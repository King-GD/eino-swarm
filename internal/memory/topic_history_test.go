package memory

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"
)

type topicCase struct {
	blob, query string
	start, end  int
}

var topicCases = []topicCase{
	{"1ef890e161f560dc7d1b8526779d354a5f3c094a", "Digest", 306, 314},
	{"48542fdc517678e670531e4ed53d686d8bf4f2f2", "Digest", 306, 320},
	{"d73379032e3e372b1c79be12a45bd858384fec49", "Reading, writing and extraction", 197, 301},
	{"bab11c1ddf45a191ec6851fe8b8c5e857f6180c5", "Task side chat", 284, 340},
	{"7562207f967dff2cfd2c691085dd0a20b77e0e11", "Files and the workspace", 846, 906},
	{"6898c4538db47f206dc00b74c2770656e17b6a01", "Memory and skills", 1126, 1281},
}

// Read the original entire document, including distractors. The expected span
// is only ever used for grading and never sent to either retrieval path.
func (c topicCase) load(t *testing.T) (string, string, int) {
	t.Helper()
	raw, err := exec.Command("git", "cat-file", "blob", c.blob).Output()
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	lines := strings.SplitAfter(doc, "\n")
	return doc, strings.Join(lines[c.start-1:c.end], ""), len(strings.Join(lines[:c.start-1], ""))
}

func topicBaseline(t *testing.T, doc, query, span string, budget int) {
	t.Helper()
	_, raw := RelevantContext(query, nil, 50, Knowledge{Text: doc}, nil, budget)
	gold := splitEntries(span)
	hits := map[string]bool{}
	var extra int
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var rec RecallRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		hits[rec.Text] = true
		extra++
	}
	var count int
	for _, p := range gold {
		if hits[p] {
			count++
			extra--
			delete(hits, p)
		}
	}
	t.Logf("baseline %q budget=%d chars=%d paragraphs=%d/%d noise=%d", query, budget, utf8.RuneCountInString(raw), count, len(gold), extra)
}

const absentTopic = "Historical project memory ledger migration"

func TestHistoricalTopicBaseline(t *testing.T) {
	if os.Getenv("ZWAI_TOPIC_REPLAY") != "1" {
		t.Skip("see evals/memory/TOPICS.md")
	}
	for _, c := range topicCases {
		doc, span, _ := c.load(t)
		topicBaseline(t, doc, c.query, span, 2200)
		topicBaseline(t, doc, absentTopic, "", 2200)
	}
}
