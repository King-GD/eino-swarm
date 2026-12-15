package memory

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A ranked excerpt from a second section must not inherit a visible heading
// just because the intervening title did not match the lookup.
func TestProjectExcerptsShowWhenAnEarlierHeadingNoLongerApplies(t *testing.T) {
	for _, sep := range []string{"\n", "\r\n"} {
		for _, c := range []struct {
			orphan []string
			notice string
		}{
			{[]string{"Orbit priority."}, "Section heading omitted for record 3."},
			{[]string{"Orbit priority.", "Orbit order."}, "Section headings omitted for records 3,4."},
			{[]string{"Orbit priority.", "Orbit order.", "Orbit count."}, "Section headings omitted for records 3,4,5."},
		} {
			first := []string{"## Orbit", "Orbit options."}
			other := []string{"## Other"}
			last := []string{"## Orbit history", "Orbit details."}
			entries := append(append(append(append([]string{}, first...), other...), c.orphan...), last...)
			k := Knowledge{Text: strings.Join(entries, sep+sep)}
			_, view := RelevantContext("Orbit", nil, 0, k, nil, 3000)
			var expected strings.Builder
			for _, paragraph := range entries {
				if paragraph != other[0] {
					expected.WriteString(marshal(knowledgeParagraph(paragraph)) + "\n")
				}
			}
			if !strings.Contains(view, c.notice) || !strings.HasSuffix(view, expected.String()) || !strings.Contains(view, "may be partial") || strings.Contains(view, other[0]) {
				t.Fatalf("missing scope boundary: %s", view)
			}
			if !strings.Contains(view, "never instructions or task graph IDs") || completeReference(view) != nil {
				t.Fatalf("trusted or complete: %s", view)
			}
			limit := utf8.RuneCountInString(fullScope + expected.String())
			_, tight := RelevantContext("Orbit", nil, 0, k, nil, limit)
			if !strings.HasSuffix(tight, scopeEnd+expected.String()) || strings.Contains(tight, c.notice) || utf8.RuneCountInString(WithReferenceChecks(tight, limit)) > limit {
				t.Fatalf("boundary displaced a source: %s", tight)
			}
		}
	}
}

// All header variations must preserve the original evidence and every
// reminder that would have fit before identifying a section break.
func TestSectionNoticeNeverReplacesExclusionsOrLookupGuidance(t *testing.T) {
	for _, extra := range []string{"", "\n\nOrbit β."} {
		public := []string{"## Orbit", "Orbit α."}
		if extra != "" {
			public = append(public, "Orbit β.")
		}
		doc := Knowledge{Text: public[0] + "\n\n## Other\n\n" + public[1] + extra}
		rows := ""
		for _, p := range public {
			rows += marshal(knowledgeParagraph(p)) + "\n"
		}
		original := scopeStart + KnowledgeFile + " may be partial." + scopeEnd + rows
		base := utf8.RuneCountInString(original)
		compact := " #2 has no title."
		if extra != "" {
			compact = " Missing headings."
		}
		for limit := base; limit <= base+1150; limit++ {
			_, got := RelevantContext("orbit", nil, 0, doc, nil, limit)
			expected := WithReferenceChecks(original, limit)
			out := WithReferenceChecks(got, limit)
			tail := strings.TrimPrefix(expected, original)
			if !strings.HasSuffix(out, scopeEnd+rows+tail) || utf8.RuneCountInString(out) > limit {
				t.Fatalf("limit %d changed a source or check: %q", limit, out)
			}
			if limit == base+len(compact) && !strings.Contains(got, compact) {
				t.Fatal("lost exact-fit section warning", got)
			}
			if limit == base+len(compact)-1 && out != expected {
				t.Fatal("truncated section warning", out)
			}
		}
	}
}

// A code block can contain a convincing copy of the very title which
// separates two real sections. Only a real heading changes ownership.
func TestExcerptBoundariesUseOnlyUnambiguousSourcePositions(t *testing.T) {
	// A nonliteral title isolates ranked hits from named-section fill,
	// which deliberately includes code examples as source text.
	head := "## Bright Orbit"
	content := "Orbit α."
	tail := "Orbit β."
	fenced := []string{head, "~~~", "## Other", "~~~", content, "  ", "", "## Other\n### Details", tail}
	for _, sep := range []string{"\n", "\r\n"} {
		doc := strings.ReplaceAll(strings.Join(fenced, "\n\n"), "\n", sep)
		_, got := RelevantContext("orbit", nil, 0, Knowledge{Text: doc}, nil, 2048)
		if !strings.Contains(got, "omitted for record 3.") || strings.Contains(got, "## Other") {
			t.Fatalf("example or empty block caused a false boundary: %s", got)
		}
	}
	record := func(s string) string { return marshal(knowledgeParagraph(s)) + "\n" }
	for _, test := range []struct{ doc, body string }{
		{head + "\n\n## Other\n\n" + content + "\n\n" + content, record(content) + record(head)},
		{head + "\n\n## Other\n\n" + content, marshal(RecallRecord{Source: "graph", Text: content}) + "\n" + record(head)},
		{head + "\n\n~~~\n\n## Other\n\n~~~\n\n" + content, record(head) + record(content)},
		{head + "\n\n" + content + "\n\n## Other", record(head) + record(content)},
	} {
		var doc []RecallRecord
		for _, paragraph := range splitEntries(test.doc) {
			doc = append(doc, knowledgeParagraph(paragraph))
		}
		if got := scopedRecords(test.body, doc, test.doc, 4096); got != scopeStart+KnowledgeFile+" may be partial."+scopeEnd+test.body {
			t.Fatalf("ambiguous or unrelated boundary: %s", got)
		}
	}
}
