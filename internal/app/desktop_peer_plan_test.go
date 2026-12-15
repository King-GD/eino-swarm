package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Listing a remote file does not entitle a planning specialist to import
// it. Check both the actual model request and an out-of-contract tool call.
func TestPlanningPeerCanListFilesWithoutBeingToldToImportThem(t *testing.T) {
	var checked atomic.Bool
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, ok := readPeerModelRequest(t, w, r)
		if !ok {
			return
		}
		results := req.contents("tool")
		switch {
		case req.hasTool("desktop_peer"):
			if req.hasTool("write") || req.hasTool("edit") || !req.hasTool("read") {
				t.Error("wrong workspace access for the planning specialist")
			}
			if len(results) == 0 {
				for _, spec := range req.Tools {
					fn := spec.Function
					if fn.Name != "desktop_peer" {
						continue
					}
					body, err := json.Marshal(fn)
					if err != nil || strings.Contains(string(body), "pull") {
						t.Error("the planning tool still advertises a file import", err)
					}
					var op struct{ Enum []string }
					if json.Unmarshal(fn.Parameters.Properties["op"], &op) != nil ||
						!slices.Equal(op.Enum, []string{"takeover", "devices", "projects", "tasks", "history", "files"}) {
						t.Errorf("read-only operations = %v", op.Enum)
					}
				}
				system := strings.Join(req.contents("system"), "\n")
				if strings.Contains(strings.ToLower(system), "retrieve only necessary files") || !strings.Contains(system, "read-only") {
					t.Error("planning instruction conflicts with the file boundary")
				}
				args := peerModelArgs("pull", "source", map[string]string{"scope": "task", "thread_id": "other", "path": "sample"})
				writePeerModelTurn(w, req.Stream, "blocked", "desktop_peer", args, "")
				return
			}
			var denied struct {
				OK   bool
				Code string
			}
			if len(results) != 1 || json.Unmarshal([]byte(results[0]), &denied) != nil || denied.OK || denied.Code != "denied" {
				t.Errorf("unexpected file import receipt %v", results)
			} else {
				checked.Store(true)
			}
			writePeerModelTurn(w, req.Stream, "child", "", nil, "Investigation only.")
		case req.hasTool("spawn_agent"):
			if err := req.checkManagerSurface(); err != nil || !req.hasTool("propose_plan") {
				t.Error("wrong manager tools", err)
			}
			if len(results) == 0 {
				writePeerModelTurn(w, req.Stream, "delegate", "continue_desktop_task", map[string]string{"request": "Inspect the source task."}, "")
				return
			}
			writePeerModelTurn(w, req.Stream, "manager", "", nil, "Investigation finished.")
		default:
			writePeerModelTurn(w, req.Stream, "aux", "", nil, `{"claims":[]}`)
		}
	}))
	t.Cleanup(model.Close)
	app := localPeerModelApp(t, model.URL)
	thread := seedLocalPeerConversation(t, app)
	if err := app.Engine.SetPlanMode(thread.ID, true); err != nil {
		t.Fatal(err)
	}
	turn, err := app.Engine.StartTurn(thread.ID, "Review earlier work on a paired computer.")
	if err != nil {
		t.Fatal(err)
	}
	awaitPeer(t, func() bool {
		saved, err := app.Store.GetTurn(turn.ID)
		return err == nil && saved.Status != store.TurnRunning && !app.Engine.Status(thread.ID).Running
	})
	saved, err := app.Store.GetTurn(turn.ID)
	if err != nil || saved.Status != store.TurnDone || !checked.Load() {
		t.Fatalf("planning turn missing a refusal receipt, checked=%v, err=%v", checked.Load(), err)
	}
	if files, err := app.Store.ListAttachments(thread.ID); err != nil || len(files) != 0 {
		t.Errorf("planning imported files: %v, %v", files, err)
	}
}
