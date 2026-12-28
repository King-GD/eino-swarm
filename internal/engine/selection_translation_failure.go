package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
)

var errTranslationDeadline = fmt.Errorf("selection translation: %w", context.DeadlineExceeded)

// TranslationFailure is shared by HTTP and paired phones. A provider error can
// contain the full prompt, credentials or a private URL. Never serialize it.
type TranslationFailure struct {
	Reason     string `json:"reason"`
	Seconds    int    `json:"seconds,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
}

func DescribeTranslationFailure(err error) TranslationFailure {
	var first provider.FirstByteTimeoutError
	var idle provider.IdleTimeoutError
	var network net.Error
	switch status := provider.HTTPStatus(err); {
	case errors.As(err, &first):
		return TranslationFailure{Reason: "first_byte", Seconds: int(first.Wait / time.Second)}
	case errors.As(err, &idle):
		return TranslationFailure{Reason: "idle", Seconds: int(idle.Idle / time.Second)}
	case errors.Is(err, errTranslationDeadline):
		return TranslationFailure{Reason: "deadline", Seconds: int(selectionTranslationTimeout / time.Second)}
	case isModelRequestBlocked(err):
		return TranslationFailure{Reason: "blocked"}
	case status >= 400 && status <= 599:
		return TranslationFailure{Reason: "http", HTTPStatus: status}
	case errors.Is(err, context.DeadlineExceeded):
		return TranslationFailure{Reason: "timeout"}
	case errors.Is(err, provider.ErrAccountLoginRequired):
		return TranslationFailure{Reason: "login"}
	case errors.Is(err, provider.ErrModelPolicy), errors.Is(err, provider.ErrAccountModelsUnavailable):
		return TranslationFailure{Reason: "model"}
	case errors.Is(err, errTranslationFormat):
		return TranslationFailure{Reason: "format"}
	case errors.Is(err, ErrSelectionTranslationUnavailable):
		return TranslationFailure{Reason: "empty"}
	case errors.As(err, &network):
		if network.Timeout() {
			return TranslationFailure{Reason: "timeout"}
		}
		return TranslationFailure{Reason: "connection"}
	default:
		return TranslationFailure{Reason: "unknown"}
	}
}
