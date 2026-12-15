package engine

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Stop after the actual reviewer request. Changing the project or policy
// before the response must protect both immediate skill writes and notes.
func TestPendingReviewCannotWriteAfterItsPermissionChanges(t *testing.T) {
	for _, tc := range []struct {
		action         string
		manual, accept bool
	}{
		{action: "unchanged", accept: true}, {action: "manual", manual: true, accept: true},
		{action: "automatic"}, {action: "master"}, {action: "project"}, {action: "manual-project", manual: true},
		{action: "move"}, {action: "move-to-library"}, {action: "remove-conversation"}, {action: "remove-project"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			const text = "Use a short inspection summary. Keep the reusable inspection procedure."
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			var cite reviewCitation
			e, fixture := newReviewProtocolEngine(t, func(n int) (string, []reviewOperation) {
				if n == 1 {
					close(entered)
					<-release
				}
				return "", []reviewOperation{
					{Target: memory.ToolSkillManage, Action: "create", Name: "inspection", Description: "Used for inspections.", Content: "Read the inputs and report the findings.", Evidence: []reviewCitation{cite}},
					{Target: memory.ToolMemory, Action: "add", Content: text, Evidence: []reviewCitation{cite}},
				}
			})
			t.Cleanup(unblock)
			th, turn, pc := qualityReviewTurn(t, e, store.TurnDone, []store.Event{{Kind: KindUser, Text: text}})
			cite = reviewProtocolCitation(t, e, turn.ID, text)
			if tc.manual {
				if _, err := e.ReviewTurn(th.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				e.scheduleReview(th.ID, turn, turn.Status, pc, "Finished.")
			}
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("review never reached the HTTP model")
			}
			var err error
			switch tc.action {
			case "automatic", "master", "manual":
				err = e.cfg.Update(func(c *config.Config) error {
					if tc.action == "master" {
						c.Memory.Enabled = false
					} else {
						c.Memory.AutoReview = false
					}
					return nil
				})
			case "manual-project", "project":
				_, err = e.UpdateProject(th.ProjectID, nil, nil, nil, new(false))
			case "move":
				dst, _ := projectThread(t, e)
				err = e.MoveThread(th.ID, dst.ID)
			case "move-to-library":
				err = e.MoveThread(th.ID, "")
			case "remove-conversation":
				err = e.DeleteThread(th.ID)
			case "remove-project":
				err = e.DeleteProject(th.ProjectID)
			}
			if err != nil {
				t.Fatal(err)
			}
			unblock()
			settleReviewProtocol(t, e)
			if n := len(fixture.snapshot()); n != 1 {
				t.Errorf("unexpected repair requests: %d", n)
			}
			if tc.action == "remove-project" {
				if _, err := os.Stat(e.cfg.ProjectMemoryDir(th.ProjectID)); !os.IsNotExist(err) {
					t.Fatalf("late review recreated the removed directory: %v", err)
				}
				return
			}
			notes, err := pc.memory.Read()
			if err != nil {
				t.Fatal(err)
			}
			skills := listedSkillNames(t, e, th.ProjectID)
			if tc.accept {
				if len(notes.Entries) != 1 || notes.Entries[0] != text || skills != "inspection" {
					t.Fatalf("eligible proposal lost: %v, %q", notes.Entries, skills)
				}
			} else if len(notes.Entries) != 0 || skills != "" {
				t.Errorf("late proposal changed the old project: %v, %q", notes.Entries, skills)
			}
			if tc.action == "remove-conversation" {
				return
			}
			out := decodeReview(t, waitForReview(t, e, turn.ID))
			if out.Changed != tc.accept || !tc.accept && (out.StopReason != "error" || len(out.Refused) != 1 || out.Refused[0].Code != "scope_changed") {
				t.Errorf("wrong review receipt: %+v", out)
			}
		})
	}
}

