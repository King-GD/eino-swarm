package engine

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestLocalReplayKeepsFetchedPagesAndFilesWithoutExpandingDirectories(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, _ scheduleCompletionRequest) {
		t.Error("local replay invoked the model")
		http.Error(w, "unexpected request", http.StatusBadRequest)
	})
	thread, err := e.CreateThread("Keep relevant local results", "", "")
	if err != nil {
		t.Fatal(err)
	}
	wantEvidence := map[string]int64{}
	for _, item := range []struct {
		call, result string
		names        []string
	}{
		{`web_search({"query":"archived guide"})`, `{"results":[{"url":"https://docs.example.test/guide"},{"url":"https://unopened.example.test/hit"}]}`, nil},
		{`web_fetch({"url":"https://docs.example.test/guide"})`, "Retrieved the guide text.", []string{"docs.example.test", "https://docs.example.test/guide"}},
		{`write({"file_path":"archive.md"})`, "Updated file /volume/work/reports/archive.md (48 bytes)", []string{"/volume/work/reports/archive.md"}},
	} {
		source := saveGraphReplaySource(t, e, thread.ID, "Gather the archive", store.TurnDone)
		receipt := replayFixtureReceipt(t, e, source, item.call, item.result)
		for _, name := range item.names {
			wantEvidence[name] = receipt.Seq
		}
	}
	job, err := e.ExtractGraph(thread.ID, false, "")
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.store.ReadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 0 {
		t.Fatalf("local replay status=%s error=%q requests=%d read err=%v", finished.Status, finished.Error, len(requests.snapshot()), err)
	}
	var names []string
	for _, subject := range view.Subjects {
		names = append(names, subject.Name)
		if len(subject.Evidence) != 1 || subject.Evidence[0].Seq != wantEvidence[subject.Name] {
			t.Fatalf("unexpected evidence on %q: %+v", subject.Name, subject.Evidence)
		}
	}
	slices.Sort(names)
	want := []string{"/volume/work/reports/archive.md", "docs.example.test", "https://docs.example.test/guide"}
	if !slices.Equal(names, want) || connectedComponents(view) != 1 {
		t.Fatalf("local replay recorded incidental subjects or lost evidence: %v", names)
	}
	var paths []string
	if err := e.store.DB().Model(&store.GraphSubject{}).Where("owner_id = ? AND kind = 'file'", thread.ID).Pluck("name", &paths).Error; err != nil ||
		!slices.Equal(paths, want[:1]) {
		t.Fatalf("replay wrote extra file or directory nodes: %v (%v)", paths, err)
	}
}

func TestSemanticReplayUsesTheExistingIPSubjectForAnAddressLiteral(t *testing.T) {
	const ip = "192.0.2.17"
	e, _ := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &sources); err != nil || len(sources) != 1 {
			t.Errorf("expected one source, got %d: %v", len(sources), err)
			http.Error(w, "invalid fixture source", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: sources[0].Seq, Facts: []graphSemanticFact{{
			From: graphSemanticEntity{Kind: "domain", Attrs: map[string]any{"domain": "archive.example.test"}},
			Rel:  "has_address",
			To:   graphSemanticEntity{Kind: "address", Attrs: map[string]any{"address": "::ffff:" + ip}},
		}, {
			From: graphSemanticEntity{Kind: "company", Attrs: map[string]any{"name": "Archive Office"}},
			Rel:  "occupies",
			To:   graphSemanticEntity{Kind: "address", Attrs: map[string]any{"address": "5 Sample Lane"}},
		}}}})
	})
	thread, err := e.CreateThread("Record address identities", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Save the address record", store.TurnDone)
	recorded := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: "archive.example.test uses ::ffff:" + ip + ". Archive Office occupies 5 Sample Lane."})
	seed, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: source.ID}, graph.Batch{
		Subjects: []graph.SubjectInput{{Kind: "ip", Attrs: map[string]any{"ip": ip}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	if finished.Status != store.TurnDone {
		t.Fatalf("enrichment status=%s error=%q", finished.Status, finished.Error)
	}
	view, err := e.store.ReadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || len(view.Subjects) != 4 || len(view.Links) != 2 {
		t.Fatalf("address normalization duplicated or lost a subject: %+v, err %v", view, err)
	}
	for _, link := range view.Links {
		if len(link.Evidence) != 1 || link.Evidence[0].Seq != recorded.Seq {
			t.Fatalf("semantic link lost its answer citation: %+v", link)
		}
		if link.Rel == "has_address" && link.ToID != seed.Subjects[0].ID {
			t.Fatalf("semantic address did not resolve to the existing IP: %+v", link)
		}
	}
	for _, subject := range view.Subjects {
		if subject.Kind == "address" && subject.Attrs["address"] != "5 Sample Lane" {
			t.Fatalf("IP literal stored as a physical address: %+v", subject)
		}
	}
}
