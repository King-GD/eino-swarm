package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// Real old local replay receipts are required: a finding doesn't become
// disposable just because it looks like a search hit or one of its ancestors.
func TestGraphCurationHidesOnlyUncorroboratedReplayNoise(t *testing.T) {
	f := newGraphFixture(t, true)
	job := &Turn{ThreadID: f.owner, GraphReplay: true, GraphReplayMode: "local", GraphTools: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	search := appendCurationToolResult(t, f, "web_search")
	var hits graph.Batch
	for _, name := range []string{"noise", "fetched", "selected", "review"} {
		hits.Subjects = append(hits.Subjects,
			graph.SubjectInput{Kind: "url", Ref: name, Attrs: map[string]any{"url": "https://" + name + ".test/result"}},
			graph.SubjectInput{Kind: "domain", Ref: name + "-host", Attrs: map[string]any{"domain": name + ".test"}})
		hits.Links = append(hits.Links, graph.LinkInput{From: name, To: name + "-host", Rel: "has_host"})
	}
	legacy := applyCurationReplay(t, f, job, search, false, hits)
	fetch := appendCurationToolResult(t, f, "web_fetch")
	applyCurationReplay(t, f, job, fetch, false, graph.Batch{Subjects: hits.Subjects[2:4], Links: hits.Links[1:2]})
	f.apply(graph.Batch{Links: []graph.LinkInput{{From: legacy.Subjects[4].ID, To: legacy.Subjects[5].ID, Rel: "has_host"}}})
	f.apply(graph.Batch{Todos: []graph.TodoInput{{Title: "Review the saved lead", About: legacy.Subjects[6].ID}}})

	originalFile := appendCurationToolResult(t, f, "read")
	direct := graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "file", Kind: "file", Attrs: map[string]any{"path": "/observed/project/a.txt"}},
		{Ref: "directory", Kind: "file", Attrs: map[string]any{"path": "/observed/project"}},
	}, Links: []graph.LinkInput{{From: "file", To: "directory", Rel: "in_directory"}}}
	paired := applyCurationReplay(t, f, job, originalFile, false, direct)
	ancestor := graph.SubjectInput{Ref: "dir-2", Kind: "file", Attrs: map[string]any{"path": "/observed"}}
	join := graph.Batch{Subjects: append(slices.Clone(direct.Subjects), ancestor), Links: []graph.LinkInput{
		{From: "directory", To: ancestor.Ref, Rel: "in_directory"},
		{From: "file", To: legacy.Subjects[1].ID, Rel: "recorded_with"},
	}}
	joined := applyCurationReplay(t, f, job, originalFile, true, join)

	view := f.read(GraphQuery{All: true, Limit: -1})
	if len(view.Subjects) != 6 || view.Total != len(view.Subjects) || len(view.Links) != 2 || len(view.Todos) != 1 {
		t.Fatalf("curated graph has %d/%d subjects, %d links, %d todos", len(view.Subjects), view.Total, len(view.Links), len(view.Todos))
	}
	for _, hidden := range []string{legacy.Subjects[0].ID, legacy.Subjects[1].ID, legacy.Subjects[7].ID, paired.Subjects[1].ID, joined.Subjects[2].ID} {
		if _, err := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{ID: hidden}); !errors.Is(err, ErrGraphNotFound) {
			t.Fatalf("hidden subject was returned by id: %v", err)
		}
	}
	if page := f.read(GraphQuery{Limit: 1}); len(page.Subjects) != 1 || page.Total != view.Total || !page.More {
		t.Fatalf("curation ran after paging: %+v", page)
	}
	if digest, err := f.s.ReadGraphDigest(t.Context(), f.owner, f.owner, ""); err != nil || digest.Subjects != view.Total {
		t.Fatalf("digest returned excluded candidates: %d %v", digest.Subjects, err)
	}
	if anchor, err := f.s.GraphReplayAnchor(t.Context(), f.owner, "recorded_with"); err != nil || anchor == legacy.Subjects[1].ID || anchor == "" {
		t.Fatalf("old search-only anchor was reused: %q %v", anchor, err)
	}
	if anchor, err := f.s.EarliestGraphSubjectID(t.Context(), f.owner); err != nil || anchor == legacy.Subjects[1].ID || anchor == "" {
		t.Fatalf("restart selected a search-only subject: %q %v", anchor, err)
	}
	if merged, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project); err != nil || !merged.Changed {
		t.Fatalf("merge: %+v %v", merged, err)
	}
	project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
	if err != nil || project.Total != view.Total || len(project.Links) != len(view.Links) {
		t.Fatalf("merge revived excluded rows: subjects=%d links=%d %v", project.Total, len(project.Links), err)
	}
	var count int64
	if err := f.s.db.Model(&GraphSubject{}).Where("owner_id = ?", f.owner).Count(&count).Error; err != nil || count != 11 {
		t.Fatalf("original records were changed: %d %v", count, err)
	}

	// Later independent evidence restores a previously excluded lead without
	// recreating its identity or requiring the user's old search to be repeated.
	corroborated := applyCurationReplay(t, f, job, appendCurationToolResult(t, f, "web_fetch"), false,
		graph.Batch{Subjects: hits.Subjects[:2], Links: hits.Links[:1]})
	if corroborated.Subjects[0].ID != legacy.Subjects[0].ID || f.read(GraphQuery{All: true}).Total != 8 {
		t.Fatal("corroboration did not restore the original finding")
	}
}

