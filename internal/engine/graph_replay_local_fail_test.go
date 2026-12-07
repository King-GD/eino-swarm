package engine

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// A stopped replay must not keep writing, and a receipt that no longer matches
// must not be treated as already connected. Either failure would leave the
// next click with a graph that can never finish repairing itself.
func TestLocalReplayStopsWhenTheRunIsCancelledOrTheReceiptChanged(t *testing.T) {
	e, job, receipt := localReplayFixture(t)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	job.GraphClear = true
	if _, err := newRuntime(e, job.ThreadID).replayGraphLocally(cancelled, job); err == nil {
		t.Fatal("cancelled clear continued")
	}
	job.GraphClear = false
	if _, err := newRuntime(e, job.ThreadID).replayGraphLocally(cancelled, job); err == nil {
		t.Fatal("cancelled anchor lookup continued")
	}
	before, err := e.ReadThreadGraph(context.Background(), job.ThreadID, store.GraphQuery{All: true, Limit: -1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newRuntime(e, job.ThreadID).replayLocalReceipts(cancelled, job, ""); err == nil || before.Revision != 0 {
		t.Fatalf("cancelled page wrote revision %d: %v", before.Revision, err)
	}

	occupyReplayKey(t, e, job, receipt.Key(job.ThreadID))
	if _, err := newRuntime(e, job.ThreadID).replayGraphLocally(context.Background(), job); !errors.Is(err, graph.ErrConflict) {
		t.Fatalf("changed pair receipt err=%v", err)
	}
}

func TestLocalReplayStopsWhenTheConnectivityReceiptCannotBeStored(t *testing.T) {
	e, job, _ := localReplayFixture(t)
	cause := errors.New("connectivity receipt cannot be stored")
	var revisions atomic.Int32
	if err := e.store.DB().Callback().Create().Before("gorm:create").Register("test:replay-join-receipt", func(tx *gorm.DB) {
		if tx.Statement.Table == "graph_revisions" && revisions.Add(1) == 2 {
			_ = tx.AddError(cause)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.DB().Callback().Create().Remove("test:replay-join-receipt") })
	if _, err := newRuntime(e, job.ThreadID).replayLocalReceipts(context.Background(), job, ""); !errors.Is(err, cause) {
		t.Fatalf("connectivity receipt err=%v", err)
	}
}

func TestLocalReplayStopsWhenAPageCannotBeRead(t *testing.T) {
	e, job, _ := localReplayFixture(t)
	cause := errors.New("replay page is unreadable")
	// The receipt prefix is a bound argument, so the statement text only shows
	// the request_key predicate.
	failGraphRaw(t, e, "test:replay-page", cause, func(tx *gorm.DB) bool {
		return strings.Contains(tx.Statement.SQL.String(), "request_key")
	})
	_, err := newRuntime(e, job.ThreadID).replayLocalReceipts(context.Background(), job, "")
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "read graph replay receipts") {
		t.Fatalf("page read err=%v", err)
	}
}

func TestLocalReplayStopsWhenTheAnchorCannotBeReread(t *testing.T) {
	e, job, _ := localReplayFixture(t)
	cause := errors.New("anchor reread failed")
	failGraphQuery(t, e, "test:replay-anchor", cause, func(tx *gorm.DB) bool {
		_, ok := tx.Statement.Dest.(*store.GraphSubject)
		return ok
	})
	_, err := newRuntime(e, job.ThreadID).replayLocalReceipts(context.Background(), job, "")
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "earliest graph subject") {
		t.Fatalf("anchor reread err=%v", err)
	}
}

func TestLocalReplayStopsWhenTheAnchorIdentityCannotBeRead(t *testing.T) {
	e, job, _ := localReplayFixture(t)
	cause := errors.New("anchor identity is unreadable")
	var wroteRevision atomic.Bool
	if err := e.store.DB().Callback().Create().After("gorm:create").Register("test:replay-revision", func(tx *gorm.DB) {
		if tx.Statement.Table == "graph_revisions" {
			wroteRevision.Store(true)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.DB().Callback().Create().Remove("test:replay-revision") })
	// Identity lookup is a raw scan. It happens after the pair receipt commits
	// and before the task link is stored.
	failGraphRaw(t, e, "test:replay-identity", cause, func(tx *gorm.DB) bool {
		return wroteRevision.Load() && tx.Statement.Table == "graph_subject_keys"
	})
	_, err := newRuntime(e, job.ThreadID).replayLocalReceipts(context.Background(), job, "sj_existing")
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "graph subject identity") {
		t.Fatalf("identity read err=%v", err)
	}
}

func TestLocalReplayObservesCancellationAfterTheLastPage(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	th, err := e.CreateThread("Empty local replay", "", "")
	if err != nil {
		t.Fatal(err)
	}
	job := &store.Turn{ThreadID: th.ID, GraphTools: true, GraphReplay: true, GraphReplayMode: graphReplayLocal}
	if err := e.store.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := e.store.DB().Callback().Row().After("gorm:row").Register("test:cancel-after-replay-page", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "request_key") {
			cancel()
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.DB().Callback().Row().Remove("test:cancel-after-replay-page") })
	if _, err := newRuntime(e, th.ID).replayLocalReceipts(ctx, job, "sj_unused"); !errors.Is(err, context.Canceled) {
		t.Fatalf("final cancellation err=%v", err)
	}
}

