package provider

import (
	"encoding/json"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestMockAskExercisesLabelDerivedAndReservedOptionIDs(t *testing.T) {
	msg := mockAskMessage(1)
	if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != askUserToolName {
		t.Fatalf("want one ask_user call, got %+v", msg)
	}
	var args struct {
		Questions []struct {
			RecommendedOptionID string                       `json:"recommended_option_id"`
			Options             []map[string]json.RawMessage `json:"options"`
		} `json:"questions"`
	}
	if err := json.Unmarshal([]byte(msg.ToolCalls[0].Function.Arguments), &args); err != nil {
		t.Fatal(err)
	}
	if len(args.Questions) != 1 || len(args.Questions[0].Options) != 3 {
		t.Fatalf("want two choices and a model-provided Other, got %+v", args)
	}
	options := args.Questions[0].Options
	if args.Questions[0].RecommendedOptionID != "safer" || string(options[1]["id"]) != `"safer"` {
		t.Fatalf("the offline flow must exercise moving the recommended choice: %+v", args)
	}
	if _, exists := options[0]["id"]; exists {
		t.Fatal("the label-derived choice must omit id so E2E keeps exercising host normalization")
	}
	if string(options[0]["label"]) != `"Prefer the faster path"` {
		t.Fatalf("the label-derived choice changed: %s", options[0]["label"])
	}
	if string(options[2]["id"]) != `"other"` {
		t.Fatal("the offline flow must exercise the model-provided reserved ID")
	}
}

func TestMockPlanningAsksBeforeItProposes(t *testing.T) {
	msgs := []*schema.Message{
		schema.SystemMessage("You are planning. Implementation tools are not mounted."),
		schema.UserMessage("draft the approach"),
	}
	first := mockAskOrPlan(1, msgs)
	if first == nil || len(first.ToolCalls) != 1 || first.ToolCalls[0].Function.Name != askUserToolName {
		t.Fatalf("planning must ask first, got %+v", first)
	}
	msgs = append(msgs, first, schema.ToolMessage(`{"ok":true}`, first.ToolCalls[0].ID))
	second := mockAskOrPlan(2, msgs)
	if second == nil || len(second.ToolCalls) != 1 || second.ToolCalls[0].Function.Name != proposePlanToolName {
		t.Fatalf("after the answer, planning must propose, got %+v", second)
	}
}

func TestMockAskStaysOffUnlessEnabled(t *testing.T) {
	msgs := []*schema.Message{schema.UserMessage("do the work")}
	if got := mockAskOrPlan(1, msgs); got != nil {
		t.Fatalf("a normal mock run must not ask, got %+v", got)
	}
}
