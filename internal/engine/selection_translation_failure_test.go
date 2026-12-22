package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	openai "github.com/meguminnnnnnnnn/go-openai"
)

func TestSelectionTranslationFailureUsesOnlyTypedEvidence(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want TranslationFailure
	}{
		{provider.FirstByteTimeoutError{Wait: 17 * time.Second, Err: context.DeadlineExceeded}, TranslationFailure{Reason: "first_byte", Seconds: 17}},
		{provider.IdleTimeoutError{Idle: 6 * time.Second}, TranslationFailure{Reason: "idle", Seconds: 6}},
		{errTranslationDeadline, TranslationFailure{Reason: "deadline", Seconds: int(selectionTranslationTimeout / time.Second)}},
		{context.DeadlineExceeded, TranslationFailure{Reason: "timeout"}},
		{&provider.ResponsesIncompleteError{Reason: provider.ResponsesContentFilter}, TranslationFailure{Reason: "blocked"}},
		{&openai.APIError{HTTPStatusCode: 403, Message: "private"}, TranslationFailure{Reason: "http", HTTPStatus: 403}},
		{provider.ErrAccountLoginRequired, TranslationFailure{Reason: "login"}},
		{provider.ErrAccountModelsUnavailable, TranslationFailure{Reason: "model"}},
		{provider.ErrModelPolicy, TranslationFailure{Reason: "model"}},
		{ErrSelectionTranslationUnavailable, TranslationFailure{Reason: "empty"}},
		{&net.DNSError{IsTimeout: true}, TranslationFailure{Reason: "timeout"}},
		{&net.DNSError{IsNotFound: true}, TranslationFailure{Reason: "connection"}},
		{errors.New("private response: 403 content_filter"), TranslationFailure{Reason: "unknown"}},
	} {
		if got := DescribeTranslationFailure(fmt.Errorf("adapter: %w", tc.err)); got != tc.want {
			t.Errorf("got %+v, want %+v", got, tc.want)
		}
	}
}
