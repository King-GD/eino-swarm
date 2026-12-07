package provider

import (
	"context"
	"errors"
	"strconv"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
)

type peerHTTP2ResetError struct{ cause error }

func (e *peerHTTP2ResetError) Error() string { return e.cause.Error() }
func (e *peerHTTP2ResetError) Unwrap() error { return e.cause }

// IsPeerHTTP2InternalReset reports a peer reset witnessed while reading an
// actual HTTP/2 response. A provider's error prose cannot supply that evidence.
func IsPeerHTTP2InternalReset(err error) bool {
	var reset *peerHTTP2ResetError
	return errors.As(err, &reset)
}

func tagPeerHTTP2Reset(err error) error {
	if err == nil {
		return nil
	}
	// The standard library's HTTP/2 stream error and peer sentinel are
	// private. At the wire body boundary their exact envelope identifies
	// INTERNAL_ERROR, without confusing an SSE or HTTP error body with a reset.
	id, prefix := strings.CutPrefix(err.Error(), "stream error: stream ID ")
	id, suffix := strings.CutSuffix(id, "; INTERNAL_ERROR; received from peer")
	if !prefix || !suffix {
		return err
	}
	number, parseErr := strconv.ParseUint(id, 10, 31)
	if parseErr != nil || number == 0 || strconv.FormatUint(number, 10) != id {
		return err
	}
	return &peerHTTP2ResetError{cause: err}
}

type workerRetryableStreamReset struct{ cause error }

func (e *workerRetryableStreamReset) Error() string             { return e.cause.Error() }
func (e *workerRetryableStreamReset) Unwrap() error             { return e.cause }
func (*workerRetryableStreamReset) WorkerStreamRetryable() bool { return true }

func grantWorkerStreamReset(err error) error {
	var hosted *HostedToolStreamError
	if !IsPeerHTTP2InternalReset(err) || errors.As(err, &hosted) {
		return err
	}
	return &workerRetryableStreamReset{cause: err}
}

func (r *recordingModel) canRetryWorkerStream(ctx context.Context) bool {
	observe, _ := ctx.Value(gatewayToolObserverKey{}).(func(GatewayToolLifecycle))
	if r.agentID == "" || r.agentID == swarm.DefaultManagerID || observe != nil {
		return false
	}
	if strings.HasPrefix(r.providerID, config.AccountSourcePrefix) {
		if r.roleSource == nil {
			return false
		}
		source := r.roleSource()
		// A preset can execute its configured agents and MCP calls with no
		// tool_events requested. Only the separately negotiated gateway_models
		// catalog bypasses that hosted execution in the server contract.
		if source == nil || source.catalogGroup != "original" || !source.negotiated || !source.capabilities.Allows("conversation") {
			return false
		}
	}
	switch inner := r.inner.(type) {
	case *exclusiveContentModel:
		return true
	case *responsesModel:
		return len(inner.provider.BuiltinTools) == 0
	default:
		return false
	}
}
