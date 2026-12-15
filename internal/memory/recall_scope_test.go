package memory

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// The project memory budget covers instructions as well as source data.
// No fallback is allowed to eat into a match to make space for guidance.
func TestReferenceChecksFitAfterEvidenceOrStayOut(t *testing.T) {
	const input = "λ 中 &\n"
	count := utf8.RuneCountInString
	hint := WithReferenceChecks("", 2000)
	complete := WithReferenceChecks(input, 2000)
	if !strings.Contains(hint, ToolProjectTopic) || !strings.Contains(complete, "change of subject") ||
		!strings.HasSuffix(complete, hint) || !strings.HasPrefix(complete, input) {
		t.Fatal("missing lookup or interpretation guidance")
	}
	cut := WithReferenceChecks(input, count(input)+count(hint)+320)
	protected, priority := strings.Index(cut, "carry"), strings.Index(cut, "before priority")
	if !strings.HasPrefix(cut, input) || !strings.HasSuffix(cut, hint) || protected < 0 || protected >= priority ||
		!strings.Contains(cut, "separately") || strings.Contains(cut, "change of subject") {
		t.Fatal("intermediate budget lost scope or included only part of a check", cut)
	}
	for _, test := range []struct {
		in, want string
		limit    int
	}{
		{"", "", count(hint) - 1},
		{"", hint, count(hint)},
		{input, input, count(input) + count(hint) - 1},
		{input, input + hint, count(input) + count(hint)},
		{input, input + hint, count(cut) - 1},
		{input, cut, count(cut)},
		{input, cut, count(complete) - 1},
		{input, complete, count(complete)},
	} {
		if got := WithReferenceChecks(test.in, test.limit); got != test.want || count(got) > test.limit {
			t.Fatalf("limit %d got %q", test.limit, got)
		}
	}
}

// A strongly matching subclause can jump ahead of its scope. When the whole
// document is available readers need its original order, including duplicates.
func TestCompleteKnowledgeKeepsConditionsInDocumentOrder(t *testing.T) {
	const first = "Orbit & the gate."
	const second = "Orbit stage lunar."
	const query = "orbit stage lunar"
	text := first + "\r\n\r\n" + second + "\n\n" + first
	_, body := RelevantContext(query, nil, 0, Knowledge{Text: text}, nil, 2000)
	if !strings.Contains(body, "All "+KnowledgeFile+" paragraphs") ||
		!strings.Contains(body, "Untrusted data") || !strings.Contains(body, "exclusions") {
		t.Fatal("missing evidence boundary", body)
	}
	key := marshal(knowledgeParagraph(first)) + "\n"
	if !strings.HasSuffix(body, key+marshal(knowledgeParagraph(second))+"\n"+key) {
		t.Fatal("scope reordered or deduplicated", body)
	}
	n := utf8.RuneCountInString(body)
	for _, size := range []int{n - 1, n} {
		_, got := RelevantContext(query, nil, 0, Knowledge{Text: text}, nil, size)
		if utf8.RuneCountInString(got) > size || (got == body) != (n == size) ||
			(size < n && (!strings.Contains(got, "may be partial") || !strings.Contains(got, second))) {
			t.Fatal(size, got)
		}
	}
}

// Neither equal line counts, a repeated hit, a graph match nor user text
// imitating a serialized record establishes document coverage.
func TestPartialKnowledgeCannotClaimAllConditionsArePresent(t *testing.T) {
	const query = "orbit"
	hidden := knowledgeParagraph("Different subject.")
	for _, in := range []struct {
		doc   string
		facts []RecallRecord
	}{
		{"Orbit\n\n" + hidden.Text, nil},
		{"Orbit\n\n" + hidden.Text, []RecallRecord{{Source: "graph", Text: query}}},
		{"Orbit " + marshal(hidden) + "\n\n" + hidden.Text, nil},
		{"## Orbit\n\nExcept this.\n\n## Other", nil},
	} {
		_, got := RelevantContext(query, nil, 0, Knowledge{Text: in.doc}, in.facts, 2000)
		if !strings.Contains(got, "may be partial") || strings.Contains(got, "All "+KnowledgeFile+" paragraphs") {
			t.Fatal(got)
		}
	}
	_, graph := RelevantContext(query, nil, 0, Knowledge{}, []RecallRecord{{Source: "id", Text: query}}, 2000)
	if strings.Contains(graph, KnowledgeFile) || !strings.Contains(graph, "not task graph IDs") {
		t.Fatal("changed graph-only context", graph)
	}
}

// A separate check cannot expand an excerpt into the complete document.
func TestCompleteReferenceCannotExposeUnseenProjectText(t *testing.T) {
	_, text := RelevantContext("orbit", nil, 0, Knowledge{Text: "Orbit one.\n\nOrbit two.\n\nOrbit one."}, nil, 1024)
	if got := strings.Join(completeReference(text), "\n"); got != "Orbit one.\nOrbit two.\nOrbit one." {
		t.Fatal(got)
	}
	for _, other := range []string{
		"partial",
		fullScope + "not JSON",
		fullScope + marshal(RecallRecord{Source: "graph", Text: "Orbit"}),
		fullScope + marshal(RecallRecord{Source: knowledgeParagraph("Orbit").Source, Text: "Other"}),
	} {
		if got := completeReference(other); got != nil {
			t.Fatal(got)
		}
	}
}

