package remote

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestVisionPutsRejectOverLimitAndMismatchedFileClaims(t *testing.T) {
	for name, want := range map[string]string{"a.jpg": "image/jpeg", "b.gif": "image/gif", "c.webp": "image/webp", "d.bin": ""} {
		if got := visionMIME("application/binary", name); got != want {
			t.Errorf("MIME for %s: got %q, want %q", name, got, want)
		}
	}
	stage := NewStaging()
	var ids []string
	for index := range 9 {
		id := fmt.Sprintf("item%d", index)
		if err := stageAll(stage, id, "photo.png", "image/png", phonePNG); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := stageAll(stage, "wrong", "photo.jpg", "application/binary", phonePNG); err != nil {
		t.Fatal(err)
	}
	for _, batch := range [][]string{ids, {"wrong"}} {
		if _, err := preparePuts(stage, batch, func(preparedPuts) error {
			t.Error("invalid media allowed destination mutation")
			return nil
		}); err == nil {
			t.Error("invalid media batch was accepted")
		}
		if _, err := stage.Take(batch); err != nil {
			t.Fatalf("refused input no longer staged: %v", err)
		}
	}
	eng := testEngine(t)
	prepared := preparedPuts{files: []StagedBlob{{Name: "upload", Data: phonePNG}}}
	if _, err := prepared.materialize(eng, "missing"); err == nil {
		t.Fatal("created files for a missing thread")
	}
}

func TestVisionSelectionFailureKeepsThePreparedPuts(t *testing.T) {
	for _, op := range []string{OpStart, OpSend} {
		t.Run(op, func(t *testing.T) {
			eng := testEngine(t)
			stage := NewStaging()
			if err := stageAll(stage, "photo", "photo.png", "image/png", phonePNG); err != nil {
				t.Fatal(err)
			}
			req := Request{ID: "req", Op: op, Puts: []string{"photo"}, ProjectID: "missing", ThreadID: "missing", Reasoning: new(config.ReasoningHigh)}
			if reply := HandleWith(eng, config.RemoteConfig{}, stage, req, "relay", "client"); reply.OK {
				t.Fatal("missing project or thread accepted")
			}
			if _, err := stage.Take(req.Puts); err != nil {
				t.Fatalf("rejected destination consumed valid input: %v", err)
			}
		})
	}
}

func TestRejectedPhoneDestinationAndDeliveryKeepUploads(t *testing.T) {
	for _, item := range []struct {
		name, operation, mode, expected, text, code string
	}{
		{"send without selection", OpSend, "", "", "", "not_found"},
		{"steer without selection", OpSteer, "", "", "", "not_found"},
		{"queue without selection", OpDeliver, "queue", "", "", "not_found"},
		{"interrupt without selection", OpDeliver, "interrupt", "old", "", "not_found"},
		{"bad mode", OpDeliver, "unknown", "", "", "invalid_delivery"},
		{"queue targets a turn", OpDeliver, "queue", "old", "", "invalid_delivery"},
		{"steer without turn", OpDeliver, "steer", "", "", "invalid_delivery"},
		{"queue command", OpDeliver, "queue", "", "/plan", "invalid_delivery"},
		{"start image command", OpStart, "", "", "/image", "image_generation_text_only"},
		{"send image command", OpSend, "", "", "/image", "image_generation_text_only"},
	} {
		t.Run(item.name, func(t *testing.T) {
			eng := testEngine(t)
			thread, err := eng.CreateThread("Attachments", "", "")
			if err != nil {
				t.Fatal(err)
			}
			stage := NewStaging()
			if err := stageAll(stage, "photo", "photo.png", "image/png", phonePNG); err != nil {
				t.Fatal(err)
			}
			if err := stageAll(stage, "note", "note.txt", "text/plain", []byte("note")); err != nil {
				t.Fatal(err)
			}
			req := Request{ID: "reject", Op: item.operation, ThreadID: thread.ID, Puts: []string{"photo", "note"},
				DeliveryMode: item.mode, ExpectedTurn: item.expected, Text: item.text}
			if item.code == "not_found" {
				if err := eng.DeleteThread(thread.ID); err != nil {
					t.Fatal(err)
				}
			} else if item.operation == OpStart {
				req.ThreadID = ""
			} else if item.operation == OpDeliver {
				req.Model, req.ProviderID = "side", eng.Config().Models.Default
			}
			if reply := HandleWith(eng, config.RemoteConfig{}, stage, req, "relay", "client"); reply.OK || reply.Code != item.code {
				t.Errorf("reply ok=%v code=%s want %s", reply.OK, reply.Code, item.code)
			}
			if item.code == "invalid_delivery" {
				if row, err := eng.Store().GetThread(thread.ID); err != nil || row.Model != thread.Model {
					t.Errorf("refusal changed the model: %+v %v", row, err)
				}
				if files, err := eng.Store().ListAttachments(thread.ID); err != nil || len(files) != 0 {
					t.Errorf("refusal published %d files: %v", len(files), err)
				}
			}
			if blobs, err := stage.Take(req.Puts); err != nil || len(blobs) != 2 {
				t.Errorf("refusal lost uploads: %d, %v", len(blobs), err)
			}
		})
	}
}

func TestPhoneStartDoesNotSubmitPartialInputWhenAttachmentStorageFails(t *testing.T) {
	eng := testEngine(t)
	if err := eng.Store().DB().Exec("CREATE TRIGGER refuse_attachment BEFORE INSERT ON attachments BEGIN SELECT RAISE(ABORT, 'no metadata'); END").Error; err != nil {
		t.Fatal(err)
	}
	stage := NewStaging()
	if err := stageAll(stage, "photo", "photo.png", "image/png", phonePNG); err != nil {
		t.Fatal(err)
	}
	if err := stageAll(stage, "note", "note.txt", "text/plain", []byte("note")); err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "submit", Op: OpStart, Puts: []string{"photo", "note"}}
	if reply := HandleWith(eng, config.RemoteConfig{}, stage, req, "relay", "client"); reply.OK || reply.TurnID != "" {
		t.Fatalf("started without a required attachment: %s", reply.TurnID)
	}
	var turns int64
	if err := eng.Store().DB().Table("turns").Count(&turns).Error; err != nil || turns != 0 {
		t.Fatalf("turns after attachment storage failure: %d, %v", turns, err)
	}
}

