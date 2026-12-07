package engine

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func TestOrdinaryWorkRecordsSettleOnlyTheVerifiedAction(t *testing.T) {
	const (
		repoURL   = "https://github.com/amber-fixture/Manifest-Tool"
		planned   = "Amber Press maintains " + repoURL + ". Check the manifest. Publish the report."
		started   = "Manifest verification started."
		verified  = "All 12 manifest entries verified."
		check     = "Check the manifest"
		publish   = "Publish the report"
		answer    = "The manifest is verified. Publication is still pending."
		predicate = "maintains"
	)
	var calls atomic.Int32
	type graphReply struct {
		OK     bool         `json:"ok"`
		Result graph.Result `json:"result"`
		Error  string       `json:"error"`
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			http.Error(w, "bad fixture request", http.StatusBadRequest)
			return
		}
		// The existing schedule-claim policy is independent of work records.
		if len(req.Messages) > 0 && replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
			return
		}
		if !requestHasTool(req, ToolUpdateGraph) {
			t.Error("work records started a separate model request")
			http.Error(w, "unexpected auxiliary request", http.StatusBadRequest)
			return
		}
		call := func(id, tool string, args any) {
			raw, err := json.Marshal(args)
			if err != nil {
				t.Error(err)
				http.Error(w, "bad fixture arguments", http.StatusInternalServerError)
				return
			}
			panelAdmissionCall(w, req, id, tool, string(raw))
		}
		observe := func(id, text string) {
			// Keep the report out of the echoed command. Its unique occurrence
			// must come from the actual command result.
			encoded := base64.StdEncoding.EncodeToString([]byte(text))
			call(id, "exec", map[string]string{"command": "printf '%s' '" + encoded + "' | base64 -d"})
		}
		write := func(id string, batch graph.Batch) {
			if batch.Links == nil {
				batch.Links = []graph.LinkInput{}
			}
			call(id, ToolUpdateGraph, struct {
				graph.Batch
				Links []graph.LinkInput `json:"links"`
			}{Batch: batch, Links: batch.Links})
		}
		receipt := func(id string) graphReply {
			var reply graphReply
			if err := json.Unmarshal([]byte(scriptedToolReceipt(req, id)), &reply); err != nil {
				t.Errorf("decode %s: %v", id, err)
			}
			return reply
		}
		cite := func(id, quote string) []graph.Citation {
			var raw map[string]json.RawMessage
			var ref int64
			if err := json.Unmarshal([]byte(scriptedToolReceipt(req, id)), &raw); err != nil ||
				json.Unmarshal(raw[graphSourceRefField], &ref) != nil || ref < 1 {
				t.Errorf("missing tool source for %s: %v", id, err)
			}
			return []graph.Citation{{SourceRef: ref, Quote: quote}}
		}
		update := func(id, priorWrite, source, quote, status string, stale bool) {
			prior := receipt(priorWrite)
			if !prior.OK || len(prior.Result.Todos) == 0 {
				t.Errorf("expected the saved to-do from %s: %+v", priorWrite, prior)
				http.Error(w, "missing fixture item", http.StatusInternalServerError)
				return
			}
			item := prior.Result.Todos[0]
			if stale {
				item.Version--
			}
			write(id, graph.Batch{Todos: []graph.TodoInput{{ID: item.ID, Version: item.Version, Status: status, Citations: cite(source, quote)}}})
		}
		switch step := calls.Add(1); step {
		case 1:
			var instructions string
			for _, m := range req.Messages {
				if m.Role == schema.System {
					instructions += m.Content
				}
			}
			if !strings.Contains(instructions, "check relevant open or doing to-dos") || !strings.Contains(instructions, "same action and run") {
				t.Error("manager did not receive task maintenance guidance in its regular request")
			}
			observe("plan", planned)
		case 2:
			write("open", graph.Batch{
				Subjects: []graph.SubjectInput{
					{Ref: "publisher", Kind: "company", Attrs: map[string]any{"name": "Amber Press"}, Citations: cite("plan", "Amber Press")},
					{Ref: "repository", Kind: "url", Attrs: map[string]any{"url": repoURL}, Citations: cite("plan", repoURL)},
				},
				Links: []graph.LinkInput{{From: "publisher", To: "repository", Rel: predicate, Citations: cite("plan", "Amber Press maintains "+repoURL)}},
				Todos: []graph.TodoInput{
					{Title: check, About: "repository", Citations: cite("plan", check)},
					{Title: publish, About: "publisher", Citations: cite("plan", publish)},
				},
			})
		case 3:
			observe("started", started)
		case 4:
			update("doing", "open", "started", started, graph.TodoDoing, false)
		case 5:
			observe("ack", "ok")
		case 6:
			update("unproved", "doing", "ack", `"stdout":"ok"`, graph.TodoDone, false)
		case 7:
			if bad := receipt("unproved"); bad.OK || !strings.Contains(bad.Error, "proving completion") {
				t.Errorf("bare acknowledgement settled the action: %+v", bad)
			}
			observe("outcome", verified)
		case 8:
			update("stale", "doing", "outcome", verified, graph.TodoDone, true)
		case 9:
			if bad := receipt("stale"); bad.OK || !strings.Contains(bad.Error, "read it again") {
				t.Errorf("stale version settled the action: %+v", bad)
			}
			write("duplicate", graph.Batch{Todos: []graph.TodoInput{{Title: check, Status: graph.TodoDone, Citations: cite("outcome", verified)}}})
		case 10:
			if bad := receipt("duplicate"); bad.OK || !strings.Contains(bad.Error, "already has an unresolved to-do") {
				t.Errorf("an identity-free write duplicated the action: %+v", bad)
			}
			update("finish", "doing", "outcome", verified, graph.TodoDone, false)
		case 11:
			if settled := receipt("finish"); !settled.OK || len(settled.Result.Todos) != 1 || settled.Result.Todos[0].Status != graph.TodoDone {
				t.Errorf("verified action stayed open: %+v", settled)
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"content": answer}, "stop")
		default:
			t.Errorf("unexpected model request %d", step)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle, e.cfg.Swarm.ComposerPredictions = false, false
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].Model = "offline-work-records"
	e.pool = provider.New(e.cfg)
	thread, err := e.CreateThread("Manifest work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Track the outcome of the work.")
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if finished.Status != store.TurnDone || finished.Final != answer || calls.Load() != 11 {
		t.Fatalf("ordinary turn did not finish after the expected tool flow: %+v requests=%d", finished, calls.Load())
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true})
	if err != nil || view.Revision != 3 || len(view.Subjects) != 2 || len(view.Links) != 1 || len(view.Todos) != 2 {
		t.Fatalf("unexpected work records: %+v (%v)", view, err)
	}
	if view.Links[0].Rel != predicate || view.Links[0].ToID != view.Todos[0].About || view.Links[0].FromID != view.Todos[1].About {
		t.Errorf("the direction and to-do links were lost: %+v", view)
	}
	for _, subject := range view.Subjects {
		if subject.ID == view.Links[0].ToID && (subject.Kind != "repo" || subject.Name != "amber-fixture/Manifest-Tool") {
			t.Errorf("the manager's URL was not classified as a repository: %+v", subject)
		}
	}
	if item := view.Todos[0]; item.Title != check || item.Version != 3 || item.Status != graph.TodoDone || len(item.OriginEvidence) != 2 || len(item.Evidence) != 1 || item.UpdatedTurnID != turn.ID {
		t.Errorf("verified action did not preserve its progression and evidence: %+v", item)
	}
	if item := view.Todos[1]; item.Title != publish || item.Status != graph.TodoOpen || len(item.Evidence) != 0 {
		t.Errorf("unverified action was settled: %+v", item)
	}
}
