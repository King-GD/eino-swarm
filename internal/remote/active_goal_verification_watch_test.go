package remote

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestActiveVerifiedGoalEvidenceReachesEncryptedPhoneWatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture needs a POSIX shell exit code")
	}
	for _, tc := range []struct {
		name          string
		exitCode      int
		refuseReceipt bool
		legacyFields  bool
		largeQueue    bool
		want          string
	}{
		{name: "durable failed check", exitCode: 7, want: "failed"},
		{name: "legacy goal edited into verification", exitCode: 7, legacyFields: true, want: "failed"},
		{name: "volatile successful check", exitCode: 0, refuseReceipt: true, want: "pending"},
		{name: "oversized followups do not hide the check result", exitCode: 7, largeQueue: true, want: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const callID = "read-exact-goal-status"
			command := fmt.Sprintf("exit %d", tc.exitCode)
			var modelCalls atomic.Int32
			release := make(chan struct{})
			startCheck := make(chan struct{})
			defer close(release)
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Hold the manager's next observation so the phone observes an
				// open goal after the real command has returned.
				if modelCalls.Add(1) != 1 {
					select {
					case <-release:
					case <-r.Context().Done():
					}
					return
				}
				select {
				case <-startCheck:
				case <-release:
					return
				case <-r.Context().Done():
					return
				}
				args, _ := json.Marshal(map[string]string{"command": command})
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprintf(w, "data: {\"id\":\"goal-watch-fixture\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":%q,\"type\":\"function\",\"function\":{\"name\":\"exec\",\"arguments\":%q}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", callID, args)
			}))
			t.Cleanup(endpoint.Close)
			cfg, err := config.Load(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cfg.Product.Mode = config.ProductModeLocal
			cfg.Models.Default = "goal-watch-fixture"
			cfg.Models.Providers = []config.Provider{{ID: cfg.Models.Default, BaseURL: endpoint.URL, Model: "fixture"}}
			cfg.Swarm.AutoTitle = false
			cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false
			st, err := store.Open(cfg.DBPath())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			e := engine.New(cfg, st, provider.New(cfg), slog.New(slog.NewTextHandler(io.Discard, nil)))
			t.Cleanup(e.Shutdown)
			th, err := e.CreateThread("Verify a command", "", "")
			if err != nil {
				t.Fatal(err)
			}
			verifiedGoal := fmt.Sprintf("--verify %q Verify the result.", command)
			if tc.legacyFields {
				if err := e.SetThreadGoal(th.ID, "Verify the result."); err != nil {
					t.Fatal(err)
				}
				// The older schema allowed both values to be absent. Editing a
				// still-open goal leaves its lifecycle columns untouched.
				if err := st.DB().Exec("UPDATE threads SET project_id = NULL, goal_complete = NULL WHERE id = ?", th.ID).Error; err != nil {
					t.Fatal(err)
				}
				if err := e.EditThreadGoal(th.ID, verifiedGoal); err != nil {
					t.Fatal(err)
				}
			} else if err := e.SetThreadGoal(th.ID, verifiedGoal); err != nil {
				t.Fatal(err)
			}
			if tc.refuseReceipt {
				err := st.DB().Exec(`CREATE TRIGGER refuse_watch_verifier_receipt BEFORE INSERT ON events
					WHEN NEW.kind = 'tool_result' AND NEW.tool_call_id = 'read-exact-goal-status'
					BEGIN SELECT RAISE(ABORT, 'retain the tool result only on the live wire'); END`).Error
				if err != nil {
					t.Fatal(err)
				}
			}
			link := newFollowupRelay(t, e)
			watch := Request{ID: "before-verification", Op: OpWatch, ThreadID: th.ID, CompactHistory: true, IncludeDetail: true}
			ready := link.rpc(t, watch)
			if !ready.OK || ready.Op != OpReady || ready.Detail == nil {
				t.Fatalf("watch did not open the verified goal: %+v", ready)
			}
			assertPhoneGoalVerification(t, ready.Status, "pending", nil)
			turn, err := e.StartTurn(th.ID, "Start the chosen check.")
			if err != nil {
				t.Fatal(err)
			}
			var queuedIDs []string
			if tc.largeQueue {
				// Keep the watch admission and startup frames outside the stress
				// window. The offline provider is still holding its first reply.
				deadline := time.After(5 * time.Second)
				for {
					got := link.receive(t, deadline)
					if got.Event != nil && got.Event.TurnID == turn.ID && got.Event.Kind == "generation_started" {
						break
					}
				}
				// Each draft can fit its own encrypted request. Repeating the
				// full queue in a verifier frame would drop the entire event.
				draft := strings.Repeat("x", plaintextBudget()/2+1)
				for range 2 {
					queued, err := st.EnqueueFollowup(th.ID, draft)
					if err != nil {
						t.Fatal(err)
					}
					queuedIDs = append(queuedIDs, queued.ID)
				}
			}
			close(startCheck)
			if tc.largeQueue {
				awaitPhoneVerificationStoreReceipt(t, st, turn.ID, callID)
			}
			var result Response
			deadline := time.After(5 * time.Second)
			for result.Event == nil {
				got := link.receive(t, deadline)
				if got.Op == OpEvent && got.Event != nil && got.Event.TurnID == turn.ID &&
					got.Event.Kind == "tool_result" && got.Event.ToolCallID == callID {
					result = got
				}
			}
			var output struct {
				Command  string `json:"full_command"`
				ExitCode *int   `json:"exit_code"`
			}
			if err := json.Unmarshal([]byte(result.Event.Text), &output); err != nil || output.Command != command || output.ExitCode == nil || *output.ExitCode != tc.exitCode {
				t.Fatalf("phone did not receive the real verifier result: %q, %v", result.Event.Text, err)
			}
			var wantExit *int
			if tc.refuseReceipt {
				if result.Event.Seq != 0 || goalVerificationWire(t, result.Status) != nil {
					t.Fatalf("volatile tool output gained durable identity or progress: %+v %+v", result.Event, result.Status)
				}
			} else {
				wantExit = &tc.exitCode
				stored, err := st.GetEvent(th.ID, result.Event.Seq)
				if err != nil || stored.TurnID != turn.ID || stored.ToolCallID != callID {
					t.Fatalf("live check did not identify its stored receipt: %+v, %v", stored, err)
				}
				assertPhoneGoalVerification(t, result.Status, tc.want, wantExit)
			}
			for _, queuedID := range queuedIDs {
				if err := st.DeleteFollowup(th.ID, queuedID); err != nil {
					t.Fatal(err)
				}
			}
			watch.ID = "after-verification"
			ready = link.rpc(t, watch)
			if !ready.OK || ready.Op != OpReady || ready.Status == nil || !ready.Status.Running || ready.Status.TurnID != turn.ID {
				t.Fatalf("watch did not return to the same open turn: %+v", ready)
			}
			assertPhoneGoalVerification(t, ready.Status, tc.want, wantExit)
			if tc.refuseReceipt {
				for _, seen := range link.seen {
					if got := phoneGoalVerification(t, seen.Status); got.State == "passed" || got.State == "failed" {
						t.Fatalf("uncommitted receipt was advertised on the phone: %+v", got)
					}
				}
				return
			}
			if err := e.EditThreadGoal(th.ID, fmt.Sprintf("--verify %q Verify the revised requirement.", command)); err != nil {
				t.Fatal(err)
			}
			deadline = time.After(5 * time.Second)
			for {
				got := link.receive(t, deadline)
				if got.Op == OpEvent && got.Event != nil && got.Event.Kind == "goal_edited" {
					assertPhoneGoalVerification(t, got.Status, "pending", nil)
					break
				}
			}
			if err := e.SetThreadGoal(th.ID, "Use the reviewed result."); err != nil {
				t.Fatal(err)
			}
			watch.ID = "ordinary-goal"
			ready = link.rpc(t, watch)
			if !ready.OK || ready.Op != OpReady || string(goalVerificationWire(t, ready.Status)) != "null" {
				t.Errorf("an ordinary goal must explicitly clear verification on ready: %+v", ready.Status)
			}
		})
	}
}

