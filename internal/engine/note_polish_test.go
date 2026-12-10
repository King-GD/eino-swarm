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
			got, err := readNotePolishReply(stream)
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
	if _, err := readNotePolishReply(stream); !errors.Is(err, ErrNotePolishInvalid) {
		t.Fatalf("tool call was accepted: %v", err)
	}
	broken, writer := schema.Pipe[*schema.Message](1)
	defer broken.Close()
	writer.Send(nil, context.Canceled)
	writer.Close()
	if _, err := readNotePolishReply(broken); !errors.Is(err, context.Canceled) {
		t.Fatalf("stream error did not reach the caller: %v", err)
	}
	if validNotePolishText("Readings below −3°C require investigation.", "Investigate readings below 3°C.") {
		t.Fatal("negative threshold lost its sign")
	}
}

func TestNotePolishUsesOnlyExistingProjectNotesAndKeepsTheOriginalRevision(t *testing.T) {
	const before = "Draft ≥ 20 pages: do not publish unless reviewed. Exception: private drafts."
	const after = "For drafts ≥ 20 pages, publish only after review. This rule does not apply to private drafts."
	response, err := json.Marshal(map[string]any{"edits": []notePolishEdit{{Index: 1, Text: after}}})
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
	preview, err := e.PreviewNotePolish(t.Context(), project.ID, snap.Rev)
	if err != nil || preview.Rev != snap.Rev || !reflect.DeepEqual(preview.Entries, []string{after, "。"}) {
		t.Fatalf("preview: %+v, err: %v", preview, err)
	}
	requests := fixture.snapshot()
	if len(requests) != 1 {
		t.Fatalf("preview used %d model calls", len(requests))
	}
	if input := reviewProtocolUserInput(t, requests[0]); !strings.Contains(input, before) || !strings.Contains(input, "。") ||
		strings.Contains(string(requests[0]), `"tools":[{`) || !strings.Contains(string(requests[0]), "exception, negation") {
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

func TestNotePolishRejectsUnusableEditsWithoutChangingNotes(t *testing.T) {
	const before = "If score ≥ 3, do not call `publish` before review."
	snap := memory.Snapshot{Entries: []string{before, "。"}, Limit: 70}
	for name, raw := range map[string]string{
		"missing":         `{}`,
		"trailing":        `{"edits":[]}{}`,
		"unknown":         `{"edits":[],"remove":[1]}`,
		"duplicate":       `{"edits":[{"index":2,"text":"。"},{"index":2,"text":"。"}]}`,
		"out of range":    `{"edits":[{"index":0,"text":"New text"}]}`,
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
			if err := applyNotePolishPreview(snap, append([]string{}, snap.Entries...), raw); !errors.Is(err, ErrNotePolishInvalid) {
				t.Fatalf("accepted unusable edit: %v", err)
			}
			if snap.Entries[0] != before || snap.Entries[1] != "。" {
				t.Fatalf("preview mutated the source slice: %v", snap.Entries)
			}
		})
	}
	entries := append([]string{}, snap.Entries...)
	if err := applyNotePolishPreview(snap, entries, `{"edits":[]}`); err != nil || !reflect.DeepEqual(entries, snap.Entries) {
		t.Fatalf("empty preview failed or changed its source: %v %v", entries, err)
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
		return `{"edits":[{"index":1,"text":""}]}`, nil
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
