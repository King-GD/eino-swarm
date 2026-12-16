package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The editor can save while the manager is still drafting. Serialize the
// two writes in the harmful order and check what the model actually receives.
func TestPlanProposalInFlightCannotUndoAHumanEdit(t *testing.T) {
	for _, tc := range []struct {
		name, base string
		revisions  int
	}{
		{"before the first proposal", "", 0},
		{"revising a saved draft", "# Review", 0},
		{"after successive proposals", "# Review", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const human = "# Review\n\nHold for confirmation."
			proposals := []string{"# Outline", "# Outline\n\nCompare totals.", "# Superseded", "# Another attempt"}
			first := 2 - tc.revisions
			entered, release := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			var requests atomic.Int32
			type reply struct {
				OK    *bool  `json:"ok"`
				Error string `json:"error"`
			}
			receipts := make(chan reply, len(proposals))
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Stream   bool
					Tools    []struct{ Function struct{ Name string } }
					Messages []struct {
						Content string
						Call    string `json:"tool_call_id"`
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Messages) == 0 {
					http.Error(w, "bad request", http.StatusBadRequest)
					return
				}
				var names []string
				for _, tool := range in.Tools {
					names = append(names, tool.Function.Name)
				}
				if !slices.Contains(names, engine.ToolProposePlan) {
					slashReply(w, in.Stream, map[string]any{"content": `{"claims":[]}`}, "stop")
					return
				}
				if slices.Contains(names, "write") {
					t.Error("implementation enabled during planning")
				}
				i := first + int(requests.Add(1)) - 1
				if i == first && tc.base != "" && !strings.Contains(in.Messages[0].Content, tc.base) {
					t.Error("original draft not sent")
				}
				if i > first && i <= len(proposals) {
					last := in.Messages[len(in.Messages)-1]
					var out reply
					if last.Call == "" || json.Unmarshal([]byte(last.Content), &out) != nil {
						t.Error("missing proposal result")
					}
					receipts <- out
				}
				if i >= len(proposals) {
					slashReply(w, in.Stream, map[string]any{"content": "Review complete."}, "stop")
					return
				}
				if i == 2 {
					close(entered)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				args, _ := json.Marshal(map[string]string{"markdown": proposals[i]})
				slashReply(w, in.Stream, map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": "proposal-" + string(rune('a'+i)), "type": "function",
					"function": map[string]any{"name": engine.ToolProposePlan, "arguments": string(args)},
				}}}, "tool_calls")
			}))
			t.Cleanup(model.Close)
			h, _ := newRestartAskHTTPHarness(t, t.TempDir(), model.URL)
			t.Cleanup(resume)
			id := h.newThread()
			path := "/api/threads/" + id
			h.json(http.MethodPatch, path, map[string]any{"plan_mode": true}, http.StatusOK)
			if tc.base != "" {
				h.json(http.MethodPatch, path, map[string]any{"plan_markdown": tc.base}, http.StatusOK)
			}
			h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Review the scope."}, http.StatusAccepted)
			waitPlanPreparation(t, entered)
			basis := tc.base
			if tc.revisions > 0 {
				basis = proposals[1]
			}
			h.json(http.MethodPatch, path, map[string]any{"plan_markdown": human, "expected_plan_markdown": basis}, http.StatusOK)
			resume()
			if turn := h.waitTurnDone(id); turn.Status != store.TurnDone {
				t.Fatal(turn.Status, turn.Error)
			}
			if len(receipts) != len(proposals)-first {
				t.Fatal("missing tool receipts", len(receipts))
			}
			for i := first; i < len(proposals); i++ {
				got := <-receipts
				if got.OK == nil || *got.OK != (i < 2) || i >= 2 && !strings.Contains(got.Error, "changed") {
					t.Errorf("proposal %d returned success=%t error=%q", i, got.OK != nil && *got.OK, got.Error)
				}
			}
			visible := h.json(http.MethodGet, path, nil, http.StatusOK)["thread"].(map[string]any)
			if visible["plan_markdown"] != human || visible["plan_mode"] != true {
				t.Errorf("saved edit replaced: %v", visible["plan_markdown"])
			}
			if data, err := os.ReadFile(h.app.Config.ThreadPlanFile(id)); err != nil || string(data) != human {
				t.Errorf("draft file %q, err %v", data, err)
			}
			events, err := h.app.Store.ListEvents(id, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			var updates []string
			for _, e := range events {
				if e.Kind == engine.KindPlanUpdated {
					updates = append(updates, e.Text)
				}
				if e.Kind == engine.KindPlanImplemented {
					t.Error("unexpected approval")
				}
			}
			want := []string{}
			if tc.base != "" {
				want = append(want, tc.base)
			}
			want = append(want, proposals[first:2]...)
			want = append(want, human)
			if !slices.Equal(updates, want) {
				t.Errorf("published drafts %q want %q", updates, want)
			}
		})
	}
}
