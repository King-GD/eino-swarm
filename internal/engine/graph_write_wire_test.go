package engine

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphWriteRecoversEveryFieldOfAProviderEncodedBatch(t *testing.T) {
	const (
		subjects = `[{"kind":"company","name":"Amber Press","attrs":{"name":"Amber Press"},"citations":[{"source_ref":8,"quote":"Amber Press"}]}]`
		links    = `[{"from":"edition","to":"press","rel":"published-by","description":"Second edition only","citations":[{"source_ref":8,"quote":"Second edition only"}]}]`
		todos    = `[{"title":"Verify the edition","citations":[{"source_ref":8,"quote":"Verify the edition"}]}]`
	)
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"tail starts with links", map[string]any{"links": links + `,"subjects":` + subjects + `,"todos":` + todos + `}`}},
		{"todo tail after ordinary fields", map[string]any{"links": json.RawMessage(links), "subjects": json.RawMessage(subjects), "todos": todos + `}`}},
		{"array strings", map[string]any{"links": links, "subjects": subjects, "todos": todos}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			var batch graph.Batch
			recovered, err := decodeGraphWriteArgs(string(raw), &batch)
			if err != nil || !recovered || len(batch.Links) != 1 || len(batch.Subjects) != 1 || len(batch.Todos) != 1 {
				t.Fatalf("decoded %v: %+v (%v)", recovered, batch, err)
			}
			if link, subject, todo := batch.Links[0], batch.Subjects[0], batch.Todos[0]; link.From != "edition" ||
				link.To != "press" || link.Attrs["detail"] != "Second edition only" || subject.Attrs["name"] != "Amber Press" ||
				todo.Title != "Verify the edition" || link.Citations[0].SourceRef != 8 || subject.Citations[0].Quote != "Amber Press" ||
				todo.Citations[0].Quote != "Verify the edition" {
				t.Fatalf("the repair lost or changed a claim: %+v", batch)
			}
		})
	}
	for _, raw := range []string{
		" ",
		`{"links":[],"subjects":[{"kind":"company","attrs":{"name":"Amber Press"}}]}`,
		`{"links":[{"from":"a","to":"b","rel":"uses","attrs":{"detail":"unchanged","description":"keep this attribute"}}]}`,
		`{"links":[],"subjects":[{"id":"sj_saved","version":2,"attrs":{"title":"unchanged"}}]}`,
	} {
		if changed, err := decodeGraphWriteArgs(raw, new(graph.Batch)); changed || err != nil {
			t.Errorf("ordinary arguments %q changed=%t err=%v", raw, changed, err)
		}
	}
}

func TestGraphWriteRejectsAmbiguousOrIncompleteProviderEncoding(t *testing.T) {
	for _, tc := range []struct {
		raw, wants string
	}{
		{`[]`, "expected one JSON object"},
		{`{"subjects" "links":[]}`, "invalid JSON object value"},
		{`{"links":[],"LINKS":[]}`, "duplicate"},
		{`{"links":[]}{}`, "complete JSON object"},
		{`{"links":"some text"}`, "JSON array"},
		{`{"links":"[{"}`, "complete JSON array"},
		{`{"links":"[],\"subjects\":[]}","subjects":[]}`, "conflicting or unexpected"},
		{`{"links":"[],\"links\":[]}"}`, "complete JSON array"},
		{`{"links":"[],\"evidence\":[]}"}`, "conflicting or unexpected"},
		{`{"links":"[],\"subjects\":\"[]\"}"}`, "conflicting or unexpected"},
		{`{"links":"[{\"from\":\"a\",\"unrecognized\":true}]"}`, "unknown field"},
		{`{"links":[{"description":"a","attrs":{"detail":"b"}}]}`, "conflicts"},
		{`{"links":[{"description":"a","attrs":{"detail":"a","detail":"b"}}]}`, "duplicate"},
		{`{"links":[{"description":1}]}`, "must be text"},
		{`{"links":[null]}`, "expected one JSON object"},
		{`{"subjects":[{"kind":"file","name":"not a file identity"}]}`, "unknown field"},
		{`{"subjects":[{"kind":"invented","name":"not an identity"}]}`, "unknown field"},
		{`{"subjects":[{"kind":"company","attrs":{"name":"different"},"name":"Amber Press"}]}`, "conflicts"},
		{`{"subjects":[{"kind":"company","attrs":[],"name":"Amber Press"}]}`, "expected one JSON object"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			_, err := decodeGraphWriteArgs(tc.raw, new(graph.Batch))
			if !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), tc.wants) {
				t.Fatalf("wanted an invalid request containing %q, got %v", tc.wants, err)
			}
		})
	}
}

func TestGraphWriteRequiresAnExplicitRefToAgreeWithThePassage(t *testing.T) {
	for _, tc := range []struct {
		detail string
		reject bool
	}{
		{`"passage":"24:p_selected"`, false},
		{`"passage":"24:p_selected","source_ref":24`, false},
		{`"passage":"p_legacy","source_ref":24`, false},
		{`"passage":"24:p_selected","source_ref":1`, true},
		{`"passage":"24:p_selected","source_ref":0`, true},
		{`"passage":"24:p_selected","source_ref":null`, true},
		{`"passage":"24:p_selected","source_ref":"24"`, true},
		{`"passage":"24:p_selected","source_ref":1,"SOURCE_REF":24`, true},
		{`"passage":"024:p_selected"`, true},
	} {
		for _, collection := range graphWriteCollections {
			call := `{"` + collection + `":[{"citations":[{` + tc.detail + `}]}]}`
			_, err := decodeGraphWriteArgs(call, new(graph.Batch))
			if tc.reject && !errors.Is(err, graph.ErrInvalid) || !tc.reject && err != nil {
				t.Errorf("%s error=%v, reject=%t", call, err, tc.reject)
			}
		}
	}
}

func TestGraphTodoDescriptionCanSupplyResultWithoutOverwritingIt(t *testing.T) {
	for _, tc := range []struct {
		todo, want, refusal string
	}{
		{`"description":"Observed progress"`, "Observed progress", ""},
		{`"description":"Observed progress","result":"Observed progress"`, "Observed progress", ""},
		{`"description":"Observed progress","result":"Different progress"`, "", "conflicts with result"},
		{`"description":null`, "", "must be text"},
		{`"description":"Observed progress","details":"Unknown field"`, "", "unknown field"},
	} {
		t.Run(tc.todo, func(t *testing.T) {
			var batch graph.Batch
			changed, err := decodeGraphWriteArgs(`{"todos":[{"title":"Check the register",`+tc.todo+`}]}`, &batch)
			if tc.refusal != "" {
				if !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), tc.refusal) {
					t.Fatalf("wanted %q, got %v", tc.refusal, err)
				}
				return
			}
			if err != nil || !changed || len(batch.Todos) != 1 || batch.Todos[0].Result != tc.want {
				t.Fatalf("todo=%+v changed=%t err=%v", batch.Todos, changed, err)
			}
		})
	}
}
