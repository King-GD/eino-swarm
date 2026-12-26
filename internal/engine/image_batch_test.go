package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestManagerDistinctImages(t *testing.T) {
	const count = 4
	var pixels [count][]byte
	for i := range pixels {
		img := image.NewRGBA(image.Rect(0, 0, 3, 2))
		img.Set(1, 1, color.RGBA{R: byte(i), A: 255})
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		pixels[i] = buf.Bytes()
	}
	var requests [count]atomic.Int32
	var models atomic.Int32
	e, th := imageHTTPEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/images/generations") {
			var input struct {
				Prompt string
				N      int
			}
			var index int
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				return
			}
			if _, err := fmt.Sscanf(input.Prompt, "pattern %d", &index); err != nil || index < 0 || index >= count || input.N != 1 {
				t.Errorf("unexpected request %+v", input)
				return
			}
			requests[index].Add(1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(pixels[index]))
			return
		}
		var req scheduleCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if len(req.Messages) > 0 && replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
			return
		}
		round := models.Add(1)
		if round <= 2 {
			var calls []any
			// Multiple calls in a single response and a later call in the same turn.
			start, end := 0, count-1
			if round == 2 {
				start, end = count-1, count
			}
			for i := start; i < end; i++ {
				calls = append(calls, map[string]any{"index": len(calls), "id": fmt.Sprintf("draw-%d", i), "type": "function",
					"function": map[string]any{"name": generateImageToolName, "arguments": fmt.Sprintf(`{"prompt":"pattern %d"}`, i)}})
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": calls}, "tool_calls")
			return
		}
		saved := map[string]bool{}
		for _, m := range req.Messages {
			if m.Role == "tool" && modelJSONReceiptBody(t, m.Content) == imageToolResult(nil) {
				saved[m.ToolCallID] = true
			}
		}
		if len(saved) != count {
			t.Errorf("only %d successful receipts: %v", len(saved), saved)
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Finished."}, "stop")
	})
	turn, err := e.StartTurn(th.ID, "Make separate images of the requested patterns.")
	if err != nil {
		t.Fatal(err)
	}
	if row := waitForTurn(t, e, turn.ID); row.Status != store.TurnDone {
		t.Fatalf("turn: %+v", row)
	}
	events, err := e.Replay(th.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	stages := map[string][]string{}
	ids := map[string]bool{}
	for _, ev := range events {
		if ev.Kind != KindImageGeneration || ev.TurnID != turn.ID {
			continue
		}
		stages[ev.ToolCallID] = append(stages[ev.ToolCallID], ev.Text)
		if ev.Text != "completed" {
			continue
		}
		var i int
		if _, err := fmt.Sscanf(ev.ToolCallID, "draw-%d", &i); err != nil || i < 0 || i >= count || len(ev.Images) != 1 {
			t.Fatalf("bad receipt %+v", ev)
		}
		ref := ev.Images[0]
		if ids[ref.ID] || ref.Width != 3 || ref.Height != 2 || ref.MIME != "image/png" {
			t.Fatalf("bad ref %+v", ref)
		}
		ids[ref.ID] = true
		file, mime, err := e.OpenGeneratedImage(th.ID, ref.ID)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(file)
		file.Close()
		if err != nil || mime != ref.MIME || !bytes.Equal(got, pixels[i]) {
			t.Fatalf("wrong bytes for %s", ev.ToolCallID)
		}
	}
	for i := range requests {
		if requests[i].Load() != 1 || strings.Join(stages[fmt.Sprintf("draw-%d", i)], ",") != "running,completed" {
			t.Errorf("image %d requests=%d stages=%v", i, requests[i].Load(), stages)
		}
	}
}

