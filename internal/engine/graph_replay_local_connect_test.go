package engine

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func connectedComponents(view store.GraphView) int {
	parent := map[string]string{}
	var find func(string) string
	find = func(id string) string {
		if parent[id] == "" {
			parent[id] = id
		}
		if parent[id] != id {
			parent[id] = find(parent[id])
		}
		return parent[id]
	}
	union := func(a, b string) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}
	for _, subject := range view.Subjects {
		find(subject.ID)
	}
	for _, link := range view.Links {
		union(link.FromID, link.ToID)
	}
	roots := map[string]struct{}{}
	for _, subject := range view.Subjects {
		roots[find(subject.ID)] = struct{}{}
	}
	return len(roots)
}

func TestFileAncestorsStopBeforeTheVolumeRoot(t *testing.T) {
	deep := "/volume"
	for i := 0; i < 60; i++ {
		deep += "/d"
	}
	deep += "/file"
	cases := []struct {
		file    string
		parents []string
	}{
		{"/workspace/docs/a.md", []string{"/workspace/docs", "/workspace"}},
		{"/workspace/a.md", []string{"/workspace"}},
		{"C:/work/guide.md", []string{"C:/work"}},
		{deep, nil},
	}
	for _, tt := range cases {
		batch := fileAncestorBatch(tt.file)
		if tt.file == deep {
			if len(batch.Subjects) != 48 || len(batch.Links) != 46 {
				t.Fatalf("ancestor cap = %d subjects %d links", len(batch.Subjects), len(batch.Links))
			}
			continue
		}
		got := map[string]bool{}
		for _, subject := range batch.Subjects {
			got[subject.Attrs["path"].(string)] = true
			if subject.Attrs["path"] == "/" || subject.Attrs["path"] == "C:" {
				t.Fatalf("volume root became a subject: %+v", batch)
			}
		}
		if !got[tt.file] {
			t.Fatalf("missing file %s in %+v", tt.file, batch.Subjects)
		}
		for _, parent := range tt.parents {
			if !got[parent] {
				t.Fatalf("%s missing parent %s", tt.file, parent)
			}
		}
		if tt.file == "/workspace/a.md" || tt.file == "C:/work/guide.md" {
			if len(batch.Links) != 0 {
				t.Fatalf("direct parent is not an ancestor link: %+v", batch.Links)
			}
		}
	}
	if key, value := replayIdentity(graph.SubjectInput{Kind: "company"}); key != "" || value != "" {
		t.Fatalf("identity for an unused kind = %s %s", key, value)
	}
	if !fileAncestorBatch("").Empty() || !fileAncestorBatch("notes.md").Empty() {
		t.Fatal("a path without a directory parent still entered the chain")
	}
	if !fileAncestorBatch("/" + strings.Repeat("p", graph.MaxEvidenceURL)).Empty() {
		t.Fatal("a path past the evidence limit entered the chain")
	}
}

func TestReplayAnchorLinkUsesAnotherSubjectWhenTheRootIsTheAnchor(t *testing.T) {
	batch := fileAncestorBatch("/workspace/docs/a.md")
	kept := attachReplayAnchor(batch, "", false, nil)
	if len(kept.Links) != 1 || kept.Links[0].Rel != "in_directory" {
		t.Fatalf("ancestor link dropped without an anchor: %+v", kept)
	}
	if !attachReplayAnchor(fileAncestorBatch("/workspace/a.md"), "", false, nil).Empty() {
		t.Fatal("a direct child without an anchor still wrote a batch")
	}
	linked := attachReplayAnchor(batch, "sj_anchor", false, func(subject graph.SubjectInput) bool { return subject.Ref == "file" })
	if len(linked.Links) != 2 || linked.Links[1].From == "file" || linked.Links[1].Rel != replayRecordedWith {
		t.Fatalf("anchor root did not yield to another subject: %+v", linked.Links)
	}
	pages := graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "a", Kind: "url"}, {Ref: "ah", Kind: "domain"},
		{Ref: "b", Kind: "url"}, {Ref: "bh", Kind: "domain"},
	}}
	joined := attachReplayAnchor(pages, "sj_host", true, func(subject graph.SubjectInput) bool { return subject.Ref == "ah" })
	if len(joined.Links) != 2 || joined.Links[0].From != "a" || joined.Links[1].From != "b" {
		t.Fatalf("pages on different hosts were not both attached: %+v", joined.Links)
	}
	// A missing predicate still has to attach the file. Otherwise a caller that
	// has not classified the anchor would drop the connectivity receipt.
	assumed := attachReplayAnchor(batch, "sj_task", false, nil)
	if len(assumed.Links) != 2 || assumed.Links[1].From != "file" || assumed.Links[1].Rel != replayRecordedWith || assumed.Links[1].To != "sj_task" {
		t.Fatalf("missing anchor predicate dropped the file: %+v", assumed.Links)
	}
}