func TestOversizedWatchStatusKeepsTheDurableResultFrame(t *testing.T) {
	draft := strings.Repeat("x", plaintextBudget()/2+1)
	pending := []FollowupView{{ID: "first", Text: draft}, {ID: "second", Text: draft}}
	status := &WatchStatus{
		Running: true, TurnID: "turn", Followups: &pending,
		GoalVerificationUpdate: &engine.GoalVerificationUpdate{
			GoalVerification: &store.GoalVerificationProgress{State: "passed"},
		},
	}
	event := store.Event{ThreadID: "thread", TurnID: "turn", Seq: 9, Kind: "tool_result", Text: "ok"}
	type outcome struct {
		frame []byte
		ok    bool
	}
	finished := make(chan outcome, 1)
	go func() {
		frame, ok := encodeEventPushStatus("relay", "session", event.ThreadID, event, config.RemoteConfig{}, status)
		finished <- outcome{frame: frame, ok: ok}
	}()
	select {
	case got := <-finished:
		var frame Response
		if !got.ok || json.Unmarshal(got.frame, &frame) != nil || frame.Event == nil ||
			frame.Event.Seq != event.Seq || frame.Event.Kind != event.Kind || frame.Status == nil || !frame.Status.Running || frame.Status.Followups != nil {
			t.Fatalf("could not keep the durable result and runtime status in %d bytes: %+v", len(got.frame), frame)
		}
		assertPhoneGoalVerification(t, frame.Status, "passed", nil)
	case <-time.After(time.Second):
		t.Fatal("oversized watch status prevented the two-rune result frame from shrinking")
	}
}

