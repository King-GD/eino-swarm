package memory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLongTermKnowledgePreservesCompleteTextIndependentlyOfPromptLimits(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, 8)
	empty, err := store.Knowledge()
	if err != nil || empty.Text != "" || empty.Rev == "" {
		t.Fatalf("first open: %+v %v", empty, err)
	}
	text := "发布前核对 17 项，不可跳过例外。\n除非用户明确取消。\n\nOther rule."
	current, err := store.SaveKnowledge(empty.Rev, text)
	if err != nil || current.Text != text {
		t.Fatal(err)
	}
	if saved, err := New(dir, 8).Knowledge(); err != nil || saved != current {
		t.Fatal("reopen lost data")
	}
	if _, err := store.SaveKnowledge(empty.Rev, ""); !errors.Is(err, ErrConflict) {
		t.Fatal("stale save replaced knowledge")
	}
	if saved, err := store.SaveKnowledge(current.Rev, text); err != nil || saved != current {
		t.Fatal("unchanged save was not idempotent")
	}
	if _, err := store.SaveKnowledge(current.Rev, strings.Repeat("x", MaxKnowledgeBytes+1)); !errors.Is(err, ErrKnowledgeFormat) {
		t.Fatal("oversized write")
	}
	path := filepath.Join(dir, KnowledgeFile)
	if err := os.WriteFile(path, []byte{255}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Knowledge(); !errors.Is(err, ErrKnowledgeFormat) {
		t.Fatal("invalid UTF-8")
	}
	if _, err := store.SaveKnowledge(current.Rev, ""); !errors.Is(err, ErrKnowledgeFormat) {
		t.Fatal("an unreadable revision authorized a write")
	}
}

func TestKnowledgeNeverReadsOutsideMemoryOrOverwritesAnUnrelatedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KnowledgeFile)
	other := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(other, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path+".tmp"); err != nil {
		t.Skip(err)
	}
	store := New(dir, 8)
	saved, err := store.SaveKnowledge(noteFingerprint(""), "text ")
	if err != nil || saved.Rev == noteFingerprint("text") {
		t.Fatalf("save lost trailing space: %v", err)
	}
	if body, err := os.ReadFile(other); err != nil || string(body) != "private" {
		t.Fatal("save followed a temporary symlink")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Knowledge(); err == nil {
		t.Fatal("external link was readable")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Knowledge(); err == nil {
		t.Fatal("directory appeared to be empty text")
	}
}

func TestRecallKeepsWholeConditionsAndDoesNotRankByUsage(t *testing.T) {
	skills := []SkillInfo{{Name: "alpha", Views: 900}, {Name: "zulu", Description: "发布流程"}}
	doc := Knowledge{Text: "发布前必须检查 17 项，除非已取消。\n不允许缺失。\n\nUnrelated."}
	ranked, context := RelevantContext("发布流程", skills, 1, doc, []RecallRecord{{Source: "other", Text: "Out of scope"}}, 400)
	if ranked[0].Name != "zulu" || skills[0].Name != "alpha" || !strings.Contains(context, "17 项，除非已取消。\\n不允许缺失。") ||
		strings.Contains(context, "Unrelated") || strings.Contains(context, "Out of scope") {
		t.Fatalf("recall=%q skills=%v", context, ranked)
	}
	if _, short := RelevantContext("发布", nil, 1, doc, nil, utf8.RuneCountInString(context)-1); short != "" {
		t.Fatal("truncated a condition to fit")
	}
	if unchanged, text := RelevantContext("?!", skills, 1, doc, nil, 100); unchanged[0].Name != "alpha" || text != "" {
		t.Fatal("empty query reordered fallback")
	}
	if alphabet, _ := RelevantContext("ALPHA", ranked, 1, doc, nil, 100); alphabet[0].Name != "alpha" {
		t.Fatal("case-insensitive name match lost")
	}
	preserved, _ := RelevantContext("发布", append([]SkillInfo{{Name: "first"}}, skills...), 2, doc, nil, 300)
	if preserved[0].Name != "first" || preserved[1].Name != "zulu" {
		t.Fatal("a newly discovered procedure displaced the protected prefix")
	}
}
