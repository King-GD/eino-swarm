package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/skills"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/components/tool"
)

// ErrInvalidWorkdir means the working directory a project was given cannot be
// used. It is its own error so the HTTP layer can point the settings field at
// it instead of showing a generic failure next to the wrong control.
var ErrInvalidWorkdir = errors.New("engine: that working directory cannot be used")

// projectMemory caches one memory.Store per project.
//
// Sharing the instance is not an optimization: the store's mutex is what keeps
// a turn's manager and the review of the previous turn from losing each other's
// entries, and two instances over one directory have two mutexes and no
// protection at all.
type projectMemory struct {
	mu       sync.Mutex
	stores   map[string]*memory.Store
	external map[string]*skills.Store
}

// CreateProject opens a new project and prepares the directories it needs.
func (e *Engine) CreateProject(name, systemPrompt, workdir string, memoryEnabled bool) (*store.Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("engine: a project needs a name")
	}
	workdir, err := normalizeWorkdir(workdir)
	if err != nil {
		return nil, err
	}
	p := &store.Project{
		Name:          name,
		SystemPrompt:  strings.TrimSpace(systemPrompt),
		Workdir:       workdir,
		MemoryEnabled: memoryEnabled,
	}
	if err := e.store.CreateProject(p); err != nil {
		return nil, err
	}
	if err := e.prepareProjectDirs(p); err != nil {
		// A project whose directories could not be created would fail every
		// turn, so it does not get to exist half-made.
		_ = e.store.DeleteProject(p.ID)
		return nil, err
	}
	e.markProjectsChanged()
	return p, nil
}

// UpdateProject applies the fields the caller set. Each is a pointer so
// clearing the working directory (back to the managed one) is a different
// request from leaving it alone.
func (e *Engine) UpdateProject(id string, name, systemPrompt, workdir *string, memoryEnabled *bool) (*store.Project, error) {
	return e.EditProject(id, name, systemPrompt, workdir, memoryEnabled, nil, nil)
}

// EditProject keeps review decisions separate from ordinary form fields.
// Only editor transports call this method. Managers can only propose.
func (e *Engine) EditProject(id string, name, systemPrompt, workdir *string, memoryEnabled *bool, revision *int64, decision *store.InstructionDecision) (*store.Project, error) {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	if decision != nil {
		if name != nil || systemPrompt != nil || workdir != nil || memoryEnabled != nil || revision != nil {
			return nil, store.ErrProjectDescriptionConflict
		}
		e.generations.Lock()
		err := e.store.DecideProjectInstruction(id, *decision)
		e.generations.Unlock()
		if err != nil {
			return nil, err
		}
		e.markProjectsChanged()
		return e.store.GetProject(id)
	}
	candidate, err := e.store.GetProject(id)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if trimmed == "" {
			return nil, fmt.Errorf("engine: a project needs a name")
		}
		fields["name"] = trimmed
	}
	if systemPrompt != nil {
		fields["system_prompt"] = strings.TrimSpace(*systemPrompt)
		if revision != nil {
			fields["instruction_revision"] = *revision
		}
	}
	if workdir != nil {
		normalized, err := normalizeWorkdir(*workdir)
		if err != nil {
			return nil, err
		}
		fields["workdir"] = normalized
		candidate.Workdir = normalized
	}
	if memoryEnabled != nil {
		fields["memory_enabled"] = *memoryEnabled
	}
	if err := e.prepareProjectDirs(candidate); err != nil {
		return nil, err
	}
	e.generations.Lock()
	err = e.store.UpdateProject(id, fields)
	e.generations.Unlock()
	if err != nil {
		return nil, err
	}
	if len(fields) > 0 {
		e.markProjectsChanged()
	}
	return e.store.GetProject(id)
}

// DeleteProject removes a project, its conversations and the directories zwai
// created for it.
//
// A working directory the user chose is left alone. It is their code; a
// feature that can delete it because a project was tidied up is a feature
// nobody can risk using.
func (e *Engine) DeleteProject(id string) error {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	p, err := e.store.GetProject(id)
	if err != nil {
		return err
	}
	threadIDs, err := e.store.ListThreadIDsByProject(id)
	if err != nil {
		return err
	}
	threads := make([]*store.Thread, 0, len(threadIDs))
	for _, tid := range threadIDs {
		th, err := e.store.GetThread(tid)
		if err != nil {
			return err
		}
		threads = append(threads, th)
		if err := e.Interrupt(tid); err != nil && !errors.Is(err, ErrIdle) && !errors.Is(err, ErrNotFound) {
			return err
		}
		e.closeRuntime(tid)
	}
	e.generations.Lock()
	if err := e.store.DeleteProject(id); err != nil {
		e.generations.Unlock()
		return err
	}
	e.generations.threads = nil
	e.generations.Unlock()
	e.markProjectsChanged()
	for _, th := range threads {
		e.dropSubscribers(th.ID)
		e.removeManagedTaskWorkspace(th)
	}
	e.forgetProjectMemory(id)
	dir := e.cfg.ProjectDir(p.ID)
	err = e.managedDirectory(e.cfg.ProjectsDir(), false)
	if err == nil {
		err = removeProjectFiles(dir, e.cfg.ProjectWorkspaceDir(p.ID))
	}
	if err != nil && !os.IsNotExist(err) {
		e.log.Warn("could not remove a project directory", "project", p.ID, "path", dir, "err", err)
	}
	return nil
}

