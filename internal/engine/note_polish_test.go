package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func TestNotePolishRefusesTruncatedOrToolCallingModelStreams(t *testing.T) {
	part := schema.AssistantMessage(`{"edits":[]}`, nil)
	for _, reason := range []string{"length", "max_tokens", "content_filter", "stop"} {
		t.Run(reason, func(t *testing.T) {
			stream := schema.StreamReaderFromArray([]*schema.Message{nil, part, {ResponseMeta: &schema.ResponseMeta{FinishReason: reason}}})
			defer stream.Close()
			got, err := readNotePolishReply(stream, nil)
			if reason == "stop" {
				if got != part.Content || err != nil {
					t.Fatalf("complete stream = %q, %v", got, err)
				}
			} else if !errors.Is(err, ErrNotePolishInvalid) {
				t.Fatalf("incomplete stream = %q, %v", got, err)
			}
		})
	}
	stream := schema.StreamReaderFromArray([]*schema.Message{schema.AssistantMessage("", []schema.ToolCall{{ID: "unexpected"}})})
	defer stream.Close()
	if _, err := readNotePolishReply(stream, nil); !errors.Is(err, ErrNotePolishInvalid) {
		t.Fatalf("tool call was accepted: %v", err)
	}
	broken, writer := schema.Pipe[*schema.Message](1)
	defer broken.Close()
	writer.Send(nil, context.Canceled)
	writer.Close()
	if _, err := readNotePolishReply(broken, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("stream error did not reach the caller: %v", err)
	}
	exhausted, exhaustedWriter := schema.Pipe[*schema.Message](1)
	defer exhausted.Close()
	exhaustedWriter.Send(nil, swarm.ErrOutputBudget)
	exhaustedWriter.Close()
	if _, err := readNotePolishReply(exhausted, nil); !errors.Is(err, ErrNotePolishInvalid) {
		t.Fatalf("output budget should produce an invalid preview: %v", err)
	}
	if validNotePolishText("Readings below −3°C require investigation.", "Investigate readings below 3°C.") {
		t.Fatal("negative threshold lost its sign")
	}
}

