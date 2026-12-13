package engine

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestImageRecoveryRejectsUnreadableMediaAndMalformedIDs(t *testing.T) {
	engine := newTestEngineAt(t, t.TempDir())
	ref := store.ImageRef{ID: "../img_1", Width: 3, Height: 2, MIME: "image/png"}
	if _, _, err := engine.openGeneratedMedia("thread", ref); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("invalid reference: %v", err)
	}
	pixels := generatedPNG(t)
	if matchesGeneratedMedia(bytes.NewReader(pixels), int64(len(pixels)+1), ref) {
		t.Fatal("accepted a short legacy read")
	}
	ref.ID = "img_1"
	dir := engine.generatedImagesDir("thread")
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, pixels, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := engine.openGeneratedMedia("thread", ref); err == nil {
		t.Fatal("accepted a file in place of the media directory")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other"), pixels, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", filepath.Join(dir, ref.ID)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if file, _, err := engine.openGeneratedMedia("thread", ref); !errors.Is(err, store.ErrNotFound) {
		if file != nil {
			_ = file.Close()
		}
		t.Fatalf("accepted a symlink instead of the original file: %v", err)
	}
}

func TestRecoveryCannotConfirmAnImageWithoutItsOwnedMedia(t *testing.T) {
	for _, path := range []string{"command", "manager"} {
		for _, fault := range []string{"original", "legacy", "missing", "substitute", "truncated", "dimensions", "mime", "no-reference", "wrong-message", "wrong-call", "worker", "conflict"} {
			t.Run(path+"/"+fault, func(t *testing.T) {
				engine, thread := imageHTTPEngine(t, func(http.ResponseWriter, *http.Request) {
					t.Error("recovery repeated a gateway request")
				})
				turn := &store.Turn{ThreadID: thread.ID, ImageCommand: path == "command"}
				if err := engine.store.CreateTurn(turn); err != nil {
					t.Fatal(err)
				}
				callID := turn.ID
				if !turn.ImageCommand {
					callID = "pending-image"
					engine.record(store.Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID,
						Kind: swarm.NotifyToolCall.String(), ToolCallID: callID, Text: `generate_image({})`})
				}
				stage := imageStage(turn, callID, "running", "")
				if err := engine.recordImageEvent(t.Context(), stage); err != nil {
					t.Fatal(err)
				}
				pixels := generatedPNG(t)
				ref, err := engine.commitGeneratedImage(t.Context(), stage, provider.GeneratedImage{Data: pixels, Width: 3, Height: 2, MIME: "image/png"})
				if err != nil {
					t.Fatal(err)
				}
				filename := filepath.Join(engine.generatedImagesDir(thread.ID), ref.ID)
				switch fault {
				case "original":
				case "missing":
					if err := os.Remove(filename); err != nil {
						t.Fatal(err)
					}
				case "substitute":
					var replacement bytes.Buffer
					if err := png.Encode(&replacement, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filename, replacement.Bytes(), 0o600); err != nil {
						t.Fatal(err)
					}
				default:
					stage.Text, stage.MessageID = "completed", ref.ID
					legacy := store.ImageRef{ID: ref.ID, MIME: ref.MIME, Width: ref.Width, Height: ref.Height}
					stage.Images = []store.ImageRef{legacy}
					switch fault {
					case "truncated":
						if err := os.Truncate(filename, int64(len(pixels)-10)); err != nil {
							t.Fatal(err)
						}
					case "dimensions":
						stage.Images[0].Width++
					case "mime":
						stage.Images[0].MIME = "image/jpeg"
					case "no-reference":
						stage.Images = nil
					case "wrong-message":
						stage.MessageID = "img_dead"
					case "wrong-call":
						stage.ToolCallID = "foreign"
					case "worker":
						stage.AgentID = "worker"
					case "conflict":
						stage.Err = "image_generation_failed"
					}
					if err := engine.recordImageEvent(t.Context(), stage); err != nil {
						t.Fatal(err)
					}
				}
				if fault == "substitute" || fault == "truncated" || fault == "missing" {
					file, _, err := engine.OpenGeneratedImage(thread.ID, ref.ID)
					if file != nil {
						_ = file.Close()
					}
					if !errors.Is(err, store.ErrNotFound) {
						t.Errorf("altered content available for export: %v", err)
					}
				}
				wantSuccess := fault == "original" || fault == "legacy"
				if turn.ImageCommand {
					if count, err := engine.ResumeOrphanedTurns(); count != 0 || err != nil {
						t.Fatalf("resumed %d turns: %v", count, err)
					}
					want := store.TurnError
					if wantSuccess {
						want = store.TurnDone
					}
					if row, err := engine.store.GetTurn(turn.ID); err != nil || row.Status != want {
						t.Fatalf("recovered command want %s, got %+v: %v", want, row, err)
					}
					return
				}
				engine.closeOrphanedToolCalls(turn)
				results, err := engine.store.ListEventsOfKind(thread.ID, swarm.NotifyToolResult.String(), 0, 10)
				if err != nil || len(results) != 1 || results[0].ToolCallID != callID {
					t.Fatalf("tool receipts %+v: %v", results, err)
				}
				wantText, wantError := swarm.HandoffUnknownToolResult, errImageUnknown.Error()
				if wantSuccess {
					wantText, wantError = imageToolResult(nil), ""
				}
				if results[0].Text != wantText || results[0].Err != wantError {
					t.Fatalf("recovered tool %q, %q", results[0].Text, results[0].Err)
				}
			})
		}
	}
}