// ListProjects returns every project for the sidebar.
func (e *Engine) ListProjects() ([]store.Project, error) { return e.store.ListProjects() }

// ProjectsRevision invalidates open sidebars after project management writes.
// Each engine starts with a fresh token so a replacement also triggers a read.
func (e *Engine) ProjectsRevision() string { return *e.projectsRevision.Load() }

func (e *Engine) markProjectsChanged() {
	revision := store.NewID("")
	e.projectsRevision.Store(&revision)
}

// ReorderProjects saves the order seen by every sidebar.
func (e *Engine) ReorderProjects(ids []string) error {
	if err := e.store.ReorderProjects(ids); err != nil {
		return err
	}
	if len(ids) > 0 {
		e.markProjectsChanged()
	}
	return nil
}

// GetProject loads one project.
func (e *Engine) GetProject(id string) (*store.Project, error) { return e.store.GetProject(id) }

// MoveThread puts a conversation in a project, or takes it out of one. Its
// files do not move: the workspace it worked in is where its output already
// is, and silently relocating that would lose it.
func (e *Engine) MoveThread(threadID, projectID string) error {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	if _, err := e.store.GetThread(threadID); err != nil {
		return err
	}
	if projectID = strings.TrimSpace(projectID); projectID != "" {
		if _, err := e.store.GetProject(projectID); err != nil {
			return err
		}
	}
	rt := e.runtimeFor(threadID)
	rt.projectMoveMu.Lock()
	defer rt.projectMoveMu.Unlock()
	// Generation observers take generations before the runtime mutex.
	e.generations.Lock()
	defer e.generations.Unlock()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return e.store.SetThreadProject(threadID, projectID)
}

// ProjectWorkdir is where a project's conversations work: the directory the
// user named, or the one zwai manages for it.
func (e *Engine) ProjectWorkdir(p *store.Project) string {
	if strings.TrimSpace(p.Workdir) != "" {
		return p.Workdir
	}
	return e.cfg.ProjectWorkspaceDir(p.ID)
}

// ProjectMemory returns the shared memory store for a project, whether or not
// that project has memory switched on — the Memory panel still reads it, so a
// project that was switched off does not look like it lost its notes.
func (e *Engine) ProjectMemory(projectID string) *memory.Store {
	e.memory.mu.Lock()
	defer e.memory.mu.Unlock()
	if s, ok := e.memory.stores[projectID]; ok {
		return s
	}
	settings := e.cfg.MemorySnapshot()
	s := memory.NewLimited(e.cfg.ProjectMemoryDir(projectID), settings.Limit(), settings.EntryLimit())
	e.memory.stores[projectID] = s
	return s
}

// LibraryMemory is the shared skill library for conversations that belong to
// no project. It is one store, cached like a project's, because two reviews
// writing the same directory need one mutex.
func (e *Engine) LibraryMemory() *memory.Store {
	e.memory.mu.Lock()
	defer e.memory.mu.Unlock()
	if s, ok := e.memory.stores[memory.LibraryID]; ok {
		return s
	}
	settings := e.cfg.MemorySnapshot()
	s := memory.NewLimited(e.cfg.LibraryDir(), settings.Limit(), settings.EntryLimit())
	e.memory.stores[memory.LibraryID] = s
	return s
}

// libraryContextForThread is the post-turn review target for a conversation
// in no project. The live turn uses libraryLiveContext, which carries the
// same store into the prompt as a read-only index.
func (e *Engine) libraryContextForThread(threadID string) *projectContext {
	if !e.cfg.MemorySnapshot().Enabled {
		return nil
	}
	th, err := e.store.GetThread(threadID)
	if err != nil || strings.TrimSpace(th.ProjectID) != "" {
		return nil
	}
	return &projectContext{memory: e.LibraryMemory(), library: true}
}

func (e *Engine) forgetProjectMemory(projectID string) {
	e.memory.mu.Lock()
	delete(e.memory.stores, projectID)
	if catalog := e.memory.external[projectID]; catalog != nil {
		catalog.Invalidate()
		delete(e.memory.external, projectID)
	}
	e.memory.mu.Unlock()
}

