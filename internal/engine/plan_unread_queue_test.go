package engine

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"net/http"
	"os"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// No mode change: the late request still gets the next turn. A string in a
// steering message is prose and must not be reinterpreted as a new command.
func TestUnreadPlanningSteerStaysAheadOfOrdinaryWaitingWork(t *testing.T) {
	e, wire := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, r scheduleCompletionRequest) {
		writeContextFlowReply(w, r.Stream, map[string]any{"content": "Review complete."}, "stop")
	})
	th, err := e.CreateThread("Ordering", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	leave := holdTurn(t, e, th.ID)
	first := e.Status(th.ID).TurnID
	leave()
	pending, err := e.Store().EnqueueFollowup(th.ID, "Other records")
	if err != nil {
		t.Fatal(err)
	}
	const text = "/plan a literal line"
	if err := e.runtimeFor(th.ID).queuePlanningSteer(first, text, nil); err != nil {
		t.Fatal(err)
	}
	turns := waitForTurnCount(t, e, th.ID, 3)
	waitForTurn(t, e, turns[2].ID)
	if turns[1].UserText != text || turns[2].UserText != pending.Text {
		t.Fatal("unread message lost its place or became a command")
	}
	requests := wire.snapshot()
	if len(requests) != 2 {
		t.Fatalf("manager calls: %d", len(requests))
	}
	for _, r := range requests {
		if !requestHasTool(r, ToolProposePlan) || requestHasTool(r, "write") {
			t.Fatal("wrong tools")
		}
	}
	if rows, err := e.ListFollowups(th.ID); err != nil || len(rows) != 0 {
		t.Fatalf("extra requests: %+v %v", rows, err)
	}
}

// A row left waiting after a mode change must use independent bytes. The
// original steer is still part of the transcript when the human drops it.
func TestUnreadPlanningSteerDoesNotLoseAnImageOrClaimTheOriginal(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Picture review", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	legacy := &store.Turn{ThreadID: th.ID}
	if !rt.steerNeedsPlanning(legacy) {
		t.Fatal("legacy planning rights widened")
	}
	leave := holdTurn(t, e, th.ID)
	origin := e.Status(th.ID).TurnID
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	pic, err := NewImageInput("example.png", "image/png", data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := e.DeliverComposerInput(th.ID, DeliverySteer, origin, "", UserInput{Images: []ImageInput{pic}})
	if err != nil || receipt.SteerSeq == 0 {
		t.Fatalf("send: %+v %v", receipt, err)
	}
	events, err := e.Store().ListEvents(th.ID, receipt.SteerSeq-1, 1)
	if err != nil || len(events) != 1 || len(events[0].Images) != 1 {
		t.Fatalf("original: %v %v", events, err)
	}
	original := events[0].Images[0].ID
	pending := rt.reg.TakePendingSteerMessages()
	leave()
	if err := e.SetPlanMode(th.ID, false); err != nil {
		t.Fatal(err)
	}
	if rt.steerNeedsPlanning(legacy) {
		t.Fatal("legacy ordinary mode lost")
	}
	if !rt.runLateSteerMessages(store.TurnDone, pending, origin) {
		t.Fatal("missing picture")
	}
	rows, err := e.ListFollowups(th.ID)
	if err != nil || len(rows) != 1 || len(rows[0].Images) != 1 || rows[0].Text != "" || rows[0].ExecutionAllowed {
		t.Fatalf("wanted image-only planning entry: %+v %v", rows, err)
	}
	id := rows[0].Images[0].ID
	if id == original {
		t.Fatal("queue took original image")
	}
	check := func(id string) {
		t.Helper()
		raw, mime, err := e.ReadInputImage(th.ID, id)
		if err != nil || mime != "image/png" || !bytes.Equal(raw, data.Bytes()) {
			t.Fatalf("image changed: %s %v", mime, err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil || img.Bounds().Dx() != 3 || img.Bounds().Dy() != 2 {
			t.Fatal("bad dimensions", err)
		}
	}
	check(id)
	restored, err := e.followupInput(&rows[0])
	if err != nil || len(restored.Images) != 1 || !bytes.Equal(restored.Images[0].Data, data.Bytes()) || restored.Images[0].MIME != pic.MIME {
		t.Fatal("lost visual input", err)
	}
	if err := e.DeleteFollowup(th.ID, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.ReadInputImage(th.ID, id); err == nil {
		t.Fatal("dropped copy still present")
	}
	check(original)
}

func TestUnreadPlanningSteerCannotInventAuthorityOnFailure(t *testing.T) {
	e := newTestEngine(t)
	missing := e.runtimeFor("missing")
	if !missing.steerNeedsPlanning(&store.Turn{}) {
		t.Fatal("unavailable scope became execution")
	}
	th, err := e.CreateThread("Storage refusal", "", "")
	if err != nil {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	ordinary := false
	if rt.steerNeedsPlanning(&store.Turn{PlanModeAtStart: &ordinary}) {
		t.Fatal("ordinary turn lost")
	}
	e.mu.Lock()
	e.backupRunning = true
	e.mu.Unlock()
	err = rt.queuePlanningSteer("prior", "pending", nil)
	e.mu.Lock()
	e.backupRunning = false
	e.mu.Unlock()
	if !errors.Is(err, ErrBackupBusy) {
		t.Fatalf("unexpected refusal: %v", err)
	}
	if err := rt.queuePlanningSteer("prior", "", []ImageInput{{Data: []byte("bad")}}); err == nil {
		t.Fatal("invalid pixels accepted")
	}
	if err := e.Store().DB().Exec("DROP TABLE followups").Error; err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	picture, err := NewImageInput("preview.png", "image/png", data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.queuePlanningSteer("prior", "pending", []ImageInput{picture}); err == nil {
		t.Fatal("store failure ignored")
	}
	if !rt.runLateSteerMessages(store.TurnDone, []*schema.Message{schema.UserMessage("pending")}, "prior") {
		t.Fatal("attempted other work after failure")
	}
	files, err := os.ReadDir(e.cfg.ThreadInputsDir(th.ID))
	if err != nil || len(files) != 0 {
		t.Fatalf("private copies leaked: %v %v", files, err)
	}
	if rows, err := e.Store().ListTurns(th.ID); err != nil || len(rows) != 0 {
		t.Fatalf("unsafe fallback: %+v %v", rows, err)
	}
}
