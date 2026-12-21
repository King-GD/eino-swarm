package memory

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRelationFallbackOnlyWhenNoRecordFits(t *testing.T) {
	link := RecallRecord{Source: "L1", Text: "Maple → audited → Salt", Relation: "audited"}
	other := RecallRecord{Source: "L2", Text: "Maple → audits → Salt", Relation: "audits"}
	unrelated := RecallRecord{Source: "S", Text: "名字 → audits → 名字"}
	facts := []RecallRecord{link, other, unrelated}
	original := slices.Clone(facts)
	context := func(query, doc string, records []RecallRecord, budget int) string {
		t.Helper()
		_, body := RelevantContext(query, nil, 0, Knowledge{Text: doc}, records, budget)
		if utf8.RuneCountInString(body) > budget {
			t.Fatal("recall exceeded budget")
		}
		return body
	}
	for _, test := range []struct {
		query, doc string
		hits       []RecallRecord
	}{
		{"需要审计的材料", "", []RecallRecord{link, other}},
		{"AUDIT?", "Other section", []RecallRecord{link, other}},
		{"spinning", "", nil},
		{"preauditing", "", nil},
		{"核查", "", []RecallRecord{link, other}},
		{"核查", "Other section", []RecallRecord{link, other}},
		{"核查", "仅核查摘要", []RecallRecord{knowledgeParagraph("仅核查摘要")}},
		{"核查名字", "", []RecallRecord{unrelated}},
		{"核查 audited", "", []RecallRecord{link}},
		{"unrecognized", "", nil},
		{"", "", nil},
	} {
		t.Run(test.query, func(t *testing.T) {
			body := context(test.query, test.doc, facts, 2000)
			if len(test.hits) == 0 && body != "" {
				t.Fatalf("unexpected fallback %q", body)
			}
			var lines []string
			for line := range strings.SplitSeq(body, "\n") {
				if strings.HasPrefix(line, "{") {
					lines = append(lines, line)
				}
			}
			if len(lines) != len(test.hits) {
				t.Fatalf("unexpected records %q", body)
			}
			for i, want := range test.hits {
				raw, _ := json.Marshal(map[string]string{"source": want.Source, "text": want.Text})
				if lines[i] != string(raw) {
					t.Fatalf("changed record: %s", lines[i])
				}
			}
		})
	}
	if !slices.Equal(original, facts) {
		t.Fatal("input mutated")
	}
	one := context("核查", "", facts[:1], 2000)
	size := utf8.RuneCountInString(one)
	if one == "" || context("核查", "", facts, size) != one || context("核查", "", facts[:1], size-1) != "" {
		t.Fatal("partial or oversized relationship")
	}
	long := RecallRecord{Source: "big", Text: strings.Repeat("核查", size)}
	if context("核查", "", []RecallRecord{long, link}, size) != one {
		t.Fatal("unusable lexical match prevented fallback")
	}
}

func TestRelationAliasBoundaries(t *testing.T) {
	for _, x := range []struct {
		query, rel string
		want       bool
	}{
		{"SOURCE computed-from", "数据源", true},
		{"数据源", "Computed_From", true},
		{"数据源", "computed-from", true},
		{"数据源", "not_computed_from", false},
		{"数据源", "unknown", false},
		{"绑定", "bound_to", true},
		{"哪个团队发布", "PUBLISHED", true},
		{"author", "作者", true},
		{"AUTHOR", "authored", true},
		{"spinning", "pins", false},
		{"预审计", "", false},
		{"audit", "audit_pending", false},
		{"关系", "未定义", false},
		{"老版本", "superseded", false},
	} {
		raw := recallRelations(x.query, []RecallRecord{{Source: "x", Text: "unchanged", Relation: x.rel}}, 500)
		if (raw != "") != x.want {
			t.Errorf("query %q relation %q: got %q", x.query, x.rel, raw)
		}
	}
}
