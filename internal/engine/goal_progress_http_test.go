package engine

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

const goalBaselineFixture = `{"items":[{"criterion":"Inspect all required inputs","done":false}],"next_step":"Check every assigned input."}`

func goalProgressWithReceipt(id string) string {
	return strings.Replace(goalProgressFixture, `"done":true`, `"done":true,"call_id":"`+id+`"`, 1)
}

const goalProgressFixture = `{"items":[{"criterion":"Inspect all required inputs","done":true,"evidence":"All required results were read."}]}`

func TestGoalCannotCloseASliceOrDiscardTheOriginalTarget(t *testing.T) {
	const progress = "record_goal_progress"
	const partial = `{"items":[{"criterion":"Inspect required inputs","expected":5,"observed":3,"done":false,"evidence":"Three inputs returned."},{"criterion":"Deliver the result","done":false}],"next_step":"Inspect the remaining inputs."}`
	const ready = `{"items":[{"criterion":"Inspect required inputs","expected":5,"observed":5,"done":true,"evidence":"All five checks returned."},{"criterion":"Deliver the result","done":true,"evidence":"The result was delivered."}]}`
	steps := []struct {
		id, tool, args string
		ok             bool
	}{
		{"summary", ToolCompleteGoal, `{"summary":"The current slice is done."}`, false},
		{"self-certify", progress, goalProgressFixture, false},
		{"partial", progress, partial, true},
		{"early", ToolCompleteGoal, `{}`, false},
		{"short", progress, strings.Replace(ready, `"observed":5`, `"observed":3`, 1), false},
		{"shrink", progress, strings.ReplaceAll(ready, ":5", ":3"), false},
		{"drop", progress, goalProgressFixture, false},
		{"missing", progress, strings.Replace(ready, "The result was delivered.", "", 1), false},
		{"ready", progress, ready, true},
		{"parallel", ToolCompleteGoal, `{}`, false},
		{"stale", ToolCompleteGoal, `{}`, false},
		{"confirm", progress, ready, true},
		{"final", ToolCompleteGoal, `{"summary":"All conditions checked."}`, true},
	}
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, n int, r scheduleCompletionRequest) {
		if n > 1 && n <= len(steps)+1 {
			prev := steps[n-2]
			found := false
			for _, m := range r.Messages {
				if m.Role != schema.Tool || m.ToolCallID != prev.id {
					continue
				}
				found = true
				var receipt struct{ OK *bool }
				if json.Unmarshal([]byte(m.Content), &receipt) != nil || receipt.OK == nil || *receipt.OK != prev.ok {
					t.Errorf("%s: want ok=%v, got %q", prev.id, prev.ok, m.Content)
				}
			}
			if !found {
				t.Errorf("missing %s receipt", prev.id)
			}
		}
		if n > len(steps) {
			writeContextFlowReply(w, r.Stream, map[string]any{"content": "All work accounted for."}, "stop")
			return
		}
		s := steps[n-1]
		if s.id == "parallel" {
			other := goalVerificationFixtureTool(t, "work-after", "exec", map[string]any{"command": "pwd"})
			other["index"] = 1
			writeContextFlowReply(w, r.Stream, map[string]any{"tool_calls": []any{goalVerificationFixtureTool(t, s.id, s.tool, map[string]any{}), other}}, "tool_calls")
			return
		}
		scriptedToolReply(w, r, s.id, s.tool, s.args)
	})
	e.cfg.Swarm.GoalMaxAutoTurns = 1
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	th, err := e.CreateThread("Track a full objective", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := e.StartTurn(th.ID, "/goal Inspect five inputs and deliver the result.")
	if err != nil {
		t.Fatal(err)
	}
	if end := waitForTurn(t, e, tr.ID); end.Status != store.TurnDone {
		t.Fatalf("status %s: %s", end.Status, end.Error)
	}
	if len(fixture.snapshot()) != len(steps)+1 {
		t.Fatal("unexpected model requests")
	}
	events, err := e.Store().ListTurnEvents(tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	var progressSeq int64
	var completed, stages int
	for _, ev := range events {
		switch ev.Kind {
		case "goal_progress":
			stages++
			progressSeq = ev.Seq
		case KindGoalComplete:
			completed++
			var link struct {
				ProgressSeq int64 `json:"progress_seq"`
			}
			if err := json.Unmarshal([]byte(ev.Text), &link); err != nil || link.ProgressSeq == 0 || link.ProgressSeq != progressSeq || stages != 3 {
				t.Errorf("missing link to the full acceptance snapshot: %s", ev.Text)
			}
		}
	}
	if completed != 1 || stages != 3 {
		t.Fatalf("got %d completions, %d progress records", completed, stages)
	}
}

func TestOrdinaryGoalRejectsAFailedCommandEvenWithoutACitation(t *testing.T) {
	steps := []struct{ id, name, input, expect string }{
		{"baseline", ToolGoalProgress, goalBaselineFixture, `"ready":false`},
		{"bad-command", "exec", `{"command":"exit 7"}`, `"exit_code":7`},
		{"unsupported", ToolGoalProgress, goalProgressFixture, `"ok":false`},
		{"invented", ToolGoalProgress, goalProgressWithReceipt("missing"), `"ok":false`},
		{"premature", ToolCompleteGoal, `{}`, `"goal_progress_required"`},
		{"recheck", "exec", `{"command":"exit 0"}`, `"exit_code":0`},
		{"cite-failure", ToolGoalProgress, goalProgressWithReceipt("bad-command"), `"ok":false`},
		{"bad-schema", ToolGoalProgress, `{"ready":true}`, `"ok":false`},
		{"lost-proof", ToolGoalProgress, goalProgressWithReceipt("recheck"), `"ready":true`},
		{"missing-result", ToolCompleteGoal, `{}`, `"goal_progress_required"`},
		{"proof", ToolGoalProgress, goalProgressWithReceipt("recheck"), `"ready":true`},
		{"complete", ToolCompleteGoal, `{}`, `"ok":true`},
	}
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, n int, r scheduleCompletionRequest) {
		if n > 1 && n <= len(steps)+1 {
			prev := steps[n-2]
			var got string
			for _, m := range r.Messages {
				if m.Role == schema.Tool && m.ToolCallID == prev.id {
					got = m.Content
				}
			}
			if !strings.Contains(strings.ReplaceAll(got, " ", ""), prev.expect) {
				t.Errorf("%s expected %s got %q", prev.id, prev.expect, got)
			}
		}
		if n > len(steps) {
			writeContextFlowReply(w, r.Stream, map[string]any{"content": "Inspected the outcome."}, "stop")
			return
		}
		s := steps[n-1]
		scriptedToolReply(w, r, s.id, s.name, s.input)
	})
	e.cfg.Swarm.GoalMaxAutoTurns = 1
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	// The adapter receives a successful snapshot even if its distinct tool
	// result fails to persist. Only the next fully recorded proof may close.
	if err := e.Store().DB().Exec(`CREATE TRIGGER lose_progress_result BEFORE INSERT ON events
		WHEN NEW.kind = 'tool_result' AND NEW.tool_call_id = 'lost-proof'
		BEGIN SELECT RAISE(ABORT, 'progress receipt rejected'); END`).Error; err != nil {
		t.Fatal(err)
	}
	th, err := e.CreateThread("Local evidence", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := e.StartTurn(th.ID, "/goal Inspect the local result.")
	if err != nil {
		t.Fatal(err)
	}
	if end := waitForTurn(t, e, tr.ID); end.Status != store.TurnDone {
		t.Fatal(end.Error)
	}
	done, err := e.store.ListEventsOfKind(th.ID, KindGoalComplete, 0, -1)
	last, readErr := e.store.LatestGoalProgress(t.Context(), th.ID)
	if err != nil || readErr != nil || len(done) != 1 || done[0].Seq <= last.Seq || len(fixture.snapshot()) != len(steps)+1 || last.CallID != "proof" || !last.Ready || last.Items[0].CallID != "recheck" {
		t.Fatalf("completion %v %v progress %+v %v", done, err, last, readErr)
	}
}

