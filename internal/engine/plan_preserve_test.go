package engine

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/tool"
)

// The assistant must also see a rejected proposal instead of success for a
// draft that lost its last condition.
func TestProposedPlanPreservesTheLastCondition(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	proposer := ProposePlanTool(func(s string) (string, error) { return e.proposePlanJSON(th.ID, s) }).(tool.InvokableTool)
	invoke := func(s string) bool {
		t.Helper()
		args, _ := json.Marshal(map[string]string{"markdown": s})
		out, err := proposer.InvokableRun(t.Context(), string(args))
		var reply struct {
			OK bool `json:"ok"`
		}
		if err != nil || json.Unmarshal([]byte(out), &reply) != nil {
			t.Fatalf("invalid tool result %v", err)
		}
		return reply.OK
	}
	valid := strings.Repeat("a", PlanMaxRunes-1) + "◇"
	if !invoke(valid) {
		t.Fatal("exactly the limit should fit")
	}
	for _, next := range []string{" ", valid + "x"} {
		if err := e.SavePlanMarkdown(th.ID, next); err == nil {
			t.Fatal("human edit accepted an invalid draft")
		}
		if invoke(next) {
			t.Fatalf("accepted invalid draft with %d bytes", len(next))
		}
		published, err := e.store.GetThread(th.ID)
		if err != nil || published.PlanMarkdown != valid {
			t.Fatalf("published a partial draft: %v", err)
		}
		if data, err := os.ReadFile(e.threadPlanFile(th.ID)); err != nil || string(data) != valid {
			t.Fatalf("lost previous draft on disk: %v", err)
		}
	}
	events, err := e.store.ListEvents(th.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	updates := 0
	for _, ev := range events {
		if ev.Kind == KindPlanUpdated {
			updates++
			if ev.Text != valid {
				t.Fatal("streamed a truncated draft")
			}
		}
	}
	if updates != 1 {
		t.Fatalf("got %d publications after one successful proposal", updates)
	}
}

// A proposal can be published between opening the editor and blurring it.
// Only a new edit from that version can replace it.
func TestPlanProposalInvalidatesAnEarlierEdit(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	empty := ""
	if err := e.SavePlanMarkdownIfCurrent(th.ID, "draft", &empty); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatalf("outside planning %v", err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	first := "# Draft"
	if err := e.SavePlanMarkdownIfCurrent(th.ID, first, &empty); err != nil {
		t.Fatal(err)
	}
	next := "# New proposal"
	out, err := e.proposePlanJSON(th.ID, next)
	if err != nil || out != `{"ok":true}` {
		t.Fatal(out, err)
	}
	if err := e.SavePlanMarkdownIfCurrent(th.ID, "edited", &first); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatalf("old edit %v", err)
	}
	if data, err := os.ReadFile(e.threadPlanFile(th.ID)); err != nil || string(data) != next {
		t.Fatalf("invalid edit reached file %v", err)
	}
	if err := e.SavePlanMarkdownIfCurrent(th.ID, "edited", &next); err != nil {
		t.Fatal(err)
	}
}
