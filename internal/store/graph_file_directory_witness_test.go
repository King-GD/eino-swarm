package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestNewGraphDirectoryRequiresAnExactObservationWhenCitingDescendantLocator(t *testing.T) {
	const dir = "/case/manuals"
	const file = dir + "/one.txt"
	const head = "encoding=utf-8 path=" + file + " offset=1 limit=2"
	const irrelevant = "The annual budget report uses revision four."
	const explicit = "The directory " + dir + " was inspected."
	for _, tc := range []struct {
		name, candidate, extra string
		refuse                 bool
	}{
		{"locator-only", dir, "", true},
		{"same-file-unrelated-body", dir, "same", true},
		{"separate-valid-unrelated-body", dir, "unrelated", true},
		{"separate-file-locator", dir, "outside", true},
		{"one-quote-with-locator-and-unrelated-body", dir, "joined-unrelated", true},
		{"directory-name-is-a-longer-path-prefix", dir, "prefix", true},
		{"directory-name-is-a-descendant", dir, "descendant", true},
		{"excerpt-cuts-off-negating-prefix", dir, "truncated", true},
		{"excerpt-cuts-off-qualifying-suffix", dir, "trailing", true},
		{"directory-was-not-found", dir, "absent", true},
		{"directory-approved-without-observation", dir, "approved", true},
		{"explicit-directory-observation", dir, "explicit", false},
		{"one-quote-with-locator-and-complete-directory-observation", dir, "joined-explicit", false},
		{"structured-directory-listing", dir, "listing", false},
		{"structured-listing-has-ambiguous-directory", dir, "duplicate-listing", true},
		{"failed-listing-does-not-observe-directory", dir, "failed-listing", true},
		{"stdout-selected-listing", dir, "stdout-listing", false},
		{"stdout-selected-explicitly-successful-listing", dir, "stdout-positive-listing", false},
		{"stdout-selected-failed-listing-in-successful-envelope", dir, "stdout-inner-failed", true},
		{"stdout-selected-absent-directory-in-successful-envelope", dir, "stdout-inner-absent", true},
		{"stdout-selected-listing-error-in-successful-envelope", dir, "stdout-inner-error", true},
		{"stdout-selected-explicit-observation", dir, "stdout-observation", false},
		{"stdout-selected-unrelated-excerpt", dir, "stdout-unrelated", true},
		{"legitimate-exact-file", file, "", false},
		{"legitimate-exact-file-with-unrelated-metadata", file, "unrelated", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGraphFixture(t, false)
			f.citationEvent(f.turn, "tool_call", "source", "read({\"file_path\":\""+file+"\"})")
			origin := f.citationEvent(f.turn, "tool_result", "source", head+"\n1|"+irrelevant+"\n2|"+explicit+"\n")
			quotes := []graph.Citation{{SourceRef: origin.Seq, Quote: "path=" + file}}
			caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager",
				CurrentToolCallID: "update", RequireItemCitations: true, ToolEvidenceOnly: true}
			switch tc.extra {
			case "same":
				quotes = append(quotes, graph.Citation{SourceRef: origin.Seq, Quote: irrelevant})
			case "joined-unrelated":
				quotes = []graph.Citation{{SourceRef: origin.Seq, Quote: head + "\n1|" + irrelevant}}
			case "joined-explicit":
				quotes = []graph.Citation{{SourceRef: origin.Seq, Quote: head + "\n1|" + irrelevant + "\n2|" + explicit}}
			case "prefix", "descendant", "truncated", "trailing", "absent", "approved":
				f.citationEvent(f.turn, "tool_call", "explicit", "read({\x22file_path\x22:\x22/other/reports/note.txt\x22})")
				quote, original := explicit, explicit
				switch tc.extra {
				case "prefix":
					quote = strings.Replace(quote, dir, dir+"-old", 1)
					original = quote
				case "descendant":
					quote = strings.Replace(quote, dir, dir+"/nested", 1)
					original = quote
				case "truncated":
					original = "It is false that " + quote
				case "trailing":
					quote = strings.TrimSuffix(explicit, ".")
					original = quote + " only in the example, not on disk."
				case "absent":
					quote = "The directory " + dir + " was not found."
					original = quote
				case "approved":
					quote = "The directory " + dir + " was approved."
					original = quote
				}
				other := f.citationEvent(f.turn, "tool_result", "explicit", "encoding=utf-8 path=/other/reports/note.txt offset=1 limit=1\n1|"+original+"\n")
				quotes = append(quotes, graph.Citation{SourceRef: other.Seq, Quote: quote})
			case "explicit":
				quotes = append(quotes, graph.Citation{SourceRef: origin.Seq, Quote: explicit})
			case "unrelated", "outside":
				f.citationEvent(f.turn, "tool_call", "other", "read({\"file_path\":\"/other/reports/budget.txt\"})")
				otherHead := "encoding=utf-8 path=/other/reports/budget.txt offset=1 limit=2"
				other := f.citationEvent(f.turn, "tool_result", "other", otherHead+"\n1|"+irrelevant+"\n")
				quote := irrelevant
				if tc.extra == "outside" {
					quote = otherHead
				}
				quotes = append(quotes, graph.Citation{SourceRef: other.Seq, Quote: quote})
			case "listing", "duplicate-listing", "failed-listing", "stdout-listing", "stdout-positive-listing", "stdout-inner-failed", "stdout-inner-absent", "stdout-inner-error", "stdout-observation", "stdout-unrelated":
				listing := "{\"directory\":\"" + dir + "\",\"entries\":[{\"name\":\"one.txt\",\"type\":\"file\"}]}"
				switch tc.extra {
				case "duplicate-listing":
					listing = "{\"directory\":\"/other\",\"directory\":\"" + dir + "\",\"entries\":[]}"
				case "failed-listing", "stdout-inner-failed":
					listing = "{\"directory\":\"" + dir + "\",\"entries\":[],\"success\":false}"
				case "stdout-inner-absent":
					listing = "{\"directory\":\"" + dir + "\",\"entries\":[],\"exists\":false}"
				case "stdout-inner-error":
					listing = "{\"directory\":\"" + dir + "\",\"entries\":[],\"error\":\"listing unavailable\"}"
				case "stdout-positive-listing":
					listing = "{\"directory\":\"" + dir + "\",\"entries\":[],\"success\":true,\"exists\":true,\"error\":null}"
				case "stdout-observation":
					listing = dir + ": directory\n"
				case "stdout-unrelated":
					listing = irrelevant
				}
				f.citationEvent(f.turn, "tool_call", "list", "inspect({\"directory\":\""+dir+"\"})")
				if strings.HasPrefix(tc.extra, "stdout-") {
					body, err := json.Marshal(map[string]any{"stdout": listing, "exit_code": 0})
					if err != nil {
						t.Fatal(err)
					}
					result := f.citationEvent(f.turn, "tool_result", "list", string(body))
					passages, err := f.s.GraphSourcePassages(t.Context(), caller, result.Seq)
					if err != nil || len(passages) != 1 || passages[0].Label != "stdout" {
						t.Fatalf("could not select the original stdout passage: %+v, %v", passages, err)
					}
					quotes = append(quotes, graph.Citation{SourceRef: result.Seq, Passage: passages[0].ID, Quote: passages[0].Text})
				} else {
					result := f.citationEvent(f.turn, "tool_result", "list", listing)
					quotes = append(quotes, graph.Citation{SourceRef: result.Seq, Quote: listing})
				}
			}
			result, replay, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{Subjects: []graph.SubjectInput{{
				Kind: "file", Attrs: map[string]any{"path": tc.candidate}, Citations: quotes,
			}}})
			view := f.read(GraphQuery{})
			if tc.refuse {
				if !errors.Is(err, graph.ErrInvalid) || view.Revision != 0 || view.Total != 0 || replay {
					t.Fatalf("unsupported directory reached the graph: err=%v replay=%t revision=%d total=%d", err, replay, view.Revision, view.Total)
				}
				return
			}
			if err != nil || replay || len(result.Subjects) != 1 || view.Total != 1 || view.Subjects[0].Attrs["path"] != tc.candidate {
				t.Fatalf("valid path/refused: err=%v replay=%t revision=%d total=%d", err, replay, view.Revision, view.Total)
			}
		})
	}
}

