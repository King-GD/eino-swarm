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

func TestFileReplayKeepsTheFullPathOnOneNode(t *testing.T) {
	for _, file := range []string{"/volume/workspace/docs/a.md", "/workspace/a.md", "C:/work/guide.md", "/root-file.md"} {
		batch := fileGraphBatch(file)
		if len(batch.Subjects) != 1 || batch.Subjects[0].Attrs["path"] != file || len(batch.Links) != 0 {
			t.Fatalf("file %s expanded into directory subjects: %+v", file, batch)
		}
	}
	if key, value := replayIdentity(graph.SubjectInput{Kind: "company"}); key != "" || value != "" {
		t.Fatalf("identity for an unused kind = %s %s", key, value)
	}
	if !fileGraphBatch("").Empty() || !fileGraphBatch("notes.md").Empty() {
		t.Fatal("an unidentifiable file path produced a node")
	}
	if !fileGraphBatch("/workspace/" + strings.Repeat("p", graph.MaxEvidenceURL)).Empty() {
		t.Fatal("a path past the evidence limit produced a node")
	}
}

func TestReplayAnchorLinkUsesAnotherSubjectWhenTheRootIsTheAnchor(t *testing.T) {
	batch := graph.Batch{Subjects: []graph.SubjectInput{{Ref: "page", Kind: "url"}, {Ref: "host", Kind: "domain"}}}
	linked := attachReplayAnchor(batch, "sj_anchor", map[string]bool{"page": true})
	if len(linked.Links) != 1 || linked.Links[0].From != "host" || linked.Links[0].Rel != replayRecordedWith {
		t.Fatalf("anchor root did not yield to another subject: %+v", linked.Links)
	}
	file := fileGraphBatch("/workspace/docs/a.md")
	joined := attachReplayAnchor(file, "sj_task", nil)
	if len(joined.Links) != 1 || joined.Links[0].From != "file" || joined.Links[0].To != "sj_task" {
		t.Fatalf("receipt did not attach its main result: %+v", joined.Links)
	}
	if !attachReplayAnchor(graph.Batch{}, "sj_task", nil).Empty() {
		t.Fatal("empty receipt generated an anchor link")
	}
	if !attachReplayAnchor(file, "sj_task", map[string]bool{"file": true}).Empty() {
		t.Fatal("the file was linked to itself")
	}
}

func TestLocalReplayJoinsSeparateSitesAndFiles(t *testing.T) {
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
		{`write({"file_path":"report.md"})`, "Updated file /workspace/docs/report.md (1 bytes)"},
		{`write({"file_path":"report.md"})`, "Updated file /workspace/src/report.md (1 bytes)"},
		{`read({"file_path":"/workspace/src/report.md"})`, "encoding=utf-8 path=/workspace/src/report.md offset=1 limit=10\n1|a"},
	}
	for _, item := range receipts {
		source := saveGraphReplaySource(t, e, th.ID, "Record a separate result", store.TurnDone)
		ev := replayFixtureReceipt(t, e, source, item.call, item.result)
		receipt := store.GraphReplayReceipt{ID: ev.ID, TurnID: source.ID, Seq: ev.Seq, CallText: item.call, Text: item.result}
		batch := localGraphBatch(receipt)
		if batch.Subjects[0].Kind == "file" {
			continue
		}
		batch.Evidence = []graph.Evidence{{ThreadID: th.ID, TurnID: source.ID, Seq: ev.Seq}}
		if _, _, err := e.applyReplayBatch(t.Context(), store.GraphCaller{
			ThreadID: th.ID, TurnID: source.ID, ReceiptKey: receipt.Key(th.ID),
		}, batch); err != nil {
			t.Fatal(err)
		}
	}
	before, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || connectedComponents(before) != 2 {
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
	files := map[string]int{}
	for _, subject := range view.Subjects {
		if subject.Kind == "file" {
			files[subject.Name] = len(subject.Evidence)
		}
	}
	if len(files) != 2 || files["/workspace/docs/report.md"] != 1 || files["/workspace/src/report.md"] != 2 ||
		len(view.Subjects) != 6 || connectedComponents(view) != 1 || len(requests.snapshot()) != 0 {
		t.Fatalf("task did not become one component with just the observed files: components=%d graph=%+v", connectedComponents(view), view)
	}
	again := run()
	if again.Revision != view.Revision || len(again.Links) != len(view.Links) {
		t.Fatalf("second replay rewrote the connected graph: before=%d/%d after=%d/%d", view.Revision, len(view.Links), again.Revision, len(again.Links))
	}
}

