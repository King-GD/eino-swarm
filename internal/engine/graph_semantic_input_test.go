package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestGraphSemanticRefusalHintsOnlyIncludeKnownCorrections(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("store: a quote must occur exactly once in its selected source window"), "a longer exact passage"},
		{fmt.Errorf("store transition: %w", graph.ErrConflict), "versions in the refreshed graph"},
		{errors.New("untrusted reason from rejected data"), ""},
	} {
		if hint := graphSemanticRefusalHint(tc.err); (tc.want == "" && hint != "") || !strings.Contains(hint, tc.want) {
			t.Fatalf("unexpected repair guidance for %v: %q", tc.err, hint)
		}
	}
}

func TestGraphSemanticSourceReadFailuresDoNotReturnPartialEvidence(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	engine := &Engine{store: st}
	round := store.GraphSemanticRound{Status: store.TurnDone, TurnID: "round", Seq: 8, ThroughSeq: 8, Text: "Unverified fallback"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if source, err := engine.graphSemanticSource(ctx, "owner", round); !errors.Is(err, context.Canceled) || source.Text != "" {
		t.Fatalf("primary read failed but returned a model input: %+v, %v", source, err)
	}
	rt := &runtime{engine: engine}
	if final, err := rt.enrichGraph(ctx, &store.Turn{ThreadID: "owner", Seq: 9}); !errors.Is(err, context.Canceled) || final != "" {
		t.Fatalf("enrichment treated a failed source listing as a successful replay: %q, %v", final, err)
	}
	outage := errors.New("prior graph context unavailable")
	if err := st.DB().Callback().Row().Before("gorm:row").Register("graph-test:failed-prior-context", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "ORDER BY t.seq DESC LIMIT 2") {
			_ = tx.AddError(outage)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if source, err := engine.graphSemanticSource(t.Context(), "owner", round); !errors.Is(err, outage) || source.Text != "" {
		t.Fatalf("prior read failed but returned a model input: %+v, %v", source, err)
	}
	if state, err := engine.graphSemanticState(ctx, "owner", nil); !errors.Is(err, context.Canceled) || state != nil {
		t.Fatalf("cancelled graph read returned state: %+v, %v", state, err)
	}
}

func TestGraphSemanticRecordedFileKeepsVerifiedPathWithoutInventingAnAlias(t *testing.T) {
	const absolute = "/reports/summary.txt"
	const receipt = "Updated file " + absolute + " (20 bytes)"
	for _, tc := range []struct {
		name, call, result, path, alias string
	}{
		{"completed write", `write({"file_path":"summary.txt"})`, receipt, absolute, "summary.txt"},
		{"truncated call", `write({"file_path":"summary.txt","content":"`, receipt, absolute, ""},
		{"other tool", `list({"file_path":"summary.txt"})`, receipt, "", ""},
		{"write error", `write({"file_path":"summary.txt"})`, "write failed", "", ""},
		{"same-file read", `read({"file_path":"summary.txt","base_dir":"/reports"})`, "encoding=utf-8 path=summary.txt offset=0 limit=20\nSummary", absolute, "summary.txt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, alias := graphSemanticRecordedFile(tc.call, tc.result)
			if path != tc.path || alias != tc.alias {
				t.Fatalf("file location = %q, alias = %q, want %q, %q", path, alias, tc.path, tc.alias)
			}
		})
	}
}

func TestGraphSemanticPassageSelectionKeepsExactSourceAndOriginalQuote(t *testing.T) {
	const answer = "Summary recorded. Distinct material condition."
	const suffix = "Attempted earlier. Archive approved."
	const earlier = "Earlier report. Disabled by default."
	s := graphSemanticSource{Seq: 9, turnID: "current", Text: answer,
		Evidence: []graphSemanticPassage{{Seq: -7, turnID: "current", Text: suffix, start: 512}},
		Prior:    []graphSemanticPassage{{Seq: 5, turnID: "older", Text: earlier}},
	}
	windows := s.citationSources("owner")
	s.Choices = semanticCitationChoices(windows[9], 9)
	s.Evidence[0].Choices = semanticCitationChoices(windows[-7], -7)
	s.Prior[0].Choices = semanticCitationChoices(windows[5], 5)
	input := []graph.Citation{
		{SourceRef: 9, Passage: s.Choices[1].ID},
		{SourceRef: -7, Passage: s.Evidence[0].Choices[1].ID},
		{SourceRef: 5, Passage: s.Prior[0].Choices[1].ID},
		{SourceRef: 9, Passage: s.Choices[1].ID, Quote: "material condition"},
		{SourceRef: 7, Passage: s.Evidence[0].Choices[1].ID},
		{SourceRef: 9, Passage: s.Prior[0].Choices[1].ID},
		{SourceRef: 9, Passage: "unoffered"},
	}
	original := slices.Clone(input)
	got := s.expandPassageCitations(input)
	want := []string{"Distinct material condition.", "Archive approved.", "Disabled by default.", "material condition", "", "", ""}
	for i, citation := range got {
		if citation.Quote != want[i] || citation.SourceRef != original[i].SourceRef || citation.Passage != original[i].Passage {
			t.Fatalf("citation %d lost its source or exact passage: %+v", i, citation)
		}
	}
	if !slices.Equal(input, original) || !slices.Equal(s.expandPassageCitations(input[3:]), input[3:]) {
		t.Fatal("expansion must preserve the model input and leave invalid selectors for validation")
	}
}

func TestGraphSemanticProposalsCanOnlySelectAnOfferedRoundOrItsOwnEvent(t *testing.T) {
	first := graphSemanticSource{
		Seq: 10, turnID: "first",
		Evidence: []graphSemanticPassage{
			{Seq: 4, turnID: "first"}, {Seq: -10, turnID: "first"}, {Seq: 3, turnID: "other"},
		},
		Prior: []graphSemanticPassage{{Seq: 1, turnID: "prior"}},
	}
	second := graphSemanticSource{Seq: 21, turnID: "second", Evidence: []graphSemanticPassage{{Seq: 4, turnID: "second"}}}
	single := graphSemanticProposalSources([]graphSemanticSource{first})
	if single[0] != 10 || single[4] != 10 || single[-10] != 10 || single[3] != 0 || single[1] != 0 {
		t.Fatal("a single round must supply its own source and reject prior or unrelated events")
	}
	multiple := graphSemanticProposalSources([]graphSemanticSource{first, second})
	if multiple[0] != 0 || multiple[4] != 0 || multiple[10] != 10 || multiple[21] != 21 {
		t.Fatal("multiple rounds must reject omitted and ambiguous source handles")
	}
}

func TestGraphSemanticSourcePreservesAnOriginalToolResultSuffix(t *testing.T) {
	engine := newTestEngineAt(t, t.TempDir())
	thread, err := engine.CreateThread("Review report", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := saveGraphReplaySource(t, engine, thread.ID, "Check the final result", store.TurnDone)
	const detail = "Rendering is complete with two pages."
	prefix := strings.Repeat("文", graphSemanticPrimaryExcerpt+600)
	receipt := replayFixtureReceipt(t, engine, turn, `read({"file_path":"/report.txt"})`, prefix+detail)
	terminal := replayFixtureEvent(t, engine, turn, store.Event{Kind: "done", Text: "Results are available."})
	round := store.GraphSemanticRound{Status: store.TurnDone, TurnID: turn.ID, TurnSeq: turn.Seq, Seq: terminal.Seq,
		ThroughSeq: terminal.Seq, Text: terminal.Text}
	source, err := engine.graphSemanticSource(t.Context(), thread.ID, round)
	if err != nil {
		t.Fatal(err)
	}
	if len(source.Evidence) != 2 || source.Evidence[0].Seq != receipt.Seq || source.Evidence[1].Seq != -receipt.Seq {
		t.Fatalf("tool result prefix and suffix lost their distinct citation handles: %+v", source.Evidence)
	}
	passages := source.citationSources(thread.ID)
	suffix := passages[-receipt.Seq]
	original := prefix + detail
	if suffix.Seq != receipt.Seq || suffix.ThreadID != thread.ID || suffix.TurnID != turn.ID ||
		!strings.HasSuffix(suffix.Text, detail) || suffix.Start <= len(passages[receipt.Seq].Text) || original[suffix.Start:] != suffix.Text {
		t.Fatalf("suffix did not point to its exact source bytes: %+v", suffix)
	}
	locators := source.Evidence[1].Choices
	storeChoices := store.GraphCitationPassages(suffix, -receipt.Seq)
	if len(source.Choices) != 0 || len(locators) < 2 || len(locators) != len(storeChoices) {
		t.Fatalf("the model must receive compact choices for the offered suffix: %+v", locators)
	}
	for i, locator := range locators {
		host := storeChoices[i]
		if locator.ID != host.ID || locator.Start != host.Start-suffix.Start || locator.Bytes != len(host.Text) ||
			len([]rune(locator.Preview)) > 24 || !strings.HasPrefix(host.Text, locator.Preview) {
			t.Fatalf("locator must identify the same exact window without repeating its text: %+v", locator)
		}
	}
}

func TestGraphSemanticExistingStateKeepsRelevantVersionsAndLocalChronologyWithinBudget(t *testing.T) {
	date := time.Unix(1710000000, 0)
	view := store.GraphView{OwnerID: "owner", Subjects: []store.GraphSubject{{ID: "destination", Name: "Summary", Kind: "other"}}}
	for i := range 21 {
		id := fmt.Sprintf("unrelated-%d", i)
		view.Subjects = append(view.Subjects, store.GraphSubject{ID: id, Name: id, Kind: "other"})
		view.Links = append(view.Links, store.GraphLink{ID: "link-" + id, FromID: id, ToID: "destination", Rel: "refers_to", CreatedAt: date})
		view.Todos = append(view.Todos, store.GraphTodo{ID: "todo-" + id, Title: id, Status: graph.TodoOpen})
	}
	evidence := []graph.Evidence{{ThreadID: "owner", Seq: 11}, {ThreadID: "foreign", Seq: 50}, {ThreadID: "owner", Seq: 60, Unavailable: true}}
	view.Subjects = append(view.Subjects, store.GraphSubject{ID: "focus", Name: "Translated report", Kind: "other", Version: 4, Evidence: evidence})
	view.Links = append(view.Links,
		store.GraphLink{ID: "membership", FromID: "focus", ToID: "destination", Rel: replayRecordedWith, CreatedAt: date.Add(2 * time.Hour)},
		store.GraphLink{ID: "old-fact", FromID: "focus", ToID: "destination", Rel: "describes", CreatedAt: date},
		store.GraphLink{ID: "latest-fact", FromID: "focus", ToID: "destination", Rel: "summarizes", Version: 3,
			CreatedAt: date.Add(time.Hour), Evidence: evidence, Attrs: map[string]any{"detail": strings.Repeat("文", 300)}},
	)
	view.Todos = append(view.Todos, store.GraphTodo{ID: "focus-work", About: "focus", Title: "Inspect output", Version: 5, Status: graph.TodoDone,
		Result: "Reviewed", Evidence: evidence, OriginEvidence: []graph.Evidence{{ThreadID: "owner", Seq: 12}}})
	state := relevantGraphSemanticState(view, "the translated report contains two sections")
	if len(state.Subjects) != 20 || len(state.Links) != 20 || len(state.Todos) != 20 {
		t.Fatalf("existing graph exceeded the prompt budget: %d subjects, %d links, %d todos", len(state.Subjects), len(state.Links), len(state.Todos))
	}
	if subject := state.Subjects[0]; subject.ID != "focus" || subject.Version != 4 || subject.EvidenceSeq != 11 {
		t.Fatalf("relevant subject lost its version or locally available evidence: %+v", subject)
	}
	if link := state.Links[0]; link.ID != "latest-fact" || link.Version != 3 || link.EvidenceSeq != 11 || link.Detail != strings.Repeat("文", 260)+"…" {
		t.Fatalf("latest supported link was not ranked first and bounded: %+v", link)
	}
	if slices.ContainsFunc(state.Links, func(link graphSemanticKnownLink) bool { return link.Rel == replayRecordedWith }) {
		t.Fatal("a presentation edge was offered as a fact to revise")
	}
	if todo := state.Todos[0]; todo.ID != "focus-work" || todo.Result != "Reviewed" || todo.Version != 5 || todo.EvidenceSeq != 12 {
		t.Fatalf("associated action lost result or chronology: %+v", todo)
	}
}

func TestGraphSemanticWireOmitsOnlyAnExactPriorAlreadyInTheRequest(t *testing.T) {
	const full = "Results were limited to weekdays."
	sources := []graphSemanticSource{
		{Seq: 10, Text: full},
		{Seq: 20, Text: "Sundays are now included.", Prior: []graphSemanticPassage{
			{Seq: 10, Text: full},
			{Seq: 3, Text: "The original trial ran for one week."},
			{Seq: 10, Text: "Results were limited"},
		}},
	}
	wire := graphSemanticWireSources(sources)
	if len(wire[1].Prior) != 2 || wire[1].Prior[0].Seq != 3 ||
		wire[1].Prior[1].Text != "Results were limited" || len(sources[1].Prior) != 3 {
		t.Fatalf("wire deduplication changed the available source windows: %+v", wire[1].Prior)
	}
}
