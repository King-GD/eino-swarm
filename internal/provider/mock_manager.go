package provider

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// managerScript runs the same shape a real manager does: think, fan out two
// workers in one message (one of them inheriting the conversation), wait for
// them, then answer in markdown quoting what came back.
func managerScript(turn int, msgs []*schema.Message) *schema.Message {
	if msg := mockTaskPanels(msgs); msg != nil {
		return msg
	}
	if msg := mockWorkerTimeout(msgs); msg != nil {
		return msg
	}
	if msg := mockTaskCoordination(msgs); msg != nil {
		return msg
	}
	if msg := mockAskOrPlan(turn, msgs); msg != nil {
		return msg
	}
	if msg := mockScheduleScript(turn, msgs); msg != nil {
		return msg
	}
	const progress = "record_goal_progress"
	checklist := false
	if mockShouldCompleteGoal(msgs) {
		for _, m := range msgs {
			if m != nil && m.Role == schema.System && strings.Contains(m.Content, progress) {
				checklist = true
				break
			}
		}
		if checklist && !alreadyCalledTool(msgs, progress) {
			return schema.AssistantMessage("", []schema.ToolCall{
				call(fmt.Sprintf("mock-plan-%d", turn), progress, `{"items":[{"criterion":"Collect the assigned results","done":false}],"next_step":"Collect all assigned worker results."}`),
			})
		}
	}
	task := lastUserText(msgs)
	ids := knownWorkerIDs(msgs)
	// Spawn only when this conversation has no workers yet. A continued run
	// starts a new model instance whose turn counter is 1 again; re-spawning
	// would fan out forever instead of finishing the work already in flight.
	if len(ids) == 0 {
		plan, _ := json.Marshal(map[string]any{
			"role": "researcher",
			"task": "Collect what is needed for: " + task,
		})
		review, _ := json.Marshal(map[string]any{
			"role":         "reviewer",
			"task":         "Review the collected material for: " + task,
			"fork_context": true,
		})
		return &schema.Message{
			Role:             schema.Assistant,
			ReasoningContent: "This needs two independent passes, so I will run them in parallel rather than one after the other.\n",
			Content:          "Splitting this into a research pass and a review pass.\n",
			ToolCalls: []schema.ToolCall{
				call("mock-spawn-1", "spawn_agent", string(plan)),
				call("mock-spawn-2", "spawn_agent", string(review)),
			},
		}
	}
	// wait_agents returns as soon as one sub-agent finishes, so the manager
	// waits in a loop: it answers once everyone is done and otherwise
	// reports what just came back before waiting for the rest.
	state := defaultMockWaitState(msgs, ids)
	if len(state.pending) == 0 {
		if state.failed {
			return schema.AssistantMessage("Worker results include a failure or an unknown worker:\n"+strings.Join(collectResults(state.report), "\n"), nil)
		}
		if mockShouldCompleteGoal(msgs) {
			if checklist && !mockSubmittedFinalChecklist(msgs, progress) {
				return schema.AssistantMessage("", []schema.ToolCall{
					call(fmt.Sprintf("mock-check-%d", turn), progress, `{"items":[{"criterion":"Collect the assigned results","done":true,"evidence":"All assigned workers returned successfully."}]}`),
				})
			}
			args, _ := json.Marshal(map[string]any{
				"summary": "the standing objective is satisfied",
			})
			return &schema.Message{
				Role:    schema.Assistant,
				Content: "The standing objective is satisfied.\n",
				ToolCalls: []schema.ToolCall{
					call(fmt.Sprintf("mock-complete-%d", turn), completeGoalToolName, string(args)),
				},
			}
		}
		return schema.AssistantMessage(mockAnswer(task, collectResults(state.report)), nil)
	}
	args, _ := json.Marshal(map[string]any{"agent_ids": state.pending, "timeout_s": 60})
	content := "Checking the workers’ current results.\n"
	if len(state.report.Agents) > 0 {
		content = fmt.Sprintf("%d reported, %d still working; waiting for the rest.\n", len(ids)-len(state.pending), len(state.pending))
	}
	return &schema.Message{
		Role:      schema.Assistant,
		Content:   content,
		ToolCalls: []schema.ToolCall{call(nextWaitCallID(msgs), "wait_agents", string(args))},
	}
}

func mockSubmittedFinalChecklist(msgs []*schema.Message, name string) bool {
	var lastID string
	ready := false
	for _, m := range msgs {
		if m == nil {
			continue
		}
		for _, c := range m.ToolCalls {
			if c.Function.Name == name {
				lastID, ready = c.ID, false
			}
		}
		if lastID != "" && m.Role == schema.Tool && m.ToolCallID == lastID {
			var proof struct {
				OK    bool `json:"ok"`
				Ready bool `json:"ready"`
			}
			ready = json.Unmarshal([]byte(m.Content), &proof) == nil && proof.OK && proof.Ready
		}
	}
	return ready
}
