package engine

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphWriteRecoversOnlyCompleteArrayMembers(t *testing.T) {
	const subjects = `[{"kind":"company","attrs":{"name":"Publisher"},"citations":[{"passage":"12:p_source"}]}]`
	const edits = `[{"id":"edge","version":1,"detail":"Later report","citations":[{"passage":"12:p_source"}]}]`
	for _, tail := range []string{
		`[], "subjects":` + subjects + `, "link_edits":` + edits,
		`[], "subjects":` + subjects + `, "link_edits":` + edits + `}`,
	} {
		raw, _ := json.Marshal(map[string]string{"links": tail})
		var batch graph.Batch
		changed, err := decodeGraphWriteArgs(string(raw), &batch)
		if err != nil || !changed || len(batch.Subjects) != 1 || len(batch.LinkEdits) != 1 ||
			batch.LinkEdits[0].Attrs["detail"] != "Later report" || batch.Subjects[0].Citations[0].Passage != "12:p_source" {
			t.Errorf("complete members lost or changed: %+v, changed=%t, err=%v", batch, changed, err)
		}
	}
	for _, tail := range []string{
		`[], "subjects":[{"kind":"company"}`, `[], "subjects":[{"kind":"company"}],`,
		`[], "subjects":[], "links":[]`, `[], "todos":[],"other":[]`, `[], "todos":[] } {}`,
		`[], "subjects":[], "link_edits":` + edits[:len(edits)-1],
	} {
		raw, _ := json.Marshal(map[string]string{"links": tail})
		if _, err := decodeGraphWriteArgs(string(raw), new(graph.Batch)); !errors.Is(err, graph.ErrInvalid) {
			t.Errorf("accepted incomplete or ambiguous members %q: %v", tail, err)
		}
	}
}

func TestGraphWriteMovesOnlyUnambiguousRelationshipDetails(t *testing.T) {
	for _, field := range []string{"links", "link_edits"} {
		for _, alias := range []string{"description", "detail"} {
			raw := `{"` + field + `":[{"` + alias + `":"verified","attrs":{"other":"keep"}}]}`
			var batch graph.Batch
			if changed, err := decodeGraphWriteArgs(raw, &batch); err != nil || !changed {
				t.Errorf("%s: changed=%t, err=%v", raw, changed, err)
				continue
			}
			var attrs map[string]any
			if field == "links" {
				attrs = batch.Links[0].Attrs
			} else {
				attrs = batch.LinkEdits[0].Attrs
			}
			if attrs["detail"] != "verified" || attrs["other"] != "keep" {
				t.Errorf("lost relationship attributes: %v", attrs)
			}
		}
		for _, body := range []string{
			`"detail":"first","description":"second"`, `"detail":"first","attrs":{"detail":"second"}`,
			`"detail":"first","DETAIL":"second"`, `"description":"first","description":"first"`, `"detail":null`,
		} {
			raw := `{"` + field + `":[{` + body + `}]}`
			if _, err := decodeGraphWriteArgs(raw, new(graph.Batch)); !errors.Is(err, graph.ErrInvalid) {
				t.Errorf("accepted conflicting relationship attributes: %s, %v", raw, err)
			}
		}
	}
}

func TestGraphRefusalExplainsNativeBatchShapeWithoutEchoingOpaqueInput(t *testing.T) {
	_, err := decodeGraphWriteArgs(`{"links":"[{\"detail\":\"private material\"}"}`, new(graph.Batch))
	if !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), "complete JSON array") ||
		!strings.Contains(err.Error(), "smaller") || !strings.Contains(err.Error(), "links") || strings.Contains(err.Error(), "private material") {
		t.Fatalf("unsafe or unhelpful array refusal: %v", err)
	}
}

