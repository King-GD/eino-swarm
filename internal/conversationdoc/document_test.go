package conversationdoc

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSelectionBindsContentAndThreadAndNeverExpandsAnEmptySelection(t *testing.T) {
	d := Document{Title: "A\nheading", Messages: []Message{{Role: "user", Text: "question"}, {Role: "assistant", Text: "answer"}}}
	revision := d.Revision("first")
	pick := Selection{Revision: revision, Indices: []int{0, 1}}
	if _, err := d.Select("next", pick); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	for _, indices := range [][]int{nil, {0, 0}, {1, 0}, {2}, {-1}} {
		if _, err := d.Select("first", Selection{Revision: revision, Indices: indices}); !errors.Is(err, ErrSelection) {
			t.Fatal(err)
		}
	}
	got, err := d.Select("first", pick)
	if err != nil || string(got.Markdown(false)) != "# A heading\n\n## User\n\nquestion\n\n## Assistant\n\nanswer\n" {
		t.Fatal("wrong Markdown", err)
	}
	pick.HideTitle = true
	pick.Indices = []int{0}
	got, err = d.Select("first", pick)
	if err != nil || string(got.Markdown(true)) != "# 未命名对话\n\n## 用户\n\nquestion\n" || !strings.Contains(string(got.Markdown(false)), "Untitled conversation") {
		t.Fatal(err)
	}
	d.Messages[0].Text = "edited"
	if _, err = d.Select("first", pick); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
}

// Inspect the produced PDF text objects as well as its header. A byte prefix
// alone cannot establish that wrapping, fonts or page breaks kept all prose.
func TestPDFPaginatedAndSearchable(t *testing.T) {
	d := Document{Title: "对话记录 / 文档校验", Messages: []Message{
		{"user", "起始内容\n\nEnglish title & a long URL " + strings.Repeat("a", 180)},
		{"assistant", "# 分析步骤\n\n```go\nfmt.Println(\"test\")\n```\n- 结果如下\n" + strings.Repeat("中英交替段落，需要完整换行。", 500) + "\n\n尾部内容 🙂"},
	}}
	pdf, err := d.PDF(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Contains(pdf, []byte("/ToUnicode")) || !bytes.Contains(pdf, []byte("/FontFile2")) || bytes.Count(pdf, []byte("/Type /Page\n")) < 2 || !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) {
		t.Fatal("incomplete or non-searchable PDF")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.PDF(ctx, false); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled export", err)
	}
}
