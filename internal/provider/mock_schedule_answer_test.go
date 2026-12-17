package provider

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestMockScheduleAnswerPolicyUsesItsReadOnlyRole(t *testing.T) {
	out, err := newMockModel("schedule-answer-policy").Generate(context.Background(), []*schema.Message{schema.SystemMessage("classify the scripted candidate"), schema.UserMessage(`{"messages":["The inspection finished."]}`)})
	if err != nil || out.Content != `{"claims":[]}` || len(out.ToolCalls) != 0 {
		t.Fatalf("read-only role fell into the worker script: %+v %v", out, err)
	}
}

func TestMockScheduleAnswerIncludesVerdictOnlyForScheduledTask(t *testing.T) {
	for _, tc := range []struct{ input, output string }{
		{`{"messages":["unchanged"],"scheduled_task":"observe"}`, `{"claims":[],"scheduled_result":"answer"}`},
		{`{"messages":["scheduled_task"]}`, `{"claims":[]}`},
		{`{"messages":[],"scheduled_task":null}`, `{"claims":[]}`},
	} {
		out, err := newMockModel("schedule-answer-policy").Generate(t.Context(), []*schema.Message{schema.UserMessage(tc.input)})
		if err != nil || out == nil || out.Content != tc.output || len(out.ToolCalls) != 0 {
			t.Fatalf("result=%+v err=%v", out, err)
		}
	}
}
