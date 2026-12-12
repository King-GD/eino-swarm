package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestNewTurnRecordsItsFileWithoutAnEnrichmentRequest(t *testing.T) {
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		switch step {
		case 1:
			panelAdmissionCall(w, req, "write-artifact", "write", `{"file_path":"../results/report.txt","content":"Measurements\n"}`)
		case 2:
			writeContextFlowReply(w, req.Stream, map[string]any{"content": "I saved the measurements."}, "stop")
		default:
			t.Error("automatic local projection made a model request")
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	})
	thread, err := e.CreateThread("Current receipt", "", "")
	if err != nil {
		t.Fatal(err)
	}
	old := saveGraphReplaySource(t, e, thread.ID, "An earlier task", store.TurnDone)
	replayFixtureReceipt(t, e, old, `write({"file_path":"previous.txt"})`, "Updated file /workspace/previous.txt (1 bytes)")
	replayFixtureEvent(t, e, old, store.Event{Kind: "done", Text: "Recorded"})
	turn, err := e.StartTurn(thread.ID, "Save the measurements in a report.")
	if err != nil {
		t.Fatal(err)
	}
	if summary := waitForTurn(t, e, turn.ID); summary.Status != store.TurnDone || summary.Final != "I saved the measurements." {
		t.Fatalf("ordinary answer did not finish: %+v", summary)
	}
	view := waitForGraphLocalProjection(t, e, turn)
	if len(view.Subjects) != 1 || len(view.Todos) != 0 || filepath.Base(view.Subjects[0].Name) != "report.txt" || len(view.Subjects[0].Evidence) != 1 || view.Subjects[0].Evidence[0].TurnID != turn.ID {
		t.Fatalf("automatic records must come only from the new durable receipt: %+v", view)
	}
	if calls := len(requests.snapshot()); calls != 2 {
		t.Fatalf("made %d provider requests, want the one tool call and final response", calls)
	}
	job, err := e.ExtractGraph(thread.ID, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if finished := waitForTurn(t, e, job.ID); finished.Status != store.TurnDone {
		t.Fatalf("explicit replay failed: %s", finished.Error)
	}
	replayed, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true})
	if err != nil || len(replayed.Subjects) != 2 || replayed.Revision != view.Revision+1 {
		t.Fatalf("explicit replay should only add the historical receipt: %+v err=%v", replayed, err)
	}
}

func TestEngineReadinessResumesThePendingLocalGraphProjection(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, _ scheduleCompletionRequest) {
		t.Error("local recovery made a model request")
		http.Error(w, "unexpected request", http.StatusBadRequest)
	})
	thread, err := e.CreateThread("Interrupted graph work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	e.BeginRestore()
	turn := &store.Turn{ThreadID: thread.ID, GraphTools: true, GraphLocalPending: true}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	replayFixtureReceipt(t, e, turn, `write({"file_path":"report.txt"})`, "Updated file /workspace/report.txt (1 bytes)")
	replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: "Recorded"})
	if err := e.store.FinishTurn(turn.ID, store.TurnDone, "Recorded", ""); err != nil {
		t.Fatal(err)
	}
	e.scheduleGraphLocalProjection()
	e.FinishRestore()
	view := waitForGraphLocalProjection(t, e, turn)
	if len(view.Subjects) != 1 || len(requests.snapshot()) != 0 {
		t.Fatalf("persisted work was lost after startup: %+v", view)
	}
}

func TestAutomaticGraphProjectionResumesAfterAPageTimesOut(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Large projection", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, GraphTools: true, GraphLocalPending: true}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	const receipts = graphLocalProjectionPageSize + 1
	for i := range receipts {
		id := fmt.Sprint(i)
		replayFixtureEvent(t, e, turn, store.Event{Kind: "tool_call", ToolCallID: id, Text: `write({})`})
		replayFixtureEvent(t, e, turn, store.Event{Kind: "tool_result", ToolCallID: id,
			Text: fmt.Sprintf("Updated file /workspace/record-%d.txt (1 bytes)", i)})
	}
	replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: "Recorded"})
	if err := e.store.FinishTurn(turn.ID, store.TurnDone, "Recorded", ""); err != nil {
		t.Fatal(err)
	}
	var queryCount atomic.Int32
	if err := e.store.DB().Callback().Row().Before("gorm:row").Register("test:local-projection-page-timeout", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "WITH receipt_pairs") && queryCount.Add(1) == 2 {
			<-tx.Statement.Context.Done()
		}
	}); err != nil {
		t.Fatal(err)
	}
	e.scheduleGraphLocalProjection()
	view := waitForGraphLocalProjection(t, e, turn)
	if queryCount.Load() != 3 || len(view.Subjects) != receipts || view.Revision != receipts {
		t.Fatalf("expected one resumed page without reapplying committed receipts: pages=%d view=%+v", queryCount.Load(), view)
	}
}