func TestGoalChecklistSubmissionRefreshesAfterALiveHumanEdit(t *testing.T) {
	const updated = "Inspect the revised objective."
	var e *Engine
	var tid string
	var f *scheduleCompletionHTTP
	e, f = newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, n int, r scheduleCompletionRequest) {
		switch n {
		case 1:
			scriptedToolReply(w, r, "old", ToolGoalProgress, `{"items":[{"criterion":"Retired condition","done":false}],"next_step":"Read remaining inputs."}`)
		case 2:
			if err := e.EditThreadGoal(tid, updated); err != nil {
				t.Error(err)
			}
			scriptedToolReply(w, r, "stale", ToolGoalProgress, goalProgressFixture)
		case 3:
			if seen := scriptedToolReceipt(r, "stale"); !strings.Contains(seen, `"ok":false`) || !strings.Contains(seen, updated) {
				t.Errorf("edit not shown before fresh checklist: %q", seen)
			}
			scriptedToolReply(w, r, "new-plan", ToolGoalProgress, goalBaselineFixture)
		case 4:
			scriptedToolReply(w, r, "revised", ToolGoalProgress, goalProgressFixture)
		case 5:
			if !strings.Contains(scriptedToolReceipt(r, "revised"), `"ready":true`) {
				t.Error("updated checklist refused after edit")
			}
			scriptedToolReply(w, r, "finish", ToolCompleteGoal, "{}")
		default:
			writeContextFlowReply(w, r.Stream, map[string]any{"content": "The revised work was checked."}, "stop")
		}
	})
	e.cfg.Swarm.GoalMaxAutoTurns = 1
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	th, err := e.CreateThread("A revised goal", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tid = th.ID
	tr, err := e.StartTurn(th.ID, "/goal Inspect the first request.")
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, tr.ID)
	waitSettled(t, e, tid)
	th, err = e.Store().GetThread(tid)
	p, checkErr := e.store.LatestGoalProgress(t.Context(), tid)
	if err != nil || checkErr != nil || th.Goal != updated || !th.GoalComplete || p.GoalSeq != th.GoalRevisionSeq || p.CallID != "revised" || len(f.snapshot()) != 6 {
		t.Fatalf("wrong revision %v %v completed=%v progress=%+v requests=%d", err, checkErr, th.GoalComplete, p, len(f.snapshot()))
	}
}
