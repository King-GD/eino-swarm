package server_test

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestScheduleEndpointsExposeTheTargetAndRunningState(t *testing.T) {
	h := newHarness(t)
	threadID := h.newThread()
	wake := h.json(http.MethodPost, "/api/schedules", map[string]any{
		"kind": store.ScheduleThread, "thread_id": threadID, "title": "Wake",
		"prompt": scheduleWaitPrompt, "every_s": 3600,
	}, http.StatusCreated)["schedule"].(map[string]any)
	job := h.json(http.MethodPost, "/api/schedules", map[string]any{
		"kind": store.ScheduleStandalone, "title": "Inspection",
		"prompt": scheduleWaitPrompt, "every_s": 3600,
	}, http.StatusCreated)["schedule"].(map[string]any)
	if wake["target_thread_id"] != threadID || job["target_thread_id"] != nil {
		t.Fatalf("create returned the wrong destination: wake=%v job=%v", wake, job)
	}
	assertState := func(id string, wantTarget, wantRunning any) {
		t.Helper()
		detail := h.json(http.MethodGet, "/api/schedules/"+id, nil, http.StatusOK)["schedule"].(map[string]any)
		rows := h.json(http.MethodGet, "/api/schedules", nil, http.StatusOK)["schedules"].([]any)
		for _, raw := range rows {
			listed := raw.(map[string]any)
			if listed["id"] != id {
				continue
			}
			if detail["target_thread_id"] != wantTarget || detail["running"] != wantRunning || !reflect.DeepEqual(listed, detail) {
				t.Fatalf("want target=%v running=%v, list=%v detail=%v", wantTarget, wantRunning, listed, detail)
			}
			return
		}
		t.Fatalf("list omitted schedule %s", id)
	}
	wakeID, jobID := wake["id"].(string), job["id"].(string)
	assertState(wakeID, threadID, nil)
	assertState(jobID, nil, nil)
	provider.SetMockAskUser(true)
	t.Cleanup(func() { provider.SetMockAskUser(false) })
	h.json(http.MethodPost, "/api/threads/"+threadID+"/turns", map[string]any{
		"text": scheduleWaitPrompt,
	}, http.StatusAccepted)
	waitThreadRunning(t, h, threadID)
	assertState(wakeID, threadID, true)
	assertState(jobID, nil, nil)
	duringTurn := h.json(http.MethodPost, "/api/schedules", map[string]any{
		"kind": store.ScheduleThread, "thread_id": threadID, "title": "Wake during a turn",
		"prompt": scheduleWaitPrompt, "every_s": 3600,
	}, http.StatusCreated)["schedule"].(map[string]any)
	if duringTurn["target_thread_id"] != threadID || duringTurn["running"] != true {
		t.Errorf("creation response missed the running target: %v", duringTurn)
	}

	result := h.newThread()
	run := &store.ScheduleRun{ScheduleID: jobID, ThreadID: result, Kind: store.ScheduleStandalone, Status: store.ScheduleRunRunning}
	if err := h.app.Store.CreateRun(run); err != nil {
		t.Fatal(err)
	}
	assertState(jobID, result, true)
	if err := h.app.Store.FinishRun(run.ID, store.ScheduleRunError, "Inspection failed", true); err != nil {
		t.Fatal(err)
	}
	assertState(jobID, result, nil)
	h.json(http.MethodPatch, "/api/threads/"+result, map[string]any{"plan_mode": true}, http.StatusOK)
	assertState(jobID, result, nil)
	if got := h.json(http.MethodPost, "/api/schedules/"+jobID+"/run", nil, http.StatusConflict); got["code"] != "skipped_busy" {
		t.Errorf("idle plan mode did not refuse Run now: %v", got)
	}
	h.json(http.MethodPatch, "/api/threads/"+result, map[string]any{"plan_mode": false}, http.StatusOK)
	h.json(http.MethodPost, "/api/threads/"+result+"/turns", map[string]any{
		"text": scheduleWaitPrompt,
	}, http.StatusAccepted)
	waitThreadRunning(t, h, result)
	assertState(jobID, result, true)
	edited := h.json(http.MethodPatch, "/api/schedules/"+jobID, map[string]any{
		"title": "Inspection update",
	}, http.StatusOK)["schedule"].(map[string]any)
	if edited["target_thread_id"] != result || edited["running"] != true {
		t.Errorf("patch response missed the running standalone result: %v", edited)
	}
	if err := h.app.Engine.SetThreadArchived(result, true); err != nil {
		t.Fatal(err)
	}
	assertState(jobID, nil, nil)
}

