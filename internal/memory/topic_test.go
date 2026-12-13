package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"
)

func lookupTopic(t *testing.T, reader tool.InvokableTool, q, cursor string) topicPage {
	t.Helper()
	raw, err := reader.InvokableRun(t.Context(), marshal(map[string]string{"query": q, "cursor": cursor}))
	var page topicPage
	if err != nil || len(raw) > topicPageBytes || json.Unmarshal([]byte(raw), &page) != nil || !page.Success {
		t.Fatalf("topic lookup: %q %v", raw, err)
	}
	return page
}

func saveTopic(t *testing.T, s *Store, text string) Knowledge {
	t.Helper()
	doc, err := s.Knowledge()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.SaveKnowledge(doc.Rev, text)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

// A topic is a current reading of distinct sources. Skill text and usage only
// belong to an actual skill open, and provenance lookup must not hold Store.mu.
func TestTopicReadUsesLatestProjectSourcesWithoutRecordingViews(t *testing.T) {
	s := New(t.TempDir(), 2000)
	note := "Consult the project calendar for exceptions."
	before, _, err := s.Add(note)
	if err != nil {
		t.Fatal(err)
	}
	skill, err := s.WriteSkill("calendar-import", "When parsing exported dates", "Private procedure text")
	if err != nil {
		t.Fatal(err)
	}
	first := "## Calendar\nScope\n\n### Base\nFirst rule.\n\n"
	doc := saveTopic(t, s, first+"## Other\nCalendar commentary")
	var ids []string
	reader := NewTopicTool(s, func(_ context.Context, n NoteRecord) any {
		if _, err := s.Read(); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
		return map[string]int{"count": 2}
	})
	info, err := reader.Info(t.Context())
	if err != nil || info.Name != ToolProjectTopic || info.ParamsOneOf == nil {
		t.Fatal("unusable schema")
	}
	index := lookupTopic(t, reader, "", "")
	if len(index.Items) != 3 || len(ids) != 0 || index.Items[1].Text != "### Base\n" {
		t.Fatalf("index=%#v", index)
	}
	result := lookupTopic(t, reader, " CALENDAR ", "")
	if len(result.Items) != 3 || len(ids) != 1 || ids[0] != before.Records[0].ID {
		t.Fatalf("%+v %v", result, ids)
	}
	n, k, d := result.Items[0], result.Items[1], result.Items[2]
	if n.Text != note || n.ID != ids[0] || n.Source != MemoryFile || n.Rev != noteFingerprint(note) || string(n.History) != `{"count":2}` {
		t.Fatalf("note=%+v", n)
	}
	if k.ID != skill.Name || k.Rev != skill.ContentDigest || k.Source != ToolSkillView || k.Text != skill.Description {
		t.Fatalf("skill=%+v", k)
	}
	if d.Source != KnowledgeFile || d.Text != first || d.Rev != doc.Rev || d.Offset != 0 {
		t.Fatalf("doc=%+v", d)
	}
	after, err := s.Read()
	if err != nil || marshal(after) != marshal(before) {
		t.Fatal("topic changed notes")
	}
	got, err := s.ReadSkill(skill.Name)
	if err != nil || got.Views != 0 {
		t.Fatal("topic recorded procedure use")
	}
	if _, err := s.Replace(note, "A revised calendar exception."); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSkill(skill.Name); err != nil {
		t.Fatal(err)
	}
	saveTopic(t, s, "## Calendar\nUpdated")
	newer := lookupTopic(t, reader, "calendar", "")
	if len(newer.Items) != 2 || newer.Items[0].Text == note || newer.Items[1].Rev == d.Rev {
		t.Fatal("stale view", newer)
	}
}

func TestTopicHeadingsPreserveFencedTextAndDuplicateNames(t *testing.T) {
	a := "## 对照\r\n\r\n~~~go\r\n## not a heading\r\n~~~~ \r\n    ## ignored\r\n\x60\x60\x60\r\n## ignored\n\x60\x60\x60\n### Child\nException\n#ignored\n"
	b := "  ## 对照\n####### ignore\n#"
	text := "Preface\n" + a + "## Unrelated\nException\n" + b
	s := New(t.TempDir(), 1000)
	saveTopic(t, s, text)
	reader := NewTopicTool(s, nil)
	assertParts := func(query string, want ...string) {
		t.Helper()
		hits := lookupTopic(t, reader, query, "")
		if len(hits.Items) != len(want) {
			t.Fatalf("query=%q hits=%+v", query, hits)
		}
		for i, item := range hits.Items {
			if item.Text != want[i] || !strings.HasPrefix(text[item.Offset:], item.Text) {
				t.Fatalf("unexpected item %+v", item)
			}
		}
	}
	assertParts("对照", a, strings.TrimSuffix(b, "#"))
	assertParts("exception", "### Child\nException\n#ignored\n", "## Unrelated\nException\n")
	assertParts("preface", "Preface\n")
	assertParts("", "## 对照\r\n", "### Child\n", "## Unrelated\n", "  ## 对照\n", "#")
	assertParts("absent")
	text = "无标题正文"
	saveTopic(t, s, text)
	assertParts("正文", text)
}

// A page cursor is valid for one edition only. A later edit must not silently
// switch a reader to a different task's rules while it is collecting caveats.
func TestTopicPaginationRejectsChangedSourcesAndInvalidOffsets(t *testing.T) {
	s := New(t.TempDir(), 1000)
	reader := NewTopicTool(s, nil)
	const q = "例外"
	start := "前文\n"
	section := "# 例外\n" + strings.Repeat("😀<\"&\n", 2300) + "不得遗漏\n"
	saveTopic(t, s, start+section+"# end\n")
	var total strings.Builder
	cursor := ""
	for i := 0; ; i++ {
		if i > 20 {
			t.Fatal("no progress")
		}
		page := lookupTopic(t, reader, q, cursor)
		if len(page.Items) != 1 || page.Items[0].Offset != len(start)+total.Len() || page.Items[0].Partial != (page.Next != "") {
			t.Fatal("wrong page")
		}
		total.WriteString(page.Items[0].Text)
		cursor = page.Next
		if cursor == "" {
			break
		}
	}
	if total.String() != section {
		t.Fatal("lost source bytes")
	}
	first := lookupTopic(t, reader, q, "")
	rev, _, ok := strings.Cut(first.Next, ":")
	if !ok {
		t.Fatal("missing cursor")
	}
	for _, bad := range []string{"bad", rev + ":0:3", rev + ":-1:0", rev + ":0:a", rev + ":77:0", rev + ":0:99999999"} {
		if run(t, reader, map[string]any{"query": q, "cursor": bad})["success"] != false {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, edit := range []func(){
		func() { saveTopic(t, s, section) },
		func() {
			if _, _, err := s.Add("Another requirement"); err != nil {
				t.Fatal(err)
			}
		},
		func() {
			if _, err := s.WriteSkill("deltas", "Read changes", "Compare two trees"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		raw := lookupTopic(t, reader, q, "")
		edit()
		if run(t, reader, map[string]any{"query": q, "cursor": raw.Next})["success"] != false {
			t.Fatal("mixed revisions")
		}
	}
}

func TestTopicOnlyRequestsEvidenceForReturnedNotes(t *testing.T) {
	s := New(t.TempDir(), 10000)
	for i := 0; i < 6; i++ {
		if _, _, err := s.Add(fmt.Sprintf("Signal %d %s", i, strings.Repeat("x", 200))); err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	reader := NewTopicTool(s, func(context.Context, NoteRecord) any { count++; return strings.Repeat("y", 2000) })
	page := lookupTopic(t, reader, "signal", "")
	if len(page.Items) != 4 || count != 4 || !page.Items[0].HistoryOmitted || page.Next == "" {
		t.Fatal("unbounded history scan", count)
	}
	tail := lookupTopic(t, reader, "signal", page.Next)
	if len(tail.Items) != 2 || count != 6 || tail.Next != "" {
		t.Fatal("invalid continuation")
	}
}

func TestTopicIndexAndSearchDoNotDropOverflowRows(t *testing.T) {
	s := New(t.TempDir(), 2200)
	text := strings.Repeat("## A\nbody\n", 180)
	saveTopic(t, s, text)
	for _, q := range []string{"", "A"} {
		reader := NewTopicTool(s, nil)
		total := 0
		cursor := ""
		for {
			page := lookupTopic(t, reader, q, cursor)
			total += len(page.Items)
			cursor = page.Next
			if cursor == "" {
				break
			}
			if total > 180 {
				t.Fatal("non-advancing cursor")
			}
		}
		if total != 180 {
			t.Fatal(total)
		}
	}
}

func TestTopicReportsUnusableSources(t *testing.T) {
	dir := t.TempDir()
	reader := NewTopicTool(New(dir, 500), nil)
	for _, path := range []string{KnowledgeFile, MemoryFile, SkillsDir} {
		bad := filepath.Join(dir, path)
		if path == SkillsDir {
			if err := os.WriteFile(bad, nil, filePerm); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Mkdir(bad, dirPerm); err != nil {
			t.Fatal(err)
		}
		if run(t, reader, map[string]any{"query": "x"})["success"] != false {
			t.Fatalf("incomplete view with %s", path)
		}
		if err := os.Remove(bad); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, MemoryFile), []byte{'x', 0xff}, filePerm); err != nil {
		t.Fatal(err)
	}
	if run(t, reader, map[string]any{"query": "x"})["success"] != false {
		t.Fatal("invalid UTF-8")
	}
	if run(t, reader, map[string]any{"query": 17})["success"] != false {
		t.Fatal("invalid query")
	}
}

// Even a malformed identifier must not cause a reader to retry the same byte
// forever if the envelope alone would fill the page.
func TestTopicRefusesRowsThatCannotMakeProgress(t *testing.T) {
	if _, size := topicFragment(topicItem{ID: strings.Repeat("A", topicPageBytes), Text: "x"}, topicPageBytes); size != 0 {
		t.Fatal("oversized identity accepted")
	}
	s := New(t.TempDir(), 1000)
	if _, err := s.WriteSkill("entry", "When checking availability", "Load inventory"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Add("Use entry for validation."); err != nil {
		t.Fatal(err)
	}
	reader := NewTopicTool(s, func(context.Context, NoteRecord) any { return json.RawMessage(`"ok"`) })
	if got := lookupTopic(t, reader, "entry", ""); len(got.Items) != 2 || string(got.Items[0].History) != `"ok"` {
		t.Fatal("missing evidence")
	}
}

func TestTopicIncludesEveryMatchingSkillWithoutOpeningProcedures(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 1000)
	for i := 0; i < 7; i++ {
		name := fmt.Sprintf("row-%d", i)
		if err := os.MkdirAll(filepath.Join(dir, SkillsDir, name), dirPerm); err != nil {
			t.Fatal(err)
		}
		raw := renderSkill(name, strings.Repeat("x", 2000), "Use a procedure.", nil)
		if err := os.WriteFile(s.skillPath(name), []byte(raw), filePerm); err != nil {
			t.Fatal(err)
		}
	}
	reader := NewTopicTool(s, nil)
	cursor := ""
	var got []string
	for {
		page := lookupTopic(t, reader, "row", cursor)
		for _, row := range page.Items {
			got = append(got, row.ID)
		}
		cursor = page.Next
		if cursor == "" {
			break
		}
	}
	if len(got) != 7 || got[6] != "row-6" {
		t.Fatal(got)
	}
}

// Corrections can replace every word. Never attribute a similar old note,
// a reverted version or a retired note in another store to this edition.
func TestTopicOnlyResolvesACompletePreviousEditionInItsProject(t *testing.T) {
	s := New(t.TempDir(), 1000)
	const prior = "Apply the original condition."
	const latest = "Use updated limits."
	d := beginHistory(t, s)
	historyEdit(t, d, "", prior, historySource(1))
	if _, _, err := d.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Replace(prior, latest); err != nil {
		t.Fatal(err)
	}
	reader := NewTopicTool(s, nil)
	item := lookupTopic(t, reader, prior, "").Items[0]
	if !item.Previous || item.Text != latest || strings.Contains(marshal(item), prior) {
		t.Fatal("leaked or stale content")
	}
	for _, q := range []string{prior + " ", strings.ToLower(prior), "original condition"} {
		if got := lookupTopic(t, reader, q, ""); len(got.Items) > 0 {
			t.Fatal("non-exact historical match")
		}
	}
	if got := lookupTopic(t, NewTopicTool(New(t.TempDir(), 1000), nil), prior, ""); len(got.Items) > 0 {
		t.Fatal("cross-project history match")
	}
	if _, err := s.Replace(latest, prior); err != nil {
		t.Fatal(err)
	}
	if got := lookupTopic(t, reader, prior, ""); len(got.Items) != 1 || got.Items[0].Previous {
		t.Fatal("revert called historical")
	}
	if _, _, err := s.Remove(prior); err != nil {
		t.Fatal(err)
	}
	if got := lookupTopic(t, reader, latest, ""); len(got.Items) > 0 {
		t.Fatal("deleted note reappeared")
	}
}

func TestTopicRefusesAnEditDuringEvidenceResolution(t *testing.T) {
	s := New(t.TempDir(), 1000)
	if _, _, err := s.Add("A live constraint"); err != nil {
		t.Fatal(err)
	}
	reader := NewTopicTool(s, func(context.Context, NoteRecord) any {
		if _, err := s.Replace("live", "A changed rule"); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	result := run(t, reader, map[string]any{"query": "live"})
	if result["success"] != false || strings.Contains(marshal(result), "live constraint") {
		t.Fatal("old snapshot returned")
	}
}

// The same content can return with different evidence. Tie continuation to
// the history as well as the query's exact spelling.
func TestTopicCursorIsInvalidAfterARevert(t *testing.T) {
	s := New(t.TempDir(), 1000)
	d := beginHistory(t, s)
	historyEdit(t, d, "", "Original", historySource(1))
	if _, _, err := d.Commit(); err != nil {
		t.Fatal(err)
	}
	saveTopic(t, s, "# Original\n"+strings.Repeat("z", topicPageBytes))
	reader := NewTopicTool(s, nil)
	first := lookupTopic(t, reader, "Original", "")
	if first.Next == "" {
		t.Fatal("missing continuation")
	}
	if run(t, reader, map[string]any{"query": "original", "cursor": first.Next})["success"] != false {
		t.Fatal("case-folded cursor")
	}
	if _, err := s.Replace("Original", "Different"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Replace("Different", "Original"); err != nil {
		t.Fatal(err)
	}
	if run(t, reader, map[string]any{"query": "Original", "cursor": first.Next})["success"] != false {
		t.Fatal("stale history cursor")
	}
}

func TestTopicRefusesKnowledgeChangedWhileResolvingANote(t *testing.T) {
	s := New(t.TempDir(), 1000)
	saveTopic(t, s, "# Selected\nold material")
	addActivityNote(t, s, "Selected note")
	reader := NewTopicTool(s, func(context.Context, NoteRecord) any {
		saveTopic(t, s, "# Selected\nnew material")
		return nil
	})
	result := run(t, reader, map[string]any{"query": "Selected"})
	if result["success"] != false || strings.Contains(marshal(result), "old material") {
		t.Fatal("returned a retired section")
	}
}