// Manual extraction and post-turn consolidation have separate settings.
// Neither may revive a disabled project or learn from a moved conversation.
func TestQueuedReviewRechecksBeforeSendingContextOrFoldingFiles(t *testing.T) {
	for _, action := range []string{"auto-off", "master-off", "project-off", "move", "fold-only", "manual-off"} {
		t.Run(action, func(t *testing.T) {
			e, fixture := newReviewProtocolEngine(t, func(n int) (string, []reviewOperation) { return "", nil })
			th, turn, pc := qualityReviewTurn(t, e, store.TurnDone, []store.Event{{Kind: KindUser, Text: "Keep the inspection method."}})
			plantProjectSkill(t, e, th.ProjectID, "weekly-rollup-notes", "when filing notes", "Gather notes.")
			plantProjectSkill(t, e, th.ProjectID, "weekly-rollup-send", "when sending", "Send a message.")
			before := listedSkillNames(t, e, th.ProjectID)
			gate := e.reviews.begin(pc.reviewKey())
			gate <- struct{}{}
			var once sync.Once
			release := func() { once.Do(func() { <-gate; e.reviews.done() }) }
			t.Cleanup(release)
			if action == "fold-only" {
				if err := e.cfg.Update(func(c *config.Config) error { c.Memory.AutoReview = false; return nil }); err != nil {
					t.Fatal(err)
				}
			}
			if action == "manual-off" {
				if _, err := e.ReviewTurn(th.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				e.scheduleReview(th.ID, turn, turn.Status, pc, "Finished.")
			}
			var err error
			switch action {
			case "auto-off", "master-off":
				err = e.cfg.Update(func(c *config.Config) error {
					if action == "master-off" {
						c.Memory.Enabled = false
					} else {
						c.Memory.AutoReview = false
					}
					return nil
				})
			case "project-off", "manual-off", "fold-only":
				_, err = e.UpdateProject(th.ProjectID, nil, nil, nil, new(false))
			case "move":
				err = e.MoveThread(th.ID, "")
			}
			if err != nil {
				t.Fatal(err)
			}
			release()
			settleReviewProtocol(t, e)
			if n := len(fixture.snapshot()); n != 0 {
				t.Errorf("queued reviewer sent %d requests despite the changed scope", n)
			}
			want := before
			if action == "auto-off" {
				want = "weekly-rollup"
			}
			if got := listedSkillNames(t, e, th.ProjectID); got != want {
				t.Errorf("wrong catalog after %s: %q want %q", action, got, want)
			}
		})
	}
}

func TestLibraryReviewCannotFollowAConversationIntoAnotherProject(t *testing.T) {
	const procedure = "Keep the reusable procedure for checking the signed report."
	for _, phase := range []string{"queued", "in-flight", "previously-disabled-project"} {
		t.Run(phase, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			var citation reviewCitation
			e, fixture := newReviewProtocolEngine(t, func(n int) (string, []reviewOperation) {
				if phase == "in-flight" && n == 1 {
					close(entered)
					<-release
				}
				return "", []reviewOperation{{Target: memory.ToolSkillManage, Action: "create", Name: "check-report", Description: "Check a published report.", Content: procedure, Evidence: []reviewCitation{citation}}}
			})
			t.Cleanup(unblock)
			destination, _ := projectThread(t, e)
			projectID := ""
			if phase == "previously-disabled-project" {
				projectID = destination.ID
				if _, err := e.UpdateProject(projectID, nil, nil, nil, new(false)); err != nil {
					t.Fatal(err)
				}
			}
			th, err := e.CreateThread("Inspection task", "", projectID)
			if err != nil {
				t.Fatal(err)
			}
			pc, err := e.projectContextFor(th)
			if err != nil {
				t.Fatal(err)
			}
			turn := &store.Turn{ThreadID: th.ID, ProjectID: projectID, Status: store.TurnDone}
			if err := e.store.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: procedure}); err != nil {
				t.Fatal(err)
			}
			citation = reviewProtocolCitation(t, e, turn.ID, procedure)
			if phase == "previously-disabled-project" {
				if err := e.MoveThread(th.ID, ""); err != nil {
					t.Fatal(err)
				}
			}
			var free func()
			if phase == "queued" {
				gate := e.reviews.begin(pc.reviewKey())
				gate <- struct{}{}
				var o sync.Once
				free = func() { o.Do(func() { <-gate; e.reviews.done() }) }
				t.Cleanup(free)
			}
			e.scheduleReview(th.ID, turn, turn.Status, pc, "")
			want := 0
			if phase == "in-flight" {
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("review did not start")
				}
				want = 1
			}
			if phase != "previously-disabled-project" {
				if err := e.MoveThread(th.ID, destination.ID); err != nil {
					t.Fatal(err)
				}
			}
			if free != nil {
				free()
			}
			unblock()
			settleReviewProtocol(t, e)
			skills, err := e.LibraryMemory().ListSkills()
			if err != nil || len(skills) != 0 || len(fixture.snapshot()) != want || listedSkillNames(t, e, destination.ID) != "" {
				t.Fatalf("review escaped its scope: skills=%d calls=%d err=%v", len(skills), len(fixture.snapshot()), err)
			}
		})
	}
}

