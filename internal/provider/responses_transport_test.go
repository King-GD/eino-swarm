package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/schema"
)

func TestResponsesGatewayHeartbeatsDoNotInterruptCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, frame string
	}{
		{"comment", ": keepalive\n\n"},
		{"empty data", "data:\n\n"},
		{"whitespace data", "data:   \r\ndata: \t\r\n\r\n"},
		{"name without data", "event: aigateway.tool\nid: heartbeat\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The Gateway native proxy forwards empty-data frames as-is.
			// The completion deliberately has no explicit event name.
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "%sdata: {\"type\":\"response.completed\",\"response\":%s}\n\n", tc.frame, responsesTimeoutFixture)
			}))
			t.Cleanup(srv.Close)
			m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
			msg, err := runResponsesTimeoutCall(t.Context(), m, true)
			if err != nil || msg != "ready" {
				t.Fatalf("heartbeat interrupted the completion: content=%q err=%v", msg, err)
			}
		})
	}
}

func TestResponsesBytesRetireAnAlreadyDispatchedIdleCallback(t *testing.T) {
	allowCompletion := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"rea\"}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-allowCompletion:
			fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", responsesTimeoutFixture)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture", TimeoutSeconds: 60})
	transport := m.client.Transport
	var body *idleBody
	m.client.Transport = responsesRoundTripper(func(req *http.Request) (*http.Response, error) {
		resp, err := transport.RoundTrip(req)
		if err == nil {
			body = resp.Body.(*idleBody)
		}
		return resp, err
	})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stream, err := m.Stream(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := stream.Recv()
	if err != nil || first.Content != "rea" {
		stream.Close()
		t.Fatalf("the stream did not publish fresh body bytes: msg=%+v err=%v", first, err)
	}
	// Dispatch the real callback after Read published progress, the ordering
	// possible when a previous AfterFunc stopped waiting for its deadline
	// before Read reset the timer but only acquired the body lock afterwards.
	// Wall-clock scheduling of two goroutines cannot establish this ordering.
	body.onIdle()
	close(allowCompletion)
	rest, err := responsesReadAll(t, stream)
	if err != nil {
		t.Fatalf("the old callback disconnected an active response: %v", err)
	}
	msg, err := schema.ConcatMessages(append([]*schema.Message{first}, rest...))
	if err != nil || msg.Content != "ready" {
		t.Fatalf("the terminal did not finish the same response: msg=%+v err=%v", msg, err)
	}
}

func TestGatewayResponsesHeaderTimeoutDoesNotRepeatSentPOST(t *testing.T) {
	const firstByte = 250 * time.Millisecond
	var dispatched atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Stream     bool
			ToolEvents struct{ Version string } `json:"tool_events"`
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read negotiated POST: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal(raw, &body); err != nil || !body.Stream || body.ToolEvents.Version != "2" {
			t.Errorf("unexpected negotiated POST: %+v, %v", body, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		dispatched.Add(1)
		// The service has received the POST. No response header means the
		// client's knowledge of dispatch is incomplete, not that dispatch failed.
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	m, err := newResponsesModelWithClient(config.Provider{BaseURL: srv.URL, Model: "fixture"}, chatHTTPClient(time.Second, firstByte))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, gatewayToolObserverKey{}, func(GatewayToolLifecycle) {})
	stream, err := m.Stream(ctx, []*schema.Message{schema.UserMessage("Read the fixture status.")})
	if stream != nil {
		stream.Close()
	}
	var timeout FirstByteTimeoutError
	if dispatched.Load() != 1 || !errors.As(err, &timeout) || timeout.Wait != firstByte || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("header timeout should retain its configured budget and the one sent POST: dispatched=%d err=%v", dispatched.Load(), err)
	}
}

func TestGatewayResponsesIdleAfterSettledReceiptRetainsBothCauses(t *testing.T) {
	const requestID = "0123456789abcdef0123456789abcdef"
	const idle = 250 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-ID", requestID)
		for _, status := range []string{"started", "completed"} {
			fmt.Fprintf(w, "event: aigateway.tool\ndata: "+`{"type":"aigateway.tool","version":"2","request_id":%q,"kind":"lifecycle","call_id":"fixture","tool_name":"inventory_lookup","status":%q}`+"\n\n",
				requestID, status)
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	m, err := newResponsesModelWithClient(config.Provider{BaseURL: srv.URL, Model: "fixture"}, chatHTTPClient(idle, time.Second))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var statuses []string
	ctx = context.WithValue(ctx, gatewayToolObserverKey{}, func(event GatewayToolLifecycle) {
		statuses = append(statuses, event.Status)
	})
	stream, err := m.Stream(ctx, []*schema.Message{schema.UserMessage("Read the fixture status.")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = responsesReadAll(t, stream)
	var hosted *HostedToolStreamError
	var timeout IdleTimeoutError
	if !errors.As(err, &hosted) || !hosted.Interrupted || !errors.As(err, &timeout) || timeout.Idle != idle ||
		!isBackoffFailure(err) || len(statuses) != 2 || statuses[0] != "started" || statuses[1] != "completed" {
		t.Fatalf("idle should preserve its cause and both Gateway receipts: statuses=%v err=%v", statuses, err)
	}
}
