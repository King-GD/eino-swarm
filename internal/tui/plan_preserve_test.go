package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/cloudwego/eino/components/tool"
)

// A tool failure must never make a draft available to /implement.
func TestTerminalCannotApproveAPlanThatFailedToSave(t *testing.T) {
	if err := (*PlanState)(nil).SetMarkdown("draft"); err != nil {
		t.Fatal(err)
	}
	for _, failure := range []string{"mkdir", "write", "length", "blank"} {
		t.Run(failure, func(t *testing.T) {
			p := NewPlanState(nil, nil, "", nil)
			p.SetOn(true)
			root := t.TempDir()
			p.path = filepath.Join(root, "draft")
			switch failure {
			case "mkdir":
				if err := os.WriteFile(p.path, nil, 0600); err != nil {
					t.Fatal(err)
				}
				p.path = filepath.Join(p.path, "draft")
			case "write":
				p.path = root
			}
			var proposer tool.InvokableTool
			for _, v := range p.ManagerTools() {
				if info, err := v.Info(t.Context()); err == nil && info.Name == engine.ToolProposePlan {
					proposer = v.(tool.InvokableTool)
				}
			}
			if proposer == nil {
				t.Fatal("missing plan tool")
			}
			next := "unsaved"
			if failure == "length" {
				next = strings.Repeat("界", engine.PlanMaxRunes+1)
			}
			if failure == "blank" {
				next = " "
			}
			reply, err := proposer.InvokableRun(t.Context(), `{"markdown":"`+next+`"}`)
			ok := p.approve()
			if err != nil || !strings.Contains(reply, `"ok":false`) || p.Markdown() != "" || ok || p.takeApproval() != "" {
				t.Fatalf("tool error=%v, result=%.120s, saved bytes=%d, approved=%v", err, reply, len(p.Markdown()), ok)
			}
			p.path = filepath.Join(root, "available")
			if err := p.SetMarkdown("  updated  "); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(p.path); err != nil || string(data) != "updated" || !p.approve() || p.takeApproval() != "updated" {
				t.Fatalf("lost a valid retry %v", err)
			}
			reply, err = proposer.InvokableRun(t.Context(), `{"markdown":"late"}`)
			if err != nil || !strings.Contains(reply, `"ok":false`) || p.Markdown() != "updated" {
				t.Fatalf("late proposal replaced the saved draft: %s %v", reply, err)
			}
		})
	}
}
