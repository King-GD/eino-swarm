package swarm

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

type certifiedWorkerReset struct{ allowed bool }

func (e certifiedWorkerReset) Error() string               { return "recorded model stream reset" }
func (e certifiedWorkerReset) WorkerStreamRetryable() bool { return e.allowed }

func TestWorkerModelRetryKeepsInputAndFencesPartialTools(t *testing.T) {
	for _, tc := range []struct {
		name    string
		msg     *schema.Message
		cause   error
		stopped bool
		retry   bool
	}{
		{name: "reasoning and answer", msg: &schema.Message{ReasoningContent: "Inspecting.", Content: "Partial answer."}, cause: certifiedWorkerReset{allowed: true}, retry: true},
		{name: "tool fragment", msg: &schema.Message{ToolCalls: []schema.ToolCall{{}}}, cause: certifiedWorkerReset{allowed: true}},
		{name: "terminal frame", msg: &schema.Message{ResponseMeta: &schema.ResponseMeta{FinishReason: "stop"}}, cause: certifiedWorkerReset{allowed: true}},
		{name: "uncertified surface", cause: certifiedWorkerReset{}},
		{name: "plain text is not a model transport receipt", cause: errors.New("stream error: stream ID 1; INTERNAL_ERROR; received from peer")},
		{name: "Stop during streaming", cause: certifiedWorkerReset{allowed: true}, stopped: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := &adk.ChatModelAgentState{Messages: []*schema.Message{schema.ToolMessage("recorded result", "inspection")}}
			middleware := &workerModelInput{}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ctx, rewritten, err := middleware.BeforeModelRewriteState(ctx, state, nil)
			if err != nil || rewritten != state || middleware.rounds.Load() != 1 {
				t.Fatalf("worker model input was not captured: %v", err)
			}
			reader, writer := schema.Pipe[*schema.Message](2)
			if tc.msg != nil {
				writer.Send(tc.msg, nil)
			}
			writer.Send(nil, tc.cause)
			writer.Close()
			out := recoverWorkerModelStream(ctx, reader)
			defer out.Close()
			state.Messages[0].Content = "later middleware state"
			if tc.stopped {
				cancel()
			}
			if tc.msg != nil {
				msg, err := out.Recv()
				if err != nil || msg != tc.msg {
					t.Fatalf("worker lost live output: %v", err)
				}
			}
			_, err = out.Recv()
			var reset *workerModelReset
			if errors.As(err, &reset) != tc.retry || !errors.Is(err, tc.cause) || err.Error() != tc.cause.Error() {
				t.Fatalf("wrong reset verdict or lost original error: %v", err)
			}
			if tc.retry && (len(reset.input) != 1 || reset.input[0].ToolCallID != "inspection" || reset.input[0].Content != "recorded result") {
				t.Fatalf("retry dropped the preceding tool receipt: %v", reset.input)
			}
		})
	}
	t.Run("ordinary readers have no worker replay input", func(t *testing.T) {
		reader := schema.StreamReaderFromArray([]*schema.Message{})
		if got := recoverWorkerModelStream(t.Context(), reader); got != reader {
			t.Fatal("an ordinary model reader acquired worker replay")
		}
	})
}

func TestJoiningFailedWorkerRunClosesAnyRemainingStream(t *testing.T) {
	events, output := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	reader, writer := schema.Pipe[*schema.Message](1)
	output.Send(nil)
	output.Send(&adk.AgentEvent{Output: &adk.AgentOutput{MessageOutput: &adk.MessageVariant{IsStreaming: true, MessageStream: reader}}})
	output.Close()
	joinWorkerModelRun(events)
	if !writer.Send(nil, io.EOF) {
		t.Fatal("a leftover stream remained open after joining the old runner")
	}
	writer.Close()
}