func TestGraphWriteUnpacksOnlyCompleteIndependentlyCitedEndpoints(t *testing.T) {
	const subject = `{"kind":"other","ref":"edition","attrs":{"name":"Atlas"},"citations":[{"passage":"15:p_book"}]}`
	const other = `{"kind":"company","ref":"publisher","attrs":{"name":"Cedar"},"citations":[{"passage":"15:p_press"}]}`
	const link = `{"from":` + other + `,"to":` + subject + `,"rel":"publishes","citations":[{"passage":"15:p_both"}]}`
	for _, body := range []string{
		`{"links":[` + link + `]}`,
		`{"links":[` + strings.Replace(link, other, `"publisher"`, 1) + `],"subjects":[` + other + `]}`,
	} {
		var batch graph.Batch
		changed, err := decodeGraphWriteArgs(body, &batch)
		if err != nil || !changed || len(batch.Subjects) != 2 || len(batch.Links) != 1 {
			t.Fatalf("independent endpoint shape: %+v changed=%t err=%v", batch, changed, err)
		}
		if batch.Subjects[0].Ref != "publisher" || batch.Subjects[0].Citations[0].Passage != "15:p_press" ||
			batch.Subjects[1].Ref != "edition" || batch.Subjects[1].Citations[0].Passage != "15:p_book" ||
			batch.Links[0].From != "publisher" || batch.Links[0].To != "edition" || batch.Links[0].Citations[0].Passage != "15:p_both" {
			t.Fatalf("unpacking changed direction or reassigned evidence: %+v", batch)
		}
	}
	for _, endpoint := range []string{
		`{"kind":"other","ref":"edition","attrs":{"name":"Atlas"}}`,
		`{"ref":"edition","kind":"other","attrs":{},"citations":[]}`,
		`{"id":"sj_known","version":2}`,
		`{"kind":"other","ref":"edition","citations":[{"passage":"15:p_book"}]}`,
		strings.Replace(subject, `"ref":"edition",`, "", 1),
		strings.Replace(subject, `"ref":"edition"`, `"ref":"edition","id":"sj_existing"`, 1),
		strings.Replace(subject, `"ref":"edition"`, `"ref":"edition","version":1`, 1),
		strings.Replace(subject, `"ref":"edition"`, `"ref":"edition","REF":"extra"`, 1),
		strings.Replace(subject, `"ref":"edition"`, `"ref":"publisher"`, 1),
		strings.Replace(subject, `"ref":"edition"`, `"ref":"sj_reserved"`, 1),
		strings.Replace(subject, `"ref":"edition"`, `"ref":"edition","hidden":true`, 1),
		strings.Replace(subject, `"passage":"15:p_book"`, `"passage":"15:p_book","source_ref":16`, 1),
	} {
		body := `{"links":[` + strings.Replace(link, subject, endpoint, 1) + `]}`
		if _, err := decodeGraphWriteArgs(body, new(graph.Batch)); !errors.Is(err, graph.ErrInvalid) {
			t.Errorf("accepted an ambiguous subject: %s", endpoint)
		}
	}
	for _, raw := range []string{
		`{"subjects":[` + subject + `],"links":[` + link + `]}`,
		`{"subjects":{},"links":[` + link + `]}`,
		`{"links":[` + strings.Replace(link, `"rel"`, `"id":"lk_existing","rel"`, 1) + `]}`,
	} {
		if _, err := decodeGraphWriteArgs(raw, new(graph.Batch)); !errors.Is(err, graph.ErrInvalid) {
			t.Errorf("accepted competing endpoint definitions or an edit: %s", raw)
		}
	}
}

func TestGraphWriteMovesOnlyUnambiguousVersionedTodoChanges(t *testing.T) {
	const change = `{"id":"td_09ae982af21c1707","version":2,"status":"doing","result":"Evidence received","citations":[{"passage":"15:p_offered"}]}`
	const other = `{"id":"td_0000000000000001","version":1,"title":"Check edition","citations":[{"source_ref":16,"quote":"edition"}]}`
	const endpoint = `{"ref":"source","kind":"other","attrs":{"name":"Atlas"},"citations":[{"passage":"15:p_book"}]}`
	for _, raw := range []string{
		`{"links":[` + change + `,` + other + `],"subjects":[` + endpoint + `]}`,
		`{"links":[],"subjects":[` + endpoint + `,` + strings.Replace(change, "{", `{"attrs":{},`, 1) + `,` + other + `]}`,
		`{"links":[` + other + `],"subjects":[` + endpoint + `],"todos":[` + change + `]}`,
	} {
		var b graph.Batch
		changed, err := decodeGraphWriteArgs(raw, &b)
		if err != nil || !changed || len(b.Links) != 0 || len(b.Subjects) != 1 || b.Subjects[0].Ref != "source" ||
			len(b.Todos) != 2 || b.Todos[0].Version != 2 || b.Todos[0].ID != "td_09ae982af21c1707" ||
			b.Todos[0].Status != graph.TodoDoing || b.Todos[0].Result != "Evidence received" ||
			b.Todos[0].Citations[0].Passage != "15:p_offered" || b.Todos[1].Citations[0].Quote != "edition" {
			t.Errorf("wrong to-do assignment: %+v changed=%v err=%v", b, changed, err)
		}
	}
	for _, raw := range []string{
		`{"links":[` + change + `],"todos":[` + change + `]}`,
		`{"links":[` + change + `],"subjects":[` + change + `]}`,
		`{"links":[` + change + `],"todos":{}}`,
		`{"subjects":[` + strings.Replace(change, "td_", "sj_", 1) + `]}`,
		`{"links":[` + strings.Replace(change, "td_", "lk_", 1) + `]}`,
		`{"subjects":[` + strings.Replace(change, `"version":2`, `"version":0`, 1) + `]}`,
		`{"links":[` + strings.Replace(change, `"version":2,`, "", 1) + `]}`,
		`{"links":[` + strings.Replace(change, `"version":2`, `"version":2,"from":"someone"`, 1) + `]}`,
		`{"links":[` + strings.Replace(change, `"version":2`, `"version":2,"attrs":{"detail":"retain"}`, 1) + `]}`,
		`{"subjects":[` + strings.Replace(change, `"version":2`, `"version":2,"kind":"other"`, 1) + `]}`,
		`{"subjects":[` + strings.Replace(change, `[{"passage":"15:p_offered"}]`, "[]", 1) + `]}`,
		`{"links":[` + strings.Replace(change, `"passage":`, `"source_ref":14,"passage":`, 1) + `]}`,
		`{"subjects":[` + strings.Replace(change, `"version":2`, `"version":2,"version":3`, 1) + `]}`,
		`{"link_edits":[` + change + `]}`,
	} {
		if _, err := decodeGraphWriteArgs(raw, new(graph.Batch)); !errors.Is(err, graph.ErrInvalid) {
			t.Errorf("accepted an ambiguous or unverified change: %s, %v", raw, err)
		}
	}
}

