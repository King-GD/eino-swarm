package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

func TestGoalActivityUsesCanonicalActionsAndEvidenceWithoutTransportNoise(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Activity", "", "")
	if err != nil {
		t.Fatal(err)
	}
	post := func(turn, kind, body, id, agent string) {
		t.Helper()
		if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn, Kind: kind, AgentID: agent, ToolCallID: id, Text: body}); err != nil {
			t.Fatal(err)
		}
	}
	const manager = swarm.DefaultManagerID
	read := func(turn string) goalActivity {
		t.Helper()
		result, err := e.goalActivity(th.ID, turn)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	for _, test := range []struct{ turn, call, result string }{
		{"first", `exec({"command":"pwd","cwd":"."})`, `{"exit_code":0,"elapsed_ms":1,"stdout":"a"}`},
		{"same", `exec({ "cwd":".", "command": "pwd"})`, `{"stdout":"a","elapsed_ms":5,"exit_code":0,"__zwai_graph_source_ref":11}`},
		{"different", `exec({"command":"pwd","cwd":"."})`, `{"exit_code":0,"elapsed_ms":1,"stdout":"b"}`},
		{"plain", `read({})`, "a full observation"},
	} {
		post(test.turn, "tool_call", test.call, test.turn, manager)
		post(test.turn, "tool_result", test.result, test.turn, manager)
	}
	got := read("first")
	if !got.counted || got.waitOnly || got.advanced || got.digest != read("same").digest || got.digest == read("different").digest || got.digest == read("plain").digest {
		t.Error("incorrect action or result comparison")
	}
	post("report", KindGoalProgress, `{"advanced":false}`, "", manager)
	if a := read("report"); !a.counted || a.advanced {
		t.Fatalf("repeated report advanced %+v", a)
	}
	post("report", KindGoalProgress, `{"advanced":true}`, "", manager)
	if !read("report").advanced {
		t.Fatal("missed actual advancement")
	}
	post("worker", "finished", "ready", "", "worker")
	if !read("worker").advanced {
		t.Fatal("missed worker settlement")
	}
	for i := 0; i <= goalActivityLimit; i++ {
		post("busy", "tool_call", "read({})", "r", manager)
	}
	if !read("busy").advanced {
		t.Fatal("partial comparison could trigger a false hold")
	}
	post("broken", KindGoalProgress, "{", "", manager)
	if _, err := e.goalActivity(th.ID, "broken"); err == nil {
		t.Fatal("invalid state counted as idle")
	}
	rt := e.runtimeFor(th.ID)
	if _, _, err := rt.nextGoalAction(&store.Turn{ID: "broken"}); err == nil {
		t.Fatal("corrupt evidence ignored")
	}
	if cue, hold, err := rt.nextGoalAction(&store.Turn{ID: "report"}); err != nil || cue != "" || hold != "" {
		t.Fatalf("advance did not continue: %q %q %v", cue, hold, err)
	}
	if cue, hold, err := rt.nextGoalAction(&store.Turn{ID: "first"}); err != nil || cue != "" || hold != "" {
		t.Fatalf("no prior window: %q %q %v", cue, hold, err)
	}
}

func TestGoalCannotSilentlyPursueAfterLosingActivityOrRetryEvidence(t *testing.T) {
	for _, kind := range []string{"missing-retry", "malformed-progress"} {
		t.Run(kind, func(t *testing.T) {
			e := newTestEngine(t)
			th, err := e.CreateThread("Missing recovery data", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.SetThreadGoal(th.ID, "Verify remaining work."); err != nil {
				t.Fatal(err)
			}
			tr := &store.Turn{ThreadID: th.ID, GoalContinue: true, Status: store.TurnDone}
			if err := e.store.CreateTurn(tr); err != nil {
				t.Fatal(err)
			}
			want := "model_retry_state_unavailable"
			if kind == "missing-retry" {
				if e.allowGoalModelRetry(tr, errors.New("status code: 503")) {
					t.Fatal("missing terminal receipt was retried")
				}
			} else {
				want = "goal_progress_unavailable"
				if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: tr.ID, Kind: KindGoalProgress, AgentID: swarm.DefaultManagerID, Text: "{"}); err != nil {
					t.Fatal(err)
				}
				e.runtimeFor(th.ID).continueGoal(store.TurnDone)
			}
			current, err := e.store.GetThread(th.ID)
			if err != nil || !current.GoalCapped || current.GoalIdle || current.GoalBlocked || current.GoalPauseReason != want {
				t.Errorf("incorrect recovery reason: %q %v", current.GoalPauseReason, err)
			}
			if e.allowGoalModelRetry(tr, errors.New("status code: 503")) {
				t.Error("human pause overridden")
			}
		})
	}
}

