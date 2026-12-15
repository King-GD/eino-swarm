package memory

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// Selecting a known heading should retrieve even the exceptions whose wording
// has no overlap with the heading. Compare the previous budget and equal space.
func TestHistoricalTopicSectionReplay(t *testing.T) {
	if os.Getenv("ZWAI_TOPIC_REPLAY") != "1" {
		t.Skip("see evals/memory/TOPICS.md")
	}
	s := New(t.TempDir(), 2200)
	reader := NewTopicTool(s, nil)
	rev := noteFingerprint("")
	for _, c := range topicCases {
		doc, span, start := c.load(t)
		saved, err := s.SaveKnowledge(rev, doc)
		if err != nil {
			t.Fatal(err)
		}
		rev = saved.Rev
		var got strings.Builder
		var pages, chars int
		var cursor string
		for {
			pages++
			if pages > 3 {
				t.Fatal("too many pages")
			}
			raw, err := reader.InvokableRun(t.Context(), marshal(map[string]string{"query": c.query, "cursor": cursor}))
			var page topicPage
			if err != nil || len(raw) > 8192 || json.Unmarshal([]byte(raw), &page) != nil || !page.Success {
				t.Fatalf("%v %d bytes", err, len(raw))
			}
			chars += utf8.RuneCountInString(raw)
			for _, row := range page.Items {
				if row.Source != KnowledgeFile || row.Rev != rev || row.Offset != start+got.Len() {
					t.Fatalf("invalid source for %s", c.blob)
				}
				got.WriteString(row.Text)
			}
			cursor = page.Next
			if cursor == "" {
				break
			}
		}
		if got.String() != span {
			t.Fatalf("wrong span for %s got=%d want=%d", c.blob, got.Len(), len(span))
		}
		miss, err := reader.InvokableRun(t.Context(), marshal(map[string]string{"query": absentTopic}))
		var none topicPage
		if err != nil || json.Unmarshal([]byte(miss), &none) != nil || !none.Success || none.Next != "" || len(none.Items) > 0 {
			t.Fatalf("unexpected answer to absent query for %s", c.blob)
		}
		t.Logf("topic %s paragraphs=%d chars=%d pages=%d negative_chars=%d", c.query, len(splitEntries(span)), chars, pages, len(miss))
		topicBaseline(t, doc, c.query, span, chars)
	}
}
