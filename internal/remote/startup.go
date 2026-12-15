package remote

import (
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
)

func requireStartupReady(eng *engine.Engine, op string) error {
	switch strings.TrimSpace(op) {
	case OpGraphMerge, OpGraphExtract, OpGraphEnrich, OpGraphCorrect, OpTaskPanelClose, OpSetProductMode, OpTranslateSelection, OpSideChat, OpProjectCreate, OpProjectUpdate, OpStart, OpPlanningInput, OpFollowupSelection, OpSend, OpEditInput, OpRetryFailed, OpDeliver, OpSteer, OpPreempt, OpAnswer, OpContinue, OpRunNow, OpCancelWait, OpResumeGoal, OpFollowupDrop, OpFollowupSteer, OpTune, OpSetTimeouts, OpSetCompletionLimit, OpHostUpdateStart:
		if err := eng.RequireReady(); err != nil {
			return err
		}
		return eng.RejectIfBackup()
	default:
		return nil
	}
}
