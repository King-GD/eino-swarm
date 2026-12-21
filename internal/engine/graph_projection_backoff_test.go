package engine

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestProjectionTimeoutDefersRepeatedNotifications(t *testing.T) {
	e, turn := newPendingGraphLocalFixture(t)
	calls := 0
	if err := e.store.DB().Callback().Row().Before("gorm:row").Register("test:cooldown", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "WITH receipt_pairs") {
			calls++
			_ = tx.AddError(context.DeadlineExceeded)
		}
	}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		e.drainGraphLocalProjection(t.Context())
	}
	if calls != 3 {
		t.Fatalf("restarted exhausted page %d times", calls)
	}
	got, err := e.store.GetTurn(turn.ID)
	if err != nil || !got.GraphLocalPending || got.Status != store.TurnDone {
		t.Fatalf("lost pending source: %v", err)
	}
}

func TestProjectionTimeoutRetriesAndCapsDelay(t *testing.T) {
	now := time.Now()
	var retry projectionRetry
	for _, seconds := range []int{15, 30, 60, 120, 240, 300, 300} {
		retry = retry.later(now, 7)
		if retry.generation != 7 || retry.at.Sub(now) != time.Duration(seconds)*time.Second {
			t.Fatalf("retry = %+v", retry)
		}
	}
	e, turn := newPendingGraphLocalFixture(t)
	retry.generation = e.graphLocalDataGeneration()
	retry.at = time.Now().Add(250 * time.Millisecond)
	e.graphLocal.retries = map[string]projectionRetry{turn.ID: retry}
	e.scheduleGraphLocalProjection()
	if view := waitForGraphLocalProjection(t, e, turn); view.Revision != 1 || time.Now().Before(retry.at) {
		t.Fatalf("unexpected replay at %v, revision %d", time.Now(), view.Revision)
	}
	e.graphLocal.stop()
}

func TestProjectionTimeoutWakeSkipsDeferredWorkAndStops(t *testing.T) {
	e, turn := newPendingGraphLocalFixture(t)
	e.graphLocal.retries = map[string]projectionRetry{turn.ID: {generation: e.graphLocalDataGeneration(), at: time.Now().Add(time.Minute)}}
	scanned := make(chan struct{})
	var scans atomic.Int32
	if err := e.store.DB().Callback().Row().Before("gorm:row").Register("test:retry-wait", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "JOIN events terminal") && scans.Add(1) == 2 {
			close(scanned)
		}
	}); err != nil {
		t.Fatal(err)
	}
	e.scheduleGraphLocalProjection()
	waitProjectionSignal(t, scanned)
	other := &store.Turn{ThreadID: turn.ThreadID, GraphTools: true, GraphLocalPending: true}
	if err := e.store.CreateTurn(other); err != nil {
		t.Fatal(err)
	}
	replayFixtureEvent(t, e, other, store.Event{Kind: "done", Text: "Recorded"})
	if err := e.store.FinishTurn(other.ID, store.TurnDone, "Recorded", ""); err != nil {
		t.Fatal(err)
	}
	e.scheduleGraphLocalProjection()
	waitForGraphLocalProjection(t, e, other)
	assertGraphLocalProjectionPending(t, e, turn)
	done := make(chan struct{})
	go func() { e.graphLocal.stop(); close(done) }()
	waitProjectionSignal(t, done)
}

func TestProjectionTimeoutCannotDelayRestoredWork(t *testing.T) {
	e, turn := newPendingGraphLocalFixture(t)
	e.graphLocal.retries = map[string]projectionRetry{turn.ID: {generation: e.graphLocalDataGeneration() + 1, at: time.Now().Add(time.Hour)}}
	if next := e.drainGraphLocalProjection(t.Context()); !next.IsZero() || len(e.graphLocal.retries) != 0 {
		t.Fatal("stale retry survived store replacement")
	}
	waitForGraphLocalProjection(t, e, turn)
}
