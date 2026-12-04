package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestHumanGraphCorrectionUpdatesTheTaskWithoutStartingATurn(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	project := &store.Project{Name: "Manual review"}
	if err := h.app.Store.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Store.SetThreadProject(id, project.ID); err != nil {
		t.Fatal(err)
	}

	// Two identical occurrences make the selected Unicode byte interval
	// observable in the saved evidence, independently of its displayed text.
	const quote = "操作手册已复核"
	source := store.Event{ThreadID: id, Kind: "user_message", Text: quote + "。此前的备忘也写着：" + quote}
	turn := &store.Turn{ThreadID: id, Status: store.TurnDone}
	if err := h.app.Store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	source.TurnID = turn.ID
	if err := h.app.Store.AppendEvent(&source); err != nil {
		t.Fatal(err)
	}
	start := strings.LastIndex(source.Text, quote)
	path := "/api/threads/" + id + "/graph"

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, h.srv.URL+"/api/threads/"+id+"/events?graph=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := h.srv.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	reader := bufio.NewScanner(stream.Body)
	nextRevision := func() int64 {
		t.Helper()
		for {
			frame := nextPanelFrame(t, reader)
			if frame.kind != "graph_updated" {
				continue
			}
			var reply struct {
				Revision int64 `json:"revision"`
			}
			if frame.id != "" || json.Unmarshal([]byte(frame.data), &reply) != nil {
				t.Fatalf("invalid graph revision frame: %+v", frame)
			}
			return reply.Revision
		}
	}
	if got := nextRevision(); got != 0 {
		t.Fatalf("initial graph revision = %d", got)
	}

	in := localHTTPGraphCorrection()
	in["source"] = map[string]any{
		"turn_id": turn.ID, "seq": source.Seq, "quote": quote,
		"start_byte": start, "end_byte": start + len(quote),
	}
	added := h.json(http.MethodPost, path+"/corrections", in, http.StatusOK)
	if added["revision"] != float64(1) || added["link_id"] == "" || nextRevision() != 1 {
		t.Fatalf("correction receipt: %+v", added)
	}
	view := h.json(http.MethodGet, path, nil, http.StatusOK)
	link := view["links"].([]any)[0].(map[string]any)
	evidence := link["evidence"].([]any)[0].(map[string]any)
	span := evidence["span"].(map[string]any)
	if link["id"] != added["link_id"] || link["human_recorded"] != true ||
		evidence["seq"] != float64(source.Seq) || span["start"] != float64(start) {
		t.Fatalf("wrong human provenance or selected occurrence: %+v", link)
	}
	if copied := h.json(http.MethodGet, "/api/projects/"+project.ID+"/graph", nil, http.StatusOK); copied["revision"] != float64(0) {
		t.Fatalf("task correction changed project graph: %+v", copied)
	}
	replayed := h.json(http.MethodPost, path+"/corrections", in, http.StatusOK)
	if replayed["revision"] != added["revision"] || replayed["replayed"] != true {
		t.Fatalf("same request should replay original receipt: %+v", replayed)
	}

	undone := h.json(http.MethodPost, path+"/corrections", map[string]any{
		"data_generation": 0, "action": "undo", "request_id": "manual-undo-http", "undo_revision": added["revision"],
	}, http.StatusOK)
	if undone["revision"] != float64(2) || nextRevision() != 2 {
		t.Fatalf("undo revision: %+v", undone)
	}
	view = h.json(http.MethodGet, path, nil, http.StatusOK)
	if len(view["links"].([]any)) != 0 {
		t.Fatalf("undo left the relationship active: %+v", view)
	}
	if turns, err := h.app.Store.ListTurns(id); err != nil || len(turns) != 1 || turns[0].ID != turn.ID {
		t.Fatalf("human correction created a turn: turns=%+v err=%v", turns, err)
	}
}

func TestHumanGraphCorrectionRejectsStaleDraftAndUnexpectedInput(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id + "/graph/corrections"
	cases := []struct {
		name string
		edit func(map[string]any)
		code int
	}{
		{"missing data generation", func(in map[string]any) { delete(in, "data_generation") }, http.StatusBadRequest},
		{"stale saved generation", func(in map[string]any) { in["data_generation"] = 7 }, http.StatusConflict},
		{"model actor override", func(in map[string]any) { in["agent_id"] = "manager" }, http.StatusBadRequest},
		{"too large", func(in map[string]any) { in["detail"] = strings.Repeat("x", 40<<10) }, http.StatusBadRequest},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			in := localHTTPGraphCorrection()
			test.edit(in)
			h.json(http.MethodPost, path, in, test.code)
		})
	}

	h.json(http.MethodPost, "/api/threads/absent/graph/corrections", localHTTPGraphCorrection(), http.StatusNotFound)
	valid, err := json.Marshal(localHTTPGraphCorrection())
	if err != nil {
		t.Fatal(err)
	}
	trailing, err := http.Post(h.srv.URL+path, "application/json", strings.NewReader(string(valid)+" {}"))
	if err != nil {
		t.Fatal(err)
	}
	trailing.Body.Close()
	if trailing.StatusCode != http.StatusBadRequest {
		t.Fatalf("two JSON values returned %d", trailing.StatusCode)
	}

	request, err := http.NewRequest(http.MethodPost, h.srv.URL+path, strings.NewReader(`{} {}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://unrelated.invalid")
	response, err := h.srv.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin returned %d", response.StatusCode)
	}

	if err := h.app.Config.Update(func(c *config.Config) error {
		c.Swarm.Graph = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if disabled := h.json(http.MethodPost, path, localHTTPGraphCorrection(), http.StatusConflict); disabled["code"] != "graph_disabled" {
		t.Fatalf("disabled graph edit: %+v", disabled)
	}
	h.app.Engine.BeginRestore()
	if restoring := h.json(http.MethodPost, path, localHTTPGraphCorrection(), http.StatusConflict); restoring["code"] != "restoring" {
		t.Fatalf("graph accepted a mutation during restore: %+v", restoring)
	}
	if graph := h.json(http.MethodGet, strings.TrimSuffix(path, "/corrections"), nil, http.StatusOK); graph["revision"] != float64(0) {
		t.Fatalf("a refusal changed the work records: %+v", graph)
	}
}

func localHTTPGraphCorrection() map[string]any {
	return map[string]any{
		"request_id": "manual-add-http", "action": "add", "data_generation": 0,
		"from": map[string]any{"kind": "company", "attrs": map[string]any{"name": "QA Atelier"}},
		"to":   map[string]any{"kind": "file", "attrs": map[string]any{"path": "/ops/manual.md"}},
		"rel":  "reviewed", "detail": "Approved for the next shift",
	}
}
