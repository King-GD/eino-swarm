package engine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
)

func TestOCRCommandOnlySendsPixelsToOCR(t *testing.T) {
	pixels := generatedPNG(t)
	original := base64.StdEncoding.EncodeToString(pixels)
	var ocr, chat atomic.Int32
	var replay atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Model    string
			Tools    []any
			Messages []json.RawMessage
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Error(err)
			return
		}
		if req.Model == imageOCRModel {
			if len(req.Tools) > 0 || len(req.Messages) != 2 || !strings.Contains(string(body), "data:image/png;base64,"+original) {
				t.Error("incorrect OCR request")
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"ocr","choices":[{"index":0,"message":{"role":"assistant","content":"  token%d\nend"},"finish_reason":"stop"}]}`, ocr.Add(1))
			return
		}
		chat.Add(1)
		if strings.Contains(string(body), "token1") && strings.Contains(string(body), "token2") {
			replay.Store(true)
		}
		if req.Model != imageConversationModel || strings.Contains(string(body), original) || strings.Contains(string(body), "image_url") {
			t.Errorf("wrong chat model, missing text or image leak: %s", req.Model)
		}
		writeCheckedCompletion(w, body)
	}))
	defer srv.Close()
	e := imageInputAccount(t, srv.URL+"/v1", true)
	th, err := e.CreateThread("OCR command", accountCatalogID, "")
	if err != nil {
		t.Fatal(err)
	}
	img := ImageInput{MIME: "image/png", Data: pixels}
	turn, err := e.StartTurnInput(th.ID, UserInput{Text: "/ocr", Images: []ImageInput{img, img}})
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(t, e, turn.ID)
	if ocr.Load() != 2 || chat.Load() != 0 {
		t.Fatalf("ocr=%d chat=%d", ocr.Load(), chat.Load())
	}
	saved, _ := e.store.GetTurn(turn.ID)
	if saved.Final != "  token1\nend\n\n  token2\nend" {
		t.Fatalf("lost pages or whitespace %q", saved.Final)
	}
	if _, err := e.StartTurn(th.ID, "/ocr"); err == nil {
		t.Fatal("used an old image")
	}
	next, err := e.StartTurn(th.ID, "follow up")
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(t, e, next.ID)
	if ocr.Load() != 2 || chat.Load() == 0 || !replay.Load() {
		t.Fatal("wrong replay")
	}
}

func TestOCRCommandRetriesOnlyFailedStage(t *testing.T) {
	var ocr, chat atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Model string
			Tools []any
		}
		json.Unmarshal(body, &req)
		if req.Model == imageOCRModel {
			n := ocr.Add(1)
			if n == 2 {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"ocr","choices":[{"index":0,"message":{"role":"assistant","content":"page%d"},"finish_reason":"stop"}]}`, n)
			return
		}
		if req.Model != imageConversationModel || len(req.Tools) != 0 || strings.Contains(string(body), "image_url") || !strings.Contains(string(body), "page1") || !strings.Contains(string(body), "page3") || !strings.Contains(string(body), "action") {
			t.Error("processing lacks input or has tools/pixels")
		}
		if chat.Add(1) == 1 {
			w.WriteHeader(400)
			return
		}
		writeCheckedCompletion(w, body)
	}))
	defer srv.Close()
	e := imageInputAccount(t, srv.URL+"/v1", true)
	th, err := e.CreateThread("OCR retry", accountCatalogID, "")
	if err != nil {
		t.Fatal(err)
	}
	img := ImageInput{MIME: "image/png", Data: generatedPNG(t)}
	turn, err := e.StartTurnInput(th.ID, UserInput{Text: "／ocr action", Images: []ImageInput{img, img}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		failed := waitForTurn(t, e, turn.ID)
		if failed.Status != store.TurnError || chat.Load() != int32(i) || e.RetryableFailureID(th.ID, nil) != turn.ID {
			t.Fatalf("retry %d: %s %s", i, failed.Status, failed.Error)
		}
		if _, err = e.RetryFailedTurn(th.ID, turn.ID); err != nil {
			t.Fatal(err)
		}
	}
	waitTurn(t, e, turn.ID)
	rows, err := e.store.ListMessages(th.ID)
	if err != nil || len(rows) != 3 || rows[1].Source != store.MessageSourceOCRText || rows[2].Source != store.MessageSourceOCRResult ||
		strings.Count(rows[1].Content, "page1") != 1 || strings.Count(rows[1].Content, "page3") != 1 || strings.Contains(rows[2].Content, "page1") {
		t.Fatalf("expected one transcript and a separate result, got %d messages: %v", len(rows), err)
	}
	if ocr.Load() != 3 || chat.Load() != 2 {
		t.Fatalf("ocr=%d chat=%d", ocr.Load(), chat.Load())
	}
}