func TestLocalReplayFinishesALegacyRepositoryURLReceiptWithoutCreatingANewSubject(t *testing.T) {
	e, _ := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, _ scheduleCompletionRequest) {
		t.Error("local replay invoked the model")
		http.Error(w, "unexpected request", http.StatusBadRequest)
	})
	th, err := e.CreateThread("Interrupted replay", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, th.ID, "Earlier fetch", store.TurnDone)
	const address = "https://github.com/sample-org/example-project"
	call := `web_fetch({"url":"` + address + `"})`
	event := replayFixtureReceipt(t, e, source, call, "Fetched the project overview.")
	receipt := store.GraphReplayReceipt{ID: event.ID, TurnID: source.ID, Seq: event.Seq, CallText: call, Text: event.Text}
	batch := localGraphBatch(receipt)
	batch.Evidence = []graph.Evidence{{ThreadID: th.ID, TurnID: source.ID, Seq: receipt.Seq}}
	hash, err := store.HashGraphBatch(batch)
	if err != nil {
		t.Fatal(err)
	}
	const priorURL = "sj_legacy_repository_url"
	const priorDomain = "sj_legacy_domain"
	legacy := []store.GraphSubject{
		{ID: priorURL, OwnerID: th.ID, Kind: "url", Name: address, Attrs: map[string]any{"url": address}, Status: graph.StatusLead, Version: 1},
		{ID: priorDomain, OwnerID: th.ID, Kind: "domain", Name: "github.com", Attrs: map[string]any{"domain": "github.com"}, Status: graph.StatusLead, Version: 1},
	}
	if err := e.store.DB().Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	key := receipt.Key(th.ID)
	body := `{"revision":1,"subjects":[{"id":"` + priorURL + `","kind":"url","ref":"subject-1"},` +
		`{"id":"` + priorDomain + `","kind":"domain","ref":"subject-2"}]}`
	if err := e.store.DB().Create(&store.GraphRevision{OwnerID: th.ID, ThreadID: th.ID, Revision: 1, RequestKey: &key, RequestHash: hash, Payload: body}).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.store.DB().Create(&store.GraphSubjectKey{OwnerID: th.ID, Kind: "domain", KeyName: "domain", Value: "github.com", SubjectID: priorDomain}).Error; err != nil {
		t.Fatal(err)
	}
	job, err := e.ExtractGraph(th.ID, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, job.ID); got.Status != store.TurnDone {
		t.Fatalf("legacy replay did not finish: %s", got.Error)
	}
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true})
	if err != nil || view.Revision != 2 || len(view.Subjects) != 2 || len(view.Links) != 1 ||
		view.Links[0].FromID != priorURL || view.Links[0].ToID != priorDomain {
		t.Fatalf("retry changed the identity of an already recorded finding: %+v err=%v", view, err)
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
	if len(before.Subjects) != 1 || len(before.Links) != 0 || connectedComponents(before) != 1 {
		t.Fatalf("first replay graph = %+v", before)
	}

	page := saveGraphReplaySource(t, e, th.ID, "Record a page", store.TurnDone)
	const call, result = `web_fetch({"url":"https://site.example/page"})`, "Fetched page."
	event := replayFixtureReceipt(t, e, page, call, result)
	receipt := store.GraphReplayReceipt{ID: event.ID, TurnID: page.ID, Seq: event.Seq, CallText: call, Text: result}
	// Freeze the older writer's exact direct pair rather than deriving its
	// receipt hash with the current projector. A changed hash would refuse
	// the pending join and leave its component stranded after restart.
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "subject-1", Kind: "url", Attrs: map[string]any{"url": "https://site.example/page"}},
			{Ref: "subject-2", Kind: "domain", Attrs: map[string]any{"domain": "site.example"}},
		},
		Links:    []graph.LinkInput{{From: "subject-1", To: "subject-2", Rel: "has_host"}},
		Evidence: []graph.Evidence{{ThreadID: th.ID, TurnID: page.ID, Seq: event.Seq}},
	}
	if _, _, err := e.applyReplayBatch(t.Context(), store.GraphCaller{
		ThreadID: th.ID, TurnID: page.ID, ReceiptKey: receipt.Key(th.ID),
	}, batch); err != nil {
		t.Fatal(err)
	}

	after := replay()
	if got := connectedComponents(after); len(after.Subjects) != 3 || got != 1 {
		t.Fatalf("replayed %d subjects in %d components, want three in one", len(after.Subjects), got)
	}
}
