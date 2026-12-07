package graph

import (
	"errors"
	"fmt"
	"testing"
)

func TestGraphPassageReferenceDistinguishesEmbeddedAndLegacySelectors(t *testing.T) {
	for _, tc := range []struct {
		input string
		ref   int64
		id    string
	}{
		{input: "", ref: 0, id: ""},
		{input: "p_legacy", ref: 0, id: "p_legacy"},
		{input: "31:p_selected", ref: 31, id: "p_selected"},
	} {
		ref, id, err := ToolPassageReference(tc.input)
		if err != nil || ref != tc.ref || id != tc.id {
			t.Errorf("decode %q = (%d, %q, %v)", tc.input, ref, id, err)
		}
	}
	for _, invalid := range []string{"no-ref:p_abc", "0:p_abc", "-5:p_abc", "031:p_abc", "31:not-an-id"} {
		if _, _, err := ToolPassageReference(invalid); !errors.Is(err, ErrInvalid) {
			t.Errorf("accepted malformed passage %q: %v", invalid, err)
		}
	}
}

func TestGraphBatchRefusesMoreThanTheEvidenceLimit(t *testing.T) {
	evidence := make([]Evidence, MaxEvidence+1)
	for i := range evidence {
		evidence[i].URL = fmt.Sprintf("https://example.test/evidence/%d", i)
	}
	batch := Batch{
		Todos:    []TodoInput{{Title: "Review the collected evidence", Status: TodoDone}},
		Evidence: evidence[:MaxEvidence],
	}
	if err := batch.Valid(); err != nil {
		t.Fatalf("evidence at the limit: %v", err)
	}
	batch.Evidence = evidence
	if err := batch.Valid(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("evidence over the limit was not refused: %v", err)
	}
}