func TestAutomaticGraphWritesHonorDeadlineWhileForegroundOwnsTheirLocks(t *testing.T) {
	e := newTestEngine(t)
	for name, held := range map[string]*sync.Mutex{"settings": &e.configUpdateMu, "transcript": &e.recordMu} {
		t.Run(name, func(t *testing.T) {
			held.Lock()
			defer held.Unlock()
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				unlock, err := e.lockGraphLocalWrite(ctx, "turn")
				if unlock != nil {
					unlock()
				}
				result <- err
			}()
			select {
			case err := <-result:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected cancellation while foreground holds the lock, got %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("foreground lock blocked the automatic graph write beyond its deadline")
			}
		})
	}
}

func TestAutomaticGraphProjectionCoalescesWakeupsAndJoinsOnShutdown(t *testing.T) {
	e, turn := newPendingGraphLocalFixture(t)
	first, again, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	if err := e.store.DB().Callback().Row().Before("gorm:row").Register("test:pending-graph-scan", func(tx *gorm.DB) {
		if !strings.Contains(tx.Statement.SQL.String(), "JOIN events terminal") {
			return
		}
		switch calls.Add(1) {
		case 1:
			close(first)
			select {
			case <-release:
			case <-tx.Statement.Context.Done():
			}
			_ = tx.AddError(errors.New("pending receipts temporarily unavailable"))
		case 2:
			close(again)
			<-tx.Statement.Context.Done()
			_ = tx.AddError(tx.Statement.Context.Err())
		}
	}); err != nil {
		t.Fatal(err)
	}
	e.scheduleGraphLocalProjection()
	waitProjectionSignal(t, first)
	e.scheduleGraphLocalProjection()
	close(release)
	waitProjectionSignal(t, again)
	stopped := make(chan struct{})
	go func() {
		e.Shutdown()
		close(stopped)
	}()
	waitProjectionSignal(t, stopped)
	e.scheduleGraphLocalProjection()
	if e.graphLocal.done != nil || calls.Load() != 2 {
		t.Fatalf("shutdown left a worker or started a third scan: calls=%d", calls.Load())
	}
	assertGraphLocalProjectionPending(t, e, turn)
}

