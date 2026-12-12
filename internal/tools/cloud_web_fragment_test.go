package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// A successful fetch can still lose the only relevant passage to the generic head/tail cap.
func TestCloudFetchKeepsMiddlePassageWithoutSendingTheTextDirective(t *testing.T) {
	const page = "https://reference.invalid/article?q=topic%20a"
	const phrase = "条目+验证"
	const excerpt = "before · " + phrase + " · after"
	long := strings.Repeat("字", 900) + excerpt + strings.Repeat("文", 1300)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ URL string }
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.URL != page {
			t.Error("text directive leaked outside the client")
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]string{"markdown": long}})
	}))
	defer server.Close()
	cfg := configFor(t)
	signInWebAccount(t, cfg, server.URL)
	cfg.Tools.ResultMaxChars = 600
	fetch := builtCloudTool(t, cfg, "web_fetch")
	for _, needle := range []string{phrase, "absent", ""} {
		link := page
		if needle != "" {
			link += "#:~:text=" + url.PathEscape(needle)
		}
		args, _ := json.Marshal(map[string]string{"url": link})
		got, err := fetch.InvokableRun(context.Background(), string(args))
		if err != nil {
			t.Fatal(err)
		}
		if needle == phrase {
			if !strings.Contains(got, excerpt) || !strings.Contains(got, "truncated") || utf8.RuneCountInString(got) > 600 || !utf8.ValidString(got) {
				t.Error("missing surrounding text or exceeded budget")
			}
		} else if got != capToolResult(long, 600) {
			t.Error("changed default cap or manufactured a match")
		}
	}
}

func TestPageDirectivesNeverChangeTheResourceOrSendPrivateText(t *testing.T) {
	const base = "https://catalog.invalid/guide?lang=fr"
	for _, tc := range []struct{ suffix, resource, needle string }{
		{"", "", ""}, {"#chapter", "#chapter", ""}, {"#chapter:~:text=a%20b", "#chapter", "a b"},
		{"#:~:text=a%2Cb", "", "a,b"}, {"#:~:text=ab+cd", "", "ab+cd"},
		{"#:~:text=a,b", "", ""}, {"#:~:text=x&text=y", "", ""}, {"#:~:text=%ff", "", ""},
		{"#:~:text=%0a", "", ""}, {"#:~:text=%", "", ""}, {"#:~:other=abc", "", ""}, {"#:~:text=+%09", "", "+\t"},
	} {
		got, term := cloudPageTarget(base + tc.suffix)
		if got != base+tc.resource || term != tc.needle {
			t.Fatalf("%q: resource %q term %q", tc.suffix, got, term)
		}
	}
}

// The ordinary wrapper must still see the original body when focus isn't needed
// or the configured budget cannot represent the complete literal.
func TestCloudPageFocusLeavesExistingCapsAndMissingEvidenceAlone(t *testing.T) {
	doc := "first" + strings.Repeat("南", 500) + "xyz" + strings.Repeat("北", 200) + "end"
	for _, c := range []struct {
		needle string
		limit  int
	}{
		{"", 200}, {"xyz", 0}, {"xyz", 3000}, {"xyz", 1200}, {"missing", 400}, {"xyz", 10}, {"first", 300}, {"end", 300},
	} {
		if focusCloudPage(doc, c.needle, c.limit) != doc {
			t.Fatalf("changed document for %v", c)
		}
	}
	for _, pos := range []int{196, 198, 201, 265, 299, 301} {
		body := strings.Repeat("a", pos) + "目标行和限定词" + strings.Repeat("b", 397-pos)
		got := focusCloudPage(body, "目标行和限定词", 300)
		if !strings.Contains(got, "目标行和限定词") || (got != body && utf8.RuneCountInString(got) > 300) {
			t.Fatalf("boundary %d", pos)
		}
	}
}

// Long navigation sections can put a byline well inside the document.
// A focused passage should keep nearby attribution on either side of the hit.
func TestCloudPageFocusPreservesNearbyAttribution(t *testing.T) {
	const left, right = "date and authors", "later correction"
	body := strings.Repeat("n", 1500) + left + strings.Repeat("p", 610) + "headline" + strings.Repeat("x", 610) + right + strings.Repeat("s", 4500)
	got := focusCloudPage(body, "headline", 2200)
	if !strings.Contains(got, left) || !strings.Contains(got, right) || utf8.RuneCountInString(got) > 2200 {
		t.Fatal("surrounding attribution or correction lost")
	}
}