func TestImageBatchRecovery(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop=%t", stop), func(t *testing.T) {
			e, th := imageHTTPEngine(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected POST") })
			turn := &store.Turn{ThreadID: th.ID}
			if err := e.store.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"saved", "pending", "other", "denied"} {
				if err := e.recordImageEvent(t.Context(), imageStage(turn, id, "running", "")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := e.commitGeneratedImage(t.Context(), imageStage(turn, "saved", "running", ""), provider.GeneratedImage{Data: generatedPNG(t), Width: 3, Height: 2, MIME: "image/png"}); err != nil {
				t.Fatal(err)
			}
			if err := e.recordImageEvent(t.Context(), imageStage(turn, "denied", "failed", "image_generation_access_denied")); err != nil {
				t.Fatal(err)
			}
			snapshot, err := e.readRestoreSnapshot(t.Context(), th.ID)
			if err != nil {
				t.Fatal(err)
			}
			input := snapshot
			if stop {
				input = nil
			}
			if settled, err := e.restoreImageGeneration(t.Context(), turn, stop, input); settled || err != nil {
				t.Fatalf("unexpected manager settlement %t %v", settled, err)
			}
			call := orphanedToolCall{AgentID: "manager", ToolCallID: "saved", Text: `generate_image({})`}
			if result, code, handled := e.orphanedImageToolResult(turn, call, snapshot.events); !handled || code != "" || result != imageToolResult(nil) {
				t.Errorf("lost completed receipt %q %q", result, code)
			}
			events, err := e.store.ListEventsByTurn(th.ID, turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			statuses := map[string]string{}
			for _, ev := range events {
				statuses[ev.ToolCallID] = ev.Text
			}
			want := "unknown"
			if stop {
				want = "cancelled"
			}
			if len(events) != 8 || statuses["saved"] != "completed" || statuses["denied"] != "failed" || statuses["pending"] != want || statuses["other"] != want {
				t.Fatalf("restored %v", statuses)
			}
		})
	}
}

func TestImageBatchAdmissionAndLateCompletion(t *testing.T) {
	e, th := imageHTTPEngine(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected image POST") })
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	reg := swarm.NewRegistry()
	defer reg.Close()
	idle := make(chan struct{})
	_, cancel := context.WithCancel(t.Context())
	defer cancel()
	if !rt.occupy(reg, cancel, turn.ID, idle) {
		t.Fatal("runtime occupied")
	}
	defer rt.release(cancel, idle, turn.ID)
	ctx := t.Context()
	if _, err := rt.generateImage(ctx, turn, th.ProviderID, "invalid", " "); !errors.Is(err, ErrImagePrompt) {
		t.Fatal(err)
	}
	for i := range maxImageAttempts {
		id := fmt.Sprint(i)
		if err := rt.claimImageGeneration(ctx, turn, id, "design "+id); err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.claimImageGeneration(ctx, turn, "0", "new"); !errors.Is(err, errImageAlreadyAttempted) {
		t.Fatal(err)
	}
	if _, err := rt.generateImage(ctx, turn, th.ProviderID, "duplicate", "  design 0 "); !errors.Is(err, errImageAlreadyAttempted) {
		t.Fatal(err)
	}
	if err := rt.claimImageGeneration(ctx, turn, "extra", "new"); !errors.Is(err, errImageLimit) || imageErrorCode(err) != errImageLimit.Error() {
		t.Fatal(err)
	}
	if _, err := rt.finishImageGeneration(ctx, turn, "0", provider.GeneratedImage{}, context.DeadlineExceeded); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := rt.settleLiveImage(&store.Turn{ID: "foreign"}, true); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := rt.settleLiveImage(turn, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rt.finishImageGeneration(ctx, turn, "1", provider.GeneratedImage{Data: generatedPNG(t), Width: 3, Height: 2, MIME: "image/png"}, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	events, err := e.store.ListEventsByTurn(th.ID, turn.ID)
	if err != nil || len(events) != 2*maxImageAttempts {
		t.Fatalf("events=%d err=%v", len(events), err)
	}
	for _, ev := range events[maxImageAttempts:] {
		if (ev.ToolCallID == "0" && ev.Text != "failed") || (ev.ToolCallID != "0" && ev.Text != "cancelled") {
			t.Errorf("wrong stage %+v", ev)
		}
	}
	rt.release(cancel, idle, turn.ID)
	other := make(chan struct{})
	if !rt.occupy(reg, cancel, turn.ID, other) {
		t.Fatal("could not resume")
	}
	defer rt.release(cancel, other, turn.ID)
	if err := rt.claimImageGeneration(ctx, turn, "new", "new"); !errors.Is(err, errImageAlreadyAttempted) {
		t.Fatalf("resume allowed another attempt: %v", err)
	}
}
