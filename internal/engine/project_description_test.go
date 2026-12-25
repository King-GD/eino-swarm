package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/tool"
)

func TestProjectDescriptionToolRequiresAnExplicitDescription(t *testing.T) {
	e := newTestEngine(t)
	project, err := e.CreateProject("Instructions", "Keep this policy", "", false)
	if err != nil {
		t.Fatal(err)
	}
	thread := &store.Thread{Title: "Update instructions", ProjectID: project.ID}
	if err := e.store.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, ProjectID: project.ID}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	writer := e.projectDescriptionTool(project, turn).(tool.InvokableTool)
	info, err := writer.Info(context.Background())
	if err != nil || !strings.Contains(info.Desc, "review") || !strings.Contains(info.Desc, "does not change") {
		t.Fatalf("description tool does not explain approval: %+v %v", info, err)
	}
	ctx := context.Background()
	for _, args := range []string{
		`{}`, `{"description":null}`, `{"description":3}`, `{"description":"partial"`, `[]`,
		`{"description":"first","description":"second"}`, `{"Description":"wrong case"}`,
		`{"description":"first"} {}`, `{"description":"` + string([]byte{0xff}) + `"}`,
	} {
		out, err := writer.InvokableRun(ctx, args)
		if err != nil || !strings.Contains(out, `"ok":false`) {
			t.Fatalf("malformed input %q: %s %v", args, out, err)
		}
	}
	got, err := e.GetProject(project.ID)
	if err != nil || got.SystemPrompt != project.SystemPrompt {
		t.Fatalf("invalid inputs changed project: %+v %v", got, err)
	}

	const revised = "Keep the revised policy."
	out, err := writer.InvokableRun(ctx, `{"description":"`+revised+`"}`)
	if err != nil || !strings.Contains(out, "pending_review") {
		t.Fatalf("proposal: %s %v", out, err)
	}
	got, err = e.GetProject(project.ID)
	if err != nil || got.SystemPrompt != project.SystemPrompt || got.InstructionProposal == nil || got.InstructionProposal.Text != revised {
		t.Fatalf("draft: %+v %v", got, err)
	}
	decide := func(action string) {
		t.Helper()
		got, err = e.EditProject(project.ID, nil, nil, nil, nil, nil, &store.InstructionDecision{Action: action, ProposalID: got.InstructionProposal.ID, Revision: &got.InstructionRevision})
		if err != nil || got.InstructionProposal != nil {
			t.Fatalf("decision: %+v %v", got, err)
		}
	}
	decide("reject")
	if got.SystemPrompt != project.SystemPrompt {
		t.Fatal("rejected change applied")
	}
	out, err = writer.InvokableRun(ctx, `{"description":""}`)
	if err != nil || !strings.Contains(out, "pending_review") {
		t.Fatalf("clear: %s %v", out, err)
	}
	got, err = e.GetProject(project.ID)
	if err != nil || got.SystemPrompt != project.SystemPrompt || got.InstructionProposal == nil {
		t.Fatal("cleared before approval")
	}
	decide("approve")
	if got.SystemPrompt != "" {
		t.Fatal("clear not applied")
	}
	out, err = writer.InvokableRun(ctx, `{"description":"stale"}`)
	if err != nil || !strings.Contains(out, `"ok":false`) {
		t.Fatalf("stale: %s %v", out, err)
	}
}

func TestProjectInstructionStaleEditorsAndVersionLookup(t *testing.T) {
	e := newTestEngine(t)
	p, err := e.CreateProject("Policy", "first", "", false)
	if err != nil {
		t.Fatal(err)
	}
	text := "second"
	if _, err = e.EditProject(p.ID, nil, &text, nil, nil, &p.InstructionRevision, nil); err != nil {
		t.Fatal(err)
	}
	v, err := e.ProjectInstructionVersion(p.ID, 0)
	if err != nil || v.Text != "first" {
		t.Fatalf("history: %+v %v", v, err)
	}
	decision := &store.InstructionDecision{Action: "restore", Revision: &p.InstructionRevision, Restore: &p.InstructionRevision}
	rev := e.ProjectsRevision()
	for _, d := range []*store.InstructionDecision{nil, decision} {
		if _, err = e.EditProject(p.ID, nil, &text, nil, nil, &p.InstructionRevision, d); err != store.ErrProjectDescriptionConflict {
			t.Fatalf("stale or mixed request: %v", err)
		}
	}
	if _, err = e.EditProject(p.ID, nil, nil, nil, nil, nil, decision); err != store.ErrProjectDescriptionConflict || e.ProjectsRevision() != rev {
		t.Fatalf("stale restore: %v", err)
	}
}
