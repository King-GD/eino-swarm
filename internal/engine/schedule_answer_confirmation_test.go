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
		additionalCall string
		previousResult string
		laterResult    string
		wantEvidence   bool
	}{
		{name: "valid-independent-fire", wantEvidence: true},
		{name: "wrong-run-owner-requires-classification", wrongRun: true},
		{name: "legacy-implicit-id-requires-classification", legacyID: true},
		{name: "malformed-confirmation-requires-classification", malformed: true},
		{name: "later-unrelated-call-requires-classification", additionalCall: `mcp_list_reminders({})`},
		{name: "later-malformed-call-requires-classification", additionalCall: `report_schedule({)`},
		{name: "later-valid-call-with-same-id-requires-classification", additionalCall: `report_schedule({"next_in_s":120})`},
		{name: "already-consumed-call-requires-classification", previousResult: `{"ok":false}`},
		{name: "later-conflicting-result-requires-classification", laterResult: `{"ok":false}`},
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
			appendEvent := func(kind, text string) {
				t.Helper()
				if err := e.store.AppendEvent(&store.Event{ThreadID: owner.ID, TurnID: turn.ID, AgentID: "manager",
					Kind: kind, ToolCallID: "rearm", Text: text}); err != nil {
					t.Fatal(err)
				}
			}
			appendEvent("tool_call", ToolReportSchedule+`({"next_in_s":90})`)
			if tc.additionalCall != "" {
				appendEvent("tool_call", tc.additionalCall)
			}
			if tc.previousResult != "" {
				appendEvent("tool_result", tc.previousResult)
			}
			appendEvent("tool_result", string(body))
			if tc.laterResult != "" {
				appendEvent("tool_result", tc.laterResult)
			}
			if tc.additionalCall != "" || tc.previousResult != "" || tc.laterResult != "" {
				events, err := e.store.ListTurnEvents(turn.ID)
				if err != nil || !e.scheduleAnswerReceipts(turn, events, run)[schedule.ID] {
					t.Fatalf("ordinary classification lost its compatible scheduling evidence: %v", err)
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
						_ = tx.AddError(errors.New("schedule evidence unavailable"))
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
				t.Fatalf("confirmation used missing or ambiguous source evidence: admitted %t, want %t", len(evidence) > 0, tc.wantEvidence)
			}
		})
	}
}
