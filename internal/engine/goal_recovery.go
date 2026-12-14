package engine

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// A model can issue the same write with a new call ID after a lost response.
// Keep the recovery window separate from ordinary deliberate repetitions.
type goalRecoveryGuard struct {
	prior       map[[sha256.Size]byte]bool
	inspections sync.Map
	observed    atomic.Bool
}

const goalCheckEffectsResult = `{"ok":false,"code":"goal_check_effects","error":"This operation was already attempted before model recovery. Inspect the result with a separate read or independent check first. Repeat only if the evidence shows it is necessary."}`

func recoveryKey(name, args string) [sha256.Size]byte {
	var value any
	dec := json.NewDecoder(strings.NewReader(args))
	dec.UseNumber()
	if json.Valid([]byte(args)) && dec.Decode(&value) == nil {
		canonical, _ := json.Marshal(value)
		args = string(canonical)
	}
	return sha256.Sum256([]byte(name + "\x00" + args))
}

func (e *Engine) goalRecoveryGuard(th *store.Thread, turn *store.Turn, retry bool) (*goalRecoveryGuard, error) {
	if !pursuingGoal(th) || pausedStandingGoal(th) || th.PlanMode {
		return nil, nil
	}
	cross := turn.GoalContinue && turn.UserText == GoalContinueText()+" "+recoveryEffectsCue
	if !retry && !cross {
		return nil, nil
	}
	ids := []string{turn.ID}
	if cross {
		previous, err := e.store.RecentGoalAttempts(th.ID, consecutiveGoalErrorLimit)
		if err != nil {
			return nil, err
		}
		for _, p := range previous {
			if p.Status != store.TurnError || p.ScheduleContinue {
				break
			}
			ids = append(ids, p.ID)
			if !p.GoalContinue {
				break
			}
		}
	}
	calls, err := e.store.GoalRecoveryCalls(th.ID, ids, th.GoalRevisionSeq, goalActivityLimit)
	if err != nil {
		return nil, err
	}
	g := &goalRecoveryGuard{prior: map[[sha256.Size]byte]bool{}}
	for _, row := range calls {
		name, rest, ok := strings.Cut(row.Text, "(")
		args, closed := strings.CutSuffix(rest, ")")
		if ok && closed && (slices.Contains(tools.MutatingCatalogNames(), name) || strings.HasPrefix(name, "mcp_") || name == tools.ExecSessionToolName) {
			g.prior[recoveryKey(name, args)] = true
		}
	}
	if len(g.prior) == 0 {
		return nil, nil
	}
	return g, nil
}

func (g *goalRecoveryGuard) refuses(tc *adk.ToolContext, args string) bool {
	if g == nil || tc == nil || g.observed.Load() {
		return false
	}
	if g.prior[recoveryKey(tc.Name, args)] {
		return true
	}
	if tc.CallID != "" && (tc.Name == "read" || tc.Name == "exec") {
		g.inspections.Store(tc.CallID, tc.Name)
	}
	return false
}

// A sibling call in a parallel batch cannot count as prior inspection. Only
// a fresh successful receipt reaching a later model request ends the guard.
func (g *goalRecoveryGuard) observe(messages []*schema.Message) {
	if g == nil || g.observed.Load() {
		return
	}
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg == nil {
			continue
		}
		if msg.Role == schema.Assistant || msg.Role == schema.User {
			break
		}
		if msg.Role != schema.Tool {
			continue
		}
		if name, ok := g.inspections.LoadAndDelete(msg.ToolCallID); ok && store.GoalInspectionSucceeded(name.(string), msg.Content) {
			g.observed.Store(true)
			return
		}
	}
}
