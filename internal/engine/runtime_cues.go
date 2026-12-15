package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// This historical correction remains recognizable in saved conversations.
const legacyGraphRecordCue = "Tool results from this turn are not on the working graph yet. Record each distinct thing they established with one update_graph call, then answer. Do not repeat those tools."

func withMessageSource(message *schema.Message, source string) *schema.Message {
	if message == nil || source == "" {
		return message
	}
	if message.Extra == nil {
		message.Extra = map[string]any{}
	}
	message.Extra[store.MessageSourceKey] = source
	return message
}

func runtimeUserMessage(text string) *schema.Message {
	return withMessageSource(schema.UserMessage(text), store.MessageSourceRuntime)
}

func messageSource(message *schema.Message) string {
	if message == nil {
		return ""
	}
	source, _ := message.Extra[store.MessageSourceKey].(string)
	return source
}

func isRuntimeMessage(message *schema.Message) bool {
	return messageSource(message) == store.MessageSourceRuntime
}

func inputMessageSource(in UserInput) string {
	switch {
	case in.ContinueGoal:
		return store.MessageSourceRuntime
	case in.ContinueSchedule:
		return "schedule"
	case in.ImplementPlan:
		return store.MessageSourcePlan
	default:
		return store.MessageSourceHuman
	}
}

// A plan approval is an instruction within its own implementation only.
// Keep it for same-turn recovery, never as a human request in later turns.
func (e *Engine) markLegacyApproval(row *store.Message) error {
	if row.Source != "" || row.Role != string(schema.User) || row.Content != PlanImplementText() {
		return nil
	}
	accepted, err := e.store.LegacyPlanInput(*row)
	if err != nil {
		return err
	}
	if accepted {
		row.Source = store.MessageSourcePlan
	}
	return nil
}

func turnLocalInput(role schema.RoleType, source string) bool {
	return source == store.MessageSourceRuntime || (role == schema.User && source == store.MessageSourcePlan)
}

// Legacy matching is deliberately exact. A quoted prefix or similar prose is
// not evidence that a human message came from the runtime.
func legacyRuntimeCue(text string) bool {
	switch text {
	case GoalContinueText(), legacyGoalContinueCue, workerCollectionCorrectionCue, legacyModelRetryCue, modelRetryCue, reasoningOutputRecoveryCue,
		resumeCue, resumeWorkersCue, parkedWorkersCue, scheduleCompletionCue, legacyGraphRecordCue,
		scheduleAnswerCorrectionCue, legacyScheduleAnswerCorrectionCue, goalSessionWrapSteer(), "[steer] " + goalSessionWrapSteer():
		return true
	}
	if suffix, ok := strings.CutPrefix(text, workerCollectionCorrectionCue+"\nUncollected worker IDs: "); ok {
		var ids []string
		return json.Unmarshal([]byte(suffix), &ids) == nil && workerCollectionCue(ids) == text
	}
	if suffix, ok := strings.CutPrefix(text, workerCollectionStateHead); ok {
		var groups workerCollectionGroups
		if json.Unmarshal([]byte(suffix), &groups) != nil {
			return false
		}
		workers := make([]swarm.PendingAgent, 0, len(groups.Running)+len(groups.Finished))
		seen := map[string]bool{}
		for _, group := range []struct {
			workers []swarm.PendingAgent
			running bool
		}{{groups.Running, true}, {groups.Finished, false}} {
			for _, w := range group.workers {
				if w.AgentID == "" || strings.TrimSpace(w.AgentID) != w.AgentID || seen[w.AgentID] || w.Generation <= 0 || w.Running != group.running {
					return false
				}
				seen[w.AgentID] = true
				workers = append(workers, w)
			}
		}
		return workerCollectionStateCue(workers) == text
	}
	lead := formatInterruptedWorkersCue([]stoppedWorker{{ID: ""}})
	if suffix, ok := strings.CutPrefix(text, lead); ok && suffix != "" {
		var workers []stoppedWorker
		for _, id := range strings.Split(suffix, "\n- ") {
			if id == "" || strings.ContainsAny(id, "\r\n") {
				return false
			}
			workers = append(workers, stoppedWorker{ID: id})
		}
		return formatInterruptedWorkersCue(workers) == text
	}
	return false
}

// Unmarked rows can be from an older runtime or an actual human quoting that
// runtime. Durable human input wins; source-marked rows need no text matching.
func (e *Engine) withoutRuntimeRows(rows []store.Message) ([]store.Message, error) {
	out := make([]store.Message, 0, len(rows))
	for _, row := range rows {
		if err := e.markLegacyApproval(&row); err != nil {
			return nil, err
		}
		if turnLocalInput(schema.RoleType(row.Role), row.Source) {
			continue
		}
		if row.Role == string(schema.User) && row.Source == "" && legacyRuntimeCue(row.Content) {
			human, err := e.store.MessageHasHumanSource(row)
			if err != nil {
				return nil, fmt.Errorf("engine: classify legacy transcript source: %w", err)
			}
			if !human {
				continue
			}
			row.Source = store.MessageSourceHuman
		}
		out = append(out, row)
	}
	return out, nil
}