// A refused new expansion cannot prune, rewrite, or reclassify an older row.
// The companion observed file must roll back with the rejected batch.
func TestNewGraphDirectoryRefusalKeepsExistingSubjectAndHistory(t *testing.T) {
	f := newGraphFixture(t, false)
	const historical = "/archive/books"
	earlier := f.event(f.thread, f.turn, "Archived directory record")
	legacy := f.apply(graph.Batch{Evidence: []graph.Evidence{earlier}, Subjects: []graph.SubjectInput{
		{Kind: "file", Attrs: map[string]any{"path": historical}},
	}})
	preexisting := f.readSubject(legacy.Subjects[0].ID)
	const directory = "/case/new"
	const file = directory + "/note.txt"
	f.citationEvent(f.turn, "tool_call", "source", fmt.Sprintf("write({\"file_path\":%q})", file))
	source := f.citationEvent(f.turn, "tool_result", "source", fmt.Sprintf("Updated file %s (11 bytes)\n", file))
	quotes := []graph.Citation{{SourceRef: source.Seq, Quote: file}}
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager",
		CurrentToolCallID: "update", RequireItemCitations: true, ToolEvidenceOnly: true}
	_, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{Subjects: []graph.SubjectInput{
		{Kind: "file", Attrs: map[string]any{"path": file}, Citations: quotes},
		{Kind: "file", Attrs: map[string]any{"path": directory}, Citations: quotes},
	}})
	view := f.read(GraphQuery{})
	if !errors.Is(err, graph.ErrInvalid) || view.Revision != legacy.Revision || view.Total != 1 ||
		!reflect.DeepEqual(preexisting, f.readSubject(preexisting.ID)) {
		t.Fatalf("refused batch changed older graph state: revision=%d total=%d err=%v", view.Revision, view.Total, err)
	}
}

