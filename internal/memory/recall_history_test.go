package memory

import (
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Use the contract the patch actually changed as a routing label. Never put the
// changed document, diff or label into the inputs. This is opt-in because a
// shallow clone need not have either the history or a git executable.
func TestRecallHistoricalContracts(t *testing.T) {
	partition := os.Getenv("ZWAI_RECALL_PARTITION")
	if partition == "" {
		t.Skip("see evals/memory/RETRIEVAL.md")
	}
	if partition != "even" && partition != "odd" && partition != "feature" {
		t.Fatal("expected odd, even or feature")
	}
	git := func(args ...string) string {
		t.Helper()
		raw, err := exec.Command("git", args...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return string(raw)
	}
	const baseline = "07dbf7882a4fdbaa15a50f895892692d61b070d3"
	file := "docs/CONTRACTS.md"
	expected := 477
	skip := map[string]bool{}
	if partition == "feature" {
		for _, sha := range strings.Fields(git("log", "--no-merges", "--format=%H", baseline, "--", "../../"+file)) {
			skip[sha] = true
		}
		file, expected = "docs/FEATURES.md", 463
	}
	const budget = 2200
	log := strings.TrimSpace(git("log", "--no-merges", "--format=%H %s", baseline, "--", "../../"+file))
	tasks := strings.Split(log, "\n")
	if len(tasks) != expected {
		t.Fatalf("incomplete history (%d commits)", len(tasks))
	}
	var hits, first, paragraphs, rows, offTopic, chars, count int
	var durations []time.Duration
	for _, task := range tasks[:len(tasks)-1] {
		sha, query, _ := strings.Cut(task, " ")
		if skip[sha] {
			continue
		}
		before := recallContracts(git("show", sha+"^:"+file))
		after := recallContracts(git("show", sha+":"+file))
		if len(before) != len(after) || len(before) < 10 {
			continue
		}
		var changes []string
		for i, section := range before {
			if section.id != after[i].id {
				changes = nil
				break
			}
			if section.text != after[i].text {
				changes = append(changes, section.id)
			}
		}
		if len(changes) != 1 {
			continue
		}
		target := changes[0]
		if partition != "feature" && (target[len(target)-1]%2 == 0) != (partition == "even") {
			continue
		}
		// A source paragraph stands alone. Keep contract names as separate
		// graph-shaped records so even the first matching title pays its cost.
		var docs []string
		var graph []RecallRecord
		for _, section := range before {
			for _, line := range strings.Split(section.text, "\n") {
				if strings.HasPrefix(line, "- ") {
					docs = append(docs, section.id+" "+line)
				}
			}
			graph = append(graph, RecallRecord{Source: section.id, Text: section.title})
		}
		knowledge := Knowledge{Text: strings.Join(docs, "\n\n")}
		if len(knowledge.Text) > MaxKnowledgeBytes {
			t.Fatalf("%s over knowledge limit", sha)
		}
		start := time.Now()
		_, body := RelevantContext(query, nil, 50, knowledge, graph, budget)
		durations = append(durations, time.Since(start))
		size := utf8.RuneCountInString(body)
		if size > budget {
			t.Fatalf("%s exceeds budget", sha)
		}
		hit, paragraph := 0, 0
		returned, other := 0, 0
		lead := "-"
		for _, line := range strings.Split(body, "\n") {
			if !strings.HasPrefix(line, "{") {
				continue
			}
			var record RecallRecord
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				t.Fatal(err)
			}
			returned++
			if returned == 1 {
				lead = noteFingerprint(line)
			}
			if strings.HasPrefix(record.Text, target+" ") {
				paragraph = 1
			} else if record.Source != target {
				other++
			}
			if hit == 0 && (paragraph == 1 || record.Source == target) {
				hit = returned
			}
		}
		if hit == 1 {
			first++
		}
		if hit != 0 {
			hits++
		}
		paragraphs += paragraph
		chars += size
		rows += returned
		offTopic += other
		count++
		t.Logf("case %s %s %d %d %d %d %d %s", sha[:8], target, hit, paragraph, returned, size, other, lead)
	}
	if count == 0 {
		t.Fatal("no qualifying cases")
	}
	slices.Sort(durations)
	t.Logf("summary %s cases=%d first=%d any=%d paragraph=%d rows=%d other=%d chars=%d median=%v p95=%v", partition, count, first, hits, paragraphs, rows, offTopic, chars, durations[count/2], durations[(count*95-1)/100])
}

type recallContract struct{ id, title, text string }

func recallContracts(body string) []recallContract {
	heading := regexp.MustCompile("(?m)^###? ([CF]-[0-9]{3}) ([^\\n]+)")
	offsets := heading.FindAllStringSubmatchIndex(body, -1)
	var sections []recallContract
	for i, o := range offsets {
		end := len(body)
		if i+1 < len(offsets) {
			end = offsets[i+1][0]
		}
		sections = append(sections, recallContract{body[o[2]:o[3]], body[o[4]:o[5]], strings.TrimSpace(body[o[1]:end])})
	}
	return sections
}
