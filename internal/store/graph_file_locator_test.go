package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

func TestGraphFileLocatorRequiresAnExactKnownToolReceipt(t *testing.T) {
	for _, tt := range []struct {
		name, call, text string
		argument, full   string
	}{
		{"read with explicit base", `read({"file_path":"bench/a.txt","base_dir":"/review"})`,
			"encoding=utf-8 path=bench/a.txt offset=1 limit=2\n1|Inspected.\n", "bench/a.txt", "/review/bench/a.txt"},
		{"relative read keeps literal identity", `read({"file_path":"bench/a.txt"})`,
			"encoding=utf-8 path=bench/a.txt offset=1 limit=2\n", "bench/a.txt", ""},
		{"windows absolute read", `read({"file_path":"C:\\review\\bench\\a.txt"})`,
			"encoding=utf-8 path=C:\\review\\bench\\a.txt offset=1 limit=2\n", "C:/review/bench/a.txt", "C:/review/bench/a.txt"},
		{"resolved write", `write({"file_path":"bench/a.txt"})`,
			"Updated file /review/bench/a.txt (81 bytes)\n", "bench/a.txt", "/review/bench/a.txt"},
		{"write to exact absolute path", `write({"file_path":"/review/bench/a.txt"})`,
			"Updated file /review/bench/a.txt (81 bytes)\n", "/review/bench/a.txt", "/review/bench/a.txt"},
		{"precise edit", `edit({"file_path":"/review/bench/a.txt"})`,
			"ok: replaced block in /review/bench/a.txt\n", "/review/bench/a.txt", "/review/bench/a.txt"},
		{"fresh edit", `edit({"file_path":"/review/bench/a.txt"})`,
			"ok: patched /review/bench/a.txt\n", "/review/bench/a.txt", "/review/bench/a.txt"},
		{"mismatched filename", `read({"file_path":"bench/a.txt"})`, "encoding=utf-8 path=bench/b.txt offset=1 limit=2\n", "", ""},
		{"malformed offset", `read({"file_path":"bench/a.txt"})`, "encoding=utf-8 path=bench/a.txt offset=x limit=2\n", "", ""},
		{"missing limit", `read({"file_path":"bench/a.txt"})`, "encoding=utf-8 path=bench/a.txt offset=1\n", "", ""},
		{"different tool", `inspect({"file_path":"bench/a.txt"})`, "encoding=utf-8 path=bench/a.txt offset=1 limit=2\n", "", ""},
		{"malformed call", `read({"file_path":"bench/a.txt"`, "encoding=utf-8 path=bench/a.txt offset=1 limit=2\n", "", ""},
		{"traversal path", `read({"file_path":"bench/../a.txt"})`, "encoding=utf-8 path=bench/../a.txt offset=1 limit=2\n", "", ""},
		{"mismatched edit", `edit({"file_path":"/review/bench/a.txt"})`, "ok: patched /review/bench/b.txt", "", ""},
		{"mismatched write", `write({"file_path":"/review/bench/a.txt"})`, "Updated file /review/bench/b.txt (81 bytes)", "", ""},
		{"mismatched relative write", `write({"file_path":"bench/a.txt"})`, "Updated file /review/bench/b.txt (81 bytes)", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := parseGraphFileLocator(tt.call, tt.text)
			if got.argument != tt.argument || got.absolute != tt.full {
				t.Fatalf("wrong file receipt locator: %+v", got)
			}
			if got.argument != "" {
				line, _, _ := strings.Cut(tt.text, "\n")
				if got.end != len(line) {
					t.Fatalf("citation bound %d does not match the original locator bytes", got.end)
				}
			}
		})
	}
}