func TestGraphDirectoryListingRequiresCompleteUnambiguousTypedProof(t *testing.T) {
	const path = "/case/manuals"
	for _, tc := range []struct {
		name, text string
		ok         bool
	}{
		{"empty observed directory", "{\"directory\":\"/case/manuals\",\"entries\":[]}", true},
		{"plain mention", "The path /case/manuals", false},
		{"malformed field", "{\"directory\"}", false},
		{"malformed object close", "{\"directory\":\"/case/manuals\",\"entries\":[]", false},
		{"duplicate directory field", "{\"directory\":null,\"directory\":\"/case/manuals\",\"entries\":[]}", false},
		{"wrong directory type", "{\"directory\":true,\"entries\":[]}", false},
		{"entries is not a list", "{\"directory\":\"/case/manuals\",\"entries\":null}", false},
		{"no entries field", "{\"directory\":\"/case/manuals\"}", false},
		{"wrong exact directory", "{\"directory\":\"/case/manuals/further\",\"entries\":[]}", false},
		{"malformed status does not hide failure", "{\"directory\":\"/case/manuals\",\"entries\":[],\"status\":{},\"success\":false}", false},
		{"explicit unknown existence", "{\"directory\":\"/case/manuals\",\"entries\":[],\"exists\":null}", false},
		{"trailing data", "{\"directory\":\"/case/manuals\",\"entries\":[]} unrelated", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := graphDirectoryListing(tc.text, path, ""); got != tc.ok {
				t.Fatalf("listing evidence matched=%t, want %t", got, tc.ok)
			}
		})
	}
}
