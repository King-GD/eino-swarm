package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestResponsesDialTimeoutRecoversBeforePosting(t *testing.T) {
	for _, tc := range []struct {
		name               string
		alwaysTimeout      bool
		stopDuringRecovery bool
		isolate            bool
		wantDials          int32
		wantPosts          int32
		wantBackoffs       int32
	}{
		{name: "managed model delivers one request", wantDials: 2, wantPosts: 1, wantBackoffs: 1},
		{name: "second dial timeout retains its cause", alwaysTimeout: true, wantDials: 2, wantBackoffs: 1},
		{name: "stop during reconnect admission", stopDuringRecovery: true, wantDials: 1, wantBackoffs: 1},
		{name: "isolated caller owns its retry", isolate: true, wantDials: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dials, posts, backoffs atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				posts.Add(1)
				var body struct {
					Stream     bool
					ToolEvents struct{ Version string } `json:"tool_events"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != http.MethodPost ||
					r.URL.Path != "/v1/responses" || !body.Stream || body.ToolEvents.Version != "2" {
					t.Errorf("request lost its Responses route or negotiated fields: %s %s body=%+v err=%v", r.Method, r.URL.Path, body, err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", responsesTimeoutFixture)
			}))
			t.Cleanup(endpoint.Close)

			// A real net.Dialer owns its timeout while waiting for this
			// keyless loopback resolver. No external DNS or route is used.
			resolver, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = resolver.Close() })
			dialer := &net.Dialer{}
			silent := &net.Dialer{Timeout: 150 * time.Millisecond, Resolver: &net.Resolver{
				PreferGo: true,
				Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return dialer.DialContext(ctx, network, resolver.LocalAddr().String())
				},
			}}
			firstCause := make(chan error, 1)
			base := chatTransport(time.Second)
			base.Proxy = nil
			base.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				attempt := dials.Add(1)
				if attempt == 1 || tc.alwaysTimeout {
					conn, err := silent.DialContext(ctx, "tcp4", "sse-fixture.invalid.:8080")
					if attempt == 1 {
						firstCause <- err
					}
					return conn, err
				}
				return dialer.DialContext(ctx, network, address)
			}
			t.Cleanup(base.CloseIdleConnections)
			row := config.Provider{BaseURL: endpoint.URL + "/v1", Model: "fixture"}
			m := testResponsesModel(t, row)
			m.client.Transport = &idleTransport{base: base, idle: time.Second, firstByte: time.Second}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			ctx = context.WithValue(ctx, gatewayToolObserverKey{}, func(GatewayToolLifecycle) {})
			ctx = context.WithValue(ctx, reconnectBackoffKey{}, func() error {
				backoffs.Add(1)
				if tc.stopDuringRecovery {
					cancel()
				}
				return nil
			})
			if tc.isolate {
				ctx = WithIsolatedRecovery(ctx)
			}
			answer, err := runResponsesTimeoutCall(ctx, m, true)
			var dial *net.OpError
			var first error
			select {
			case first = <-firstCause:
			default:
				t.Fatal("the request never attempted its first dial")
			}
			if !errors.As(first, &dial) || dial.Op != "dial" || !dial.Timeout() || !errors.Is(first, context.DeadlineExceeded) {
				t.Fatalf("real dial test did not exercise Go's deadline alias: %T %v", first, first)
			}
			if err := resolver.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if n, _, err := resolver.ReadFrom(make([]byte, 512)); err != nil || n == 0 {
				t.Fatalf("the timed-out dial never reached loopback DNS: bytes=%d err=%v", n, err)
			}
			if dials.Load() != tc.wantDials || posts.Load() != tc.wantPosts || backoffs.Load() != tc.wantBackoffs {
				t.Errorf("unexpected dispatch after dial timeout: dials=%d posts=%d backoffs=%d ctx=%v err=%v",
					dials.Load(), posts.Load(), backoffs.Load(), ctx.Err(), err)
			}
			switch {
			case tc.stopDuringRecovery:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("Stop lost its cause: %v", err)
				}
			case tc.wantPosts == 0:
				if ctx.Err() != nil || !errors.As(err, &dial) || !dial.Timeout() || !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("dial failure lost its diagnostic or caller ownership: ctx=%v err=%v", ctx.Err(), err)
				}
			default:
				if answer != "ready" || err != nil {
					t.Fatalf("healthy reconnect did not complete: answer=%q err=%v", answer, err)
				}
			}
		})
	}
}

func TestDialErrorAfterAnAssignedConnectionCannotReplayThePost(t *testing.T) {
	var posts atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) == 0 {
			t.Errorf("the first POST did not reach the handler intact: err=%v", err)
		}
		posts.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(endpoint.Close)

	// Keep the actual net/http connection hook and server POST, then model
	// the last failure a lower transport can return after using a connection.
	base := chatTransport(time.Second)
	base.Proxy = nil
	t.Cleanup(base.CloseIdleConnections)
	later := &net.OpError{Op: "dial", Net: "tcp", Err: context.DeadlineExceeded}
	m := testResponsesModel(t, config.Provider{BaseURL: endpoint.URL, Model: "fixture"})
	m.client.Transport = &idleTransport{idle: time.Second, base: responsesRoundTripper(func(req *http.Request) (*http.Response, error) {
		resp, err := base.RoundTrip(req)
		if err != nil {
			return resp, err
		}
		_ = resp.Body.Close()
		return nil, later
	})}
	ctx := context.WithValue(t.Context(), gatewayToolObserverKey{}, func(GatewayToolLifecycle) {})
	ctx = context.WithValue(ctx, reconnectBackoffKey{}, func() error {
		t.Error("ambiguous dispatch incorrectly asked for a replacement")
		return nil
	})
	_, err := runResponsesTimeoutCall(ctx, m, true)
	if !errors.Is(err, later) || posts.Load() != 1 {
		t.Fatalf("later dial failure replayed or obscured a dispatched POST: posts=%d err=%v", posts.Load(), err)
	}
}
