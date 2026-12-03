package remote

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The phone needs evidence that a quiet check ran both on the live wait and
// after reopening the conversation, since a quiet run has no findings to show.
func TestPhoneWaitShowsTheLastQuietCheck(t *testing.T) {
	const everyS = 300
	for _, trigger := range []string{"automatic", "run_now"} {
		t.Run(trigger, func(t *testing.T) {
			t.Setenv("ZWAI_MOCK_SCHEDULE_QUIET", "1")
			e := testEngine(t)
			th, err := e.CreateThread("waiting", "", "")
			if err != nil {
				t.Fatal(err)
			}
			visible := &store.Turn{ThreadID: th.ID, Status: store.TurnDone, Final: "Visible result"}
			if err := e.Store().CreateTurn(visible); err != nil {
				t.Fatal(err)
			}
			wake, err := e.CreateSchedule(engine.ScheduleInput{
				Kind: store.ScheduleThread, ThreadID: th.ID, EveryS: everyS,
				Title: "Recurring check", Prompt: "Check the current status.",
				CreatedBy: store.ScheduleCreatedHuman,
			})
			if err != nil {
				t.Fatal(err)
			}
			assertWake := func(view *WakeView, wantNext, wantLast string) {
				t.Helper()
				if view == nil || view.ID != wake.ID || view.NextRunAt != wantNext {
					t.Fatalf("phone wait = %+v, want schedule %s and next check %s", view, wake.ID, wantNext)
				}
				raw, err := json.Marshal(view)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]string
				if err := json.Unmarshal(raw, &fields); err != nil {
					t.Fatal(err)
				}
				if got, present := fields["last_run_at"]; got != wantLast || present != (wantLast != "") {
					t.Fatalf("last_run_at in %s, want %q (omit when empty)", raw, wantLast)
				}
			}

			phone := newFollowupRelay(t, e)
			ready := phone.rpc(t, Request{ID: "watch", Op: OpWatch, ThreadID: th.ID})
			if !ready.OK || ready.Status == nil || !ready.Status.Waiting {
				t.Fatalf("phone never saw the initial wait: %+v", ready)
			}
			assertWake(ready.Status.Wake, wake.NextRunAt.UTC().Format(time.RFC3339), "")

			if trigger == "automatic" {
				if err := e.Store().UpdateSchedule(wake.ID, map[string]any{"next_run_at": time.Now().UTC().Add(-time.Minute)}); err != nil {
					t.Fatal(err)
				}
				e.StartScheduler()
			} else if run := phone.rpc(t, Request{ID: "run", Op: OpRunNow, ThreadID: th.ID}); !run.OK {
				t.Fatalf("phone could not run the check immediately: %+v", run)
			}

			var terminal Response
			deadline := time.After(5 * time.Second)
			for i := 0; terminal.Event == nil; i++ {
				if i == len(phone.seen) {
					phone.receive(t, deadline)
				}
				if frame := phone.seen[i]; frame.Event != nil && (frame.Event.Kind == "done" || frame.Event.Kind == "error") {
					terminal = frame
				}
			}
			if terminal.Event.Kind != "done" || terminal.Status == nil || !terminal.Status.Waiting || terminal.Status.Running {
				t.Fatalf("phone never saw the check return to waiting: %+v", terminal)
			}

			waitFor(t, func() bool {
				runs, err := e.Store().ListRuns(wake.ID)
				if err != nil {
					t.Fatal(err)
				}
				return len(runs) == 1 && runs[0].TurnID == terminal.Event.TurnID && runs[0].Status == store.ScheduleRunQuiet && !runs[0].Unread
			}, "the durable quiet check")
			turn, err := e.Store().GetTurn(terminal.Event.TurnID)
			if err != nil || !turn.Quiet {
				t.Fatalf("scheduled turn was not marked quiet: %+v, err=%v", turn, err)
			}
			row, err := e.Store().GetSchedule(wake.ID)
			if err != nil {
				t.Fatal(err)
			}
			if row.LastRunAt == nil || !row.NextRunAt.Equal(row.LastRunAt.Add(everyS*time.Second)) {
				t.Fatalf("check did not retain its recurring cadence: %+v", row)
			}
			wantNext, wantLast := row.NextRunAt.UTC().Format(time.RFC3339), row.LastRunAt.UTC().Format(time.RFC3339)
			assertWake(terminal.Status.Wake, wantNext, wantLast)

			opened := phone.rpc(t, Request{ID: "open", Op: OpOpen, ThreadID: th.ID})
			if !opened.OK || opened.Detail == nil || !opened.Detail.Waiting {
				t.Fatalf("reopening the conversation lost its parked wait: %+v", opened)
			}
			assertWake(opened.Detail.Wake, wantNext, wantLast)
			previews := opened.Detail.Turns
			if len(previews) != 2 || previews[0].ID != visible.ID || previews[1].ID != turn.ID {
				t.Fatalf("reopening lost or reordered the turn previews: %+v", previews)
			}
			visibleJSON, err := json.Marshal(previews[0])
			if err != nil || bytes.Contains(visibleJSON, []byte(`"quiet"`)) {
				t.Fatalf("an ordinary result gained a quiet field: %s, err=%v", visibleJSON, err)
			}
			quietJSON, err := json.Marshal(previews[1])
			if err != nil || !bytes.Contains(quietJSON, []byte(`"quiet":true`)) {
				t.Fatalf("a quiet check without its live events could be mistaken for a visible result: %s, err=%v", quietJSON, err)
			}
		})
	}
}