func TestLocalReplayJoinsSeparateSitesAndDirectoryTrees(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, _ scheduleCompletionRequest) {
		t.Error("local replay invoked the model")
		http.Error(w, "unexpected request", http.StatusBadRequest)
	})
	th, err := e.CreateThread("Connected local replay", "", "")
	if err != nil {
		t.Fatal(err)
	}
	receipts := []struct{ call, result string }{
		{`web_fetch({"url":"https://alpha.example/a"})`, "Fetched alpha."},
		{`web_fetch({"url":"https://beta.example/b"})`, "Fetched beta."},
		{`write({"file_path":"a.md"})`, "Updated file /workspace/docs/a.md (1 bytes)"},
		{`write({"file_path":"b.md"})`, "Updated file /workspace/src/b.md (1 bytes)"},
	}
	for _, item := range receipts {
		source := saveGraphReplaySource(t, e, th.ID, "Record a separate result", store.TurnDone)
		ev := replayFixtureReceipt(t, e, source, item.call, item.result)
		receipt := store.GraphReplayReceipt{ID: ev.ID, TurnID: source.ID, Seq: ev.Seq, CallText: item.call, Text: item.result}
		batch := localGraphBatch(receipt)
		batch.Evidence = []graph.Evidence{{ThreadID: th.ID, TurnID: source.ID, Seq: ev.Seq}}
		if _, err := e.applyReplayBatch(t.Context(), store.GraphCaller{
			ThreadID: th.ID, TurnID: source.ID, ReceiptKey: receipt.Key(th.ID),
		}, batch); err != nil {
			t.Fatal(err)
		}
	}
	before, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || connectedComponents(before) != 4 {
		t.Fatalf("direct pairs = %d components, graph %+v, err %v", connectedComponents(before), before, err)
	}
	e.cfg.Models.Providers = nil
	e.pool = provider.New(e.cfg)
	run := func() store.GraphView {
		t.Helper()
		turn, err := e.ExtractGraph(th.ID, false, "")
		if err != nil {
			t.Fatal(err)
		}
		finished := waitForTurn(t, e, turn.ID)
		waitSettled(t, e, th.ID)
		view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
		if err != nil || finished.Status != store.TurnDone {
			t.Fatalf("replay status=%s error=%q err=%v", finished.Status, finished.Error, err)
		}
		return view
	}
	view := run()
	names := map[string]string{}
	for _, subject := range view.Subjects {
		names[subject.ID] = subject.Name
		if subject.Name == "/" || subject.Name == "C:" {
			t.Fatalf("volume root was stored: %+v", subject)
		}
	}
	ancestor := false
	for _, link := range view.Links {
		if link.Rel == "in_directory" && names[link.FromID] == "/workspace/docs" && names[link.ToID] == "/workspace" {
			ancestor = true
		}
	}
	if !ancestor || connectedComponents(view) != 1 || len(requests.snapshot()) != 0 {
		t.Fatalf("task did not become one component: ancestor=%v components=%d graph=%+v", ancestor, connectedComponents(view), view)
	}
	again := run()
	if again.Revision != view.Revision || len(again.Links) != len(view.Links) {
		t.Fatalf("second replay rewrote the connected graph: before=%d/%d after=%d/%d", view.Revision, len(view.Links), again.Revision, len(again.Links))
	}
}

// A lower-sorting subject from a partially applied source must not strand the
// component whose join receipts already committed on an earlier replay.
func TestLocalReplayKeepsEarlierComponentAfterAnInterruptedPair(t *testing.T) {
	e, _ := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, _ scheduleCompletionRequest) {
		t.Error("local replay invoked the model")
		http.Error(w, "unexpected request", http.StatusBadRequest)
	})
	th, err := e.CreateThread("Resume an interrupted replay", "", "")
	if err != nil {
		t.Fatal(err)
	}
	replay := func() store.GraphView {
		t.Helper()
		turn, err := e.ExtractGraph(th.ID, false, "")
		if err != nil {
			t.Fatal(err)
		}
		if finished := waitForTurn(t, e, turn.ID); finished.Status != store.TurnDone {
			t.Fatalf("replay status=%s error=%q", finished.Status, finished.Error)
		}
		waitSettled(t, e, th.ID)
		view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	file := saveGraphReplaySource(t, e, th.ID, "Record a file", store.TurnDone)
	replayFixtureReceipt(t, e, file, `write({"file_path":"report.md"})`, "Updated file /workspace/report.md (1 bytes)")
	before := replay()
	if len(before.Subjects) != 2 || connectedComponents(before) != 1 {
		t.Fatalf("first replay graph = %+v", before)
	}

	page := saveGraphReplaySource(t, e, th.ID, "Record a page", store.TurnDone)
	const call, result = `web_fetch({"url":"https://site.example/page"})`, "Fetched page."
	event := replayFixtureReceipt(t, e, page, call, result)
	receipt := store.GraphReplayReceipt{ID: event.ID, TurnID: page.ID, Seq: event.Seq, CallText: call, Text: result}
	batch := localGraphBatch(receipt)
	batch.Evidence = []graph.Evidence{{ThreadID: th.ID, TurnID: page.ID, Seq: event.Seq}}
	// Persist the real direct write without the next transaction to reproduce
	// the durable state left by a cancellation between them.
	if _, err := e.applyReplayBatch(t.Context(), store.GraphCaller{
		ThreadID: th.ID, TurnID: page.ID, ReceiptKey: receipt.Key(th.ID),
	}, batch); err != nil {
		t.Fatal(err)
	}

	after := replay()
	if got := connectedComponents(after); len(after.Subjects) != 4 || got != 1 {
		t.Fatalf("replayed %d subjects in %d components, want four in one", len(after.Subjects), got)
	}
}
