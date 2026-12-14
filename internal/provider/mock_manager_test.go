package provider

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func TestDefaultOfflineManagerStillAsksWaitsAndCompletesTheGoal(t *testing.T) {
	t.Setenv("ZWAI_MOCK_TASK_COORDINATION", "")
	SetMockAskUser(true)
	t.Cleanup(func() { SetMockAskUser(false) })
	question := managerScript(1, []*schema.Message{schema.UserMessage("work")})
	if len(question.ToolCalls) != 1 || question.ToolCalls[0].Function.Name != askUserToolName {
		t.Fatalf("question=%+v", question)
	}
	SetMockAskUser(false)
	msgs := []*schema.Message{schema.UserMessage("work"), schema.ToolMessage(`{"agent_id":"worker"}`, "spawn")}
	msgs = append(msgs, schema.ToolMessage(`{"agents":[{"agent_id":"worker","status":"running"}],"timed_out":true}`, "wait"))
	progress := managerScript(2, msgs)
	if len(progress.ToolCalls) != 1 || progress.ToolCalls[0].Function.Name != "wait_agents" || !strings.Contains(progress.Content, "1 still working") {
		t.Fatalf("progress=%+v", progress)
	}
	msgs = append(msgs, schema.ToolMessage(`{"agents":[{"agent_id":"worker","status":"finished","result":"verified"}]}`, "wait-done"), schema.SystemMessage("An open objective can call "+completeGoalToolName))
	completed := managerScript(3, msgs)
	if len(completed.ToolCalls) != 1 || completed.ToolCalls[0].Function.Name != completeGoalToolName {
		t.Fatalf("completion=%+v", completed)
	}
}

// An already-collected result must not turn a wait for a slow worker into polling.
func TestMockManagerWaitsOnlyForPendingWorkers(t *testing.T) {
	msgs := []*schema.Message{
		schema.UserMessage("work"),
		schema.ToolMessage(`{"agent_id":"done-worker","generation":1}`, "spawn-first"),
		schema.ToolMessage(`{"agent_id":"pending-worker","generation":1}`, "spawn-second"),
		schema.ToolMessage(`{"agents":[{"agent_id":"done-worker","generation":1,"status":"finished","result":"first result"},{"agent_id":"pending-worker","generation":1,"status":"running"}]}`, "wait-first"),
	}
	got := managerScript(3, msgs)
	if len(got.ToolCalls) != 1 || got.ToolCalls[0].Function.Name != "wait_agents" {
		t.Fatalf("pending worker was not waited: %+v", got)
	}
	var args struct {
		IDs []string `json:"agent_ids"`
	}
	if err := json.Unmarshal([]byte(got.ToolCalls[0].Function.Arguments), &args); err != nil {
		t.Fatal(err)
	}
	if len(args.IDs) != 1 || args.IDs[0] != "pending-worker" {
		t.Fatalf("wait includes an already-collected worker: %v", args.IDs)
	}
}

// A partial report cannot settle a worker absent from that report.
func TestMockManagerWaitsForKnownWorkersMissingFromTheLastReport(t *testing.T) {
	msgs := []*schema.Message{
		schema.UserMessage("work"),
		schema.ToolMessage(`{"agent_id":"done-worker","generation":1}`, "spawn-first"),
		schema.ToolMessage(`{"agent_id":"pending-worker","generation":1}`, "spawn-second"),
		schema.ToolMessage(`{"agents":[{"agent_id":"done-worker","generation":1,"status":"finished","result":"first result"}]}`, "wait-partial"),
	}
	got := managerScript(3, msgs)
	if len(got.ToolCalls) != 1 || got.ToolCalls[0].Function.Name != "wait_agents" {
		t.Fatalf("partial report prematurely finishes known workers: %+v", got)
	}
}

// Recording and recovery prompts can arrive after the user has steered the
// manager. The answer must still attribute the actual request to the user.
func TestOfflineManagerKeepsRequestAfterRuntimeCue(t *testing.T) {
	const request = "keep the confirmed change"
	const cue = "record the tools before answering"
	steer := schema.UserMessage("[steer] " + request)
	runtime := schema.UserMessage(cue)
	runtime.Extra = map[string]any{store.MessageSourceKey: store.MessageSourceRuntime}
	msgs := []*schema.Message{
		schema.UserMessage("initial task"),
		schema.ToolMessage(`{"agent_id":"worker"}`, "spawn"),
		schema.ToolMessage(`{"agents":[{"agent_id":"worker","status":"finished","result":"verified"}]}`, "wait"),
		steer,
		runtime,
	}
	answer := managerScript(3, msgs)
	if !strings.Contains(answer.Content, "Request: "+request) || strings.Contains(answer.Content, cue) {
		t.Fatalf("offline manager answered the runtime cue instead of the user: %s", answer.Content)
	}
	quoted := schema.UserMessage(cue)
	quoted.Extra = map[string]any{store.MessageSourceKey: store.MessageSourceHuman}
	answer = managerScript(4, append(msgs, quoted))
	if !strings.Contains(answer.Content, "Request: "+cue) {
		t.Fatalf("offline manager discarded the human's matching text: %s", answer.Content)
	}
}

func TestOfflineGoalPlansBeforeWorkAndConfirmsOnlyAfterCollection(t *testing.T) {
	t.Setenv("ZWAI_MOCK_TASK_COORDINATION", "")
	msgs := []*schema.Message{nil, schema.SystemMessage("record_goal_progress complete_goal"), schema.UserMessage("work")}
	const progress = "record_goal_progress"
	plan := managerScript(1, msgs)
	if len(plan.ToolCalls) != 1 || plan.ToolCalls[0].Function.Name != progress || !strings.Contains(plan.ToolCalls[0].Function.Arguments, `"done":false`) {
		t.Fatalf("missing open checklist: %+v", plan)
	}
	msgs = append(msgs, plan, schema.ToolMessage(`{"ok":true,"ready":false}`, plan.ToolCalls[0].ID),
		schema.ToolMessage(`{"agent_id":"a" }`, "a"),
		schema.ToolMessage(`{"agents":[{"agent_id":"a","status":"done","result":"checked"}]}`, "collected"))
	confirmed := managerScript(2, msgs)
	if len(confirmed.ToolCalls) != 1 || confirmed.ToolCalls[0].Function.Name != progress || !strings.Contains(confirmed.ToolCalls[0].Function.Arguments, `"done":true`) {
		t.Fatalf("missing final evidence: %+v", confirmed)
	}
	for _, result := range []*schema.Message{
		nil, schema.ToolMessage(`{"ok":true,"ready":true}`, "unrelated"),
		schema.ToolMessage(`{"ok":false,"ready":true}`, confirmed.ToolCalls[0].ID),
		schema.ToolMessage(`{"ok":true,"ready":false}`, confirmed.ToolCalls[0].ID),
	} {
		retry := managerScript(3, append(msgs, confirmed, result))
		if len(retry.ToolCalls) != 1 || retry.ToolCalls[0].Function.Name != progress {
			t.Fatalf("closed without a ready receipt: %v", result)
		}
	}
	msgs = append(msgs, confirmed, schema.ToolMessage(`{"ok":true,"ready":true}`, confirmed.ToolCalls[0].ID))
	done := managerScript(3, msgs)
	if len(done.ToolCalls) != 1 || done.ToolCalls[0].Function.Name != completeGoalToolName {
		t.Fatalf("checklist did not support completion %+v", done)
	}
}
