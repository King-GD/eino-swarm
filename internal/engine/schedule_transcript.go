package engine

import (
	"sync"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type scheduleTranscriptViews struct {
	mu     sync.Mutex
	active map[string]int
}

// ObserveTranscript marks a live, selected conversation's transcript as open.
// A started or already running scheduled check remembers this observation.
// Releasing the view only affects future checks. Ordinary subscriptions and
// historical reads do not acquire a transcript observation.
func (e *Engine) ObserveTranscript(threadID string) func() {
	views := &e.scheduleViews
	views.mu.Lock()
	if views.active == nil {
		views.active = make(map[string]int)
	}
	views.active[threadID]++
	if err := e.store.MarkRunningScheduledTurnVisible(threadID); err != nil {
		e.logPersistFailure("could not preserve an observed scheduled turn", err, "thread", threadID)
	}
	views.mu.Unlock()

	var released sync.Once
	return func() {
		released.Do(func() {
			views.mu.Lock()
			if views.active[threadID] <= 1 {
				delete(views.active, threadID)
			} else {
				views.active[threadID]--
			}
			views.mu.Unlock()
		})
	}
}

func (e *Engine) withScheduleTurnVisibility(turn *store.Turn, manual bool, commit func() error) error {
	views := &e.scheduleViews
	views.mu.Lock()
	defer views.mu.Unlock()
	turn.ScheduleResultVisible = manual || views.active[turn.ThreadID] > 0
	return commit()
}

func (e *Engine) recordTurnTerminal(turn *store.Turn, terminal *store.Event) {
	if !turn.ScheduleContinue || terminal.Kind != swarm.NotifyDone.String() {
		e.record(*terminal)
		return
	}
	noFindings, _ := e.scheduledRunOutcome(turn.ID, terminal.Text)
	terminal.SuppressCompletion = noFindings
	views := &e.scheduleViews
	views.mu.Lock()
	defer views.mu.Unlock()
	quiet := noFindings && !e.scheduleResultVisible(turn)
	terminal.ScheduleQuiet = &quiet
	e.record(*terminal)
}

// Caller holds the view lock. A view admitted after the terminal has been
// recorded cannot reopen it, even before the turn row itself is finalized.
func (e *Engine) scheduleResultVisible(turn *store.Turn) bool {
	if turn.ScheduleResultVisible || e.scheduleViews.active[turn.ThreadID] > 0 {
		return true
	}
	saved, err := e.store.GetTurn(turn.ID)
	if err != nil {
		e.logPersistFailure("could not read scheduled turn visibility", err, "turn", turn.ID)
		return true
	}
	return saved.ScheduleResultVisible
}