func TestGraphCurationPreservesExplicitlyRecordedDirectories(t *testing.T) {
	f := newGraphFixture(t, false)
	job := &Turn{ThreadID: f.owner, GraphReplay: true, GraphReplayMode: "local", GraphTools: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	pair := func(tool, dir, file string) graph.Result {
		t.Helper()
		return applyCurationReplay(t, f, job, appendCurationToolResult(t, f, tool), false, graph.Batch{
			Subjects: []graph.SubjectInput{
				{Ref: "file", Kind: "file", Attrs: map[string]any{"path": dir + "/" + file}},
				{Ref: "directory", Kind: "file", Attrs: map[string]any{"path": dir}},
			},
			Links: []graph.LinkInput{{From: "file", To: "directory", Rel: "in_directory"}},
		})
	}
	readFile := pair("read", "/observed/generated", "a.txt")
	writeFile := pair("write", "/observed/generated", "b.txt")
	tracked := pair("edit", "/observed/tracked", "c.txt")
	explicit := pair("read", "/observed/explicit", "d.txt")
	generated := readFile.Subjects[1].ID
	if writeFile.Subjects[1].ID != generated {
		t.Fatal("legacy history did not reuse its generated directory identity")
	}
	f.apply(graph.Batch{Todos: []graph.TodoInput{{Title: "Review outputs", About: tracked.Subjects[1].ID}}})
	// This intentionally uses the same predicate as mechanical expansion.
	// The explicit write receipt still supplies independent provenance.
	f.apply(graph.Batch{Links: []graph.LinkInput{{From: explicit.Subjects[0].ID, To: explicit.Subjects[1].ID, Rel: "in_directory"}}})
	view := f.read(GraphQuery{All: true, Limit: -1})
	if view.Total != 6 || len(view.Links) != 1 || len(view.Todos) != 1 || view.Todos[0].About != tracked.Subjects[1].ID {
		t.Fatalf("unexpected visible subjects/links/to-dos: %d/%d/%d", view.Total, len(view.Links), len(view.Todos))
	}
	// The to-do retains its subject. The containment edge requires its own
	// provenance, which only the explicit relationship has in this fixture.
	if view.Links[0].ID != explicit.Links[0].ID {
		t.Fatalf("visible containment = %s, want documented link %s", view.Links[0].ID, explicit.Links[0].ID)
	}
	if _, err := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{ID: generated}); !errors.Is(err, ErrGraphNotFound) {
		t.Fatalf("multiple automatic touches made a generated directory visible: %v", err)
	}
	detail := f.read(GraphQuery{ID: readFile.Subjects[0].ID})
	if len(detail.Subjects) != 1 || len(detail.Links) != 0 || detail.Subjects[0].Attrs["path"] != "/observed/generated/a.txt" {
		t.Fatalf("file details lost the full path or still expose the generated directory: %+v", detail)
	}
}

