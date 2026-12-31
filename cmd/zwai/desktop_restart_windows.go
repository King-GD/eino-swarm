package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"golang.org/x/sys/windows"
)

// The event exists before lease publication and for exactly one engine life.
// It is only a nudge. The engine independently requires durable restart readiness.
func restartExitName(r lease.Record) *uint16 {
	return windows.StringToUTF16Ptr(fmt.Sprintf("Local\\zwai-restart-%d-%d", r.PID, r.StartedAt.UnixNano()))
}

func listenForRestartExit(r lease.Record) (func() bool, func()) {
	h, err := windows.CreateEvent(nil, 0, 0, restartExitName(r))
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, func() {}
	}
	return func() bool {
		state, err := windows.WaitForSingleObject(h, 0)
		return err == nil && state == windows.WAIT_OBJECT_0
	}, func() { windows.CloseHandle(h) }
}

type restartPhase int32

const (
	waitingExit restartPhase = iota
	stoppingOld
	needPermission
	needCheckpoint
)

type restartWait struct {
	start time.Time
	force chan struct{}
	phase atomic.Int32
	done  chan struct{}
}

func desktopReplacer(dir, locale string) engineReplacer {
	return func(ctx context.Context, rec lease.Record) error {
		// Thirty seconds is the interaction threshold, not a cancellation.
		if policy, ok := ctx.Value(engineStartupPolicyKey{}).(engineStartupPolicy); ok {
			ctx = policy.owner
		}
		w := &restartWait{start: time.Now(), force: make(chan struct{}, 1), done: make(chan struct{})}
		var result error
		go func() {
			result = w.run(ctx, dir, rec)
			close(w.done)
		}()
		select {
		case <-w.done:
		case <-time.After(500 * time.Millisecond):
			showRestartDialog(w, locale)
			<-w.done
		}
		return result
	}
}

func (w *restartWait) run(ctx context.Context, dir string, rec lease.Record) error {
	// Keep the exact process object across the wait, even when Windows
	// refuses termination. Never rediscover a force target by name or URL.
	var wait windows.Handle
	var target *lease.Replacement
	defer func() {
		if target != nil {
			target.Close()
		}
		if wait != 0 {
			windows.CloseHandle(wait)
		}
	}()
	signal, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, restartExitName(rec))
	if err == nil {
		defer windows.CloseHandle(signal)
	}
	check := time.NewTicker(quietPoll)
	defer check.Stop()
	acked, first, force := false, true, false
	for {
		if err := engineContextError(ctx); err != nil {
			return err
		}
		if wait == 0 {
			wait, err = windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(rec.PID))
			if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
				return nil
			}
		}
		if wait != 0 {
			if state, err := windows.WaitForSingleObject(wait, 0); err == nil && state == windows.WAIT_OBJECT_0 {
				return nil
			}
		}
		if wait == 0 && !lease.Busy(dir) {
			return nil
		}
		if first || force {
			first = false
			current, readErr := lease.Published(dir)
			if readErr == nil && (!sameLeaseHolder(current, rec) || current.URL != rec.URL || current.Mock != rec.Mock) {
				return nil // let the caller validate the successor from scratch
			}
			if target == nil && wait != 0 {
				target, err = lease.OpenReplacement(rec.PID)
			}
			switch {
			case readErr != nil:
				w.phase.Store(int32(needCheckpoint))
			case wait == 0 || (target == nil && (signal == 0 || force)):
				w.phase.Store(int32(needPermission))
			default:
				stop := func() error {
					acked = true
					if !force && signal != 0 {
						return windows.SetEvent(signal)
					}
					return target.Kill()
				}
				if acked {
					err = stop()
				} else {
					handoffCtx, cancel := context.WithTimeout(ctx, restartBudget)
					err = handoffBeforeStop(handoffCtx, rec, stop)
					cancel()
				}
				if err != nil {
					log.Printf("waiting for previous engine: %v", err)
				}
				if !acked {
					w.phase.Store(int32(needCheckpoint))
				} else {
					w.phase.Store(int32(waitingExit))
				}
			}
		}
		force = false
		select {
		case <-ctx.Done():
		case <-check.C:
		case <-w.force:
			force = time.Since(w.start) >= restartBudget
		}
	}
}
