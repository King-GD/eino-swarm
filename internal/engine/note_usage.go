package engine

import (
	"context"
	"strings"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// SaveProjectNotes orders the editor's revision-checked write against project
// deletion and backup so a late save cannot recreate a removed memory store.
func (e *Engine) SaveProjectNotes(projectID, rev, text string, ordered bool) (memory.Snapshot, error) {
	done, err := e.beginAdmission()
	if err != nil {
		return memory.Snapshot{}, err
	}
	defer done()
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	if _, err := e.store.GetProject(projectID); err != nil {
		return memory.Snapshot{}, err
	}
	mem := e.ProjectMemory(projectID)
	if ordered {
		return mem.RewriteNotesIf(rev, text)
	}
	return mem.OverwriteIf(rev, text)
}

func (e *Engine) SaveProjectKnowledge(projectID, rev, text string) (memory.Knowledge, error) {
	done, err := e.beginAdmission()
	if err != nil {
		return memory.Knowledge{}, err
	}
	defer done()
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	if _, err := e.store.GetProject(projectID); err != nil {
		return memory.Knowledge{}, err
	}
	return e.ProjectMemory(projectID).SaveKnowledge(rev, text)
}

// ViewProjectMemoryNote records an explicit human view. Keep the project alive
// across the metadata write and order it against backup and engine restart.
func (e *Engine) ViewProjectMemoryNote(projectID, noteID string) (memory.NoteRecord, error) {
	done, err := e.beginAdmission()
	if err != nil {
		return memory.NoteRecord{}, err
	}
	defer done()
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	if _, err := e.store.GetProject(projectID); err != nil {
		return memory.NoteRecord{}, err
	}
	return e.ProjectMemory(projectID).ReadNote(noteID)
}

// noteActivation is shared by the manager's model rounds in one execution.
// Merely reading memory for setup or review does not activate it.
type noteActivation struct {
	adk.BaseChatModelAgentMiddleware
	once    sync.Once
	section string
	record  func()
}

func (e *Engine) managerNoteActivation(pc *projectContext) *noteActivation {
	if pc == nil || len(pc.notes) == 0 {
		return nil
	}
	return &noteActivation{
		section: strings.TrimSpace(pc.sections),
		record: func() {
			// DeleteProject and restore invalidate this store. A late model
			// response must not recreate a removed project's metadata files.
			e.memory.mu.Lock()
			defer e.memory.mu.Unlock()
			if e.memory.stores[pc.project.ID] != pc.memory {
				return
			}
			if err := pc.memory.ActivateNotes(pc.notes); err != nil {
				e.log.Warn("could not record project memory activation", "project", pc.project.ID, "err", err)
			}
		},
	}
}

func (a *noteActivation) WrapModel(_ context.Context, inner model.BaseChatModel, _ *adk.ModelContext) (model.BaseChatModel, error) {
	return &noteActivationModel{BaseChatModel: inner, usage: a}, nil
}

func (a *noteActivation) accepted(input []*schema.Message) {
	for _, msg := range input {
		if msg != nil && msg.Role == schema.System && strings.Contains(msg.Content, a.section) {
			a.once.Do(a.record)
			return
		}
	}
}

type noteActivationModel struct {
	model.BaseChatModel
	usage *noteActivation
}

func (m *noteActivationModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	out, err := m.BaseChatModel.Generate(ctx, input, opts...)
	if err == nil {
		m.usage.accepted(input)
	}
	return out, err
}

func (m *noteActivationModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	out, err := m.BaseChatModel.Stream(ctx, input, opts...)
	if err == nil {
		m.usage.accepted(input)
	}
	return out, err
}
