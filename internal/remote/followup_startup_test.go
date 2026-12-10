package remote

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/backup"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestPhoneFollowupDeletionPreservesQueuedInputDuringRecovery(t *testing.T) {
	e, row := queuedPhoneFollowup(t)
	relay := newFollowupRelay(t, e)
	e.BeginRestore()
	drop := Request{ID: "drop", Op: OpFollowupDrop, ThreadID: row.ThreadID, FollowupID: row.ID}
	refused := relay.rpc(t, drop)
	if refused.OK || refused.Code != "restoring" {
		t.Errorf("restoring engine accepted a phone queue deletion: %+v", refused)
	}
	assertPhoneFollowupPresent(t, e, row)
	e.FinishRestore()
	drop.ID = "drop-after-recovery"
	got := relay.rpc(t, drop)
	if !got.OK || got.Followups == nil || len(*got.Followups) != 0 {
		t.Fatalf("ready engine did not accept the same deletion: %+v", got)
	}
}

func TestPhoneFollowupQueueSamplesAreOrderedAcrossWatchAndReply(t *testing.T) {
	e, row := queuedPhoneFollowup(t)
	relay := newFollowupRelay(t, e)
	watch := relay.rpc(t, Request{ID: "watch", Op: OpWatch, ThreadID: row.ThreadID})
	if !watch.OK || watch.Status == nil || watch.Status.Followups == nil ||
		len(*watch.Status.Followups) != 1 || (*watch.Status.Followups)[0].ID != row.ID ||
		watch.Status.FollowupSnapshot == nil {
		t.Fatalf("Watch did not publish the original queued row and its revision: %+v", watch)
	}
	ack := relay.rpc(t, Request{ID: "drop", Op: OpFollowupDrop, ThreadID: row.ThreadID, FollowupID: row.ID})
	if !ack.OK || ack.Followups == nil || len(*ack.Followups) != 0 || ack.FollowupSnapshot == nil {
		t.Fatalf("drop did not publish an explicit empty queue and its revision: %+v", ack)
	}
	old, fresh := watch.Status.FollowupSnapshot, ack.FollowupSnapshot
	if old.Epoch == "" || fresh.Epoch != old.Epoch || fresh.Seq <= old.Seq {
		t.Fatalf("queue snapshots cannot be ordered across transports: Watch=%+v, drop=%+v", old, fresh)
	}
}

func TestPhoneFollowupDeletionPreservesQueuedInputDuringBackup(t *testing.T) {
	e, row := queuedPhoneFollowup(t)
	db, err := e.Store().DB().DB()
	if err != nil {
		t.Fatal(err)
	}
	// Keep the private store's only connection until the real backup has
	// taken its mutation hold. A bypass reaches the query before it can use it.
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	queried := make(chan struct{}, 1)
	if err := e.Store().DB().Callback().Query().Before("gorm:query").Register("audit:queued_delete", func(*gorm.DB) {
		select {
		case queried <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatal(err)
	}
	backupDone := make(chan struct{})
	var backupErr error
	output := filepath.Join(t.TempDir(), "queue.zwai-backup")
	go func() {
		defer close(backupDone)
		_, backupErr = e.BackupData(t.Context(), backup.Options{Kind: backup.KindFull, Output: output})
	}()
	t.Cleanup(func() { <-backupDone })
	wait := time.NewTimer(5 * time.Second)
	defer wait.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for !e.BackupProgress().Running {
		select {
		case <-backupDone:
			t.Fatalf("backup exited before acquiring its hold: %v", backupErr)
		case <-wait.C:
			t.Fatal("backup did not acquire its hold")
		case <-tick.C:
		}
	}

	reply := make(chan Response, 1)
	go func() {
		reply <- Handle(e, config.RemoteConfig{}, Request{
			ID: "drop", Op: OpFollowupDrop, ThreadID: row.ThreadID, FollowupID: row.ID,
		}, "relay", "session")
	}()
	var got Response
	select {
	case got = <-reply:
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	case <-queried:
		t.Error("phone deletion queried recovery inputs during the backup hold")
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
		got = <-reply
	case <-wait.C:
		t.Fatal("phone deletion neither replied nor reached its database query")
	}
	<-backupDone
	if backupErr != nil {
		t.Fatal(backupErr)
	}
	if got.OK || got.Code != "backup_busy" {
		t.Errorf("phone deletion ignored the backup: %+v", got)
	}
	assertPhoneFollowupPresent(t, e, row)
}

func queuedPhoneFollowup(t *testing.T) (*engine.Engine, *store.Followup) {
	t.Helper()
	e := testEngine(t)
	thread, err := e.CreateThread("Queued input", "", "")
	if err != nil {
		t.Fatal(err)
	}
	row, err := e.Store().EnqueueFollowup(thread.ID, "Keep this queued message.")
	if err != nil {
		t.Fatal(err)
	}
	return e, row
}

func assertPhoneFollowupPresent(t *testing.T, e *engine.Engine, want *store.Followup) {
	t.Helper()
	row, err := e.Store().GetFollowup(want.ThreadID, want.ID)
	if err != nil || row.Text != want.Text || row.Seq != want.Seq {
		t.Fatalf("the queued input changed under a data hold: row=%+v, err=%v", row, err)
	}
}
