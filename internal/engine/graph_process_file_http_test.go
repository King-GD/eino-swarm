package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestWorkGraphKeepsMaterialsAndDeliverablesWithoutProcessFiles(t *testing.T) {
	dir := t.TempDir()
	const hit = "https://unselected.example.test/page"
	search := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/client/desktop/v1/web/search" {
			t.Errorf("unexpected search endpoint %s", r.URL.Path)
		}
		fmt.Fprintf(w, `{"success":true,"data":{"results":[{"url":%q,"title":"Search result"}]}}`, hit)
	}))
	defer search.Close()

	var scratch, material, deliverable string
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		fileCall := func(id, name, file string) {
			args, err := json.Marshal(map[string]string{"file_path": file, "content": "Northfield's public record lists a pending review.\n"})
			if err != nil {
				t.Error(err)
			}
			panelAdmissionCall(w, req, id, name, string(args))
		}
		switch step {
		case 1:
			fileCall("read-material", "read", material)
		case 2:
			fileCall("write-working", "write", scratch)
		case 3:
			fileCall("read-working", "read", scratch)
		case 4:
			fileCall("write-delivery", "write", deliverable)
		case 5:
			panelAdmissionCall(w, req, "search-hits", "web_search", `{"query":"public record"}`)
		case 6:
			findRef := func(id string) int64 {
				ref := int64(0)
				result := scriptedToolReceipt(req, id)
				if _, err := fmt.Sscanf(result, graphSourceRefHeader+"%d", &ref); err != nil || ref <= 0 {
					t.Errorf("missing source ref for %s: %q (%v)", id, result, err)
				}
				return ref
			}
			source := findRef("read-material")
			working := findRef("read-working")
			panelAdmissionCall(w, req, "record-findings", ToolUpdateGraph, fmt.Sprintf(
				`{"subjects":[{"ref":"working","kind":"file","attrs":{"path":%q},"citations":[{"source_ref":%d,"quote":%q}]},
				{"ref":"company","kind":"company","attrs":{"name":"Northfield"},"citations":[{"source_ref":%d,"quote":"Northfield"}]}],
				"links":[{"from":"working","to":"company","rel":"records","citations":[{"source_ref":%d,"quote":"Northfield"}]}]}`,
				filepath.ToSlash(scratch), working, filepath.ToSlash(scratch), source, working))
		case 7:
			var reply struct {
				OK        bool         `json:"ok"`
				Result    graph.Result `json:"result"`
				LinkCount int          `json:"link_count"`
			}
			raw := scriptedToolReceipt(req, "record-findings")
			if err := json.Unmarshal([]byte(raw), &reply); err != nil || !reply.OK || len(reply.Result.Subjects) != 1 ||
				reply.Result.Subjects[0].Kind != "company" || reply.LinkCount != 0 {
				t.Errorf("the model write did not keep only the supported finding: %q (%v)", raw, err)
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"content": "The requested file is ready."}, "stop")
		default:
			t.Errorf("unexpected request %d", step)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	e.cfg.Swarm.ComposerPredictions = false
	e.cfg.Tools.WebExecution = config.WebExecutionCloud
	e.cfg.Remote.AuthMode, e.cfg.Remote.HubURL = config.RemoteAuthAccount, search.URL
	token := strings.Repeat("a", 64)
	staged, err := e.cfg.StageRemoteToken(token, search.URL, "fixture-key")
	if err != nil {
		t.Fatal(err)
	}
	err = e.cfg.ActivateRemoteToken(staged, config.RemoteCredential{
		Token: token, Origin: search.URL, Authorized: true, HostID: strings.Repeat("1", 32), UserID: strings.Repeat("2", 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	project, err := e.CreateProject("Work graph project", "", dir, false)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("File provenance", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	root := e.TaskFileDir(thread.ID)
	scratch = filepath.Join(root, config.TaskWork, "intermediate", "source.txt")
	material = filepath.Join(dir, "source.txt")
	deliverable = filepath.Join(root, config.TaskResults, "delivery.txt")
	if err := os.WriteFile(material, []byte("Northfield's public record lists a pending review.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Consult the existing source.txt in the project and deliver results/delivery.txt.")
	if err != nil {
		t.Fatal(err)
	}
	if finished := waitForTurn(t, e, turn.ID); finished.Status != store.TurnDone {
		t.Fatalf("turn failed: %+v", finished)
	}
	waitSettled(t, e, thread.ID)

	assertGraph := func(view store.GraphView) {
		t.Helper()
		files := map[string]int{}
		visible := map[string]bool{}
		for _, subject := range view.Subjects {
			visible[subject.ID] = true
			if subject.Kind == "file" {
				files[subject.Name]++
			}
		}
		if len(view.Subjects) != 3 || len(files) != 2 || files[filepath.ToSlash(material)] != 1 ||
			files[filepath.ToSlash(deliverable)] != 1 || len(view.Links) != 2 {
			t.Fatalf("expected one finding, the original material and the deliverable: %+v", view)
		}
		for _, link := range view.Links {
			if !visible[link.FromID] || !visible[link.ToID] || link.Rel != replayRecordedWith {
				t.Fatalf("unexpected task connection: %+v", link)
			}
		}
	}
	initial := waitForGraphLocalProjection(t, e, turn)
	assertGraph(initial)
	events, err := e.store.ListEventsByTurn(thread.ID, turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var workingReceipts []store.GraphReplayReceipt
	for _, id := range []string{"write-working", "read-working", "search-hits"} {
		for _, kind := range []string{"tool_call", "tool_result"} {
			index := slices.IndexFunc(events, func(event store.Event) bool {
				return event.ToolCallID == id && event.Kind == kind && event.Err == ""
			})
			if index < 0 {
				t.Fatalf("missing original %s for %s", kind, id)
			}
			event := events[index]
			if kind == "tool_result" && id != "search-hits" {
				workingReceipts = append(workingReceipts, store.GraphReplayReceipt{ID: event.ID})
			}
			if kind == "tool_result" && id == "search-hits" && !strings.Contains(event.Text, hit) {
				t.Fatalf("search hit missing from its tool result: %s", event.Text)
			}
		}
	}
	// Simulate a source whose projection was interrupted before recording
	// its skip. Manual replay must make the same decision from the raw receipt.
	removeCompletion := func(receipt store.GraphReplayReceipt) {
		t.Helper()
		deleted := e.store.DB().Where("request_key = ?", receipt.JoinKey(thread.ID)).Delete(&store.GraphRevision{})
		if deleted.Error != nil || deleted.RowsAffected != 1 {
			t.Fatalf("expected one saved skip: rows=%d err=%v", deleted.RowsAffected, deleted.Error)
		}
	}
	removeCompletion(workingReceipts[0])
	for i := range 2 {
		job, err := e.ExtractGraph(thread.ID, false, "")
		if err != nil {
			t.Fatal(err)
		}
		if finished := waitForTurn(t, e, job.ID); finished.Status != store.TurnDone || !strings.Contains(finished.Final, "0 new evidence batches") {
			t.Fatalf("replay did not treat process files as handled: %+v", finished)
		}
		waitSettled(t, e, thread.ID)
		view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true})
		if err != nil || view.Revision != initial.Revision+1 {
			t.Fatalf("manual replay did not settle only the pending source on pass %d: rev=%d, %v", i+1, view.Revision, err)
		}
		assertGraph(view)
	}
	for _, receipt := range workingReceipts {
		var count int64
		if err := e.store.DB().Model(&store.GraphRevision{}).Where("request_key = ?", receipt.JoinKey(thread.ID)).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("expected one completion for skipped receipt %d: count=%d err=%v", receipt.ID, count, err)
		}
	}
	if len(requests.snapshot()) != 7 {
		t.Fatalf("local replay invoked the model: %d calls", len(requests.snapshot()))
	}

	// Reopen the actual database with a pending automatic pass. Both the graph
	// and the source decisions must survive a fresh engine and Store.
	e.Shutdown()
	removeCompletion(workingReceipts[1])
	if err := e.store.DB().Model(&store.Turn{}).Where("id = ?", turn.ID).UpdateColumn("graph_local_pending", true).Error; err != nil {
		t.Fatal(err)
	}
	reopened := newTestEngineAt(t, e.cfg.DataDir())
	reopened.BeginRestore()
	if err := reopened.Restore(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	reopened.FinishRestore()
	restored := waitForGraphLocalProjection(t, reopened, turn)
	assertGraph(restored)
	if restored.Revision != initial.Revision+2 {
		t.Fatalf("restart did not settle only the pending source: %d -> %d", initial.Revision, restored.Revision)
	}
	var raw int64
	if err := reopened.store.DB().Model(&store.GraphSubject{}).Where("owner_id = ? AND name = ?", thread.ID, filepath.ToSlash(scratch)).
		Count(&raw).Error; err != nil || raw != 0 {
		t.Fatalf("a skipped process file was committed: count=%d err=%v", raw, err)
	}
}