// MemoryEnabled reports whether a project's memory is live. Both switches have
// to be on: the global one is the operator's, the project's is the user's.
func (e *Engine) MemoryEnabled(p *store.Project) bool {
	return p != nil && p.MemoryEnabled && e.cfg.MemorySnapshot().Enabled
}

// projectContext is what a project contributes to one turn: the extra prompt
// sections and, when memory is on, the tools that maintain them.
//
// It is built once at the start of a turn. The memory block is therefore a
// snapshot: writes during the turn land on disk and show up in tool results,
// but the prompt's prefix stays stable so the provider's cache keeps hitting.
type projectContext struct {
	project  *store.Project
	memory   *memory.Store
	sections string
	notes    []memory.NoteRecord
	planning bool
	hasTopic bool
	// tools is the manager set. Workers get the read-only skill tools in
	// viewTools alongside their workspace tools.
	tools     []tool.BaseTool
	viewTools []tool.BaseTool
	// workerText is the notes/skills snapshot and the return-to-manager
	// contract, plus the installed skill index when present.
	workerText string
	changes    func(memory.Change)
	// library is the shared skill store for a conversation in no project.
	// The live turn lists those skills and can open one. It does not write
	// them; the post-turn review does. A project still gets its own catalog.
	library bool
}

// reviewKey is the lock a review holds. One project at a time, and every
// conversation outside a project shares the library so two of them cannot
// each decide the catalog has room.
func (pc *projectContext) reviewKey() string {
	if pc != nil && pc.project != nil {
		if id := strings.TrimSpace(pc.project.ID); id != "" {
			return id
		}
	}
	return memory.LibraryID
}

// promptSections is what this context adds to the manager's prompt. A nil
// context adds nothing: memory switched off, including a conversation in no
// project while that switch is off.
func (pc *projectContext) promptSections() string {
	if pc == nil {
		return ""
	}
	return pc.sections
}

// managerTools gives the manager the memory tools on top of the workspace
// toolset.
//
// Write tools stay here: a sub-agent sees one task and none of the
// conversation, so it is in no position to judge what is worth remembering —
// and five workers curating one bounded store at once is how it fills with
// near-duplicates. Workers still get skill_view (see workerTools).
func (pc *projectContext) managerTools(set *tools.Set) []tool.BaseTool {
	if set == nil {
		return nil
	}
	if pc == nil || len(pc.tools) == 0 {
		return set.Tools
	}
	// A fresh slice: the same backing array is registered on the sub-agents as
	// Registry.SubAgentTools, and appending in place would hand them the
	// write tools too.
	out := make([]tool.BaseTool, 0, len(set.Tools)+len(pc.tools))
	out = append(out, set.Tools...)
	return append(out, pc.tools...)
}

// workerTools is the workspace toolset plus skill_view when this project has
// memory. It never includes memory or skill_manage.
func (pc *projectContext) workerTools(set *tools.Set) []tool.BaseTool {
	if set == nil {
		return nil
	}
	if pc == nil || len(pc.viewTools) == 0 {
		return set.Tools
	}
	out := make([]tool.BaseTool, 0, len(set.Tools)+len(pc.viewTools))
	out = append(out, set.Tools...)
	return append(out, pc.viewTools...)
}

// workerPreambleTail is the memory snapshot prepended after the host facts.
func (pc *projectContext) workerPreambleTail() string {
	if pc == nil {
		return ""
	}
	return pc.workerText
}

// memoryLive reports whether this turn's project has a usable memory store.
func (pc *projectContext) memoryLive() bool {
	return pc != nil && pc.memory != nil
}

// projectContextFor assembles a turn's project contribution. A conversation
// in no project gets the shared skill library: the index in the prompt and
// skill_view, with no notes and no write tools.
func (e *Engine) projectContextFor(th *store.Thread) (*projectContext, error) {
	return e.projectContextForQuery(th, "")
}

