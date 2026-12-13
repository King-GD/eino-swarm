package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestBackupAndRestoreRespectFinishingTurns(t *testing.T) {
	h, thread := idleWorkHarness(t)
	h.srv.Client().Timeout = 15 * time.Second
	before := filepath.Join(t.TempDir(), "before.zwai-backup")
	h.json(http.MethodPost, "/api/backup", map[string]any{"kind": "full", "output": before}, http.StatusOK)

	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var terminalInserted, held atomic.Bool
	db := h.app.Store.DB()
	if err := db.Callback().Create().After("gorm:create").Register(t.Name(), func(tx *gorm.DB) {
		event, ok := tx.Statement.Dest.(*store.Event)
		if ok && event.ThreadID == thread && event.AgentID == swarm.DefaultManagerID && event.Kind == "done" && tx.Error == nil {
			terminalInserted.Store(true)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Before("gorm:query").Register(t.Name(), func(tx *gorm.DB) {
		_, singleTurn := tx.Statement.Dest.(*store.Turn)
		if tx.Statement.Table == "turns" && singleTurn && terminalInserted.Load() && held.CompareAndSwap(false, true) {
			// FinishTurn reads the row before taking its write connection.
			close(entered)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	result := h.json(http.MethodPost, "/api/threads/"+thread+"/turns", map[string]any{"text": "Inspect the recorded work."}, http.StatusAccepted)
	turnID := result["turn"].(map[string]any)["id"].(string)
	awaitIdleWorkBoundary(t, entered)
	turn, err := h.app.Store.GetTurn(turnID)
	if err != nil || turn.Status != store.TurnRunning || len(h.app.Engine.Running()) != 0 || h.app.Engine.ActiveWork() == 0 {
		t.Fatalf("fixture did not stop at the released turn's terminal write: turn=%+v error=%v", turn, err)
	}

	full := filepath.Join(t.TempDir(), "full.zwai-backup")
	busy := h.json(http.MethodPost, "/api/backup", map[string]any{"kind": "full", "output": full}, http.StatusConflict)
	assertBackupFinishingThread(t, busy, "active", thread)
	if busy["code"] != "backup_busy" || busy["skippable"] != true {
		t.Fatalf("finishing turn did not offer backup omission: %v", busy)
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Fatalf("refused backup left an archive: %v", err)
	}
	restore := h.json(http.MethodPost, "/api/backup/restore", map[string]any{
		"path": before, "confirm": true, "replace": true,
	}, http.StatusConflict)
	assertBackupFinishingThread(t, restore, "active", thread)
	if restore["code"] != "backup_busy" || restore["skippable"] == true {
		t.Fatalf("restore offered to delete a finishing turn: %v", restore)
	}
	if generation, err := h.app.Engine.DataGeneration(); err != nil || generation != 0 {
		t.Fatalf("refused restore changed generation: %d, %v", generation, err)
	}

	skipped := filepath.Join(t.TempDir(), "skipped.zwai-backup")
	manifest := h.json(http.MethodPost, "/api/backup", map[string]any{
		"kind": "full", "output": skipped, "skip_active": true,
	}, http.StatusOK)
	assertBackupFinishingThread(t, manifest, "omitted_threads", thread)
	counts, _ := manifest["counts"].(map[string]any)
	if counts["turns"] != float64(0) {
		t.Fatalf("archive retained the omitted conversation's turn: %v", counts)
	}
	preview := h.json(http.MethodPost, "/api/backup/preview", map[string]any{"path": skipped}, http.StatusOK)
	assertBackupFinishingThread(t, preview["manifest"].(map[string]any), "omitted_threads", thread)

	unblock()
	turnAfter := h.waitTurnDone(thread)
	if turnAfter.ID != turnID || turnAfter.Status != store.TurnDone || turnAfter.Final == "" {
		t.Fatalf("the same source turn did not finish after backup: %+v", turnAfter)
	}
	// The row can become visible shortly before the finish gate is released.
	deadline := time.Now().Add(10 * time.Second)
	for h.app.Engine.ActiveWork() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if h.app.Engine.ActiveWork() != 0 {
		t.Fatal("terminal persistence did not release its ownership")
	}
	h.json(http.MethodPost, "/api/backup", map[string]any{"kind": "full", "output": full}, http.StatusOK)
	h.json(http.MethodPost, "/api/backup/restore", map[string]any{"path": full, "confirm": true, "replace": true}, http.StatusOK)
	if restored, err := h.app.Store.GetTurn(turnID); err != nil || restored.Status != store.TurnDone || restored.Final != turnAfter.Final {
		t.Fatalf("backup after finalization did not preserve the result: %+v, %v", restored, err)
	}
}

func assertBackupFinishingThread(t *testing.T, response map[string]any, field, thread string) {
	t.Helper()
	items, _ := response[field].([]any)
	if len(items) != 1 {
		t.Fatalf("expected the finishing conversation in %s: %v", field, response)
	}
	item, _ := items[0].(map[string]any)
	if item["id"] != thread || item["reason"] != "running" {
		t.Fatalf("wrong owner or reason for finishing turn: %v", item)
	}
}