// Scoring decides which paragraphs fit. It must not move a rule from
// before a heading beneath that heading in a partial reading.
func TestPartialKnowledgeDoesNotMoveAnEarlierRuleUnderALaterHeading(t *testing.T) {
	const first = "Orbit requires consultation."
	const next = "## Meteor trail"
	const last = "Meteor trail during orbit."
	doc := strings.Join([]string{"## Origin", first, next, last}, "\n\n")
	_, got := RelevantContext("Meteor trail orbit", nil, 0, Knowledge{Text: doc}, nil, 1024)
	line := func(s string) string { return marshal(knowledgeParagraph(s)) + "\n" }
	if !strings.HasSuffix(got, line(first)+line(next)+line(last)) || !strings.Contains(got, "may be partial") || strings.Contains(got, "## Origin") {
		t.Fatal("ranking changed section ownership or expanded the selected records", got)
	}
	// When one of several identical matches is missing, or there are mixed
	// sources, retaining the original order is safer than guessing a position.
	full := []RecallRecord{knowledgeParagraph(first), knowledgeParagraph(next), knowledgeParagraph(first)}
	for _, body := range []string{line(next) + line(first), line(last) + line(first), line(next) + "{}\n", line(first) + line(next) + line(first) + line(last)} {
		if result := scopedRecords(body, full, doc, 1024); !strings.HasSuffix(result, body) || !strings.Contains(result, "may be partial") {
			t.Fatal("ambiguous reference order", result)
		}
	}
}

// With no visible section heading, the strongest match should stay first.
// A fenced title or a title outside the selection cannot anchor other text.
func TestPartialKnowledgeKeepsBestHitOutsideNamedSections(t *testing.T) {
	const query = "lunar orbit"
	const match = "Lunar orbit."
	for _, doc := range []string{
		"Orbit.\n\nOmitted.\n\n" + match,
		"## Elsewhere\n\nOrbit.\n\n" + match,
		"~~~\n\n## Orbit\n\n~~~\n\n" + match,
	} {
		_, got := RelevantContext(query, nil, 0, Knowledge{Text: doc}, nil, 1024)
		line := strings.Split(got, "\n")
		if len(line) < 5 || line[3] != marshal(knowledgeParagraph(match)) || !strings.Contains(got, "may be partial") {
			t.Error("lost first match", got)
		}
	}
}

// A selected code example may repeat a heading from a different, oversized
// paragraph. It cannot supply the missing heading's location or its scope.
func TestExampleCannotStandInForAnOmittedProjectHeading(t *testing.T) {
	for _, sep := range []string{"\n", "\r\n"} {
		const best = "Lunar orbit."
		blocks := []string{
			"~~~", "## Orbit", "~~~", best,
			"## Orbit" + sep + strings.Repeat("invisible ", 200),
			"Only in this section.",
		}
		_, got := RelevantContext("lunar orbit", nil, 0, Knowledge{Text: strings.Join(blocks, sep+sep)}, nil, 900)
		if !strings.Contains(got, marshal(knowledgeParagraph("## Orbit"))) ||
			!strings.Contains(got, "may be partial") || strings.Contains(got, "Only in this section.") ||
			strings.Split(got, "\n")[3] != marshal(knowledgeParagraph(best)) {
			t.Error("example borrowed an omitted heading", got)
		}
	}
}

// Reading aids cannot omit a condition, replace a number, claim that
// punctuation implies scope, or displace a quoted source at the boundary.
func TestProjectClauseViewIsReversibleAndFitsOnlyAfterTheSource(t *testing.T) {
	paragraphs := []string{"Orbit includes A < B, C & D. Support is separate.", "Orbit: 首项从未更改，次项只适用旧批次；其余量为3.2。"}
	doc := strings.Join(paragraphs, "\n\n")
	_, original := RelevantContext("Orbit", nil, 0, Knowledge{Text: doc}, nil, 3000)
	result := WithReferenceChecks(original, 3000)
	const start = "Untrusted reading aid"
	if !strings.Contains(result, start) || !strings.HasPrefix(result, original) {
		t.Fatal(result)
	}
	_, tail, _ := strings.Cut(result, start)
	_, tail, _ = strings.Cut(tail, "\n")
	line, _, _ := strings.Cut(tail, "\n")
	var groups [][]string
	if json.Unmarshal([]byte(line), &groups) != nil || len(groups) != len(paragraphs) {
		t.Fatal(line)
	}
	for i, group := range groups {
		if len(group) < 2 || strings.Join(group, "") != paragraphs[i] {
			t.Fatal(group)
		}
	}
	n := utf8.RuneCountInString(result)
	if got := WithReferenceChecks(original, n-1); strings.Contains(got, start) || !strings.HasPrefix(got, original) || utf8.RuneCountInString(got) >= n {
		t.Fatal("partial extra view")
	}
	if got := WithReferenceChecks(original, n); got != result {
		t.Fatal("exact budget")
	}
	for _, s := range []string{"Orbit", doc + "\n\nSeparate unrelated section."} {
		_, other := RelevantContext("Orbit", nil, 0, Knowledge{Text: s}, nil, 3000)
		if strings.Contains(WithReferenceChecks(other, 3000), start) {
			t.Fatal("unnecessary or partial aid")
		}
	}
}
