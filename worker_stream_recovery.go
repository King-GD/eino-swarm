package swarm

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

type workerModelInputKey struct{}

// Capture the ADK state after worker steering but before request-only host
// middleware. A new runner rebuilds the request-only layers around this state.
type workerModelInput struct {
	adk.BaseChatModelAgentMiddleware
	rounds atomic.Int32
}

func (m *workerModelInput) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.TypedModelContext[*schema.Message]) (context.Context, *adk.ChatModelAgentState, error) {
	m.rounds.Add(1)
	input := cloneMessages(state.Messages)
	return context.WithValue(ctx, workerModelInputKey{}, input), state, nil
}

type workerModelReset struct {
	cause error
	input []*schema.Message
}

func (e *workerModelReset) Error() string { return e.cause.Error() }
func (e *workerModelReset) Unwrap() error { return e.cause }

// Only the provider can certify the particular wire failure and request
// surface. Partial tool output and terminal frames also fence local replay.
func recoverWorkerModelStream(ctx context.Context, stream *schema.StreamReader[*schema.Message]) *schema.StreamReader[*schema.Message] {
	input, _ := ctx.Value(workerModelInputKey{}).([]*schema.Message)
	if len(input) == 0 {
		return stream
	}
	var blocked bool
	return schema.StreamReaderWithConvert(stream, func(msg *schema.Message) (*schema.Message, error) {
		if msg != nil && (len(msg.ToolCalls) != 0 || msg.ResponseMeta != nil && msg.ResponseMeta.FinishReason != "") {
			blocked = true
		}
		return msg, nil
	}, schema.WithErrWrapper(func(err error) error {
		var receipt interface {
			error
			WorkerStreamRetryable() bool
		}
		if !blocked && ctx.Err() == nil && errors.As(err, &receipt) && receipt.WorkerStreamRetryable() {
			return &workerModelReset{cause: err, input: input}
		}
		return err
	}))
}

// An error from the ADK iterator precedes its close. Join the failed runner
// before a replacement can update the handle's history or receive steering.
func joinWorkerModelRun(iter *adk.AsyncIterator[*adk.AgentEvent]) {
	for ev, ok := iter.Next(); ok; ev, ok = iter.Next() {
		if ev != nil && ev.Output != nil && ev.Output.MessageOutput != nil {
			if stream := ev.Output.MessageOutput.MessageStream; stream != nil {
				stream.Close()
			}
		}
	}
}
