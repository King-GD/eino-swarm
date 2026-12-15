package remote

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Historical text stays in a private transfer. Only aggregate outcomes may
// enter test logs, including when a preview exposes the previous requirement.
func TestHistoricalTopicPreviews(t *testing.T) {
	path := os.Getenv("ZWAI_NOTE_REPLAY")
	if path == "" {
		t.Skip("needs a private note transfer")
	}
	var corpus struct {
		Cases []struct {
			Steps []struct{ Action, Before, After string }
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &corpus) != nil {
		t.Fatal("unavailable note transfer")
	}
	var attempts, exposed, retained int
	for _, c := range corpus.Cases {
		for i, step := range c.Steps {
			if i == 0 {
				continue
			}
			if step.Action != "replace" || step.Before == "" || step.Before == step.After || step.Before != c.Steps[i-1].After {
				t.Fatal("nonconsecutive replacement")
			}
			args, _ := json.Marshal(map[string]string{"query": step.Before})
			call := store.Event{Kind: "tool_call", Text: "read_project_topic(" + string(args) + ")"}
			prev := store.Event{Kind: "agent_message", Text: "Continuing"}
			attempts++
			if runningPreview([]store.Event{call}, "") != "" {
				exposed++
			}
			if runningPreview([]store.Event{prev, call}, "") == prev.Text {
				retained++
			}
		}
	}
	t.Logf("attempts=%d exposed=%d retained=%d", attempts, exposed, retained)
	if attempts == 0 || exposed > 0 || retained != attempts {
		t.Fatal("topic preview displaced visible progress")
	}
}
