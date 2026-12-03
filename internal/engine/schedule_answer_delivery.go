package engine

import (
	"encoding/json"
	"slices"
	"unicode"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
)

type scheduleAnswerDelivery uint8

const (
	scheduleDeliveryNormal scheduleAnswerDelivery = iota
	scheduleDeliveryRewrite
	scheduleDeliveryFallback
)

const scheduleAnswerRewriteCue = scheduleAnswerDeferredCue + " Give the user the final answer now using the results you can substantiate. Omit all assertions about an already armed check or future follow-up in this application. Keep relevant completed findings and do not ask the user to continue."

const scheduleAnswerFallbackEN = "The system couldn’t publish the final answer after its scheduling check failed."
const scheduleAnswerFallbackZH = "调度声明校验未能完成，本轮最终答复未发布。"

const legacyScheduleAnswerFallbackEN = "I don’t have enough verified information to give a complete answer."
const legacyScheduleAnswerFallbackZH = "目前能确认的信息不足以给出完整答复。"

func (rt *runtime) rewriteScheduleInput(turn *store.Turn, res swarm.RunResult, messages []adk.Message) []adk.Message {
	input := withoutPendingManagerProse(nextManagerMessages(res, messages, nil))
	// Older checkpoints preserve the superseded identity on reasoning and tool
	// messages. The prose filter copied those messages, so detach their marker
	// before the next generation assigns its own private answer identity.
	for _, message := range input {
		if message != nil && message.Extra[pendingScheduleAnswerKey] != nil {
			delete(message.Extra, pendingScheduleAnswerKey)
		}
	}
	input = stitchManagerToolResults(input, rt.engine.managerToolResults(turn.ID))
	input = withoutScheduleAnswerRewriteCue(dropTrailingIncompleteToolCalls(input))
	return append(input, runtimeUserMessage(scheduleAnswerRewriteCue))
}

func withoutScheduleAnswerRewriteCue(messages []adk.Message) []adk.Message {
	return slices.DeleteFunc(slices.Clone(messages), func(message adk.Message) bool {
		return isRuntimeMessage(message) && message.Content == scheduleAnswerRewriteCue
	})
}

// Read delivery metadata only. A deferred transcript may predate newer
// checkpointed manager work and never supplies the replacement input.
func invalidScheduleAnswerDelivery(row *store.PendingScheduleAnswer) (scheduleAnswerDelivery, bool) {
	if row == nil || row.State != "deferred" || scheduleAnswerDeferralDetail(row) != "invalid" {
		return scheduleDeliveryNormal, false
	}
	var meta struct {
		Delivery      scheduleAnswerDelivery `json:"delivery"`
		MaxIterations bool                   `json:"max_iterations"`
	}
	// The private answer decoder already validated the complete payload.
	_ = json.Unmarshal([]byte(row.Payload), &meta)
	if meta.Delivery == scheduleDeliveryRewrite {
		return scheduleDeliveryFallback, false
	}
	return scheduleDeliveryRewrite, meta.MaxIterations
}

func (b *managerAnswerBuffer) scheduleFallback(turn *store.Turn, messages []adk.Message, history bool) swarm.RunResult {
	locale := b.acc.engine.cfg.Snapshot().UI.Locale
	text, language := scheduleAnswerFallbackEN, config.LocaleEn
	if locale == config.LocaleZh || locale == config.LocaleSystem && containsHan(turn.UserText) {
		text, language = scheduleAnswerFallbackZH, config.LocaleZh
	}
	if history {
		body, _ := json.Marshal(historyReportRequest{Version: 1, Language: language})
		text = string(body)
	}
	res := b.replaceHistoryProse(swarm.RunResult{Transcript: messages}, text)
	b.complete[0].MessageID = b.id
	return res
}

func containsHan(input string) bool {
	for _, r := range input {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func validScheduleAnswerDelivery(candidate *pendingScheduleAnswer, kind string) bool {
	switch candidate.Delivery {
	case scheduleDeliveryNormal:
		return true
	case scheduleDeliveryRewrite:
		return kind == "answer" && !candidate.MaxIterations
	case scheduleDeliveryFallback:
		if kind != "answer" || candidate.MaxIterations || len(candidate.Text) != 1 || len(candidate.Events) != 1 ||
			candidate.Text[0] != candidate.Final || candidate.Events[0].Text != candidate.Final {
			return false
		}
		if report := candidate.HistoryReport; report != nil {
			return len(report.Request.Sources) == 0 && len(report.Request.Proposals) == 0 && len(report.Request.Questions) == 0
		}
		switch candidate.Final {
		case scheduleAnswerFallbackEN, scheduleAnswerFallbackZH, legacyScheduleAnswerFallbackEN, legacyScheduleAnswerFallbackZH:
			return true
		default:
			return false
		}
	default:
		return false
	}
}
