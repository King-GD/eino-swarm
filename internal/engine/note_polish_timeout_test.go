package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestNotePolishDeadlineAlsoCoversWaitingToReadTheProject(t *testing.T) {
	e, fixture := newReviewProtocolEngine(t, func(int) (string, []reviewOperation) {
		t.Error("a preview waiting for the project must not call the model")
		return `{"edits":[]}`, nil
	})
	project, _ := projectThread(t, e)
	before, err := e.SaveProjectNotes(project.ID, "", "Only publish reviewed work.", false)
	if err != nil {
		t.Fatal(err)
	}
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	var phases []NotePolishPhase
	preview, err := e.previewNotePolishWithTimeout(t.Context(), project.ID, before.Rev, 100*time.Millisecond, func(phase NotePolishPhase) {
		phases = append(phases, phase)
	})
	if !errors.Is(err, ErrNotePolishTimeout) || preview.Rev != "" || !reflect.DeepEqual(phases, []NotePolishPhase{NotePolishReading}) {
		t.Fatalf("blocked snapshot returned %+v, %v, phases %v", preview, err, phases)
	}
	if got := len(fixture.snapshot()); got != 0 {
		t.Fatalf("timed-out preview called model %d times", got)
	}
}

func TestNotePolishDoesNotInheritAShortOrdinaryTaskBudget(t *testing.T) {
	e, _ := newReviewProtocolEngine(t, func(int) (string, []reviewOperation) {
		time.Sleep(1100 * time.Millisecond)
		return `{"edits":[]}`, nil
	})
	if err := e.cfg.Update(func(cfg *config.Config) error {
		cfg.Swarm.AgentTimeoutSeconds = 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	project, _ := projectThread(t, e)
	before, err := e.SaveProjectNotes(project.ID, "", "Only publish reviewed work.", false)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := e.PreviewNotePolish(t.Context(), project.ID, before.Rev)
	if err != nil || preview.Rev != before.Rev {
		t.Fatalf("the ordinary-task timeout cut off the preview: %+v, %v", preview, err)
	}
	if got := e.cfg.SwarmSnapshot().AgentTimeout(); got != time.Second {
		t.Fatalf("preparing a note preview changed the ordinary-task timeout to %s", got)
	}
}

func TestNotePolishDeadlineCancelsOnlyItsOwnProviderRequest(t *testing.T) {
	ordinaryStarted := make(chan struct{}, 1)
	releaseOrdinary := make(chan struct{})
	previewCanceled := make(chan struct{}, 1)
	var previewChunks atomic.Int32
	releaseFixture := make(chan struct{})
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct{ Role, Content string }
			Stream   bool
			Tools    []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
			t.Errorf("invalid model request: %v", err)
			http.Error(w, "invalid test request", http.StatusBadRequest)
			return
		}
		system := request.Messages[0].Content
		if replyNoScheduleClaimsFixture(t, w, system, request.Stream, len(request.Tools)) {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(system, "Rewrite project notes") {
			writeNotePolishTestChunk(w, map[string]any{"role": "assistant", "content": `{"edits":`}, "")
			ticker := time.NewTicker(40 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-r.Context().Done():
					previewCanceled <- struct{}{}
					return
				case <-releaseFixture:
					return
				case <-ticker.C:
					writeNotePolishTestChunk(w, map[string]any{"reasoning_content": "Continuing review."}, "")
					previewChunks.Add(1)
				}
			}
		}
		ordinaryStarted <- struct{}{}
		select {
		case <-r.Context().Done():
			t.Error("the ordinary turn's provider request was cancelled")
			return
		case <-releaseFixture:
			return
		case <-releaseOrdinary:
		}
		writeNotePolishTestChunk(w, map[string]any{"role": "assistant", "content": "Ordinary task finished."}, "stop")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(endpoint.Close)
	e := newReviewProtocolEndpointEngine(t, endpoint.URL)
	// Closing the fixture must run before engine and HTTP cleanup if a test
	// assertion stops us while the ordinary model request is still waiting.
	t.Cleanup(func() { close(releaseFixture) })
	if err := e.cfg.Update(func(cfg *config.Config) error {
		cfg.Memory.AutoReview = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	project, thread := projectThread(t, e)
	before, err := e.SaveProjectNotes(project.ID, "", "Only publish reviewed work.", false)
	if err != nil {
		t.Fatal(err)
	}
	ordinary, err := e.StartTurn(thread.ID, "Run the ordinary task.")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ordinaryStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("ordinary task did not reach the model")
	}
	var phases []NotePolishPhase
	preview, err := e.previewNotePolishWithTimeout(t.Context(), project.ID, before.Rev, 750*time.Millisecond, func(phase NotePolishPhase) {
		phases = append(phases, phase)
	})
	if !errors.Is(err, ErrNotePolishTimeout) || preview.Rev != "" {
		t.Fatalf("unfinished stream returned %+v, %v", preview, err)
	}
	if got := previewChunks.Load(); got < 2 {
		t.Fatalf("the preview did not keep receiving model data before its deadline: %d chunks", got)
	}
	if want := []NotePolishPhase{NotePolishReading, NotePolishWaiting, NotePolishGenerating}; !reflect.DeepEqual(phases, want) {
		t.Fatalf("unfinished stream phases=%v, want %v", phases, want)
	}
	select {
	case <-previewCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("timed-out preview left its provider request open")
	}
	close(releaseOrdinary)
	if got := waitForTurn(t, e, ordinary.ID); got.Status != store.TurnDone {
		t.Fatalf("ordinary task did not finish: %+v", got)
	}
	after, err := e.ProjectMemory(project.ID).Read()
	if err != nil || after.Rev != before.Rev || after.Text != before.Text {
		t.Fatalf("timeout altered existing notes: %+v, %v", after, err)
	}
}

func writeNotePolishTestChunk(w http.ResponseWriter, delta map[string]any, finishReason string) {
	chunk := map[string]any{
		"id": "preview-timeout-fixture", "object": "chat.completion.chunk",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finishReason}},
	}
	body, _ := json.Marshal(chunk)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", body)
	w.(http.Flusher).Flush()
}