func awaitPhoneVerificationStoreReceipt(t *testing.T, st *store.Store, turnID, callID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		events, err := st.ListTurnEvents(turnID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Kind == "tool_result" && event.ToolCallID == callID && event.Seq > 0 {
				t.Logf("verification result committed at sequence %d while the oversized queue was still present", event.Seq)
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("offline verification never committed a real tool result")
}

type phoneGoalVerificationView struct {
	State    string `json:"state"`
	ExitCode *int   `json:"exit_code"`
}

func phoneGoalVerification(t *testing.T, status *WatchStatus) phoneGoalVerificationView {
	t.Helper()
	var view phoneGoalVerificationView
	if raw := goalVerificationWire(t, status); raw != nil {
		if err := json.Unmarshal(raw, &view); err != nil {
			t.Fatal(err)
		}
	}
	return view
}

func goalVerificationWire(t *testing.T, status *WatchStatus) json.RawMessage {
	t.Helper()
	var wire struct {
		GoalVerification json.RawMessage `json:"goal_verification"`
	}
	raw, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	return wire.GoalVerification
}

func assertPhoneGoalVerification(t *testing.T, status *WatchStatus, state string, exitCode *int) {
	t.Helper()
	got := phoneGoalVerification(t, status)
	if got.State != state {
		t.Errorf("phone verification state = %q, want %q", got.State, state)
	}
	switch {
	case got.ExitCode == nil && exitCode != nil:
		t.Errorf("phone verification exit code missing, want %d", *exitCode)
	case got.ExitCode != nil && exitCode == nil:
		t.Errorf("phone verification exit code = %d, want no exit code", *got.ExitCode)
	case got.ExitCode != nil && exitCode != nil && *got.ExitCode != *exitCode:
		t.Errorf("phone verification exit code = %d, want %d", *got.ExitCode, *exitCode)
	}
}
