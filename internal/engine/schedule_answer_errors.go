package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
)

// A forbidden request cannot be resolved by resending the same input. Only
// an explicit guard or content filter response establishes a safety refusal.
func (failure *scheduleAnswerError) setRequestError(err error) {
	failure.Cause = err
	switch {
	case provider.HTTPStatus(err) == http.StatusForbidden:
		failure.Code, failure.Detail = "classification_blocked", "forbidden"
		if isModelRequestBlocked(err) {
			failure.Detail = "security_guard"
		}
	case isModelRequestBlocked(err):
		failure.Code, failure.Detail = "classification_blocked", "content_filter"
	}
}

// Upstream errors can quote the entire private request. Retain only typed
// diagnostics in Trace, without changing the error used for recovery.
func scheduleAnswerTraceError(err error) error {
	var header provider.FirstByteTimeoutError
	var idle provider.IdleTimeoutError
	switch status := provider.HTTPStatus(err); {
	case status >= 300:
		return fmt.Errorf("answer verification: HTTP %d %s", status, http.StatusText(status))
	case isModelRequestBlocked(err):
		return errors.New(modelRequestBlocked)
	case errors.As(err, &header):
		return fmt.Errorf("provider: no first byte within %s", header.Wait)
	case errors.As(err, &idle):
		return idle
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, provider.ErrInvalidDecisionResponse):
		return provider.ErrInvalidDecisionResponse
	default:
		return errors.New("answer verification request failed")
	}
}
