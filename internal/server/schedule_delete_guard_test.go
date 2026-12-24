package server_test

import (
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGuardedScheduleDeletePreventsStaleWakeRevocation(t *testing.T) {
	h := newHarness(t)
	th1 := h.newThread()
	th2 := h.newThread()

	// 1. Standalone retargeted to a thread wake before DELETE arrives.
	job := h.json(http.MethodPost, "/api/schedules", map[string]any{
		"kind": store.ScheduleStandalone, "title": "Standby",
		"prompt": scheduleWaitPrompt, "every_s": 3600,
	}, http.StatusCreated)["schedule"].(map[string]any)
	jobID := job["id"].(string)
	h.json(http.MethodPatch, "/api/schedules/"+jobID, map[string]any{
		"kind": store.ScheduleThread, "thread_id": th1,
	}, http.StatusOK)

	conflict := h.json(http.MethodDelete, "/api/schedules/"+jobID+"?expected_kind=standalone", nil, http.StatusConflict)
	if conflict["code"] != "schedule_changed" {
		t.Fatalf("want schedule_changed, got %v", conflict)
	}
	if policy, _, err := h.app.Store.ReadThreadWakePolicy(th1); err != nil || policy.Denied {
		t.Fatalf("refused delete revoked wake permission: %+v %v", policy, err)
	}

	// 2. Live thread wait that already completed to done refuses expected_live=1.
	wake := h.json(http.MethodPost, "/api/schedules", map[string]any{
		"kind": store.ScheduleThread, "thread_id": th2, "title": "One-shot wake",
		"prompt": scheduleWaitPrompt, "delay_s": 3600,
	}, http.StatusCreated)["schedule"].(map[string]any)
	wakeID := wake["id"].(string)
	if err := h.app.Store.DB().Model(&store.Schedule{}).Where("id = ?", wakeID).Update("status", store.ScheduleDone).Error; err != nil {
		t.Fatal(err)
	}
	conflict = h.json(http.MethodDelete, "/api/schedules/"+wakeID+"?expected_kind=thread&expected_thread_id="+th2+"&expected_live=1", nil, http.StatusConflict)
	if conflict["code"] != "schedule_changed" {
		t.Fatalf("want schedule_changed for done wait, got %v", conflict)
	}
	if policy, _, err := h.app.Store.ReadThreadWakePolicy(th2); err != nil || policy.Denied {
		t.Fatalf("refused done-wait delete revoked wake permission: %+v %v", policy, err)
	}

	// 3. Matching live thread wait cancels with 204 and records human authority.
	h.json(http.MethodDelete, "/api/schedules/"+jobID+"?expected_kind=thread&expected_thread_id="+th1+"&expected_live=1", nil, http.StatusNoContent)
	if policy, _, err := h.app.Store.ReadThreadWakePolicy(th1); err != nil || !policy.Denied {
		t.Fatalf("matching live delete did not record wake restriction: %+v %v", policy, err)
	}
	// Repeating the same guarded delete on an already-cancelled wait stays 204.
	h.json(http.MethodDelete, "/api/schedules/"+jobID+"?expected_kind=thread&expected_thread_id="+th1+"&expected_live=1", nil, http.StatusNoContent)

	// 4. Standalone project change and done+expected_live refuse with 409; matching succeeds.
	doneJob := h.json(http.MethodPost, "/api/schedules", map[string]any{
		"kind": store.ScheduleStandalone, "title": "Done standalone",
		"prompt": scheduleWaitPrompt, "delay_s": 3600,
	}, http.StatusCreated)["schedule"].(map[string]any)
	doneJobID := doneJob["id"].(string)
	if err := h.app.Store.DB().Model(&store.Schedule{}).Where("id = ?", doneJobID).Update("status", store.ScheduleDone).Error; err != nil {
		t.Fatal(err)
	}
	conflict = h.json(http.MethodDelete, "/api/schedules/"+doneJobID+"?expected_kind=standalone&expected_project_id=proj_other", nil, http.StatusConflict)
	if conflict["code"] != "schedule_changed" {
		t.Fatalf("want schedule_changed for mismatched standalone project, got %v", conflict)
	}
	conflict = h.json(http.MethodDelete, "/api/schedules/"+doneJobID+"?expected_kind=standalone&expected_project_id=&expected_live=1", nil, http.StatusConflict)
	if conflict["code"] != "schedule_changed" {
		t.Fatalf("want schedule_changed for done standalone with expected_live=1, got %v", conflict)
	}
	h.json(http.MethodDelete, "/api/schedules/"+doneJobID+"?expected_kind=standalone&expected_project_id=", nil, http.StatusNoContent)

	// 5. Invalid or explicitly blank guard query parameters return 400; missing ID returns 404.
	for _, query := range []string{
		"?expected_kind=",
		"?expected_kind=%20",
		"?expected_thread_id=",
		"?expected_project_id=",
		"?expected_live=",
		"?expected_kind=bogus",
		"?expected_kind=standalone&expected_thread_id=" + th1,
		"?expected_kind=thread",
		"?expected_kind=thread&expected_thread_id=" + th1 + "&expected_project_id=proj_a",
		"?expected_kind=standalone&expected_live=maybe",
		"?expected_kind=thread&expected_thread_id=" + th1 + "&expected_live=%ZZ",
	} {
		h.json(http.MethodDelete, "/api/schedules/"+wakeID+query, nil, http.StatusBadRequest)
	}
	h.json(http.MethodDelete, "/api/schedules/sch_missing", nil, http.StatusNotFound)
	h.json(http.MethodDelete, "/api/schedules/"+wakeID+"?expected_kind=thread&expected_thread_id="+th2+"&expected_live=false", nil, http.StatusNoContent)
}