func TestOCRCommandLimitsAndStop(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"ocr","choices":[{"index":0,"message":{"role":"assistant","content":"  "},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	e := imageInputAccount(t, srv.URL+"/v1", true)
	th, err := e.CreateThread("limits", accountCatalogID, "")
	if err != nil {
		t.Fatal(err)
	}
	img := ImageInput{MIME: "image/png", Data: generatedPNG(t)}
	in := UserInput{Text: "/ocr", Images: []ImageInput{img, img}}
	for _, bad := range []UserInput{{Text: "/ocr", Images: make([]ImageInput, 9)}, {Text: "/ocr", Files: []string{"x"}}, {Text: "/ocr", Images: []ImageInput{{Data: []byte("invalid")}}}, {Text: "/ocr", Images: in.Images, RequirePlanning: true}, {Text: "/ocr", FromEventSeq: 1}} {
		if _, err := e.StartTurnInput(th.ID, bad); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	if _, err := e.DeliverComposerInput(th.ID, DeliveryQueue, "", "", in); err == nil {
		t.Fatal("OCR was queued")
	}
	if _, err := e.EnqueueFollowup(th.ID, in.Text); err == nil {
		t.Fatal("accepted text followup")
	}
	if err := e.SteerInput(th.ID, in); err == nil {
		t.Fatal("accepted steering")
	}
	turn, err := e.StartTurnInput(th.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("missing OCR request")
	}
	if _, err := e.runtimeFor(th.ID).retryOCR(turn); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if _, err := e.StartTurnInput(th.ID, in); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if err = e.Interrupt(th.ID); err != nil {
		t.Fatal(err)
	}
	unblock()
	if term := waitForTurn(t, e, turn.ID); term.Status != store.TurnCancelled || calls.Load() != 1 {
		t.Fatalf("%+v calls %d", term, calls.Load())
	}
	events, _ := e.store.ListEventsByTurn(th.ID, turn.ID)
	if _, err = e.peekRewind(th.ID, events[0].Seq); !errors.Is(err, ErrNotRewindable) {
		t.Fatal("OCR could be resent as ordinary media")
	}
	in.Images = slices.Repeat([]ImageInput{img}, 8)
	in.Text = "/ocr process"
	turn, err = e.StartTurnInput(th.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(t, e, turn.ID)
	if calls.Load() != 9 {
		t.Fatal("expected eight empty results and no chat", calls.Load())
	}
}

func TestOCRCommandAccessAndRecovery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request"); w.WriteHeader(403) }))
	defer srv.Close()
	e := imageInputAccount(t, srv.URL+"/v1", false)
	th, err := e.CreateThread("recovery", accountCatalogID, "")
	if err != nil {
		t.Fatal(err)
	}
	in := UserInput{Text: "/ocr", Images: []ImageInput{{MIME: "image/png", Data: generatedPNG(t)}}}
	if _, err = e.StartTurnInput(th.ID, in); !errors.Is(err, ErrOCRAccess) {
		t.Fatalf("access: %v", err)
	}
	for _, stopped := range []bool{true, false} {
		turn := &store.Turn{ThreadID: th.ID, ProviderID: th.ProviderID, OCRCommand: true, UserText: in.Text}
		if err = e.store.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		if stopped {
			e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUserStopRequested})
		}
		if n, err := e.ResumeOrphanedTurns(); err != nil || n != 0 {
			t.Fatalf("resumed %d: %v", n, err)
		}
		saved, _ := e.store.GetTurn(turn.ID)
		if stopped && saved.Status != store.TurnCancelled || !stopped && (saved.Status != store.TurnError || saved.Error != "ocr_unknown") {
			t.Fatalf("recovery: %+v", saved)
		}
	}
}

func TestOCRCommandStaleAdmissionAndIncompleteHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("stale request"); w.WriteHeader(400) }))
	defer srv.Close()
	base := srv.URL + "/v1"
	e := imageInputAccount(t, base, true)
	th, err := e.CreateThread("stale", accountCatalogID, "")
	if err != nil {
		t.Fatal(err)
	}
	in := UserInput{Text: "/ocr", Images: []ImageInput{{MIME: "image/png", Data: generatedPNG(t)}}}
	if _, err = e.StartTurnInput("deleted", in); err == nil {
		t.Fatal("missing thread accepted")
	}
	src := accountCatalog(t, base, imageConversationModel)
	src.SetModelPolicy(false, map[string]string{"conversation": imageConversationModel})
	cap := provider.RoleCapability{Supported: true, Available: true, Endpoints: []string{"chat_completions"}}
	src.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]provider.RoleCapability{"conversation": cap, "ocr": cap}})
	e.pool.SetAccountSource(src)
	if _, err = e.StartTurnInput(th.ID, in); !errors.Is(err, ErrOCRUnavailable) {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	turn := &store.Turn{ThreadID: th.ID, ProviderID: th.ProviderID, PlanModeAtStart: &th.PlanMode, OCRCommand: true, UserText: in.Text}
	if err = e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.retryOCR(turn); err == nil {
		t.Fatal("retry of running turn")
	}
	ctx := context.Background()
	if _, err = rt.extractPages(ctx, turn); !errors.Is(err, ErrOCRImages) {
		t.Fatal(err)
	}
	if err = rt.saveOCRText(ctx, turn, store.MessageSourceOCRText, "stale"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: in.Text, Images: []store.ImageRef{{ID: "missing"}}})
	if _, err = rt.extractPages(ctx, turn); !errors.Is(err, errOCRFailed) {
		t.Fatal(err)
	}
	e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindOCRPage, MessageID: "1/1", Text: "preserved"})
	if _, err = rt.extractPages(ctx, turn); !errors.Is(err, errOCRFailed) {
		t.Fatal(err)
	}
	if err = e.finishImageCommand(turn, store.TurnError, "ocr_unknown"); err != nil {
		t.Fatal(err)
	}
	if err = e.store.UpdateThread(th.ID, map[string]any{"plan_mode": true}); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.retryOCR(turn); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatal(err)
	}
	if err = e.store.UpdateThread(th.ID, map[string]any{"provider_id": "other"}); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.retryOCR(turn); !errors.Is(err, ErrOCRUnavailable) {
		t.Fatal(err)
	}
	if _, err = e.processOCR(ctx, &store.Turn{ProviderID: accountCatalogID, Model: "removed"}, "action", "text"); err == nil {
		t.Fatal("unexpected processing")
	}
}

func TestOCRRecognitionErrorPreservesKnownCauses(t *testing.T) {
	if !errors.Is(ocrRecognitionError(&provider.ResponsesIncompleteError{Reason: "max_output_tokens"}), errOCRIncomplete) ||
		!isModelRequestBlocked(ocrRecognitionError(&provider.ResponsesIncompleteError{Reason: provider.ResponsesContentFilter})) {
		t.Fatal("lost Responses terminal reason")
	}
	for status, code := range map[int]string{401: "ocr_access", 403: "ocr_access", 408: "ocr_timeout", 504: "ocr_timeout", 429: "ocr_busy", 503: "ocr_busy", 500: "ocr_failed"} {
		cause := &einoopenai.APIError{HTTPStatusCode: status}
		if got := ocrRecognitionError(fmt.Errorf("wrapped: %w", cause)).Error(); got != code {
			t.Errorf("%d: got %s, want %s", status, got, code)
		}
	}
	if ocrRecognitionError(context.DeadlineExceeded).Error() != "ocr_timeout" || !errors.Is(ocrRecognitionError(provider.ErrModelPolicy), ErrOCRAccess) {
		t.Fatal("lost failure reason")
	}
}