func TestGraphCurationRequiresTheExactSourceAndKeepsUncertainRows(t *testing.T) {
	f := newGraphFixture(t, false)
	job := &Turn{ThreadID: f.owner, GraphReplay: true, GraphReplayMode: "local", GraphTools: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	source := appendCurationToolResult(t, f, "web_search")
	legacy := applyCurationReplay(t, f, job, source, false, graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "url", Kind: "url", Attrs: map[string]any{"url": "https://example.test/result"}},
		{Ref: "host", Kind: "domain", Attrs: map[string]any{"domain": "example.test"}},
	}, Links: []graph.LinkInput{{From: "url", To: "host", Rel: "has_host"}}})
	if view := f.read(GraphQuery{All: true}); view.Total != 0 {
		t.Fatalf("fixture did not initially hide two search-only subjects: %+v", view)
	}
	row := GraphSubject{Evidence: []graph.Evidence{{URL: "https://archive.example.test/check"}}}
	if err := f.s.db.Model(&row).Where("id = ?", legacy.Subjects[0].ID).
		Update("evidence", evidenceJSON(row.Evidence)).Error; err != nil {
		t.Fatal(err)
	}
	if view := f.read(GraphQuery{All: true}); view.Total != 1 || view.Subjects[0].ID != legacy.Subjects[0].ID {
		t.Fatalf("independent citation was dismissed: %+v", view)
	}
	if err := f.s.db.Model(&GraphRevision{}).Where("owner_id = ?", f.owner).Update("payload", "broken").Error; err != nil {
		t.Fatal(err)
	}
	if view := f.read(GraphQuery{All: true}); view.Total != 2 {
		t.Fatalf("unreadable history proved exclusion: %+v", view)
	}
	if err := f.s.db.Callback().Row().Before("gorm:row").Register("test:curation-receipts", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "CASE WHEN COUNT(*) = 1") {
			_ = tx.AddError(errGraphStorage)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{All: true}); !errors.Is(err, errGraphStorage) {
		t.Fatalf("unavailable proof returned a success snapshot: %v", err)
	}
	if _, err := f.s.EarliestGraphSubjectID(t.Context(), f.owner); !errors.Is(err, errGraphStorage) {
		t.Fatalf("unavailable proof returned an anchor: %v", err)
	}
}

