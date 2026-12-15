package memory

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// A large tied paragraph can crowd several equally relevant facts out of the
// tail. Keep the first fitting result, including its source, byte-for-byte.
func TestRecallPreservesTheLeadWhilePackingWholeTiedRecords(t *testing.T) {
	const query = "queue event 单元"
	leading := "queue event\n" + strings.Repeat("字", 90)
	expensive := RecallRecord{Source: strings.Repeat("&", 5), Text: "queue event"}
	short := []RecallRecord{
		{Source: "A", Text: "queue 单元"},
		{Source: "B", Text: "queue 单元"},
	}
	oversized := RecallRecord{Source: "skip", Text: query + strings.Repeat("X", 1000)}
	knowledge := Knowledge{Text: leading}
	_, expected := RelevantContext(query, nil, 0, knowledge, short, 2000)
	budget := utf8.RuneCountInString(expected)
	facts := append([]RecallRecord{oversized, expensive}, short...)
	snapshot := slices.Clone(facts)
	_, got := RelevantContext(query, nil, 0, knowledge, facts, budget)
	if !slices.Equal(facts, snapshot) || got != expected {
		t.Fatalf("got %q, want exactly %q", got, expected)
	}
	_, all := RelevantContext(query, nil, 0, knowledge, facts, 3000)
	if !strings.Contains(all, "skip") || strings.Index(all, "\\u0026") > strings.Index(all, "\"A\"") {
		t.Fatalf("unconstrained results were reordered: %q", all)
	}
	_, smaller := RelevantContext(query, nil, 0, knowledge, facts, budget-1)
	if strings.Contains(smaller, "\"B\"") || !strings.Contains(smaller, "\"A\"") {
		t.Fatalf("a one-character overrun must skip the final record: %q", smaller)
	}
}

// A short record must never beat a stronger distinct match. Repeating one
// term in a different record cannot inflate its score.
func TestRecallKeepsCoverageAheadOfRecordSize(t *testing.T) {
	facts := []RecallRecord{
		{Source: "first", Text: "alpha beta gamma"},
		{Source: "second", Text: "alpha beta " + strings.Repeat("界", 20)},
		{Source: "third", Text: "alpha alpha"},
	}
	_, correct := RelevantContext("alpha beta gamma", nil, 0, Knowledge{}, facts[:2], 2000)
	_, got := RelevantContext("alpha beta gamma", nil, 0, Knowledge{}, facts, utf8.RuneCountInString(correct))
	if correct != got || !strings.Contains(got, "second") {
		t.Fatalf("term coverage lost to a shorter result: %q", got)
	}
	// With a full first record, there is no spare room for even the
	// smallest second record.
	line, _ := json.Marshal(facts[1])
	_, got = RelevantContext("alpha beta gamma", nil, 0, Knowledge{}, facts, utf8.RuneCountInString(correct)-utf8.RuneCount(line)-1)
	if !strings.Contains(got, "first") || strings.Contains(got, "second") || strings.Contains(got, "third") {
		t.Fatal(got)
	}
}

// The catalog competes for slots, not characters. Compact-record ordering
// must never make a shorter skill push a tied skill out of the index.
func TestRecallPacksOnlyRecordsAndLeavesCatalogTiesAlone(t *testing.T) {
	skills := []SkillInfo{{Name: "zero"}, {Name: "first", Description: "alpha beta extra"}, {Name: "next", Description: "alpha beta"}, {Name: "other"}}
	original := slices.Clone(skills)
	want := []SkillInfo{skills[1], skills[2], skills[0], skills[3]}
	got, body := RelevantContext("alpha beta", skills, 1, Knowledge{Text: "alpha beta\n\nalpha\n\nbeta"}, nil, 1)
	if body != "" || len(got) != len(want) {
		t.Fatalf("unexpected selection: %#v %q", got, body)
	}
	for i, item := range got {
		if item.Name != want[i].Name || skills[i].Name != original[i].Name {
			t.Fatalf("catalog or order changed: %#v %#v", got, skills)
		}
	}
}
