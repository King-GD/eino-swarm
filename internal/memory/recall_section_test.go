package memory

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A condition need not repeat the words in the title. Fill only space the
// ranker left unused, with the whole paragraph and its normal source label.
func TestNamedSectionKeepsTheUnmatchedConditionWithoutEviction(t *testing.T) {
	const query = "按 Orbit Table 审核"
	const head = "## Orbit Table\r\n\r\nOrbit Table revision.\r\n\r\n"
	const rule = "Only the active owner may proceed & sign."
	const other = "\r\n\r\n### Extra\r\n\r\nDifferent matter."
	facts := []RecallRecord{{Source: "fact", Text: "Orbit Table graph fact"}}
	view := func(text string, budget int) string {
		_, body := RelevantContext(query, nil, 0, Knowledge{Text: text}, facts, budget)
		return body
	}
	original := view(head+other, 2200)
	got := view(head+rule+other, 2200)
	if !strings.HasPrefix(got, original) || !strings.Contains(got, "Only the active owner") ||
		!strings.Contains(got, KnowledgeFile+"#"+noteFingerprint(rule)[:16]) || strings.Contains(got, "Different") {
		t.Fatalf("bad evidence boundary: %q", got)
	}
	size := utf8.RuneCountInString(got)
	if view(head+rule+other, size-1) != original || view(head+rule+other, size) != got {
		t.Fatal("escaped JSON framing must count against the budget")
	}
	repeated := head + strings.Repeat("大", 3000) + "\n\n" + rule + "\n\n" + rule
	if s := view(repeated, size); s != got {
		t.Fatalf("oversize or repeated context changed the answer: %q", s)
	}
}

func TestNoCrossSectionFillOnAmbiguousOrPartialTitles(t *testing.T) {
	for _, pair := range [][2]string{
		{"orbit", "## Orbit Table\n\nstop here"},
		{"orbits", "## Orbit\n\nstop here"},
		{"orbit", "## Orbit\n\nstop here\n\n## Orbit\n\nstop here"},
		{"north east", "## North\n\nstop here\n\n## East\n\nstop here"},
		{"orbit", "\x60\x60\x60\n## Orbit\n\nstop here\n\x60\x60\x60"},
		{"orbit id", "## ID\n\nOrbit\n\n## Another\n\nstop here"},
		{"orbit a", "## A\n\nstop here\n\norbit"},
	} {
		_, got := RelevantContext(pair[0], nil, 0, Knowledge{Text: pair[1]}, nil, 900)
		if strings.Contains(got, "stop here") {
			t.Fatalf("unexpected expansion for %q: %q", pair[0], got)
		}
	}
	_, got := RelevantContext("查调度规则和调度规则", nil, 0, Knowledge{Text: "## 调度规则\n\n空值走默认分支。\n\n空值走默认分支。"}, nil, 500)
	if strings.Count(got, "默认分支") != 1 {
		t.Fatalf("lost repeated subject or duplicated rule: %q", got)
	}
}

// A heading outside the budget must never lend its identity to a short,
// unrelated paragraph, even when a different source supplied the lead hit.
func TestOmittedHeadingCannotExpandAnUnanchoredParagraph(t *testing.T) {
	const heading = "named section "
	title := strings.Repeat(heading, 25)
	facts := []RecallRecord{{Source: "merged", Text: heading}}
	_, body := RelevantContext(title, nil, 0, Knowledge{Text: "## " + title + "\n\nnot anchored"}, facts, 350)
	if !strings.Contains(body, "merged") || strings.Contains(body, "not anchored") {
		t.Fatalf("absent heading: %q", body)
	}
}