func TestGoalRecoveryBlocksReorderedArgumentsUntilAFreshSuccessfulCheck(t *testing.T) {
	g := &goalRecoveryGuard{prior: map[[32]byte]bool{recoveryKey("mcp_external", `{"a":{"k":2,"q":3},"b":9007199254740993}`): true}}
	tc := &adk.ToolContext{Name: "mcp_external", CallID: "new"}
	const args = `{"b":9007199254740993,"a":{"q":3,"k":2}}`
	if !g.refuses(tc, args) || g.refuses(tc, strings.Replace(args, "993", "992", 1)) || g.refuses(nil, args) {
		t.Fatal("call identity collision")
	}
	o := &liveToolOffer{recovery: g}
	next := func(context.Context, string, ...tool.Option) (string, error) { return "called", nil }
	invoke, err := o.WrapInvokableToolCall(t.Context(), next, tc)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := invoke(t.Context(), args); err != nil || got != goalCheckEffectsResult {
		t.Fatal("invokable bypass")
	}
	stream, err := o.WrapStreamableToolCall(t.Context(), func(context.Context, string, ...tool.Option) (*schema.StreamReader[string], error) {
		t.Fatal("stream replayed")
		return nil, nil
	}, tc)
	if err != nil {
		t.Fatal(err)
	}
	r, err := stream(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if got, err := r.Recv(); err != nil || got != goalCheckEffectsResult {
		t.Fatal("streaming bypass")
	}
	inspection := &adk.ToolContext{Name: "exec", CallID: "new-check"}
	if g.refuses(inspection, `{"command":"test -d ."}`) {
		t.Fatal("independent observation refused")
	}
	failed := schema.ToolMessage(`{"exit_code":1,"failed":true}`, inspection.CallID)
	success := schema.ToolMessage(`{"exit_code":0,"failed":false}`, inspection.CallID)
	g.observe([]*schema.Message{success, schema.UserMessage("continue"), nil})
	g.observe([]*schema.Message{failed})
	g.observe([]*schema.Message{success})
	if !g.refuses(tc, args) {
		t.Fatal("stale or failed receipt cleared replay protection")
	}
	inspection.CallID = "fresh"
	if g.refuses(inspection, "{}") || !g.refuses(tc, args) {
		t.Fatal("sibling check released write in same batch")
	}
	g.observe([]*schema.Message{schema.ToolMessage(success.Content, "fresh")})
	if got, err := invoke(t.Context(), args); err != nil || got != "called" {
		t.Fatal("fresh successful check not recognized")
	}
}

func TestGoalEvidenceToolRejectsAnUnboundCallAndStripsPastIdentifiers(t *testing.T) {
	result, err := (&goalProgressTool{}).InvokableRun(t.Context(), "{}")
	if err != nil || !strings.Contains(result, `"ok":false`) {
		t.Fatal("missing manager identity accepted")
	}
	p := store.GoalProgress{Seq: 1, GoalChecklist: store.GoalChecklist{Items: []store.GoalCriterion{{Criterion: "Inspect inputs", CallID: "stale-id", Evidence: "Result read."}}}}
	if section := goalProgressSection(p); strings.Contains(section, "stale-id") || !strings.Contains(section, "Result read.") || p.Items[0].CallID == "" {
		t.Fatal("old identifiers leaked or history mutated")
	}
}

func TestGoalWaitRespectsPreemptionBetweenThePreviousEpochAndTheWait(t *testing.T) {
	reg := swarm.NewRegistry()
	// Cancellation can land at the tail of the previous epoch. Its pending
	// indication must be consumed before another blocking wait is registered.
	_, previous := reg.WithEpoch(t.Context())
	reg.Preempt()
	previous()
	turn := &store.Turn{GoalContinue: true, UserText: GoalContinueText() + " " + goalWorkerCue}
	if err := awaitGoalWorker(t.Context(), turn, reg); err != nil || reg.TakePreempt() {
		t.Fatalf("missed an earlier preemption: %v", err)
	}
}
