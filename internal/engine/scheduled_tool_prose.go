package engine

import (
	"context"
	"errors"
	"regexp"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const scheduledToolProseRejected = "scheduled_tool_prose_rejected"
const scheduledToolProseReason = "scheduled_tool_prose"
const scheduledToolProseCue = "The last response printed a tool call as text. That call was not executed. Continue this scheduled check in the same turn. If an authorized action is still needed, use the API's structured tool_calls and inspect the result. Otherwise return a plain-text conclusion grounded in the available evidence. Do not print call markup or repeat completed operations."

var errScheduledToolProse = errors.New("the model printed a tool call as text again, so that call did not run")

// Recognize protocol structure only. Never parse arguments into executable
// calls, infer intent from prose, or require a particular provider or tool.
const (
	toolTagName    = `[\pL\pN_][\pL\pN_.:/-]*`
	toolTagValue   = `\s*=\s*(?:` + toolTagName + `|"` + toolTagName + `"|'` + toolTagName + `')\s*>\s*`
	parameterStart = `<parameter(?:\s+name)?\s*=`
)

var toolProseCall = regexp.MustCompile(`(?is)` +
	`<function` + toolTagValue + `(?:` + parameterStart + `|.*?</function\s*>|$)` +
	`|<function\s+name` + toolTagValue + parameterStart +
	`|<tool_call\s*>\s*\{\s*"(?:name|function|arguments)"\s*:`)

var quotedToolProse = regexp.MustCompile("(?ms)" +
	"^[ \\t]*```.*?^[ \\t]*```[^\\n]*" +
	`|^[ \t]*~~~.*?^[ \t]*~~~[^\n]*|^[ \t]*>[^\n]*` +
	"|`[^`\\n]*`")

func hasToolProseCall(text string) bool {
	if !strings.Contains(text, "<") {
		return false
	}
	// Code samples and quoted messages can legitimately document this syntax.
	return toolProseCall.MatchString(quotedToolProse.ReplaceAllString(text, " "))
}

// RunWith sets Final only for a manager output without structured calls.
// Prior rounds' actual tool results cannot vouch for a later printed call.
func (b *managerAnswerBuffer) unexecutedToolProse(final string, restored *pendingScheduleAnswer) *store.Event {
	if b.delivery != scheduleDeliveryNormal || !hasToolProseCall(final) {
		return nil
	}
	ev := &store.Event{ThreadID: b.acc.threadID, TurnID: b.acc.turnID, AgentID: swarm.DefaultManagerID, Kind: scheduledToolProseRejected, Text: final}
	if restored != nil {
		// A pending pre-upgrade answer can bypass generation. Only normal
		// manager output is eligible, never a host-rendered history report.
		if restored.HistoryReport != nil {
			return nil
		}
		for i := len(restored.Events) - 1; i >= 0; i-- {
			if restored.Events[i].Kind == swarm.NotifyAgentMessage.String() {
				ev.MessageID = restored.Events[i].MessageID
				break
			}
		}
		return ev
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.textWithTools {
		return nil
	}
	if n := len(b.complete); n > 0 {
		ev.MessageID = b.complete[n-1].MessageID
	}
	return ev
}

// The retry receipt must commit before the corrective request is sent.
func (rt *runtime) recordToolProseCorrection(ctx context.Context, turn *store.Turn, row *store.PendingScheduleAnswer, corrected bool) error {
	if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
		return err
	}
	if corrected {
		return errScheduledToolProse
	}
	return rt.recordScheduledCorrection(ctx, turn, scheduledToolProseReason)
}
