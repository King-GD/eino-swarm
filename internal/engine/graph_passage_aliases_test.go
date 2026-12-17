package engine

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func graphSourceContent(content string, ref int64, passages ...store.GraphCitationPassage) string {
	return (*graphPassageAliases)(nil).sourceContent(content, ref, passages...)
}

func TestGraphPassageAliasesStayWithTheirExactOffer(t *testing.T) {
	original := []store.GraphCitationPassage{
		{ID: "32:p_0000000000000000", Start: 0, Text: "one"},
		{ID: "32:p_0000000000000001", Start: 4, Text: "two"},
		{ID: "33:p_0000000000000000", Start: 0, Text: "one"},
	}
	var offered graphPassageAliases
	parts := slices.Clone(original)
	offered.offer(parts)
	id := parts[0].ID
	other := strings.Replace(id, "32:", "33:", 1)
	if id == original[0].ID || other == parts[2].ID || id == parts[1].ID || len(id) >= len(original[0].ID) {
		t.Fatal("short selections must distinguish both source and passage")
	}
	c := graph.Citation{SourceRef: 32, Passage: id, Quote: "one"}
	batch := graph.Batch{
		Subjects:  []graph.SubjectInput{{Citations: []graph.Citation{c}}},
		Links:     []graph.LinkInput{{Citations: []graph.Citation{c}}},
		LinkEdits: []graph.LinkEditInput{{Citations: []graph.Citation{c}}},
		Todos:     []graph.TodoInput{{Citations: []graph.Citation{c, {Passage: other}, {Passage: id + "0"}, {Passage: original[1].ID}}}},
	}
	var empty graphPassageAliases
	empty.expand(&batch)
	if batch.Subjects[0].Citations[0] != c {
		t.Error("a different invocation resolved the short ID")
	}
	offered.expand(&batch)
	c.Passage = original[0].ID
	if batch.Subjects[0].Citations[0] != c || batch.Links[0].Citations[0] != c || batch.LinkEdits[0].Citations[0] != c ||
		!slices.Equal(batch.Todos[0].Citations, []graph.Citation{c, {Passage: other}, {Passage: id + "0"}, {Passage: original[1].ID}}) {
		t.Fatal("expansion must preserve unoffered identifiers for ordinary validation and retain every quote")
	}
}

func TestGraphPassageAliasCollisionsAndCapacityFallBackToFullIDs(t *testing.T) {
	// Different full IDs with the same decimal digest prefix for one source.
	pair := []store.GraphCitationPassage{{ID: "32:p_0000000000014785"}, {ID: "32:p_0000000000062593"}}
	short := shortGraphPassage(pair[0].ID)
	if short != shortGraphPassage(pair[1].ID) {
		t.Fatal("collision fixture changed")
	}
	for _, separate := range []bool{false, true} {
		var a graphPassageAliases
		if separate {
			for _, p := range pair {
				a.offer([]store.GraphCitationPassage{p})
			}
		}
		out := slices.Clone(pair)
		a.offer(out)
		if !slices.Equal(out, pair) || a.full[short] != "" {
			t.Errorf("offered an ambiguous short ID: %+v", out)
		}
		batch := graph.Batch{Todos: []graph.TodoInput{{Citations: []graph.Citation{{Passage: short}}}}}
		a.expand(&batch)
		if batch.Todos[0].Citations[0].Passage != short {
			t.Error("a colliding selection must never rebind")
		}
	}
	var full graphPassageAliases
	parts := make([]store.GraphCitationPassage, maxGraphPassageAliases+1)
	for i := range parts {
		parts[i].ID = fmt.Sprintf("%d:p_0000000000000000", i+1)
	}
	first, last := parts[0], parts[len(parts)-1]
	full.offer(parts)
	again := []store.GraphCitationPassage{first}
	full.offer(again)
	if len(full.full) != maxGraphPassageAliases || parts[len(parts)-1] != last || again[0] != parts[0] || again[0] == first {
		t.Error("a full table must retain existing choices and offer new passages in full")
	}
}

func TestGraphPassageAliasesRegisterOnlyVisibleExcerpts(t *testing.T) {
	var a graphPassageAliases
	p := store.GraphCitationPassage{ID: "32:p_0000000000000000", Start: 0, Text: "one"}
	for _, body := range []string{`{"__zwai_graph_source_ref":2}`, `{"__zwai_graph_passages":[]}`, "[1]", "two"} {
		visible := p
		if body != "two" {
			visible.Text = body
		}
		a.sourceContent(body, 32, visible)
	}
	if len(a.full) != 0 {
		t.Fatal("registered a selector that never reached a request")
	}
	input := []store.GraphCitationPassage{p, {ID: "32:p_0000000000000001", Start: 4, Text: "private"}}
	output := a.sourceContent("one", 32, input...)
	if len(a.full) != 1 || !strings.Contains(output, shortGraphPassage(p.ID)) || strings.Contains(output, "private") || input[0] != p {
		t.Error("a clipped or borrowed passage was registered or changed")
	}
}

func TestGraphPassageAliasesShareOneChoiceUnderConcurrentAccess(t *testing.T) {
	var a graphPassageAliases
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			p := store.GraphCitationPassage{ID: fmt.Sprintf("%d:p_0123456789abcdef", i%4+1)}
			parts := []store.GraphCitationPassage{p}
			a.offer(parts)
			batch := graph.Batch{Subjects: []graph.SubjectInput{{Citations: []graph.Citation{{Passage: parts[0].ID}}}}}
			a.expand(&batch)
			if parts[0].ID == p.ID || batch.Subjects[0].Citations[0].Passage != p.ID {
				t.Error("unstable selection")
			}
		})
	}
	wg.Wait()
	if len(a.full) != 4 {
		t.Fatal("duplicate registrations")
	}
}