func TestReplayAnchorIdentityFollowsTheStoredSubject(t *testing.T) {
	e, job, receipt := localReplayFixture(t)
	batch := localGraphBatch(receipt)
	batch.Evidence = []graph.Evidence{{ThreadID: job.ThreadID, TurnID: receipt.TurnID, Seq: receipt.Seq}}
	if _, _, err := e.applyReplayBatch(context.Background(), store.GraphCaller{
		ThreadID: job.ThreadID, TurnID: job.ID, ReceiptKey: receipt.Key(job.ThreadID),
	}, batch); err != nil {
		t.Fatal(err)
	}
	page := batch.Subjects[0]
	same, err := e.sameReplayAnchor(context.Background(), job.ThreadID, "", page)
	if err != nil || same {
		t.Fatalf("empty anchor = %v %v", same, err)
	}
	if same, err = e.sameReplayAnchor(context.Background(), job.ThreadID, "sj_other", graph.SubjectInput{Kind: "company"}); err != nil || same {
		t.Fatalf("unused kind = %v %v", same, err)
	}
	id, err := e.store.GraphSubjectID(context.Background(), job.ThreadID, page.Kind, page.Kind, page.Attrs[page.Kind].(string))
	if err != nil || id == "" {
		t.Fatalf("stored page id=%q err=%v", id, err)
	}
	if same, err = e.sameReplayAnchor(context.Background(), job.ThreadID, id, page); err != nil || !same {
		t.Fatalf("stored anchor = %v %v", same, err)
	}
	if same, err = e.sameReplayAnchor(context.Background(), job.ThreadID, "sj_other", page); err != nil || same {
		t.Fatalf("different anchor = %v %v", same, err)
	}
	missing := graph.SubjectInput{Kind: "url", Attrs: map[string]any{"url": "https://missing.example/a"}}
	if same, err = e.sameReplayAnchor(context.Background(), job.ThreadID, id, missing); err != nil || same {
		t.Fatalf("unknown page = %v %v", same, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = e.sameReplayAnchor(cancelled, job.ThreadID, id, page); err == nil {
		t.Fatal("cancelled identity lookup succeeded")
	}
	if _, err = e.localJoinBatch(cancelled, job.ThreadID, localGraphBatch(receipt), id); err == nil {
		t.Fatal("cancelled join lookup succeeded")
	}
}

func localReplayFixture(t *testing.T) (*Engine, *store.Turn, store.GraphReplayReceipt) {
	t.Helper()
	e := newTestEngineAt(t, t.TempDir())
	th, err := e.CreateThread("Local replay failure", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const call = `web_fetch({"url":"https://alpha.example/a"})`
	const result = "Fetched alpha."
	source := saveGraphReplaySource(t, e, th.ID, "Fetch a page", store.TurnDone)
	ev := replayFixtureReceipt(t, e, source, call, result)
	job := &store.Turn{ThreadID: th.ID, GraphTools: true, GraphReplay: true, GraphReplayMode: graphReplayLocal}
	if err := e.store.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	return e, job, store.GraphReplayReceipt{ID: ev.ID, TurnID: source.ID, Seq: ev.Seq, CallText: call, Text: result}
}

func occupyReplayKey(t *testing.T, e *Engine, job *store.Turn, key string) {
	t.Helper()
	batch := graph.Batch{Todos: []graph.TodoInput{{Title: "Hold this receipt"}}}
	hash, err := store.HashGraphBatch(batch)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.ApplyGraph(context.Background(), store.GraphCaller{
		ThreadID: job.ThreadID, TurnID: job.ID, ReceiptKey: key, ReceiptHash: hash,
	}, batch); err != nil {
		t.Fatal(err)
	}
}

func failGraphQuery(t *testing.T, e *Engine, name string, cause error, match func(*gorm.DB) bool) {
	t.Helper()
	if err := e.store.DB().Callback().Query().Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if match(tx) {
			_ = tx.AddError(cause)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.DB().Callback().Query().Remove(name) })
}

func failGraphRaw(t *testing.T, e *Engine, name string, cause error, match func(*gorm.DB) bool) {
	t.Helper()
	if err := e.store.DB().Callback().Row().Before("gorm:row").Register(name, func(tx *gorm.DB) {
		if match(tx) {
			_ = tx.AddError(cause)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.DB().Callback().Row().Remove(name) })
}
