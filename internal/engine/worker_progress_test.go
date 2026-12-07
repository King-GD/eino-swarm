package engine

import (
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestWorkerProgressRequiresAnUnspentWaitBeforeExplicitResume(t *testing.T) {
	before := []store.Event{
		{TurnID: "turn", AgentID: "manager", Kind: "tool_call", ToolCallID: "wait", Text: `wait_agents({"agent_ids":["worker"],"timeout_s":1})`},
		{TurnID: "turn", AgentID: "manager", Kind: "tool_result", ToolCallID: "wait", Text: `{"agents":[{"agent_id":"worker","generation":1,"status":"done"}]}`},
		{TurnID: "turn", AgentID: "manager", Kind: "tool_call", ToolCallID: "resume", Text: `resume_agent({"agent_id":"worker","task":"Inspect the next input."})`},
		{TurnID: "turn", AgentID: "manager", Kind: "tool_result", ToolCallID: "resume", Text: `{"agent_id":"worker","resumed_from":"worker","generation":2}`},
	}
	pending := []swarm.PendingAgent{{AgentID: "worker", Generation: 2, Running: true}}
	if !workerProgressProven(before, pending) {
		t.Fatal("the exact terminal and resume receipts did not authorize progress")
	}
	for _, tc := range []struct {
		name string
		edit func([]store.Event)
	}{
		{"other actor", func(events []store.Event) { events[1].AgentID = "other" }},
		{"other turn", func(events []store.Event) { events[1].TurnID = "other" }},
		{"unknown result", func(events []store.Event) { events[1].Text = strings.Replace(events[1].Text, "done", "unknown", 1) }},
		{"wait timed out", func(events []store.Event) {
			events[1].Text = strings.Replace(events[1].Text, "{", `{"timed_out":true,`, 1)
		}},
		{"resume sent too early", func(events []store.Event) { events[1], events[2] = events[2], events[1] }},
		{"older generation", func(events []store.Event) { events[1].Text = strings.Replace(events[1].Text, "1", "0", 1) }},
		{"same-role spawn", func(events []store.Event) {
			events[2].Text = strings.Replace(events[2].Text, "resume_agent", "spawn_agent", 1)
		}},
		{"resume refused", func(events []store.Event) { events[3].Text = `{"error":"still running"}` }},
		{"resume returned a different generation", func(events []store.Event) { events[3].Text = strings.Replace(events[3].Text, "2", "3", 1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := append([]store.Event(nil), before...)
			tc.edit(events)
			if workerProgressProven(events, pending) {
				t.Fatal("incomplete evidence authorized progress")
			}
		})
	}
	if workerProgressProven(before, append(pending, swarm.PendingAgent{AgentID: "other", Generation: 1, Running: true})) {
		t.Fatal("one successor hid another worker's debt")
	}
	replayed := append(before, store.Event{AgentID: "manager", Kind: kindWorkerProgress, Text: `[{"agent_id":"worker","generation":2,"running":true}]`})
	if workerProgressProven(replayed, pending) {
		t.Fatal("replaying an admitted progress update granted it again")
	}
	next := []store.Event{
		{TurnID: "turn", AgentID: "manager", Kind: "tool_call", ToolCallID: "second-wait", Text: `wait_agents({"agent_ids":["worker"]})`},
		{TurnID: "turn", AgentID: "manager", Kind: "tool_result", ToolCallID: "second-wait", Text: `{"agents":[{"agent_id":"worker","generation":2,"status":"done"}]}`},
		{TurnID: "turn", AgentID: "manager", Kind: "tool_call", ToolCallID: "second-resume", Text: `resume_agent({"agent_id":"worker","task":"Inspect the next input."})`},
		{TurnID: "turn", AgentID: "manager", Kind: "tool_result", ToolCallID: "second-resume", Text: `{"agent_id":"worker","resumed_from":"worker","generation":3}`},
	}
	if !workerProgressProven(append(replayed, next...), []swarm.PendingAgent{{AgentID: "worker", Generation: 3, Running: true}}) {
		t.Fatal("collecting and resuming again could not authorize a second progress update")
	}
}

func TestProgressAdmissionKeepsTheSameGenerationIfItFinishesDuringVerification(t *testing.T) {
	progress := []swarm.PendingAgent{{AgentID: "worker", Generation: 2, Running: true}}
	if !sameWorkerProgress(progress, []swarm.PendingAgent{{AgentID: "worker", Generation: 2}}) {
		t.Fatal("the same successor lost its progress update as it finished")
	}
	if sameWorkerProgress(progress, []swarm.PendingAgent{{AgentID: "worker", Generation: 3, Running: true}}) ||
		sameWorkerProgress(progress, []swarm.PendingAgent{{AgentID: "other", Generation: 2, Running: true}}) {
		t.Fatal("another execution inherited an earlier progress decision")
	}
}