// A passing model check expires. The publication check must run under the
// same locks as conversation moves and history replacement, independently
// of whether the model supplied a valid note or skill.
func TestReviewGuardOrdersWritesWithOwnershipAndRechecksRepairs(t *testing.T) {
	e := newTestEngine(t)
	th, turn, pc := qualityReviewTurn(t, e, store.TurnDone, []store.Event{{Kind: KindUser, Text: "Remember the decision."}})
	scope := e.turnMemoryScope(th.ID, turn.ID, pc, true)
	if err := scope.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	ran := false
	if err := scope.publish(t.Context(), func() {
		ran = true
		for _, mu := range []*sync.Mutex{&e.workspaceMu, &e.recordMu} {
			if mu.TryLock() {
				mu.Unlock()
				t.Error("ownership can change in the middle of a review write")
			}
		}
	}); err != nil || !ran {
		t.Fatalf("publication ran=%v err=%v", ran, err)
	}
	reject := func() { t.Error("write ran after permission expired") }
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := scope.publish(cancelled, reject); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled lookup returned %v", err)
	}
	if err := e.cfg.Update(func(c *config.Config) error { c.Memory.AutoReview = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := scope.publish(t.Context(), reject); !errors.Is(err, errReviewScopeChanged) {
		t.Fatalf("automatic switch did not revoke the old check: %v", err)
	}
	// No inner model exists. Reaching one would be an extra request.
	model := &reviewStreamModel{scope: scope}
	if _, err := model.Generate(t.Context(), nil); !errors.Is(err, errReviewScopeChanged) {
		t.Fatalf("Generate %v", err)
	}
	if _, err := model.Stream(t.Context(), nil); !errors.Is(err, errReviewScopeChanged) {
		t.Fatalf("Stream %v", err)
	}
	current := e.turnMemoryScope(th.ID, turn.ID, pc, false)
	if err := current.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := e.MoveThread(th.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := current.publish(t.Context(), reject); !errors.Is(err, errReviewScopeChanged) {
		t.Fatalf("move did not revoke the old check: %v", err)
	}
}

// Match the ownership check independently of whether the caller needs
// just a write verdict or both catalog permissions.
func reviewScopeLookup(tx *gorm.DB) bool {
	sql := tx.Statement.SQL.String()
	return strings.Contains(sql, "FROM turns t JOIN threads h") && strings.Contains(sql, "p.memory_enabled")
}

// Change settings after the tool's initial target lookup. Testing only a
// response already revoked before parsing would miss the final write window.
func TestReviewGuardRejectsRevocationBetweenValidationAndPublication(t *testing.T) {
	const text = "Remember the inspection procedure."
	for _, target := range []string{memory.ToolSkillManage, memory.ToolMemory} {
		t.Run(target, func(t *testing.T) {
			e, _ := newReviewProtocolEngine(t, func(int) (string, []reviewOperation) { return "", nil })
			th, turn, pc := qualityReviewTurn(t, e, store.TurnDone, []store.Event{{Kind: KindUser, Text: text}})
			citation := reviewProtocolCitation(t, e, turn.ID, text)
			batch := testReviewBatch(t, map[int64]store.Event{citation.Seq: {Kind: KindUser, Text: text, Seq: citation.Seq}})
			batch.store = pc.memory
			batch.scope = e.turnMemoryScope(th.ID, turn.ID, pc, true)
			op := reviewOperation{Target: target, Action: "add", Content: text, Evidence: []reviewCitation{citation}}
			if target == memory.ToolSkillManage {
				op.Action, op.Name, op.Description = "create", "inspect", "Inspect a record."
			}
			var lookups int
			// This fixture owns its store until close. No title or turn is running.
			if err := e.store.DB().Callback().Row().Before("gorm:row").Register("review_test:disable_during_validation", func(tx *gorm.DB) {
				if !reviewScopeLookup(tx) {
					return
				}
				lookups++
				if lookups == 1 {
					if err := e.cfg.Update(func(c *config.Config) error { c.Memory.AutoReview = false; return nil }); err != nil {
						t.Error(err)
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			_, err := batch.InvokableRun(t.Context(), encodeReviewOperations(t, []reviewOperation{op}))
			if !errors.Is(err, errReviewScopeChanged) || lookups < 2 || batch.outcome.Changed {
				t.Fatalf("write checks=%d err=%v outcome=%+v", lookups, err, batch.outcome)
			}
			notes, err := pc.memory.Read()
			if err != nil || len(notes.Entries) != 0 || listedSkillNames(t, e, th.ProjectID) != "" {
				t.Fatalf("revoked write landed: notes=%v err=%v", notes.Entries, err)
			}
		})
	}
}

func TestReviewGuardReportsACatalogCheckFailure(t *testing.T) {
	e, _ := newReviewProtocolEngine(t, func(int) (string, []reviewOperation) { return "", nil })
	th, turn, pc := qualityReviewTurn(t, e, store.TurnDone, []store.Event{{Kind: KindUser, Text: "Keep the weekly checklist."}})
	injected := false
	if err := e.store.DB().Callback().Row().Before("gorm:row").Register("review_test:ownership_failure", func(tx *gorm.DB) {
		if reviewScopeLookup(tx) {
			injected = true
			_ = tx.AddError(errors.New("private error"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	var result reviewOutcome
	e.applySkillFold(th.ID, turn.ID, pc, &result)
	if !injected || result.Changed || result.Err != reviewRefusalReason("storage") {
		t.Fatalf("missing safe catalog failure: %+v", result)
	}
}
