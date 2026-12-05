package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/schema"
)

func TestResponsesStopAfterPreflightRefusalPreventsStatelessFallback(t *testing.T) {
	const requestID = "abcdefabcdefabcdefabcdefabcdefab"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("X-Request-ID", requestID)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"code":"response_state_unavailable","message":"response state storage is unavailable"}}`)
	}))
	t.Cleanup(server.Close)
	inner := testResponsesModel(t, config.Provider{BaseURL: server.URL, Model: "fixture"}).withContinuation(&ResponsesContinuation{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var seen *ModelAttemptRejection
	m := &recordingModel{
		inner: inner,
		rec: func(call CallRecord) {
			if call.ModelAttemptRejection != nil {
				seen = call.ModelAttemptRejection
				cancel()
			}
		},
	}
	_, err := m.Generate(ctx, []*schema.Message{schema.UserMessage("Test one bounded model request.")})
	if !errors.Is(err, context.Canceled) || requests.Load() != 1 {
		t.Fatalf("Stop dispatched a second request: err=%v requests=%d", err, requests.Load())
	}
	if seen == nil || seen.RequestID != requestID || seen.Phase != "preflight" || seen.Action != responsesRebuildWithoutStore {
		t.Fatalf("original rejection evidence was lost: %+v", seen)
	}
}

func TestResponsesRejectionOnlyRecordsApprovedMetadata(t *testing.T) {
	var seen []ModelAttemptRejection
	ctx := context.WithValue(t.Context(), responsesRejectionObserverKey{}, func(record ModelAttemptRejection) { seen = append(seen, record) })
	resp := &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{"X-Request-Id": {"invalid request id"}}}
	missing := responsesHTTPError(http.StatusNotFound, "404", []byte(`{"error":{"code":"opaque server data","param":"previous_response_id","message":"private body"}}`))
	recordResponsesRejection(ctx, resp, missing, true, responsesRebuildHistory)
	want := ModelAttemptRejection{HTTPStatus: http.StatusNotFound, Code: "previous_response_unavailable", Phase: "preflight", Action: responsesRebuildHistory}
	if len(seen) != 1 || seen[0] != want {
		t.Fatalf("untrusted fields escaped the rejection diagnostic: %+v", seen)
	}
	recordResponsesRejection(ctx, resp, missing, false, responsesStopOnRejection)
	recordResponsesRejection(ctx, resp, errors.New("arbitrary refusal"), true, responsesRebuildHistory)
	recordResponsesRejection(t.Context(), resp, missing, true, responsesRebuildHistory)
	recordResponsesRejection(ctx, nil, missing, true, responsesRebuildHistory)
	if len(seen) != 1 {
		t.Errorf("a missing observer or unverified refusal emitted an event: %+v", seen)
	}
}
