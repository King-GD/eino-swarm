package provider

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	openai "github.com/meguminnnnnnnnn/go-openai"
)

func TestGatewayLoggingRefusalRequiresManagedTypedWireEvidence(t *testing.T) {
	const phrase = "request logging is temporarily unavailable"
	const requestID = "0123456789abcdef0123456789abcdef"
	typed := &openai.APIError{Code: gatewayLoggingUnavailableCode, Message: phrase}
	for _, tt := range []struct {
		name    string
		managed bool
		status  int
		id      string
		cause   error
		want    bool
	}{
		{"managed refusal", true, http.StatusServiceUnavailable, requestID, typed, true},
		{"stream refusal with malformed correlation ID", true, http.StatusOK, "untrusted text", typed, true},
		{"private endpoint", false, http.StatusServiceUnavailable, requestID, typed, false},
		{"different status", true, http.StatusInternalServerError, requestID, typed, false},
		{"different code with the same wording", true, http.StatusServiceUnavailable, requestID, &openai.APIError{Code: "provider_unavailable", Message: phrase}, false},
		{"unstructured error", true, http.StatusServiceUnavailable, requestID, errors.New(phrase), false},
		{"successful attempt", true, http.StatusOK, requestID, nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, route := observeRouteRejection(t.Context(), tt.managed)
			wire := &http.Response{StatusCode: tt.status, Header: make(http.Header)}
			wire.Header.Set("X-Request-ID", tt.id)
			observeRouteResponse(httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil), wire, time.Now(), 0)
			model := &recordingModel{agentID: "manager"}
			var events []*ModelAttemptRejection
			err := model.recordGatewayLoggingRefusal(ctx, route, func(record CallRecord) {
				events = append(events, record.ModelAttemptRejection)
			}, tt.cause)
			if !tt.want {
				if err != tt.cause || len(events) != 0 {
					t.Fatalf("changed unproven outcome: %v, %v", err, events)
				}
				return
			}
			if !IsGatewayLoggingUnavailable(err) || !errors.Is(err, tt.cause) || len(events) != 1 {
				t.Fatalf("missing typed refusal or receipt: %v, %v", err, events)
			}
			id := ""
			if tt.id == requestID {
				id = tt.id
			}
			want := ModelAttemptRejection{RequestID: id, HTTPStatus: tt.status, Code: gatewayLoggingUnavailableCode,
				Phase: "unknown", Action: responsesStopOnRejection}
			if *events[0] != want {
				t.Errorf("attempt diagnostic = %+v, want %+v", events[0], want)
			}
			if err := model.recordGatewayLoggingRefusal(ctx, route, nil, tt.cause); !IsGatewayLoggingUnavailable(err) {
				t.Errorf("classification without a recorder: %v", err)
			}
		})
	}
}
