package provider

import (
	"context"
	"errors"
	"net/http"

	openai "github.com/meguminnnnnnnnn/go-openai"
)

const (
	responsesStateUnavailableCode = "response_state_unavailable"
	responsesStateCommitMessage   = "Response storage is temporarily unavailable. The gateway could not save this reply for follow-up."
)

type responsesRejectionAction string

const (
	responsesStopOnRejection     responsesRejectionAction = "stop"
	responsesRebuildHistory      responsesRejectionAction = "full_history"
	responsesReturnRefusal       responsesRejectionAction = "return_refusal"
	responsesRebuildWithoutStore responsesRejectionAction = "full_history_without_store"
)

// ModelAttemptRejection records a wire diagnostic without prompt or response
// content. Action is the decision for this refusal, recorded before a later send.
type ModelAttemptRejection struct {
	RequestID  string                   `json:"request_id,omitempty"`
	HTTPStatus int                      `json:"http_status"`
	Code       string                   `json:"code"`
	Phase      string                   `json:"phase"`
	Action     responsesRejectionAction `json:"action"`
}

type responsesRejectionObserverKey struct{}

// IsResponsesStateUnavailable recognizes the typed Responses state failure.
// The adapter owns the only recovery allowed for a proven preflight refusal.
// A 503 with this code can also follow actual model or tool execution.
func IsResponsesStateUnavailable(err error) bool {
	var api *openai.APIError
	return errors.As(err, &api) && api != nil && api.Code == responsesStateUnavailableCode
}

func (r *recordingModel) observeResponsesRejections(ctx context.Context, recorder Recorder) context.Context {
	if _, ok := r.inner.(*responsesModel); !ok || recorder == nil {
		return ctx
	}
	return context.WithValue(ctx, responsesRejectionObserverKey{}, func(event ModelAttemptRejection) {
		recorder(CallRecord{AgentID: r.agentID, WorkerGeneration: r.workerGeneration(ctx), ModelAttemptRejection: &event})
	})
}

func recordResponsesRejection(ctx context.Context, resp *http.Response, err error, preflight bool, action responsesRejectionAction) {
	observer, _ := ctx.Value(responsesRejectionObserverKey{}).(func(ModelAttemptRejection))
	if observer == nil || resp == nil {
		return
	}
	var api *openai.APIError
	if !errors.As(err, &api) || api == nil {
		return
	}
	code, _ := api.Code.(string)
	route, _ := ctx.Value(routeRejectionKey{}).(*routeRejection)
	confirmedRoute := resp.StatusCode == http.StatusServiceUnavailable && code == "provider_unavailable" &&
		route != nil && route.confirmed.Load()
	if action == responsesStopOnRejection && code != responsesStateUnavailableCode {
		if !confirmedRoute {
			return
		}
		action = responsesReturnRefusal
	}
	switch code {
	case responsesStateUnavailableCode, "provider_unavailable", "previous_response_not_found", "invalid_previous_response_id", "not_found":
	default:
		// Some providers identify a refused parent with an HTTP status
		// and parameter only. Do not copy arbitrary error data into Trace.
		code = "previous_response_unavailable"
	}
	phase := "unknown"
	switch {
	case preflight || confirmedRoute:
		phase = "preflight"
	case api.Code == responsesStateUnavailableCode && api.Message == responsesStateCommitMessage:
		phase = "response_commit"
	}
	observer(ModelAttemptRejection{
		RequestID:  streamRequestID(resp.Header),
		HTTPStatus: resp.StatusCode,
		Code:       code,
		Phase:      phase,
		Action:     action,
	})
}
