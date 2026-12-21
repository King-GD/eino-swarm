package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const (
	graphLocalProjectionPageSize = 8
	graphLocalProjectionBudget   = time.Second
	graphLocalProjectionBackoff  = 50 * time.Millisecond
	graphLocalWriteLockPoll      = 10 * time.Millisecond
)

// A single worker drains durable pending turns. The notification coalesces
// adjacent completions without tying their answer publication to graph I/O.
type graphLocalProjection struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
	wake   chan struct{}
	// Only the projection worker accesses retries. The pending bit stays durable.
	retries map[string]projectionRetry
	stopped bool
}

func (e *Engine) scheduleGraphLocalProjection() {
	if e.store == nil || !e.cfg.SwarmSnapshot().Graph {
		return
	}
	p := &e.graphLocal
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return
	}
	if p.done != nil {
		select {
		case p.wake <- struct{}{}:
		default:
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan struct{})
	p.wake = make(chan struct{}, 1)
	go e.runGraphLocalProjection(ctx)
}

type projectionRetry struct {
	generation uint64
	at         time.Time
	delay      time.Duration
}

func (r projectionRetry) later(now time.Time, generation uint64) projectionRetry {
	delay := min(5*time.Minute, max(15*time.Second, 2*r.delay))
	return projectionRetry{generation: generation, at: now.Add(delay), delay: delay}
}

func (e *Engine) runGraphLocalProjection(ctx context.Context) {
	p := &e.graphLocal
	for {
		next := e.drainGraphLocalProjection(ctx)
		if !next.IsZero() {
			// Do not hold an admission, transaction or writer lock while waiting.
			timer := time.NewTimer(time.Until(next))
			select {
			case <-p.wake:
			case <-timer.C:
			case <-ctx.Done():
			}
			timer.Stop()
			if ctx.Err() == nil {
				continue
			}
		}
		p.mu.Lock()
		if !p.stopped && len(p.wake) > 0 {
			<-p.wake
			p.mu.Unlock()
			continue
		}
		p.cancel()
		close(p.done)
		p.done, p.cancel, p.wake = nil, nil, nil
		p.mu.Unlock()
		return
	}
}

func (p *graphLocalProjection) stop() {
	p.mu.Lock()
	p.stopped = true
	done := p.done
	if p.cancel != nil {
		p.cancel()
	}
	p.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (e *Engine) drainGraphLocalProjection(ctx context.Context) (next time.Time) {
	retries := e.graphLocal.retries
	if retries == nil {
		retries = make(map[string]projectionRetry)
		e.graphLocal.retries = retries
	}
	// Rebuild from still-pending rows so cleared or deleted turns retire, too.
	pending := make(map[string]projectionRetry)
	var after store.GraphLocalSource
	for context.Cause(ctx) == nil && e.cfg.SwarmSnapshot().Graph {
		release, err := e.beginAdmission()
		if err != nil {
			// Startup and backup release notify again. A handoff leaves the
			// pending sources for the replacement engine.
			return
		}
		attempt, cancel := context.WithTimeout(ctx, graphLocalProjectionBudget)
		source, loadErr := e.store.NextGraphLocalSource(attempt, after, swarm.DefaultManagerID)
		generation := e.graphLocalDataGeneration()
		cancel()
		release()
		if loadErr != nil && context.Cause(ctx) == nil {
			e.log.Warn("could not read pending graph receipts", "err", loadErr)
		}
		if source.TurnID == "" {
			if loadErr == nil {
				e.graphLocal.retries = pending
			}
			return
		}
		retry := retries[source.TurnID]
		if retry.generation != generation {
			retry = projectionRetry{}
		}
		if !time.Now().Before(retry.at) {
			err = e.projectGraphLocalSource(ctx, source, generation)
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				retry = retry.later(time.Now(), generation)
				retries[source.TurnID] = retry
			} else {
				retry = projectionRetry{}
			}
		}
		if !retry.at.IsZero() {
			pending[source.TurnID] = retry
			if next.IsZero() || retry.at.Before(next) {
				next = retry.at
			}
		}
		if errors.Is(err, ErrBackupBusy) || errors.Is(err, ErrRestarting) || errors.Is(err, ErrRestoring) {
			return
		}
		if err != nil && context.Cause(ctx) == nil && !errors.Is(err, ErrGraphDisabled) &&
			!errors.Is(err, store.ErrGraphLocalProjectionClosed) && !errors.Is(err, store.ErrNotFound) {
			e.log.Warn("could not finish automatic graph recording", "turn", source.TurnID, "err", err)
		}
		after = source
	}
	return
}