func TestVisionValidationReservesOnlyTheNamedUploads(t *testing.T) {
	stage := NewStaging()
	for _, id := range []string{"photo", "note", "other"} {
		if err := stageAll(stage, id, id+".png", "image/png", phonePNG); err != nil {
			t.Fatal(err)
		}
	}
	blocked, release := make(chan struct{}), make(chan struct{})
	refusal := errors.New("invalid destination")
	done := make(chan error, 1)
	go func() {
		_, err := stage.takeChecked([]string{"photo", "note"}, func(blobs []StagedBlob) error {
			close(blocked)
			<-release
			return refusal
		})
		done <- err
	}()
	select {
	case <-blocked:
	case err := <-done:
		t.Fatalf("unexpected admission failure %v", err)
	}
	attempt := make(chan error, 1)
	go func() {
		if _, err := stage.Take([]string{"note"}); err == nil {
			attempt <- errors.New("claimed a reserved attachment")
			return
		}
		_, err := stage.Take([]string{"other"})
		attempt <- err
	}()
	select {
	case err := <-attempt:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(2 * time.Second):
		t.Error("validation blocked unrelated staging")
		close(release)
		<-done
		<-attempt
		return
	}
	close(release)
	if err := <-done; !errors.Is(err, refusal) {
		t.Fatalf("validation failure lost: %v", err)
	}
	if blobs, err := stage.Take([]string{"photo", "note"}); err != nil || len(blobs) != 2 || stage.bytes != 0 {
		t.Fatalf("reservation not released: %d entries, %d bytes, %v", len(blobs), stage.bytes, err)
	}
}