func TestGraphCurationKeepsRealFindingsBehindAnOldPhraseAndIPv4Alias(t *testing.T) {
	f := newGraphFixture(t, true)
	result := f.apply(graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "ip", Kind: "ip", Attrs: map[string]any{"ip": "192.0.2.4", "note": "Current note"}},
		{Ref: "old", Kind: "address", Attrs: map[string]any{"address": "192.0.2.4", "note": "Older note"}},
		{Ref: "db", Kind: "table", Attrs: map[string]any{"name": "public.results"}},
		{Ref: "phrase", Kind: "other", Attrs: map[string]any{"name": "legacy_example"}},
		{Ref: "isolated", Kind: "table", Attrs: map[string]any{"name": "public.logs"}},
		{Ref: "office", Kind: "address", Attrs: map[string]any{"address": "25 Main Street"}},
	}, Links: []graph.LinkInput{
		{From: "db", To: "old", Rel: "runs_on", Attrs: map[string]any{"first": "older"}},
		{From: "db", To: "ip", Rel: "runs_on", Attrs: map[string]any{"second": "current"}},
		{From: "old", To: "ip", Rel: "duplicate"},
		{From: "phrase", To: "isolated", Rel: "mentions"},
		{From: "ip", To: "office", Rel: "located_at"},
	}, Todos: []graph.TodoInput{{Title: "Review the note", About: "phrase"}, {Title: "Review the server", About: "old"}}})
	ip, old, db, phrase := result.Subjects[0].ID, result.Subjects[1].ID, result.Subjects[2].ID, result.Subjects[3].ID
	if err := f.s.db.Model(&GraphSubject{}).Where("id = ?", phrase).
		UpdateColumns(map[string]any{"name": "Old description", "attrs": `{"name":"Old description"}`}).Error; err != nil {
		t.Fatal(err)
	}
	view := f.read(GraphQuery{All: true})
	if view.Total != 4 || len(view.Links) != 2 || view.Todos[0].About != "" || view.Todos[1].About != ip ||
		!slices.ContainsFunc(view.Links, func(link GraphLink) bool { return link.FromID == db && link.ToID == ip && len(link.Attrs) == 2 }) {
		t.Fatalf("legacy projection: %+v", view)
	}
	for _, id := range []string{db, ip, old} {
		detail := f.read(GraphQuery{ID: id})
		if !slices.ContainsFunc(detail.Links, func(link GraphLink) bool { return link.FromID == db && link.ToID == ip }) {
			t.Fatalf("by-id read lost an aliased edge: %+v", detail)
		}
	}
	if _, err := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{ID: phrase}); !errors.Is(err, ErrGraphNotFound) {
		t.Fatalf("phrase returned by id: %v", err)
	}
	if _, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project); err != nil {
		t.Fatal(err)
	}
	project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
	if err != nil || project.Total != 4 || len(project.Links) != 2 || len(project.Todos) != 2 {
		t.Fatalf("merge of legacy rows: %+v %v", project, err)
	}
}

func TestGraphCurationLetsTheFirstValidSubjectStandAlone(t *testing.T) {
	f := newGraphFixture(t, false)
	old := f.apply(graph.Batch{Subjects: []graph.SubjectInput{{Kind: "other", Attrs: map[string]any{"name": "legacy_example"}}}})
	if err := f.s.db.Model(&GraphSubject{}).Where("id = ?", old.Subjects[0].ID).Update("name", "Old explanation").Error; err != nil {
		t.Fatal(err)
	}
	valid := f.apply(graph.Batch{Subjects: []graph.SubjectInput{ip("192.0.2.12")}})
	view := f.read(GraphQuery{All: true})
	if len(view.Subjects) != 1 || view.Subjects[0].ID != valid.Subjects[0].ID || len(view.Links) != 0 {
		t.Fatalf("first eligible subject did not stand alone: %+v", view)
	}
}

func appendCurationToolResult(t *testing.T, f *graphFixture, tool string) Event {
	t.Helper()
	call := Event{ThreadID: f.owner, TurnID: f.turn.ID, Kind: "tool_call", ToolCallID: NewID("call_"), Text: fmt.Sprintf("%s({})", tool)}
	if err := f.s.AppendEvent(&call); err != nil {
		t.Fatal(err)
	}
	result := Event{ThreadID: f.owner, TurnID: f.turn.ID, Kind: "tool_result", ToolCallID: call.ToolCallID, Text: "result"}
	if err := f.s.AppendEvent(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

func applyCurationReplay(t *testing.T, f *graphFixture, job *Turn, source Event, join bool, batch graph.Batch) graph.Result {
	t.Helper()
	receipt := GraphReplayReceipt{ID: source.ID}
	key := receipt.Key(f.owner)
	if join {
		key = receipt.JoinKey(f.owner)
	}
	caller := GraphCaller{ThreadID: f.owner, TurnID: job.ID, ReceiptKey: key, ReceiptHash: "cursor"}
	batch.Evidence = []graph.Evidence{{ThreadID: source.ThreadID, TurnID: source.TurnID, Seq: source.Seq}}
	result, replayed, err := f.s.ApplyGraph(t.Context(), caller, batch)
	if err != nil || replayed {
		t.Fatalf("legacy replay fixture: %+v %v", result, err)
	}
	return result
}
