package engine

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestProjectNotesActivateOnceWhenSuppliedToTheManager(t *testing.T) {
	const existing = "The reference register uses local dates."
	const added = "The audit register uses UTC dates."
	e, exchanges := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		var system string
		for _, msg := range req.Messages {
			if msg.Role == schema.System {
				system += msg.Content
			}
		}
		if !strings.Contains(system, existing) || strings.Contains(system, added) != (step == 3) {
			t.Errorf("request %d contains the wrong memory snapshot", step)
		}
		if step == 1 {
			writeScheduleCompletionTool(w, req, memory.ToolMemory, `{"action":"add","content":"`+added+`"}`)
			return
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Reviewed both registers."}, "stop")
	})
	e.cfg.Memory.AutoReview = false
	project, err := e.CreateProject("Registers", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	mem := e.ProjectMemory(project.ID)
	if _, _, err := mem.Add(existing); err != nil {
		t.Fatal(err)
	}
	for turnNumber := range 2 {
		thread, err := e.CreateThread("Check the register", "", project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.projectContextFor(thread); err != nil {
			t.Fatal(err)
		}
		before, err := mem.Read()
		if err != nil || len(before.Records) == 0 || before.Records[0].Activations != int64(turnNumber) {
			t.Fatalf("preparing context counted as use: %+v, err=%v", before.Records, err)
		}
		turn, err := e.StartTurn(thread.ID, "Check the register.")
		if err != nil {
			t.Fatal(err)
		}
		waitTurn(t, e, turn.ID)
		got, err := mem.Read()
		if err != nil || len(got.Records) != 2 ||
			got.Records[0].Activations != int64(turnNumber+1) || got.Records[0].Views != 0 ||
			got.Records[1].Activations != int64(turnNumber) {
			t.Fatalf("turn %d counted the wrong notes: %+v, err=%v", turnNumber+1, got.Records, err)
		}
	}
	if got := len(exchanges.snapshot()); got != 3 {
		t.Fatalf("manager requests = %d, want 3 across two activations", got)
	}
}

type noteUsageTestModel struct {
	model.BaseChatModel
	err error
}

func (m noteUsageTestModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return schema.AssistantMessage("Checked.", nil), m.err
}

func (m noteUsageTestModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, m.err
}

func TestNoteUsageWaitsForModelAcceptanceOfThePrompt(t *testing.T) {
	const section = "## Memory\n\nReference dates use UTC."
	var uses int
	usage := &noteActivation{section: section, record: func() { uses++ }}
	input := []*schema.Message{schema.SystemMessage(section)}
	refusal := errors.New("provider refused")
	wrapped, err := usage.WrapModel(context.Background(), noteUsageTestModel{err: refusal}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrapped.Generate(context.Background(), input); !errors.Is(err, refusal) || uses != 0 {
		t.Fatalf("refused request counted: uses=%d err=%v", uses, err)
	}
	if _, err := wrapped.Stream(context.Background(), input); !errors.Is(err, refusal) || uses != 0 {
		t.Fatalf("refused stream counted: uses=%d err=%v", uses, err)
	}
	wrapped, err = usage.WrapModel(context.Background(), noteUsageTestModel{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrapped.Generate(context.Background(), []*schema.Message{nil, schema.UserMessage(section)}); err != nil || uses != 0 {
		t.Fatalf("user text counted as prompt memory: uses=%d err=%v", uses, err)
	}
	if _, err := wrapped.Generate(context.Background(), input); err != nil || uses != 1 {
		t.Fatalf("accepted request did not activate the notes: uses=%d err=%v", uses, err)
	}
}

func TestLateNoteActivationCannotWriteAfterProjectDeletion(t *testing.T) {
	e := newTestEngine(t)
	project, err := e.CreateProject("Removed project", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	mem := e.ProjectMemory(project.ID)
	if _, _, err := mem.Add("Use the signed receipt."); err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("Check the receipt", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	pc, err := e.projectContextFor(thread)
	if err != nil {
		t.Fatal(err)
	}
	activation := e.managerNoteActivation(pc)
	if err := e.DeleteProject(project.ID); err != nil {
		t.Fatal(err)
	}
	activation.accepted([]*schema.Message{schema.SystemMessage(pc.sections)})
	if got, err := mem.Read(); err != nil || len(got.Records) != 0 {
		t.Fatalf("removed project has active notes: %+v, err=%v", got.Records, err)
	}
}

func TestProjectNoteViewWaitsForOwnedStartupRecovery(t *testing.T) {
	e := newTestEngine(t)
	e.BeginRestore()
	if _, err := e.ViewProjectMemoryNote("missing", "note"); !errors.Is(err, ErrRestoring) {
		t.Fatalf("a tracking mutation bypassed recovery admission: %v", err)
	}
	if _, err := e.SaveProjectNotes("missing", "preview-rev", "Reviewed wording.", true); !errors.Is(err, ErrRestoring) {
		t.Fatalf("a wording save bypassed recovery admission: %v", err)
	}
	e.FinishRestore()
}