func TestGraphWriteFeedbackLocatesTheInvalidCitation(t *testing.T) {
	for _, tc := range []struct{ citation, hint string }{
		{`{"passage":["52:p_first", "52:p_second"]}`, "separate citations"},
		{`{"passage":"52:p_first","source_ref":53}`, "different results"},
		{`{"passage":"not-an-id:broken"}`, "passage selector"},
		{`{"passage":"52:p_first","PASSAGE":"53:p_second"}`, "duplicate"},
	} {
		raw := `{"links":[],"todos":[{},{"citations":[{"passage":"52:p_first"},` + tc.citation + `]}]}`
		_, err := decodeGraphWriteArgs(raw, new(graph.Batch))
		if !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), "todos[1].citations[1]") || !strings.Contains(err.Error(), tc.hint) {
			t.Errorf("missing location or guidance for %s: %v", tc.citation, err)
		}
	}
}

func TestGraphWriteRefusesCompetingAttributesBeforeInferringAnEndpoint(t *testing.T) {
	for _, raw := range []string{
		`{"subjects":[{"kind":"company","attrs":{"name":"first","name":"second"}}],"links":[{"from":"second","to":"sj_existing","rel":"uses"}]}`,
		`{"links":[{"attrs":{"detail":"before","detail":"after"}}]}`,
		`{"links":[{"id":"td_existing","version":1,"status":null,"citations":[{"passage":"15:p_offered"}]}]}`,
		`{"subjects":[{"id":"td_existing","version":1,"result":"","citations":[{"passage":"15:p_offered"}]}]}`,
		`{"subjects":[{"ref":42}],"links":[{"to":{"ref":"book","kind":"other","attrs":{"name":"Atlas"},"citations":[{"passage":"15:p_book"}]}}]}`,
	} {
		if _, err := decodeGraphWriteArgs(raw, new(graph.Batch)); !errors.Is(err, graph.ErrInvalid) {
			t.Errorf("accepted ambiguous or incomplete arguments: %s", raw)
		}
	}
}

func TestGraphWriteSeparatesACompleteSubjectFromTodoChanges(t *testing.T) {
	const subject = `{"ref":"archive","kind":"file","attrs":{"path":"release/index.csv"},"citations":[{"passage":"17:p_file"}]}`
	const todo = `{"id":"td_saved","version":3,"status":"doing","citations":[{"source_ref":17,"passage":null,"quote":"index saved"}]}`
	var b graph.Batch
	raw := `{"links":[],"todos":[` + todo + `,` + subject + `]}`
	normalized, err := decodeGraphWriteArgs(raw, &b)
	if err != nil || !normalized || len(b.Subjects) != 1 || b.Subjects[0].Ref != "archive" || b.Subjects[0].Citations[0].Passage != "17:p_file" ||
		len(b.Todos) != 1 || b.Todos[0].ID != "td_saved" || b.Todos[0].Citations[0].Quote != "index saved" {
		t.Fatalf("lost or combined independent records: %+v %v", b, err)
	}
	for _, invalid := range []string{
		strings.Replace(subject, `"ref":"archive",`, "", 1),
		strings.Replace(subject, `"ref":"archive",`, `"title":"Publish",`, 1),
		strings.Replace(subject, `"ref":"archive",`, `"ref":"archive","status":"done",`, 1),
		strings.Replace(subject, `"ref":"archive",`, `"ref":"archive","id":"td_saved",`, 1),
		strings.Replace(subject, `[{"passage":"17:p_file"}]`, `[]`, 1),
		strings.Replace(subject, `"kind":"file"`, `"kind":"unknown"`, 1),
	} {
		if _, err := decodeGraphWriteArgs(`{"links":[],"todos":[`+invalid+`]}`, new(graph.Batch)); !errors.Is(err, graph.ErrInvalid) {
			t.Errorf("ambiguous task accepted: %s", invalid)
		}
	}
}