func TestNewGraphDirectoryRefusalUsesEveryVerifiedCitation(t *testing.T) {
	const (
		folder = "/review/bench"
		line   = "encoding=utf-8 path=/review/bench/a.txt offset=1 limit=2"
		body   = "The directory /review/bench was independently inspected."
	)
	for _, tt := range []struct {
		name, path         string
		second, secondFile string
		refused            bool
	}{
		{name: "only locator", path: folder, refused: true},
		{name: "two path fragments from one locator", path: folder, second: "fragment", refused: true},
		{name: "another receipt of the same absolute file", path: folder, second: "read", secondFile: folder + "/a.txt", refused: true},
		{name: "distinct sibling file locators", path: folder, second: "read", secondFile: folder + "/b.txt", refused: true},
		{name: "locators at different descendant depths", path: folder, second: "read", secondFile: folder + "/drafts/b.txt", refused: true},
		{name: "read body supplies independent evidence", path: folder, second: "body"},
		{name: "structured listing directly observes the directory", path: folder, second: "listing"},
		{name: "outside file does not observe the directory", path: folder, second: "read", secondFile: "/review/other/b.txt", refused: true},
		{name: "distinct tool with similar text does not observe the directory", path: folder, second: "inspect", secondFile: folder + "/b.txt", refused: true},
		{name: "path segment prefix alone is insufficient", path: "/review/ben"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newGraphFixture(t, false)
			f.citationEvent(f.turn, "tool_call", "first", `read({"file_path":"/review/bench/a.txt"})`)
			first := f.citationEvent(f.turn, "tool_result", "first", line+"\n1|"+body+"\n")
			citations := []graph.Citation{{SourceRef: first.Seq, Quote: "path=/review/bench/a.txt"}}
			switch tt.second {
			case "fragment":
				citations = append(citations, graph.Citation{SourceRef: first.Seq, Quote: "offset=1 limit=2"})
			case "body":
				citations = append(citations, graph.Citation{SourceRef: first.Seq, Quote: body})
			case "listing":
				const listing = `{"directory":"/review/bench","entries":[{"name":"a.txt","type":"file"}]}`
				f.citationEvent(f.turn, "tool_call", "second", `inspect({"directory":"/review/bench"})`)
				second := f.citationEvent(f.turn, "tool_result", "second", listing)
				citations = append(citations, graph.Citation{SourceRef: second.Seq, Quote: listing})
			case "read", "inspect":
				secondLine := strings.Replace(line, folder+"/a.txt", tt.secondFile, 1)
				f.citationEvent(f.turn, "tool_call", "second", tt.second+`({"file_path":"`+tt.secondFile+`"})`)
				second := f.citationEvent(f.turn, "tool_result", "second", secondLine+"\n")
				citations = append(citations, graph.Citation{SourceRef: second.Seq, Quote: secondLine})
			}
			call := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update",
				RequireItemCitations: true, ToolEvidenceOnly: true}
			result, replayed, err := f.s.ApplyGraph(t.Context(), call, graph.Batch{Subjects: []graph.SubjectInput{
				{Kind: "file", Attrs: map[string]any{"path": folder + "/a.txt"}, Citations: citations[:1]},
				{Kind: "file", Attrs: map[string]any{"path": tt.path}, Citations: citations},
			}})
			view := f.read(GraphQuery{})
			if tt.refused {
				if !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), "file locator alone does not establish a directory") ||
					replayed || view.Revision != 0 || view.Total != 0 {
					t.Fatalf("directory expansion must refuse and roll back: revision=%d subjects=%d replayed=%t err=%v", view.Revision, view.Total, replayed, err)
				}
			} else if err != nil || replayed || len(result.Subjects) != 2 || view.Total != 2 || view.Revision != result.Revision {
				t.Fatalf("directory evidence should be retained: revision=%d subjects=%d replayed=%t err=%v", view.Revision, view.Total, replayed, err)
			}
		})
	}
}

func TestGraphFileLocatorKeepsUncertainProofAndSurfacesStorageFailure(t *testing.T) {
	f := newGraphFixture(t, false)
	const line = "encoding=utf-8 path=/review/bench/note.txt offset=1 limit=2"
	f.citationEvent(f.turn, "tool_call", "source", `read({"file_path":"/review/bench/note.txt"})`)
	result := f.citationEvent(f.turn, "tool_result", "source", line+"\n")
	proof := graph.Evidence{ThreadID: f.owner, TurnID: f.turn.ID, Seq: result.Seq, Span: &graph.EvidenceSpan{End: len(line)}}
	w := graphWriter{tx: f.s.db}
	for _, citations := range [][]graph.Evidence{nil, {{ThreadID: f.owner, TurnID: f.turn.ID, Seq: result.Seq}}} {
		w.evidence = citations
		if parent, err := w.citesDescendantFileLocator("/review/bench"); parent || err != nil {
			t.Fatalf("uncertain proof established directory expansion: %t %v", parent, err)
		}
	}
	w.evidence = []graph.Evidence{proof}
	if parent, err := w.citesDescendantFileLocator("/review/elsewhere/../bench"); parent || err != nil {
		t.Fatalf("a path with an unresolved parent segment established equivalence: %t %v", parent, err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	w.tx = f.s.db.WithContext(canceled)
	if parent, err := w.citesDescendantFileLocator("/review/bench"); parent || !errors.Is(err, context.Canceled) {
		t.Fatalf("failed result lookup received a success decision: %t %v", parent, err)
	}

	if err := f.s.db.Callback().Query().Before("gorm:query").Register("test:locator-call", func(tx *gorm.DB) {
		if slices.Equal(tx.Statement.Selects, []string{"seq", "text", "work_record_payload"}) {
			_ = tx.AddError(errGraphStorage)
		}
	}); err != nil {
		t.Fatal(err)
	}
	w.tx = f.s.db
	if parent, err := w.citesDescendantFileLocator("/review/bench"); parent || !errors.Is(err, errGraphStorage) {
		t.Fatalf("failed call lookup received a success decision: %t %v", parent, err)
	}
}