func (e *Engine) graphLocalDataGeneration() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.backupGen
}

type graphLocalCursor struct {
	receipt store.GraphReplayReceipt
	anchor  string
}

func (e *Engine) projectGraphLocalSource(ctx context.Context, source store.GraphLocalSource, generation uint64) error {
	var cursor graphLocalCursor
	for retries := 0; ; {
		before := cursor.receipt.Seq
		complete, err := e.projectGraphLocalPage(ctx, source, generation, &cursor)
		if complete || (err != nil && !errors.Is(err, context.DeadlineExceeded)) {
			return err
		}
		if before != cursor.receipt.Seq {
			retries = 0
			continue
		}
		if context.Cause(ctx) != nil {
			return err
		}
		if retries == 2 {
			e.log.Warn("automatic graph page retry budget exhausted", "turn", source.TurnID, "after_seq", before, "retries", retries)
			return err
		}
		retries++
		timer := time.NewTimer(time.Duration(retries) * graphLocalProjectionBackoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return context.Cause(ctx)
		case <-timer.C:
		}
	}
}

func (e *Engine) projectGraphLocalPage(ctx context.Context, source store.GraphLocalSource, generation uint64, cursor *graphLocalCursor) (bool, error) {
	if err := context.Cause(ctx); err != nil {
		return false, err
	}
	release, err := e.beginAdmission()
	if err != nil {
		return false, err
	}
	defer release()
	if e.graphLocalDataGeneration() != generation {
		return false, ErrBackupBusy
	}
	if !e.cfg.SwarmSnapshot().Graph {
		return false, ErrGraphDisabled
	}
	attempt, cancel := context.WithTimeout(ctx, graphLocalProjectionBudget)
	defer cancel()
	receipts, err := e.store.GraphLocalReceipts(attempt, source, cursor.receipt, graphLocalTools, graphLocalProjectionPageSize)
	if err != nil {
		return false, err
	}
	if len(receipts) != 0 && cursor.anchor == "" {
		cursor.anchor, err = e.store.GraphReplayAnchor(attempt, source.ThreadID, replayRecordedWith)
		if err != nil {
			return false, err
		}
	}
	caller := store.GraphCaller{ThreadID: source.ThreadID, TurnID: source.TurnID, AutomaticLocal: true}
	for _, receipt := range receipts {
		cursor.anchor, _, err = e.applyLocalGraphReceipt(attempt, caller, cursor.anchor, receipt)
		if err != nil {
			return false, err
		}
		cursor.receipt = store.GraphReplayReceipt{TurnSeq: receipt.TurnSeq, Seq: receipt.Seq}
	}
	if len(receipts) == graphLocalProjectionPageSize {
		return false, nil
	}
	unlock, err := e.lockGraphLocalWrite(attempt, source.TurnID)
	if err != nil {
		return false, err
	}
	defer unlock()
	err = e.store.FinishGraphLocalProjection(attempt, source)
	return err == nil, err
}

// Apply the graph's existing lock order without pinning handoff behind a
// foreground preview or settings write that outlives this background page.
func (e *Engine) lockGraphLocalWrite(ctx context.Context, turnID string) (func(), error) {
	wait := time.NewTicker(graphLocalWriteLockPoll)
	defer wait.Stop()
	for context.Cause(ctx) == nil {
		if e.configUpdateMu.TryLock() {
			if !e.cfg.SwarmSnapshot().Graph {
				e.configUpdateMu.Unlock()
				return nil, ErrGraphDisabled
			}
			if e.recordMu.TryLock() {
				return e.checkGraphWriteOwner(ctx, turnID)
			}
			e.configUpdateMu.Unlock()
		}
		select {
		case <-ctx.Done():
		case <-wait.C:
		}
	}
	return nil, context.Cause(ctx)
}
