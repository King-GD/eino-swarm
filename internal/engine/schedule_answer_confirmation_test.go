package engine

import (
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestScheduleConfirmationRequiresACompleteSchedule(t *testing.T) {
	base := store.Schedule{ID: "sch_test", Kind: store.ScheduleThread, Status: store.ScheduleActive,
		DelayS: 90, NextRunAt: time.Date(2026, time.July, 2, 3, 4, 5, 6, time.UTC)}
	for _, tc := range []struct {
		name   string
		change func(*store.Schedule)
	}{
		{"inactive", func(row *store.Schedule) { row.Status = store.SchedulePaused }},
		{"unknown-kind", func(row *store.Schedule) { row.Kind = "" }},
		{"multiple-cadences", func(row *store.Schedule) { row.EveryS = 90 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := base
			tc.change(&row)
			if confirmation := renderScheduleConfirmation(&row); confirmation != (scheduleConfirmation{}) {
				t.Fatalf("incomplete schedule asserted current arming: %+v", confirmation)
			}
		})
	}
}

func TestScheduleConfirmationChecksTheOriginalFireAndReadableEvidence(t *testing.T) {
	for _, tc := range []struct {
		name           string
		failureCode    string
		inaccessible   string
		wrongRun       bool
		removeSchedule bool
		legacyID       bool
		malformed      bool
		wantEvidence   bool
	}{
		{name: "valid-independent-fire", wantEvidence: true},
		{name: "wrong-run-owner-requires-classification", wrongRun: true},
		{name: "legacy-implicit-id-requires-classification", legacyID: true},
		{name: "malformed-confirmation-requires-classification", malformed: true},
		{name: "removed-schedule", removeSchedule: true, failureCode: "schedule_state_changed"},
		{name: "unreadable-events", inaccessible: "events", failureCode: "schedule_receipt_unavailable"},
		{name: "unreadable-run", inaccessible: "schedule_runs", failureCode: "schedule_receipt_unavailable"},
		{name: "unreadable-schedule", inaccessible: "schedules", failureCode: "schedule_state_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngineAt(t, t.TempDir())
			origin, err := e.CreateThread("Schedule origin", "", "")
			if err != nil {
				t.Fatal(err)
			}
			owner, err := e.CreateThread("Current fire", "", "")
			if err != nil {
				t.Fatal(err)
			}
			schedule, err := e.CreateSchedule(ScheduleInput{Kind: store.ScheduleStandalone, OriginThreadID: origin.ID,
				EveryS: 90, Title: "Independent check", Prompt: "Read the current state."})
			if err != nil {
				t.Fatal(err)
			}
			turn := mustStoredTurn(t, e, owner.ID, store.Turn{ScheduleContinue: true})
			run := &store.ScheduleRun{ScheduleID: schedule.ID, ThreadID: owner.ID, TurnID: turn.ID,
				Kind: store.ScheduleStandalone, Status: store.ScheduleRunRunning}
			if tc.wrongRun {
				run.ThreadID = origin.ID
			}
			if err := e.store.CreateRun(run); err != nil {
				t.Fatal(err)
			}
			turn.ScheduleRunID = run.ID
			receipt := scheduleArmedReceiptFields(schedule)
			if tc.legacyID {
				delete(receipt, "id")
			}
			if tc.malformed {
				receipt["confirmation"] = "issuer is unknown"
			}
			body, err := json.Marshal(receipt)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range []*store.Event{
				{ThreadID: owner.ID, TurnID: turn.ID, AgentID: "manager", Kind: "tool_call", ToolCallID: "rearm", Text: ToolReportSchedule + `({"next_in_s":90})`},
				{ThreadID: owner.ID, TurnID: turn.ID, AgentID: "manager", Kind: "tool_result", ToolCallID: "rearm", Text: string(body)},
			} {
				if err := e.store.AppendEvent(event); err != nil {
					t.Fatal(err)
				}
			}
			if tc.removeSchedule {
				if err := e.store.DB().Delete(schedule).Error; err != nil {
					t.Fatal(err)
				}
			}
			var blocked atomic.Bool
			if tc.inaccessible != "" {
				if err := e.store.DB().Callback().Query().Before("gorm:query").Register("confirmation-storage-failure", func(tx *gorm.DB) {
					if blocked.Load() && tx.Statement.Table == tc.inaccessible {
						tx.AddError(errors.New("schedule evidence unavailable"))
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
			confirmation := renderScheduleConfirmation(schedule).Chinese
			blocked.Store(true)
			evidence, failure := e.verifyScheduleConfirmation(turn, confirmation)
			blocked.Store(false)
			if tc.failureCode == "" && failure != nil || tc.failureCode != "" && (failure == nil || failure.Code != tc.failureCode) {
				t.Fatalf("unexpected schedule confirmation failure: %v, want %q", failure, tc.failureCode)
			}
			if tc.wantEvidence && (len(evidence) != 1 || evidence[0].ID != schedule.ID) || !tc.wantEvidence && len(evidence) != 0 {
				t.Fatalf("confirmation used the wrong fire's evidence: %+v", evidence)
			}
		})
	}
}
