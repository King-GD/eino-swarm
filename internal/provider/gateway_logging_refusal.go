package provider

import (
	"context"
	"errors"
	"net/http"
)

const gatewayLoggingUnavailableCode = "logging_unavailable"

type gatewayResponseMetadata struct {
	status    int
	requestID string
}

// GatewayLoggingUnavailableError means the Gateway refused to journal the
// request or one of its later operations. The public code covers both phases.
type GatewayLoggingUnavailableError struct{ cause error }

func (*GatewayLoggingUnavailableError) Error() string {
	return "Gateway request logging is temporarily unavailable. The request outcome is unknown."
}

func (e *GatewayLoggingUnavailableError) Unwrap() error { return e.cause }

func IsGatewayLoggingUnavailable(err error) bool {
	var failure *GatewayLoggingUnavailableError
	return errors.As(err, &failure)
}

func (r *recordingModel) recordGatewayLoggingRefusal(ctx context.Context, route *routeRejection, recorder Recorder, err error) error {
	if err == nil {
		return nil
	}
	response := route.gatewayResponse.Load()
	if response == nil || (response.status != http.StatusServiceUnavailable && response.status != http.StatusOK) ||
		modelAPIErrorCode(err) != gatewayLoggingUnavailableCode {
		return err
	}
	if recorder != nil {
		recorder(CallRecord{AgentID: r.agentID, WorkerGeneration: r.workerGeneration(ctx), ModelAttemptRejection: &ModelAttemptRejection{
			RequestID: response.requestID, HTTPStatus: response.status, Code: gatewayLoggingUnavailableCode,
			Phase: "unknown", Action: responsesStopOnRejection,
		}})
	}
	return &GatewayLoggingUnavailableError{cause: err}
}