func TestDeletingDoneStandaloneSchedulePreservesItsResultAndFiles(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config) {
		cfg.Memory.AutoReview = false
	})
	provider.SetMockScheduleFindings(true)
	t.Cleanup(func() { provider.SetMockScheduleFindings(false) })
	job := h.json(http.MethodPost, "/api/schedules", map[string]any{
		"kind": store.ScheduleStandalone, "title": "Inspection",
		"prompt": scheduleWaitPrompt, "delay_s": 3600,
	}, http.StatusCreated)["schedule"].(map[string]any)
	id := job["id"].(string)
	started := h.json(http.MethodPost, "/api/schedules/"+id+"/run", nil, http.StatusAccepted)["turn"].(map[string]any)
	threadID := started["thread_id"].(string)
	h.waitTurnDone(threadID)
	schedulePath := "/api/schedules/" + id
	var before map[string]any
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		before = h.json(http.MethodGet, schedulePath, nil, http.StatusOK)
		if run := before["runs"].([]any)[0].(map[string]any); run["status"] == store.ScheduleRunFindings {
			break
		}
	}
	if before["schedule"].(map[string]any)["status"] != store.ScheduleDone ||
		before["runs"].([]any)[0].(map[string]any)["status"] != store.ScheduleRunFindings {
		t.Fatalf("one-shot did not finish with findings: %v", before)
	}
	const contents = "durable result"
	artifact := filepath.Join(h.app.Engine.WorkspaceDir(threadID), "result.txt")
	if err := os.WriteFile(artifact, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	events, err := h.app.Store.ListTurnEvents(started["id"].(string))
	if err != nil || len(events) == 0 {
		t.Fatalf("missing result history: %+v, %v", events, err)
	}
	for range 2 {
		h.json(http.MethodDelete, schedulePath, nil, http.StatusNoContent)
	}
	after := h.json(http.MethodGet, schedulePath, nil, http.StatusOK)
	if row := after["schedule"].(map[string]any); row["status"] != store.ScheduleCancelled || row["target_thread_id"] != threadID ||
		!reflect.DeepEqual(after["runs"], before["runs"]) {
		t.Fatalf("delete changed the result or left the task visible as done: before=%v after=%v", before, after)
	}
	h.json(http.MethodGet, "/api/threads/"+threadID, nil, http.StatusOK)
	gotEvents, err := h.app.Store.ListTurnEvents(started["id"].(string))
	if err != nil || !reflect.DeepEqual(gotEvents, events) {
		t.Fatalf("delete changed the turn history: %+v, %v", gotEvents, err)
	}
	got, err := os.ReadFile(artifact)
	if err != nil || string(got) != contents {
		t.Fatalf("delete changed the result file: %q, %v", got, err)
	}
}

func TestScheduleMutationAcknowledgesACommittedWriteWhenProjectionFails(t *testing.T) {
	h := newHarness(t)
	h.app.Engine.StopScheduler()
	var projectionFailures atomic.Int32
	if err := h.app.Store.DB().Callback().Query().Before("gorm:query").Register("test_schedule_projection_failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "schedule" {
			projectionFailures.Add(1)
			tx.AddError(errors.New("schedule projection unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	created := h.json(http.MethodPost, "/api/schedules", map[string]any{
		"kind": store.ScheduleStandalone, "title": "Inspection",
		"prompt": scheduleWaitPrompt, "every_s": 3600,
	}, http.StatusCreated)["schedule"].(map[string]any)
	id := created["id"].(string)
	edited := h.json(http.MethodPatch, "/api/schedules/"+id, map[string]any{
		"title": "Revised inspection",
	}, http.StatusOK)["schedule"].(map[string]any)
	got, err := h.app.Store.GetSchedule(id)
	if err != nil || got.Title != edited["title"] || got.Title == created["title"] || projectionFailures.Load() != 2 {
		t.Fatalf("projection failure concealed or prevented the committed edit: schedule=%+v, failed queries=%d, err=%v",
			got, projectionFailures.Load(), err)
	}
}