func TestNotePolishUsesOnlyExistingProjectNotesAndKeepsTheOriginalRevision(t *testing.T) {
	const before = "Draft ≥ 20 pages: do not publish unless reviewed. Exception: private drafts."
	const after = "For drafts ≥ 20 pages, publish only after review. This rule does not apply to private drafts."
	const reason = "Clarifies which drafts require review before publication and identifies the exception."
	response, err := json.Marshal(map[string]any{"edits": []notePolishEdit{{Index: 1, Text: after, Reason: reason}}})
	if err != nil {
		t.Fatal(err)
	}
	e, fixture := newReviewProtocolEngine(t, func(int) (string, []reviewOperation) {
		return string(response), nil
	})
	project, _ := projectThread(t, e)
	mem := e.ProjectMemory(project.ID)
	if err := os.WriteFile(filepath.Join(mem.Dir(), memory.MemoryFile), []byte(before+"\n\n。"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, err := mem.Read()
	if err != nil {
		t.Fatal(err)
	}
	var phases []NotePolishPhase
	preview, err := e.PreviewNotePolishWatch(t.Context(), project.ID, snap.Rev, func(phase NotePolishPhase) {
		phases = append(phases, phase)
	})
	if err != nil || preview.Rev != snap.Rev || !reflect.DeepEqual(preview.Entries, []string{after, "。"}) || !reflect.DeepEqual(preview.Reasons, map[int]string{1: reason}) {
		t.Fatalf("preview: %+v, err: %v", preview, err)
	}
	if want := []NotePolishPhase{NotePolishReading, NotePolishWaiting, NotePolishGenerating, NotePolishValidating}; !reflect.DeepEqual(phases, want) {
		t.Fatalf("preview phases=%v, want %v", phases, want)
	}
	requests := fixture.snapshot()
	if len(requests) != 1 {
		t.Fatalf("preview used %d model calls", len(requests))
	}
	if input := reviewProtocolUserInput(t, requests[0]); !strings.Contains(input, before) || !strings.Contains(input, "。") ||
		strings.Contains(string(requests[0]), `"tools":[{`) || !strings.Contains(string(requests[0]), "exception, negation") ||
		!strings.Contains(string(requests[0]), "what situation or decision it addresses") || !strings.Contains(string(requests[0]), "reason (one short sentence") {
		t.Fatalf("incorrect source or tool authority: %s", requests[0])
	}
	afterPreview, err := mem.Read()
	if err != nil || !reflect.DeepEqual(afterPreview, snap) {
		t.Fatalf("preview changed durable state: %+v, err: %v", afterPreview, err)
	}
	// Another reviewer can commit while the user is comparing the two texts.
	newer, err := e.SaveProjectNotes(project.ID, snap.Rev, before+"\n\nA concurrent edit.", false)
	if err != nil {
		t.Fatal(err)
	}
	var conflict *memory.ConflictError
	if _, err := e.SaveProjectNotes(project.ID, preview.Rev, strings.Join(preview.Entries, "\n\n"), true); !errors.As(err, &conflict) || conflict.Current.Rev != newer.Rev {
		t.Fatalf("saving a stale preview should return the competing edit: %v", err)
	}
}

func TestNotePolishRejectsAmbiguousBatchesAndSkipsUnsafeRewrites(t *testing.T) {
	const before = "If score ≥ 3, do not call `publish` before review."
	snap := memory.Snapshot{Entries: []string{before, "。"}, Limit: 70}
	for name, raw := range map[string]string{
		"missing":         `{}`,
		"trailing":        `{"edits":[]}{}`,
		"unknown":         `{"edits":[],"remove":[1]}`,
		"duplicate field": `{"edits":[],"edits":[]}`,
		"duplicate":       `{"edits":[{"index":2,"text":"。"},{"index":2,"text":"。"}]}`,
		"out of range":    `{"edits":[{"index":0,"text":"New text"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			preview := NotePolishPreview{Entries: append([]string{}, snap.Entries...)}
			if err := applyNotePolishPreview(snap, &preview, raw); !errors.Is(err, ErrNotePolishInvalid) {
				t.Fatalf("accepted ambiguous proposal: %v", err)
			}
		})
	}
	for name, raw := range map[string]string{
		"wrong number":    "{\"edits\":[{\"index\":1,\"text\":\"If score ≥ 4, do not call `publish` before review.\"}]}",
		"wrong sign":      "{\"edits\":[{\"index\":1,\"text\":\"If score ≤ 3, do not call `publish` before review.\"}]}",
		"wrong code":      "{\"edits\":[{\"index\":1,\"text\":\"If score ≥ 3, do not call `delete` before review.\"}]}",
		"overflow":        "{\"edits\":[{\"index\":1,\"text\":\"If score ≥ 3, do not call `publish` before review. This phrase goes over the available budget.\"}]}",
		"legacy":          `{"edits":[{"index":2,"text":"A made up statement."}]}`,
		"blank":           `{"edits":[{"index":1,"text":" "}]}`,
		"split":           `{"edits":[{"index":1,"text":"If score ≥ 3, do not call before review.\n\nA second paragraph."}]}`,
		"trailing space":  `{"edits":[{"index":1,"text":"If score ≥ 3, do not call before review. \nMore text."}]}`,
		"carriage return": `{"edits":[{"index":1,"text":"If score ≥ 3,\r do not call before review."}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			preview := NotePolishPreview{Entries: append([]string{}, snap.Entries...)}
			if err := applyNotePolishPreview(snap, &preview, raw); err != nil || preview.Skipped != 1 || !reflect.DeepEqual(preview.Entries, snap.Entries) {
				t.Fatalf("unsafe rewrite did not retain its original: %+v, %v", preview, err)
			}
		})
	}
	preview := NotePolishPreview{Entries: append([]string{}, snap.Entries...)}
	if err := applyNotePolishPreview(snap, &preview, `{"edits":[]}`); err != nil || preview.Skipped != 0 || !reflect.DeepEqual(preview.Entries, snap.Entries) {
		t.Fatalf("empty preview failed or changed its source: %+v %v", preview, err)
	}
}

func TestNotePolishKeepsTheOriginalWhenWordingIsOnlyMarginallyDifferent(t *testing.T) {
	entries := []string{
		"复测速率看两次采样净增；换挡空白读数=0不计。",
		"断线工单：未确认恢复，勿关闭。",
		"打印异常：先核对纸张规格，再重试。特殊模板仍用原规格。",
		"内部草稿：归档必保留全文，禁外发。",
	}
	snap := memory.Snapshot{Entries: entries, Limit: 2200}
	preview := NotePolishPreview{Entries: append([]string{}, snap.Entries...)}
	const replacement = "归档内部草稿时，保留全文，并且不要向外发送。"
	const reason = "明确归档内部草稿时要保留什么，以及限制发送的范围。"
	proposal, err := json.Marshal(map[string]any{"edits": []notePolishEdit{
		{Index: 1, Text: "复测速率看两次采样净增。在换挡空白读数 = 0 不计。", Reason: "说明复测时哪些读数可以计入。"},
		{Index: 2, Text: "断线工单：未确认恢复， 勿关闭。", Reason: "点明关闭断线工单前需要确认恢复。"},
		{Index: 3, Text: "打印出现异常时，先检查纸张规格，再尝试打印。特殊模板仍沿用原有规格。"},
		{Index: 4, Text: replacement, Reason: reason},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := append([]string{}, snap.Entries...)
	want[3] = replacement
	if err := applyNotePolishPreview(snap, &preview, string(proposal)); err != nil || !reflect.DeepEqual(preview.Entries, want) ||
		preview.Unhelpful != 3 || preview.Skipped != 0 || !reflect.DeepEqual(preview.Reasons, map[int]string{4: reason}) {
		t.Fatalf("preview suggested inconsequential changes: %+v, error %v", preview, err)
	}
}

func TestNotePolishDoesNotUseAnEmptyOrDuplicatedRationale(t *testing.T) {
	const original = "发版备注：通过审核再发布。"
	const revised = "准备发布新版本时，先完成审核，再提交发布。"
	for _, reason := range []string{"", "。", original, revised, "第一行\n第二行", strings.Repeat("文", 161)} {
		if usefulNotePolish(original, revised, reason) {
			t.Fatalf("accepted unusable clarification %q", reason)
		}
	}
}

func TestNotePolishTreatsSeveralSmallUnicodeEditsAsCosmetic(t *testing.T) {
	for _, tc := range []struct {
		old, text string
		cosmetic  bool
	}{
		{"Review: submit approved notes.", "REVIEW — submit approved notes", true},
		{"选定方案先试跑再切换", "选定的方案先试跑后切换", true},
		{"复测数据", "在复测数据时", true},
		{"复测数据时", "复测数据", true},
		{"复测数据", "复测异常读数后再保存结果", false},
	} {
		if got := notePolishWithinEdits(notePolishLexicalRunes(tc.old), notePolishLexicalRunes(tc.text), 2); got != tc.cosmetic {
			t.Fatalf("cosmetic classification %q -> %q = %v, want %v", tc.old, tc.text, got, tc.cosmetic)
		}
	}
}

func TestNotePolishChecksCurrentProjectAndRevisionBeforeRequestingTheModel(t *testing.T) {
	e, fixture := newReviewProtocolEngine(t, func(int) (string, []reviewOperation) { return `{"edits":[]}`, nil })
	project, _ := projectThread(t, e)
	empty, err := e.ProjectMemory(project.ID).Read()
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.PreviewNotePolish(t.Context(), project.ID, empty.Rev)
	if err != nil || got.Entries == nil || len(got.Entries) != 0 || got.Rev != empty.Rev {
		t.Fatalf("empty note preview: %+v %v", got, err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := e.PreviewNotePolish(cancelled, project.ID, empty.Rev); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preview returned %v", err)
	}
	snap, err := e.SaveProjectNotes(project.ID, empty.Rev, "New project rule.", false)
	if err != nil {
		t.Fatal(err)
	}
	var conflict *memory.ConflictError
	if _, err := e.PreviewNotePolish(t.Context(), project.ID, empty.Rev); !errors.As(err, &conflict) || conflict.Current.Rev != snap.Rev {
		t.Fatalf("stale preview returned %v", err)
	}
	if err := e.cfg.Update(func(cfg *config.Config) error {
		cfg.Memory.Enabled = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PreviewNotePolish(t.Context(), project.ID, snap.Rev); !errors.Is(err, ErrNotePolishDisabled) {
		t.Fatalf("disabled preview returned %v", err)
	}
	if _, err := e.PreviewNotePolish(t.Context(), "pj_missing", snap.Rev); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown project returned %v", err)
	}
	if _, err := e.SaveProjectNotes("pj_missing", snap.Rev, "New text", false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("saving a removed project returned %v", err)
	}
	if calls := len(fixture.snapshot()); calls != 0 {
		t.Fatalf("ineligible previews made %d provider requests", calls)
	}
}

func TestNotePolishDiscardsPreviewWhenNotesChangeDuringModelRequest(t *testing.T) {
	var e *Engine
	var projectID, originalRev string
	e, _ = newReviewProtocolEngine(t, func(int) (string, []reviewOperation) {
		if _, err := e.SaveProjectNotes(projectID, originalRev, "Edited while a preview was running.", false); err != nil {
			t.Error(err)
		}
		return `{"edits":[{"index":1,"text":"Publish after confirmation."}]}`, nil
	})
	project, _ := projectThread(t, e)
	projectID = project.ID
	snap, err := e.SaveProjectNotes(project.ID, "", "Publishing requires confirmation.", false)
	if err != nil {
		t.Fatal(err)
	}
	originalRev = snap.Rev
	var conflict *memory.ConflictError
	if _, err := e.PreviewNotePolish(t.Context(), project.ID, originalRev); !errors.As(err, &conflict) ||
		conflict.Current.Text != "Edited while a preview was running." {
		t.Fatalf("returned a preview against obsolete source text: %v", err)
	}
}

func TestNotePolishRefusesMalformedModelProposalsAndUnavailableReviewModels(t *testing.T) {
	e, fixture := newReviewProtocolEngine(t, func(int) (string, []reviewOperation) {
		return `{"edits":[{"index":1,"text":}`, nil
	})
	project, thread := projectThread(t, e)
	snap, err := e.SaveProjectNotes(project.ID, "", "Only publish after review.", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.PreviewNotePolish(t.Context(), project.ID, snap.Rev); !errors.Is(err, ErrNotePolishInvalid) {
		t.Fatalf("malformed preview returned %v", err)
	}
	if err := e.store.UpdateThread(thread.ID, map[string]any{"provider_id": "removed-preview-provider", "model": "removed-model"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PreviewNotePolish(t.Context(), project.ID, snap.Rev); err == nil || errors.Is(err, ErrNotePolishInvalid) {
		t.Fatalf("unavailable provider returned %v", err)
	}
	if got := len(fixture.snapshot()); got != 1 {
		t.Fatalf("unavailable model caused another call to the old endpoint: %d", got)
	}
	readback, err := e.ProjectMemory(project.ID).Read()
	if err != nil || readback.Rev != snap.Rev {
		t.Fatalf("failed preview changed notes: %+v %v", readback, err)
	}
}

func TestNotePolishShowsSafeCandidatesWhenAFullNotebookGetsAMixedReply(t *testing.T) {
	const rejected = "仅当读数 ≥ 24 时开启设备。"
	const concise = "先核对电源，确认正确后启动设备。"
	const expanded = "按顺序完成两项工作：先核对电源，确认正确后再启动设备。"
	const other = "对内部草稿保持全文；不得公开。"
	const otherExpanded = "内部草稿需要保留全文，并且不能向外公开。"
	reply, err := json.Marshal(map[string]any{"edits": []notePolishEdit{
		{Index: 1, Text: "仅当读数 ≥ 20 时开启设备。"},
		{Index: 2, Text: expanded, Reason: "把启动设备前必须完成的电源核对写成明确顺序。"},
		{Index: 3, Text: otherExpanded, Reason: "说明归档对象是内部草稿，并保留对外发布的限制。"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e, fixture := newReviewProtocolEngine(t, func(int) (string, []reviewOperation) {
		return "\x60\x60\x60json\n" + string(reply) + "\n\x60\x60\x60", nil
	})
	project, _ := projectThread(t, e)
	room := e.ProjectMemory(project.ID).Limit() - len([]rune(strings.Join([]string{rejected, concise, other, ""}, "\n\n"))) - 5
	filler := strings.Repeat("留", room)
	source := strings.Join([]string{rejected, concise, other, filler}, "\n\n")
	before, err := e.SaveProjectNotes(project.ID, "", source, false)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := e.PreviewNotePolish(t.Context(), project.ID, before.Rev)
	if err != nil {
		t.Fatalf("fenced response with independent safe edits produced a broken preview: %v", err)
	}
	if preview.Skipped != 1 || !reflect.DeepEqual(preview.Entries, []string{rejected, expanded, otherExpanded, filler}) {
		t.Fatalf("preview lost a safe edit or changed a protected note: %+v", preview)
	}
	if _, err := e.SaveProjectNotes(project.ID, before.Rev, strings.Join(preview.Entries, "\n\n"), true); err == nil {
		t.Fatal("an over-budget selection was saved")
	}
	preview.Entries[1] = concise
	saved, err := e.SaveProjectNotes(project.ID, before.Rev, strings.Join(preview.Entries, "\n\n"), true)
	if err != nil || saved.Chars != saved.Limit || !reflect.DeepEqual(saved.Entries, []string{rejected, concise, otherExpanded, filler}) {
		t.Fatalf("a selected subset that fits should save and retain every unselected note: %v", err)
	}
	if got := len(fixture.snapshot()); got != 1 {
		t.Fatalf("expected one model call, got %d", got)
	}
	var wire struct {
		MaxTokens int `json:"max_tokens"`
	}
	if err := json.Unmarshal(fixture.snapshot()[0], &wire); err != nil || wire.MaxTokens != notePolishMaxTokens {
		t.Fatalf("short preview inherited the task's token cap: %+v %v", wire, err)
	}
}
