package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Editing a queued request preserves its ID but may entirely replace
// the action the user saw when sending it.
func TestQueueSelectionCannotSubmitAnotherRevision(t *testing.T) {
	for _, mode := range []string{"idle", "steer", "interrupt", "deliver"} {
		t.Run(mode, func(t *testing.T) {
			h, inputs, release := planningQueueModel(t)
			defer release()
			id := h.newThread()
			path := "/api/threads/" + id
			turn := h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Check inventory"}, http.StatusAccepted)["turn"].(map[string]any)
			waitPlanWorkerTools(t, inputs)
			before := enqueueWhileRunning(t, h, id, "Summarize changes")
			fid := before["id"].(string)
			row := path + "/followups/" + fid
			if mode == "idle" {
				h.json(http.MethodPost, path+"/interrupt", nil, http.StatusAccepted)
				if h.waitTurnDone(id).Status != store.TurnCancelled {
					t.Fatal("failed to stop")
				}
			}
			next := h.json(http.MethodPatch, row, map[string]any{"text": "Replace a draft"}, http.StatusOK)["followup"].(map[string]any)
			if before["seq"] == next["seq"] {
				t.Fatalf("unchanged revision: %v", next)
			}
			send := func(seq any) *http.Response {
				endpoint := row + "/steer"
				body := map[string]any{"expected_followup_seq": seq}
				if mode != "idle" {
					body["mode"] = mode
					body["expected_turn_id"] = turn["id"]
				}
				if mode == "deliver" {
					body["mode"] = "steer"
					body["followup_id"] = fid
					endpoint = path + "/deliver"
				}
				return h.do(http.MethodPost, endpoint, body)
			}
			stale := send(before["seq"])
			var reply struct{ Code string }
			err := json.NewDecoder(stale.Body).Decode(&reply)
			stale.Body.Close()
			if mode == "idle" && stale.StatusCode == http.StatusAccepted {
				waitPlanWorkerTools(t, inputs)
			}
			events, readErr := h.app.Store.ListEvents(id, 0, 0)
			if readErr != nil {
				t.Fatal(readErr)
			}
			for _, ev := range events {
				if ev.Text == next["text"] && (ev.Kind == "steer" || ev.Kind == "user_message") {
					t.Fatalf("stale click admitted replacement: status=%d, event=%s seq=%d", stale.StatusCode, ev.Kind, ev.Seq)
				}
			}
			if err != nil || stale.StatusCode != http.StatusConflict || reply.Code != "draft_followup_changed" {
				t.Fatalf("stale selection: %d %q %v", stale.StatusCode, reply.Code, err)
			}
			left, err := h.app.Store.ListFollowups(id)
			if err != nil || len(left) != 1 || left[0].Text != next["text"] {
				t.Fatalf("edited item lost: %+v %v", left, err)
			}
			current := send(next["seq"])
			current.Body.Close()
			if current.StatusCode != http.StatusAccepted {
				t.Fatalf("fresh selection rejected: %d", current.StatusCode)
			}
			if left, err = h.app.Store.ListFollowups(id); err != nil || len(left) != 0 {
				t.Fatalf("not consumed: %+v %v", left, err)
			}
		})
	}
}
