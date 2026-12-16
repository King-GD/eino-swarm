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
	proposer := ProposePlanTool(e.runtimeFor(th.ID).planProposer("")).(tool.InvokableTool)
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
	out, err := e.runtimeFor(th.ID).planProposer(first)(next)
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

// A failed publication cannot move the expected draft forward. A conflict
// must not turn a blind retry into approval of somebody else's new content.
func TestPlanProposerFollowsOnlyItsOwnPublishedDrafts(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	propose := rt.planProposer("")
	check := func(text string, ok bool, code string) {
		t.Helper()
		out, err := propose(text)
		var result struct {
			OK    *bool  `json:"ok"`
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		if err != nil || json.Unmarshal([]byte(out), &result) != nil || result.OK == nil ||
			*result.OK != ok || result.Code != code || (result.Error != "") == ok {
			t.Fatalf("proposal %q: %q, %v", text, out, err)
		}
	}
	p := e.threadPlanFile(th.ID)
	if err := os.MkdirAll(p, 0o700); err != nil {
		t.Fatal(err)
	}
	check("unwritable", false, "")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	check(" first\n", true, "")
	db := e.store.DB()
	if err := db.Exec("CREATE TRIGGER stop_plan_write BEFORE UPDATE OF plan_markdown ON threads BEGIN SELECT RAISE(ABORT, 'publish failed'); END").Error; err != nil {
		t.Fatal(err)
	}
	check("unpublished", false, "")
	if err := db.Exec("DROP TRIGGER stop_plan_write").Error; err != nil {
		t.Fatal(err)
	}
	check("second", true, "")
	if err := e.SavePlanMarkdown(th.ID, "new edit"); err != nil {
		t.Fatal(err)
	}
	check("stale", false, "plan_changed")
	check("stale", false, "plan_changed")
	if data, err := os.ReadFile(p); err != nil || string(data) != "new edit" {
		t.Fatalf("edit on disk %q, %v", data, err)
	}
	propose = rt.planProposer("new edit")
	check("fresh", true, "")
	if err := e.store.DeleteThread(th.ID); err != nil {
		t.Fatal(err)
	}
	check("orphan", false, "")
	if data, err := os.ReadFile(p); err != nil || string(data) != "fresh" {
		t.Fatalf("a late proposal changed the file %q, %v", data, err)
	}
}