func (e *Engine) projectContextForQuery(th *store.Thread, query string) (*projectContext, error) {
	if strings.TrimSpace(th.ProjectID) == "" {
		return e.libraryLiveContext(), nil
	}
	p, err := e.store.GetProject(th.ProjectID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			// The workspace already fell back to the per-conversation one; a
			// turn is more use than a refusal.
			e.log.Warn("conversation points at a project that is not there",
				"thread", th.ID, "project", th.ProjectID)
			return nil, nil
		}
		return nil, err
	}
	pc := &projectContext{project: p, planning: th.PlanMode}
	graphEnabled := e.cfg.SwarmSnapshot().Graph
	settings := e.cfg.MemorySnapshot()
	var snap memory.Snapshot
	var skills []memory.SkillInfo
	var related string
	if p.MemoryEnabled && settings.Enabled {
		mem := e.ProjectMemory(p.ID)
		if snap, err = mem.Read(); err != nil {
			// Memory the process cannot read must not cost the user a turn:
			// run without it and say so in the log. pc.memory stays nil, so
			// nothing downstream offers a tool that would fail on every call.
			e.log.Warn("could not read a project's memory", "project", p.ID, "err", err)
		} else {
			pc.memory = mem
			pc.notes = snap.Records
			pc.viewTools = memory.TaskViewTools(mem, p.ID)
			if pc.planning {
				pc.tools = memory.TaskViewTools(mem, p.ID)
			} else {
				pc.tools = memory.TaskTools(mem, p.ID, graphEnabled)
			}
			if settings.RelevantContext {
				pc.hasTopic = true
				topic := memory.NewTopicTool(mem, e.topicHistory(p.ID))
				pc.tools = append(pc.tools, topic)
				pc.viewTools = append(pc.viewTools, topic)
			}
			// An unreadable skills directory costs the index, not the notes.
			if skills, err = mem.ListSkills(); err != nil {
				e.log.Warn("could not list a project's skills", "project", p.ID, "err", err)
			}
			if settings.RelevantContext && strings.TrimSpace(query) != "" {
				knowledge, readErr := mem.Knowledge()
				if readErr != nil {
					e.log.Warn("project knowledge unavailable", "project", p.ID, "err", readErr)
				}
				var facts []memory.RecallRecord
				if graphEnabled {
					facts = e.projectRecallRecords(p.ID)
				}
				skills, related = memory.RelevantContext(query, skills, settings.IndexMax(), knowledge, facts, settings.Limit())
				if strings.TrimSpace(knowledge.Text) != "" {
					related = memory.WithReferenceChecks(related, settings.Limit())
				}
			}
		}
	}
	if pc.planning && pc.memoryLive() {
		pc.sections, pc.workerText = memory.PlanningPromptSections(p.SystemPrompt, snap, skills, settings.IndexMax())
	} else {
		pc.sections = memory.PromptSections(p.SystemPrompt, snap, skills, settings.IndexMax(), pc.memoryLive(), graphEnabled)
		if pc.memoryLive() {
			pc.workerText = memory.WorkerPromptSections(snap, skills, settings.IndexMax(), graphEnabled)
		}
	}
	pc.sections += related
	pc.workerText += related
	e.attachExternalSkills(pc)
	return pc, nil
}

// libraryLiveContext is the prompt and the read-only skill tool for a
// conversation in no project. Memory off means the library stays on disk
// and out of the prompt, the same rule as a project.
func (e *Engine) libraryLiveContext() *projectContext {
	settings := e.cfg.MemorySnapshot()
	if !settings.Enabled {
		return nil
	}
	mem := e.LibraryMemory()
	skills, err := mem.ListSkills()
	if err != nil {
		e.log.Warn("could not list the shared skill library", "err", err)
		skills = nil
	}
	view := memory.TaskViewTools(mem, memory.LibraryID)
	return &projectContext{
		memory:     mem,
		library:    true,
		tools:      view,
		viewTools:  view,
		sections:   memory.LibraryPromptSections(skills, settings.IndexMax()),
		workerText: memory.LibraryWorkerPromptSections(skills, settings.IndexMax()),
	}
}

// prepareProjectDirs creates what a project needs before a turn runs in it.
// The tools refuse to start against a missing base directory, and a failure
// here is far easier to read than one per tool call.
func (e *Engine) prepareProjectDirs(p *store.Project) error {
	dirs := []string{e.cfg.ProjectMemoryDir(p.ID)}
	if strings.TrimSpace(p.Workdir) == "" {
		dirs = append(dirs, e.cfg.ProjectWorkspaceDir(p.ID))
	}
	for _, d := range dirs {
		if err := e.managedDirectory(d, true); err != nil {
			return fmt.Errorf("engine: create %s: %w", d, err)
		}
	}
	return nil
}

// normalizeWorkdir checks a user-supplied working directory.
//
// It must be absolute and it must already exist. Creating it would be worse
// than refusing: a typo in a path is how an agent ends up working in an empty
// directory that looks like the right one, and finding that out ten minutes
// into a turn.
func normalizeWorkdir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", nil
	}
	// Nonblank paths are filesystem identities. Trimming a selected name can
	// redirect a turn into a different existing sibling without any error.
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%w: %q is not an absolute path", ErrInvalidWorkdir, dir)
	}
	clean := filepath.Clean(dir)
	info, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrInvalidWorkdir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: %q is not a directory", ErrInvalidWorkdir, clean)
	}
	return clean, nil
}
