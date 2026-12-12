package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

const graphSecretFixture = "fake-credential-for-http-test"

func TestTraceRedactsCredentialsFromHistoricalGraphEvents(t *testing.T) {
	h := newHarness(t)
	thread := h.newThread()
	turn := &store.Turn{ThreadID: thread, Status: store.TurnDone, GraphTools: true}
	if err := h.app.Store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	payload := `{"subjects":[{"kind":"repo","attrs":{"url":"https://fixture:` + graphSecretFixture + `@example.test/acme/app"}},{"id":"sj_existing","attrs":{"credential":"` + graphSecretFixture + `"}}]}`
	if err := h.app.Store.AppendEvent(&store.Event{
		ThreadID: thread, TurnID: turn.ID, Kind: "tool_call", WorkRecordPayload: true, Text: "update_graph(" + payload + ")",
	}); err != nil {
		t.Fatal(err)
	}
	body := h.json(http.MethodGet, "/api/trace/"+turn.ID, nil, http.StatusOK)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), graphSecretFixture) || !strings.Contains(string(raw), "https://example.test/acme/app") {
		t.Fatal("Trace exposed a credential or dropped the sanitized repository URL")
	}
}

func (h *harness) writeGraph(thread, project string, batch graph.Batch) graph.Result {
	h.t.Helper()
	turn := &store.Turn{ThreadID: thread, ProjectID: project, GraphTools: true}
	if err := h.app.Store.CreateTurn(turn); err != nil {
		h.t.Fatal(err)
	}
	res, _, err := h.app.Store.ApplyGraph(context.Background(),
		store.GraphCaller{ThreadID: thread, TurnID: turn.ID, AgentID: "manager"}, batch)
	if err != nil {
		h.t.Fatal(err)
	}
	return res
}

// The panel reads the graph over HTTP. A credential is named and never sent,
// including on filtered and by-id reads.
func TestGraphRoutesServeTheGraphWithoutCredentials(t *testing.T) {
	h := newHarness(t)
	thread := h.newThread()
	h.writeGraph(thread, "", graph.Batch{
		Subjects: []graph.SubjectInput{{Ref: "r", Kind: "repo", Attrs: map[string]any{"path": "acme/app", "credential": graphSecretFixture}}, {Ref: "h", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.9"}}},
		Links:    []graph.LinkInput{{From: "r", To: "h", Rel: "deployed_on"}},
		Todos:    []graph.TodoInput{{Title: "check it", Status: graph.TodoDoing}},
	})
	resp := h.do(http.MethodGet, "/api/threads/"+thread+"/graph", nil)
	defer resp.Body.Close()
	var view store.GraphView
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&view) != nil {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if len(view.Subjects) != 2 || len(view.Links) != 1 || len(view.Todos) != 1 || view.Revision != 1 {
		t.Fatalf("view=%+v", view)
	}
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), graphSecretFixture) || !strings.Contains(string(raw), `"credentials":["credential"]`) {
		t.Fatalf("credential handling: %s", raw)
	}
	todos := h.json(http.MethodGet, "/api/threads/"+thread+"/graph?todos=1&status=doing", nil, http.StatusOK)
	if rows, _ := todos["todos"].([]any); len(rows) != 1 {
		t.Fatalf("todos=%v", todos)
	}
	one := h.json(http.MethodGet, "/api/threads/"+thread+"/graph?id="+view.Subjects[0].ID, nil, http.StatusOK)
	if len(one["subjects"].([]any)) == 0 {
		t.Fatalf("by id=%v", one)
	}
	h.json(http.MethodGet, "/api/threads/"+thread+"/graph?id=sj_missing", nil, http.StatusNotFound)
	h.json(http.MethodGet, "/api/threads/"+thread+"/graph?limit=x", nil, http.StatusBadRequest)
	h.json(http.MethodGet, "/api/threads/"+thread+"/graph?offset=-1", nil, http.StatusBadRequest)
	h.json(http.MethodGet, "/api/threads/th_missing/graph", nil, http.StatusNotFound)
	h.json(http.MethodGet, "/api/projects/pr_missing/graph", nil, http.StatusNotFound)

	kinds := h.do(http.MethodGet, "/api/graph/kinds", nil)
	defer kinds.Body.Close()
	var catalog struct {
		Kinds []struct{ ID string } `json:"kinds"`
	}
	if json.NewDecoder(kinds.Body).Decode(&catalog) != nil || len(catalog.Kinds) < 10 {
		t.Fatalf("kinds=%+v", catalog)
	}
}

