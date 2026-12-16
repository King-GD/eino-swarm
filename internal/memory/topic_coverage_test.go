package memory

import (
	"encoding/json"
	"strings"
	"testing"
)

// A blank headings list can hide an entire reference. Tell the caller
// how to find it without disclosing text through an index-only lookup.
// A final fragment or a complete section is still only part of the file.
func TestAFullTopicReadIsDistinctFromAnEmptyIndexOrALastFragment(t *testing.T) {
	s := New(t.TempDir(), 3000)
	reader := NewTopicTool(s, nil)
	check := func(q, cursor string, whole, noHeadings bool) topicPage {
		t.Helper()
		raw, err := reader.InvokableRun(t.Context(), marshal(map[string]string{"query": q, "cursor": cursor}))
		var flags map[string]any
		var page topicPage
		if err != nil || json.Unmarshal([]byte(raw), &flags) != nil || json.Unmarshal([]byte(raw), &page) != nil ||
			!page.Success || len(raw) > topicPageBytes || (flags["whole_knowledge"] == true) != whole ||
			(flags["no_headings"] == true) != noHeadings {
			t.Fatalf("unexpected topic coverage or size: %.260s %v", raw, err)
		}
		return page
	}
	check("", "", false, false)
	const hit = "Orbit"
	saveTopic(t, s, hit+" & ray\r\n\r\nA separate clause.")
	if len(check("", "", false, true).Items) != 0 {
		t.Error("index returned private text")
	}
	check("other", "", false, false)
	check(hit, "", true, false)
	if _, _, err := s.Add(hit); err != nil {
		t.Fatal(err)
	}
	check(hit, "", true, false)
	saveTopic(t, s, "# Orbit\nfirst\n## Test\nsecond\n# Last\nother")
	check("Orbit", "", false, false)
	check("Last", "", false, false)
	check("", "", false, false)
	saveTopic(t, s, "# Orbit\n"+strings.Repeat("半", 4000))
	page := check("Orbit", "", false, false)
	if page.Next == "" {
		t.Fatal("expected continuation")
	}
	for page.Next != "" {
		page = check("Orbit", page.Next, false, false)
	}
	saveTopic(t, s, "# Orbit\n")
	check("", "", false, false)
	check(hit, "", true, false)
}