func TestAutomaticGraphProjectionRefusesAnUnavailableOrSupersededStore(t *testing.T) {
	e, turn := newPendingGraphLocalFixture(t)
	source := store.GraphLocalSource{ThreadID: turn.ThreadID, TurnID: turn.ID, TurnSeq: turn.Seq}
	generation := e.graphLocalDataGeneration()
	if err := e.cfg.Update(func(c *config.Config) error { c.Swarm.Graph = false; return nil }); err != nil {
		t.Fatal(err)
	}
	e.scheduleGraphLocalProjection()
	if e.graphLocal.done != nil {
		t.Fatal("graph settings allowed an automatic launch")
	}
	if err := e.projectGraphLocalSource(t.Context(), source, generation); !errors.Is(err, ErrGraphDisabled) {
		t.Fatalf("disabled graph did not refuse queued work: %v", err)
	}
	if _, err := e.lockGraphLocalWrite(t.Context(), turn.ID); !errors.Is(err, ErrGraphDisabled) {
		t.Fatalf("disabled graph did not refuse the commit lock: %v", err)
	}
	if err := e.cfg.Update(func(c *config.Config) error { c.Swarm.Graph = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := e.projectGraphLocalSource(t.Context(), source, generation+1); !errors.Is(err, ErrBackupBusy) {
		t.Fatalf("a stale data generation reached the store: %v", err)
	}
	e.BeginRestore()
	if err := e.projectGraphLocalSource(t.Context(), source, generation); !errors.Is(err, ErrRestoring) {
		t.Fatalf("startup recovery did not retain ownership: %v", err)
	}
	e.drainGraphLocalProjection(t.Context())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := e.projectGraphLocalSource(ctx, source, generation); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled source tried to load its receipt page: %v", err)
	}
	assertGraphLocalProjectionPending(t, e, turn)
}

func TestAutomaticGraphProjectionLeavesFailedWritesRetryable(t *testing.T) {
	e, turn := newPendingGraphLocalFixture(t)
	var createAttempts atomic.Int32
	if err := e.store.DB().Callback().Create().Before("gorm:create").Register("test:local-graph-revision", func(tx *gorm.DB) {
		if tx.Statement.Table == "graph_revisions" && createAttempts.Add(1) == 1 {
			_ = tx.AddError(errors.New("graph receipt storage interrupted"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	e.drainGraphLocalProjection(t.Context())
	assertGraphLocalProjectionPending(t, e, turn)
	e.scheduleGraphLocalProjection()
	view := waitForGraphLocalProjection(t, e, turn)
	if createAttempts.Load() != 2 || len(view.Subjects) != 1 || view.Revision != 1 {
		t.Fatalf("retry duplicated evidence or failed to store it: attempts=%d view=%+v", createAttempts.Load(), view)
	}
}

func TestAutomaticGraphProjectionBoundsRetryWithoutProgress(t *testing.T) {
	e, turn := newPendingGraphLocalFixture(t)
	var queries atomic.Int32
	if err := e.store.DB().Callback().Row().Before("gorm:row").Register("test:local-graph-page-timeout", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "WITH receipt_pairs") {
			queries.Add(1)
			_ = tx.AddError(context.DeadlineExceeded)
		}
	}); err != nil {
		t.Fatal(err)
	}
	source, err := e.store.NextGraphLocalSource(t.Context(), store.GraphLocalSource{}, "manager")
	if err != nil || source.TurnID != turn.ID {
		t.Fatalf("pending source was not available: %+v err=%v", source, err)
	}
	if err := e.projectGraphLocalSource(t.Context(), source, e.graphLocalDataGeneration()); !errors.Is(err, context.DeadlineExceeded) || queries.Load() != 3 {
		t.Fatalf("persistent timeout should leave the work durable after bounded attempts: attempts=%d err=%v", queries.Load(), err)
	}
	assertGraphLocalProjectionPending(t, e, turn)
}

func newPendingGraphLocalFixture(t *testing.T) (*Engine, *store.Turn) {
	t.Helper()
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Pending graph fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, GraphTools: true, GraphLocalPending: true}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	replayFixtureReceipt(t, e, turn, `write({})`, "Updated file /workspace/record.txt (1 bytes)")
	replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: "Recorded"})
	if err := e.store.FinishTurn(turn.ID, store.TurnDone, "Recorded", ""); err != nil {
		t.Fatal(err)
	}
	return e, turn
}

func assertGraphLocalProjectionPending(t *testing.T, e *Engine, turn *store.Turn) {
	t.Helper()
	saved, err := e.store.GetTurn(turn.ID)
	if err != nil || !saved.GraphLocalPending {
		t.Fatalf("unapplied graph work disappeared: %+v err=%v", saved, err)
	}
	view, err := e.ReadThreadGraph(t.Context(), turn.ThreadID, store.GraphQuery{All: true})
	if err != nil || view.Revision != 0 || len(view.Subjects) != 0 {
		t.Fatalf("unapplied graph work leaked into the view: %+v err=%v", view, err)
	}
}

func waitProjectionSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(2 * time.Second):
		t.Fatal("automatic graph worker did not reach the expected boundary")
	}
}

func waitForGraphLocalProjection(t *testing.T, e *Engine, turn *store.Turn) store.GraphView {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		saved, err := e.store.GetTurn(turn.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !saved.GraphLocalPending {
			view, err := e.ReadThreadGraph(t.Context(), turn.ThreadID, store.GraphQuery{All: true})
			if err != nil {
				t.Fatal(err)
			}
			return view
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("local work record did not appear")
	return store.GraphView{}
}
