package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/history"
	"github.com/LubyRuffy/eino-swarm/internal/mcpclient"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/compose"
	"gorm.io/gorm"
)

// KindHistoryReadStarted records admission to a history read, not its completion.
const KindHistoryReadStarted = "history_read_started"

type historyReadOwnerKey struct{}

type historyReadOwner struct {
	ThreadID    string
	TurnID      string
	failureSink *managerAnswerBuffer
}

type historyQueryReader interface {
	Query(context.Context, string, []any, int) (history.Result, error)
}

// The owner is injected by the host at actual manager execution. Workers
// inherit that identity; model arguments cannot select a different turn.
func withHistoryReadOwner(ctx context.Context, threadID, turnID string) context.Context {
	return context.WithValue(ctx, historyReadOwnerKey{}, historyReadOwner{ThreadID: threadID, TurnID: turnID})
}

func historyWorkerContextValues(parent, detached context.Context) context.Context {
	detached = mcpclient.InheritExecution(parent, detached)
	owner, ok := parent.Value(historyReadOwnerKey{}).(historyReadOwner)
	if !ok {
		return detached
	}
	if buffer, _ := parent.Value(scheduleAnswerBufferContextKey{}).(*managerAnswerBuffer); buffer != nil {
		owner.failureSink = buffer
	}
	return context.WithValue(detached, historyReadOwnerKey{}, owner)
}

func (e *Engine) admitHistoryRead(ctx context.Context, boundThreadID, args string) (queryCtx context.Context, cancel context.CancelFunc, err error) {
	start := time.Now()
	owner, ok := ctx.Value(historyReadOwnerKey{}).(historyReadOwner)
	stage := "owner"
	var queued time.Duration
	var stopOnFailure context.CancelFunc
	defer func() {
		if err == nil {
			return
		}
		if cause := context.Cause(ctx); cause != nil && !errors.Is(err, cause) {
			err = errors.Join(err, cause)
		}
		// Neither query arguments nor arbitrary driver/cancellation text
		// belong in diagnostics. Preserve the cause for the caller.
		e.log.Warn("history read admission failed", "thread", boundThreadID, "turn", owner.TurnID,
			"stage", stage, "queue_ms", queued.Milliseconds(), "elapsed_ms", time.Since(start).Milliseconds(),
			"deadline", errors.Is(err, context.DeadlineExceeded), "cancelled", ctx.Err() == context.Canceled)
		if stopOnFailure != nil {
			stopOnFailure()
		}
		failure := &scheduleAnswerError{Code: "history_read_unavailable", Cause: err}
		buffer, _ := ctx.Value(scheduleAnswerBufferContextKey{}).(*managerAnswerBuffer)
		if buffer == nil {
			buffer = owner.failureSink
		}
		if buffer != nil {
			buffer.reportStatus(failure)
		}
		err = failure
	}()
	if cause := context.Cause(ctx); cause != nil {
		return nil, nil, cause
	}
	if !ok || owner.ThreadID == "" || owner.TurnID == "" || owner.ThreadID != boundThreadID {
		return nil, nil, fmt.Errorf("original history read has no matching trusted turn owner")
	}
	stage = "publication_queue"
	wait := time.Now()
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	queued = time.Since(wait)
	if cause := context.Cause(ctx); cause != nil {
		return nil, nil, cause
	}
	// Other conversations can occupy recordMu for longer than a query.
	// Charge the owner check, receipt and SQL to one budget after that wait.
	ctx, stop := context.WithTimeout(ctx, historyQueryTimeout)
	// On failure, capture the original cause before cancelling. On success the reader owns stop.
	stopOnFailure = stop
	stage = "owner_lookup"
	if _, deleted := e.droppedTurns[owner.TurnID]; deleted {
		return nil, nil, store.ErrNotFound
	}
	// A retained worker may legitimately outlive its manager check. Require
	// its original stored owner, without stealing a newer runtime turn ID.
	var turn store.Turn
	if err := e.store.DB().WithContext(ctx).Select("id", "thread_id").Where("id=?", owner.TurnID).First(&turn).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, store.ErrNotFound
		}
		return nil, nil, err
	}
	if turn.ThreadID != owner.ThreadID {
		return nil, nil, fmt.Errorf("original history read owner belongs to another conversation")
	}
	if cause := context.Cause(ctx); cause != nil {
		return nil, nil, cause
	}
	stage = "receipt"
	event := store.Event{ThreadID: owner.ThreadID, TurnID: owner.TurnID, Kind: KindHistoryReadStarted, ToolCallID: compose.GetToolCallID(ctx), Text: args}
	if err := e.store.AppendHistoryReceipt(ctx, &event); err != nil {
		return nil, nil, fmt.Errorf("persist original history read start: %w", err)
	}
	stage = "publication"
	e.broadcast(event)
	if cause := context.Cause(ctx); cause != nil {
		return nil, nil, cause
	}
	return ctx, stop, nil
}