func TestProjectGraphPollReusesOnlyTheSameEvidenceSnapshot(t *testing.T) {
	h := newHarness(t)
	project := &store.Project{Name: "Poll"}
	if err := h.app.Store.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	thread := &store.Thread{Title: "Evidence", ProjectID: project.ID}
	if err := h.app.Store.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	path := "/api/projects/" + project.ID + "/graph?preview=1"
	poll := func(url, previous string, status int) string {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, h.srv.URL+url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("If-None-Match", previous)
		response, err := h.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != status {
			t.Fatalf("poll returned %d, want %d", response.StatusCode, status)
		}
		return response.Header.Get("ETag")
	}
	first := poll(path, "", http.StatusOK)
	if first == "" || poll(path, first, http.StatusNotModified) != first {
		t.Fatal("missing validator on unchanged snapshot")
	}
	poll(path+"&todos=1", first, http.StatusOK)
	h.writeGraph(thread.ID, project.ID, graph.Batch{Subjects: []graph.SubjectInput{{Kind: "company", Attrs: map[string]any{"name": "Workshop"}}}})
	h.json(http.MethodPost, "/api/threads/"+thread.ID+"/graph/merge", map[string]string{"project_id": project.ID}, http.StatusOK)
	merged := poll(path, first, http.StatusOK)
	poll(path, merged, http.StatusNotModified)
	if err := h.app.Store.AppendEvent(&store.Event{ThreadID: thread.ID, Kind: "user_message", Text: "new evidence"}); err != nil {
		t.Fatal(err)
	}
	poll(path, merged, http.StatusOK)
}

func TestProjectMembershipDoesNotShareTaskGraphWrites(t *testing.T) {
	h := newHarness(t)
	p := &store.Project{Name: "shared"}
	if err := h.app.Store.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	th := &store.Thread{Title: "member", ProjectID: p.ID}
	if err := h.app.Store.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	h.writeGraph(th.ID, p.ID, graph.Batch{Subjects: []graph.SubjectInput{{Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.10"}}}})
	got := h.json(http.MethodGet, "/api/projects/"+p.ID+"/graph", nil, http.StatusOK)
	if rows, _ := got["subjects"].([]any); len(rows) != 0 {
		t.Fatalf("project graph=%v", got)
	}
	got = h.json(http.MethodGet, "/api/threads/"+th.ID+"/graph", nil, http.StatusOK)
	if rows, _ := got["subjects"].([]any); len(rows) != 1 || got["owner_id"] != th.ID {
		t.Fatalf("member read=%v", got)
	}
	mergePath := "/api/threads/" + th.ID + "/graph/merge"
	h.json(http.MethodPost, mergePath, map[string]string{}, http.StatusBadRequest)
	h.json(http.MethodPost, mergePath, map[string]string{"project_id": "pj_previous"}, http.StatusConflict)
	target := map[string]string{"project_id": p.ID}
	merged := h.json(http.MethodPost, mergePath, target, http.StatusOK)
	if merged["owner_id"] != p.ID || merged["changed"] != true || merged["revision"] != float64(1) {
		t.Fatalf("merge receipt: %+v", merged)
	}
	if err := h.app.Config.Update(func(c *config.Config) error {
		c.Swarm.Graph = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if refused := h.json(http.MethodPost, mergePath, target, http.StatusConflict); refused["code"] != "graph_disabled" {
		t.Fatalf("graph disabled: %+v", refused)
	}

}

// graph_updated is its own frame: it carries the revision, never a chat cursor,
// and comes again each time a commit moves the revision.
func TestGraphUpdatedFrameFollowsEachCommit(t *testing.T) {
	h := newHarness(t)
	thread := h.newThread()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.srv.URL+"/api/threads/"+thread+"/events?graph=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	revision := func() int64 {
		t.Helper()
		for {
			frame := nextPanelFrame(t, scanner)
			if frame.kind != "graph_updated" {
				continue
			}
			if frame.id != "" {
				t.Fatalf("graph_updated changed the chat cursor: %+v", frame)
			}
			var payload struct {
				Revision int64 `json:"revision"`
			}
			if err := json.Unmarshal([]byte(frame.data), &payload); err != nil {
				t.Fatal(err)
			}
			return payload.Revision
		}
	}
	if rev := revision(); rev != 0 {
		t.Fatalf("a new connection starts from revision %d", rev)
	}
	first := h.writeGraph(thread, "", graph.Batch{Subjects: []graph.SubjectInput{{Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.11"}}}})
	if rev := revision(); rev != 1 {
		t.Fatalf("after one commit: %d", rev)
	}
	h.writeGraph(thread, "", graph.Batch{
		Subjects: []graph.SubjectInput{{Ref: "next", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.12"}}},
		Links:    []graph.LinkInput{{From: "next", To: first.Subjects[0].ID, Rel: "next"}},
	})
	if rev := revision(); rev != 2 {
		t.Fatalf("after a second commit: %d", rev)
	}
}

func TestGraphStreamStaysWithTheTaskThroughProjectMoves(t *testing.T) {
	h := newHarness(t)
	thread := h.newThread()
	h.writeGraph(thread, "", graph.Batch{Todos: []graph.TodoInput{{Title: "Task finding"}}})
	project := &store.Project{Name: "Destination"}
	if err := h.app.Store.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	path := "/api/threads/" + thread
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.srv.URL+path+"/events?graph=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	check := func(revision int64) {
		t.Helper()
		for {
			frame := nextPanelFrame(t, scanner)
			if frame.kind != "graph_updated" {
				continue
			}
			var data struct {
				ThreadID string `json:"thread_id"`
				OwnerID  string `json:"owner_id"`
				Revision int64  `json:"revision"`
			}
			if err := json.Unmarshal([]byte(frame.data), &data); err != nil || frame.id != "" ||
				data.ThreadID != thread || data.OwnerID != thread || data.Revision != revision {
				t.Fatalf("graph frame after project membership change: %+v, %v", frame, err)
			}
			return
		}
	}
	check(1)
	h.json(http.MethodPatch, path, map[string]any{"project_id": project.ID}, http.StatusOK)
	h.json(http.MethodPost, path+"/graph/merge", map[string]string{"project_id": project.ID}, http.StatusOK)
	h.writeGraph(thread, project.ID, graph.Batch{Todos: []graph.TodoInput{{Title: "More task work"}}})
	check(2)
}

// Trace is the one-id troubleshooting path: a turn that had the graph tools
// reports how many tool results the graph was never told about, and a turn
// without them reports nothing rather than a misleading zero.
func TestTraceReportsUnrecordedToolResultsOnlyForGraphTurns(t *testing.T) {
	h := newHarness(t)
	th := h.newThread()
	with := &store.Turn{ThreadID: th, GraphTools: true}
	without := &store.Turn{ThreadID: th}
	for _, turn := range []*store.Turn{with, without} {
		if err := h.app.Store.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			ev := &store.Event{ThreadID: th, TurnID: turn.ID, Kind: "tool_result", AgentID: "manager", Text: "r"}
			if err := h.app.Store.AppendEvent(ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	trace := h.json(http.MethodGet, "/api/trace/"+with.ID, nil, http.StatusOK)
	if got, _ := trace["graph_unrecorded"].(float64); got != 2 {
		t.Fatalf("graph turn: graph_unrecorded=%v", trace["graph_unrecorded"])
	}
	trace = h.json(http.MethodGet, "/api/trace/"+without.ID, nil, http.StatusOK)
	if _, present := trace["graph_unrecorded"]; present {
		t.Fatalf("a turn without graph tools reported graph_unrecorded: %v", trace["graph_unrecorded"])
	}
}

// The panel button starts a turn. It does not write rows itself, and it does
// not run when work records are switched off.
func TestExtractGraphStartsACatchUpTurnAndRefusesWhenOff(t *testing.T) {
	h := newHarness(t)
	thread := h.newThread()
	got := h.json(http.MethodPost, "/api/threads/"+thread+"/graph/extract", nil, http.StatusAccepted)
	turn, _ := got["turn"].(map[string]any)
	id, _ := turn["id"].(string)
	stored, err := h.app.Store.GetTurn(id)
	if err != nil || stored.UserText != engine.GraphExtractText() || !stored.GraphTools || !stored.GraphReplay || stored.GraphClear || stored.GraphReplayMode != "local" {
		t.Fatalf("turn=%+v err=%v", stored, err)
	}
	h.waitTurnDone(thread)
	semantic := h.json(http.MethodPost, "/api/threads/"+thread+"/graph/enrich", nil, http.StatusAccepted)
	enrich, _ := semantic["turn"].(map[string]any)
	if enrich["graph_replay_mode"] != "semantic" || enrich["graph_clear"] == true {
		t.Fatalf("semantic action must keep the existing graph: %+v", enrich)
	}
	other := h.newThread()
	cleared := h.json(http.MethodPost, "/api/threads/"+other+"/graph/extract?clear=1", nil, http.StatusAccepted)
	clearedTurn, _ := cleared["turn"].(map[string]any)
	clearedID, _ := clearedTurn["id"].(string)
	stored, err = h.app.Store.GetTurn(clearedID)
	if err != nil || !stored.GraphReplay || !stored.GraphClear {
		t.Fatalf("clear turn=%+v err=%v", stored, err)
	}
	h.waitTurnDone(other)
	h.waitTurnDone(thread)
	if err := h.app.Config.Update(func(c *config.Config) error {
		c.Swarm.Graph = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	refused := h.json(http.MethodPost, "/api/threads/"+thread+"/graph/extract", nil, http.StatusConflict)
	if refused["code"] != "graph_disabled" {
		t.Fatalf("switch off: %+v", refused)
	}
	refused = h.json(http.MethodPost, "/api/threads/"+thread+"/graph/enrich", nil, http.StatusConflict)
	if refused["code"] != "graph_disabled" {
		t.Fatalf("semantic enrichment with switch off: %+v", refused)
	}
}

func TestGraphEnrichmentHTTPSelectsTheExplicitMode(t *testing.T) {
	h := newHarness(t)
	thread := h.newThread()
	path := "/api/threads/" + thread + "/graph/enrich"
	h.json(http.MethodPost, path+"?mode=unknown", nil, http.StatusBadRequest)
	for query, want := range map[string]string{"?mode=" + graph.EnrichmentModeSubjectsAndLinks: store.GraphSemanticBasicMode, "": "semantic"} {
		body := h.json(http.MethodPost, path+query, nil, http.StatusAccepted)
		turn, _ := body["turn"].(map[string]any)
		id, _ := turn["id"].(string)
		stored, err := h.app.Store.GetTurn(id)
		if err != nil || stored.GraphReplayMode != want || turn["graph_replay_mode"] != want || stored.GraphClear {
			t.Fatalf("request %q: turn=%+v stored=%+v err=%v", query, turn, stored, err)
		}
		h.waitTurnDone(thread)
	}
}

func TestEnrichGraphWhileReplayIsRunningLeavesTheReplayAndTranscriptAlone(t *testing.T) {
	h := newHarness(t)
	created := h.json(http.MethodPost, "/api/threads", map[string]string{"title": "Graph replay admission"}, http.StatusCreated)
	thread := created["thread"].(map[string]any)["id"].(string)
	path := "/api/threads/" + thread
	started := make(chan struct{})
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	// Pause after runtime admission while local replay reads the graph.
	pause := sync.OnceFunc(func() {
		close(started)
		<-release
	})
	if err := h.app.Store.DB().Callback().Row().Before("gorm:row").Register("hold_graph_replay", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "JOIN events r ON") {
			pause()
		}
	}); err != nil {
		t.Fatal(err)
	}
	replay := h.json(http.MethodPost, path+"/graph/extract", nil, http.StatusAccepted)
	replayID := replay["turn"].(map[string]any)["id"].(string)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("local replay did not reach the graph read")
	}
	refused := h.json(http.MethodPost, path+"/graph/enrich", nil, http.StatusConflict)
	if refused["code"] != "busy" {
		t.Fatalf("semantic enrichment during local replay: %+v", refused)
	}
	turns, err := h.app.Store.ListTurns(thread)
	if err != nil || len(turns) != 1 || turns[0].ID != replayID || turns[0].Status != store.TurnRunning {
		t.Fatalf("enrichment changed the active replay: %+v, %v", turns, err)
	}
	messages, err := h.app.Store.ListMessages(thread)
	if err != nil || len(messages) != 0 {
		t.Fatalf("graph actions should not enter model history: %+v, %v", messages, err)
	}
	unblock()
	if turn := h.waitTurnDone(thread); turn.ID != replayID || turn.Status != store.TurnDone {
		t.Fatalf("local replay did not finish: %+v", turn)
	}
	h.json(http.MethodPost, path+"/graph/enrich", nil, http.StatusAccepted)
	h.waitTurnDone(thread)
}

func TestProjectMemberReplaysOnlyIntoItsTaskGraph(t *testing.T) {
	h := newHarness(t)
	thread := h.newThread()
	project := &store.Project{Name: "Destination"}
	if err := h.app.Store.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	path := "/api/threads/" + thread
	h.json(http.MethodPatch, path, map[string]any{"project_id": project.ID}, http.StatusOK)
	h.writeGraph(thread, project.ID, graph.Batch{Todos: []graph.TodoInput{{Title: "Keep this project work"}}})
	h.json(http.MethodPost, path+"/graph/merge", map[string]string{"project_id": project.ID}, http.StatusOK)
	h.json(http.MethodPost, path+"/graph/extract?clear=1&owner_id="+project.ID, nil, http.StatusConflict)
	h.json(http.MethodPost, path+"/graph/extract?clear=1&owner_id="+thread, nil, http.StatusAccepted)
	h.waitTurnDone(thread)
	task := h.json(http.MethodGet, path+"/graph", nil, http.StatusOK)
	shared := h.json(http.MethodGet, "/api/projects/"+project.ID+"/graph", nil, http.StatusOK)
	if task["owner_id"] != thread || task["revision"] != float64(2) || len(task["todos"].([]any)) != 0 ||
		shared["revision"] != float64(1) || len(shared["todos"].([]any)) != 1 {
		t.Fatalf("replay cleared the wrong graph: task=%+v project=%+v", task, shared)
	}
}
