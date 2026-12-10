package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// Tool names. They travel in transcripts and in the Trace view, so renaming
// one changes what a stored conversation looks like on replay.
const (
	ToolMemory = "memory"
	// ToolApplyReview is the engine-bound batch tool, not a manager write tool.
	ToolApplyReview = "apply_memory_review"
	ToolSkillView   = "skill_view"
	ToolSkillManage = "skill_manage"
)

// Change is one thing a tool call did. The engine collects these to report
// what a review changed, which is better than parsing the tool's own JSON back
// out of the transcript.
type Change struct {
	// Target is ToolMemory or ToolSkillManage.
	Target string `json:"target"`
	// Action is add / replace / remove for memory, create / patch / merge / delete for
	// a skill; promote / demote move existing content during a requested tidy.
	Action string `json:"action"`
	// Name is the skill's name, empty for memory.
	Name string `json:"name,omitempty"`
	// Text previews what was written or dropped, clipped.
	//
	// "Memory updated" tells a user something happened; it does not tell them
	// whether it is something they want stored. Only the text does, and the
	// transcript is where they are already looking.
	Text string `json:"text,omitempty"`
	// Before and After retain the complete changed content. A nil side means
	// this receipt has only a preview; an empty string is a known absent side.
	Before *string `json:"before,omitempty"`
	After  *string `json:"after,omitempty"`
}

// changeTextMax bounds the preview. Long enough for a note, short enough that
// one review cannot push an answer off the screen.
const changeTextMax = 160

// Tools returns the three memory tools bound to one project's store. onChange
// may be nil; when set it is called once per write that actually landed, and
// must be safe for concurrent use. The manager gets this set. Sub-agents get
// ViewTools: they may open a recorded procedure, not curate the store.
// With a NotesDraft.Store, note callbacks describe pending draft edits; the
// caller must wait for Commit before reporting them as persisted changes.
func Tools(s *Store, onChange func(Change), graphEnabled ...bool) []tool.BaseTool {
	return memoryTools(s, &skillViewTool{store: s}, onChange, len(graphEnabled) > 0 && graphEnabled[0])
}

// TaskTools binds the manager's skill_view to the catalog that actually
// serves it, even if the conversation moves while its task is running.
func TaskTools(s *Store, catalog string, graphEnabled bool) []tool.BaseTool {
	return memoryTools(s, &skillViewTool{store: s, catalog: catalog}, nil, graphEnabled)
}

func memoryTools(s *Store, view *skillViewTool, onChange func(Change), graphEnabled bool) []tool.BaseTool {
	if onChange == nil {
		onChange = func(Change) {}
	}
	return []tool.BaseTool{
		&memoryTool{store: s, onChange: onChange, graphEnabled: graphEnabled},
		view,
		&skillManageTool{store: s, onChange: onChange},
	}
}

// ViewTools is the read-only subset: skill_view. Workers receive this so a
// recorded procedure is reachable without five of them writing the same store.
func ViewTools(s *Store) []tool.BaseTool {
	if s == nil {
		return nil
	}
	return []tool.BaseTool{&skillViewTool{store: s}}
}

// TaskViewTools gives a task's read-only consumers a catalog-bound tool.
func TaskViewTools(s *Store, catalog string) []tool.BaseTool {
	return []tool.BaseTool{&skillViewTool{store: s, catalog: catalog}}
}

// InspectTools lets a maintenance reviewer compare procedures without
// counting its inspection as a task use.
func InspectTools(s *Store) []tool.BaseTool {
	return []tool.BaseTool{&skillViewTool{store: s, maintenance: true}}
}

// CatalogTools is the Memory panel's tidy set: open a skill, then merge,
// patch or delete. Project tidy adds ReclassifyTools separately; it never
// receives direct note writes or a source-extraction batch.
func CatalogTools(s *Store, onChange func(Change)) []tool.BaseTool {
	if s == nil {
		return nil
	}
	if onChange == nil {
		onChange = func(Change) {}
	}
	return []tool.BaseTool{
		&skillViewTool{store: s, maintenance: true},
		&skillManageTool{store: s, onChange: onChange},
	}
}

// Names lists the tools Tools returns, for the system prompt and for tracing.
func Names() []string { return []string{ToolMemory, ToolSkillView, ToolSkillManage} }

// ViewNames lists the tools ViewTools returns.
func ViewNames() []string { return []string{ToolSkillView} }

// CatalogNames lists the tools CatalogTools returns.
func CatalogNames() []string { return []string{ToolSkillView, ToolSkillManage} }

// WriteNames lists the tools that mutate the store. Workers must not get them.
func WriteNames() []string { return []string{ToolMemory, ToolSkillManage} }

// ---------- memory ----------

type memoryTool struct {
	store        *Store
	onChange     func(Change)
	graphEnabled bool
}

type entryCapacityError struct {
	*EntryTooLongError
	preview *noteCapacityPreview
}

func (e *entryCapacityError) Unwrap() error { return e.EntryTooLongError }

func (t *memoryTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: ToolMemory,
		Desc: "Curate the notes carried into every future conversation in this project. " +
			memoryBoundaryForGraph([]bool{t.graphEnabled}) +
			NoteWritingGuidance + "\n\n" +
			"Do not store this conversation's working details, a remaining count or other " +
			"status that will change again, or anything easily looked up again. A pointer " +
			"must name an existing skill without restating its body. A note that restates " +
			"a recorded skill is refused. The store is bounded by a total and a per-note " +
			"cap: a write that would grow it past either is refused, including replace with a " +
			"longer note. The result includes over_by or entry_max and the current notes. " +
			"Do not retry the same content; shorten related notes or record a procedure as a skill.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"action": {Type: schema.String, Required: true,
				Desc: "add, replace or remove",
				Enum: []string{"add", "replace", "remove"}},
			"content": {Type: schema.String,
				Desc: "the note to store; required for add and replace"},
			"old_text": {Type: schema.String,
				Desc: "a short substring that identifies exactly one existing note; required for replace and remove. If several notes match, the result lists them — pass a longer unique substring."},
		}),
	}, nil
}

func (t *memoryTool) InvokableRun(_ context.Context, args string, _ ...tool.Option) (string, error) {
	var a struct {
		Action  string `json:"action"`
		Content string `json:"content"`
		OldText string `json:"old_text"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return failure("could not read the arguments: %v", err), nil
	}
	var (
		snap    Snapshot
		err     error
		changed = true
		// What the change did, for the line the user reads.
		text          = a.Content
		before, after string
	)
	action := strings.ToLower(strings.TrimSpace(a.Action))
	switch action {
	case "add":
		snap, changed, err = t.store.Add(a.Content)
		after = normalizeEntry(a.Content)
	case "replace":
		snap, before, err = t.store.replace(a.OldText, a.Content)
		after = normalizeEntry(a.Content)
	case "remove":
		snap, text, err = t.store.Remove(a.OldText)
		before = text
	default:
		return failure("unknown action %q; use add, replace or remove", a.Action), nil
	}
	if err != nil {
		var overflow *OverflowError
		if errors.As(err, &overflow) && (action == "add" || action == "replace") {
			// The refused candidate already includes separators and a replaced
			// note's removal. Subtracting its excess gives the exact content cap.
			maxContent := max(0, utf8.RuneCountInString(after)-overflow.OverBy())
			if t.store.EntryMax() > 0 {
				maxContent = min(maxContent, t.store.EntryMax())
			}
			return memoryFailure(err, maxContent), nil
		}
		var entryLimit *EntryTooLongError
		if errors.As(err, &entryLimit) {
			preview, previewErr := t.store.previewRejectedNote(action, a.OldText, after)
			if previewErr != nil {
				return memoryFailure(errors.Join(err, previewErr)), nil
			}
			return memoryFailure(&entryCapacityError{EntryTooLongError: entryLimit, preview: preview}), nil
		}
		return memoryFailure(err), nil
	}
	if changed {
		t.onChange(changeWithContent(Change{Target: ToolMemory, Action: action, Text: clipText(text)}, before, after))
	}
	out := map[string]any{
		"success": true,
		"changed": changed,
		"usage":   usage(snap),
		"entries": snap.Entries,
	}
	if changed {
		// old_text is only a selector; the transcript needs the complete note
		// captured by the mutation, including a known empty creation/deletion side.
		out["before"], out["after"] = before, after
	}
	return marshal(out), nil
}

// memoryFailure turns a store error into something the model can act on. An
// overflow in particular has to carry the current entries and how far over
// the limit the write landed: "consolidate with replace" without those numbers
// is how a model retries the same longer note until the turn budget runs out.
func memoryFailure(err error, contentBudget ...int) string {
	var overflow *OverflowError
	if errors.As(err, &overflow) {
		out := map[string]any{
			"success":         false,
			"error":           overflow.Error(),
			"usage":           fmt.Sprintf("%d/%d", overflow.Usage, overflow.Limit),
			"proposed_usage":  fmt.Sprintf("%d/%d", overflow.WouldBe, overflow.Limit),
			"available_chars": max(0, overflow.Limit-overflow.Usage),
			"over_by":         overflow.OverBy(),
			"current_entries": overflow.Entries,
		}
		if len(contentBudget) != 0 {
			out["max_content_chars"] = contentBudget[0]
		}
		if overflow.Matched != "" {
			out["matched"] = overflow.Matched
		}
		return marshal(out)
	}
	var tooLongErr *EntryTooLongError
	if errors.As(err, &tooLongErr) {
		out := map[string]any{
			"success":   false,
			"error":     err.Error(),
			"chars":     tooLongErr.Chars,
			"entry_max": tooLongErr.Max,
		}
		var planned *entryCapacityError
		if errors.As(err, &planned) {
			p := planned.preview
			out["usage"] = fmt.Sprintf("%d/%d", p.current.Chars, p.current.Limit)
			out["proposed_usage"] = fmt.Sprintf("%d/%d", p.proposed, p.current.Limit)
			out["over_by"] = max(0, p.proposed-p.current.Limit)
			out["available_chars"] = max(0, p.current.Limit-p.current.Chars)
			out["current_entries"] = p.current.Entries
			out["max_content_chars"] = p.maxContent
			if p.matched != "" {
				out["matched"] = p.matched
			}
		}
		var match *MatchError
		if errors.As(err, &match) {
			out["current_entries"] = match.Entries
			if len(match.Matching) > 0 {
				out["matching"] = match.Matching
			}
		}
		return marshal(out)
	}
	var restates *NoteSkillOverlapError
	if errors.As(err, &restates) {
		return marshal(map[string]any{
			"success":              false,
			"error":                restates.Error(),
			"existing":             restates.Name,
			"existing_description": restates.Description,
		})
	}
	var match *MatchError
	if errors.As(err, &match) {
		out := map[string]any{
			"success":         false,
			"error":           match.Error(),
			"current_entries": match.Entries,
		}
		if len(match.Matching) > 0 {
			out["matching"] = match.Matching
		}
		return marshal(out)
	}
	return failure("%s", err.Error())
}

// ---------- skill_view ----------

type skillViewTool struct {
	store       *Store
	catalog     string
	maintenance bool
}

func (t *skillViewTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: ToolSkillView,
		Desc: "Read one recorded skill in full. The system prompt lists only each " +
			"skill's name and summary; open a listed name before starting work that procedure " +
			"already covers. Names not in that index cannot be opened here — a procedure in " +
			"the workspace is a file.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"name": {Type: schema.String, Required: true, Desc: "the skill's name, as listed in the prompt"},
		}),
	}, nil
}

func (t *skillViewTool) InvokableRun(_ context.Context, args string, _ ...tool.Option) (string, error) {
	var a struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return failure("could not read the arguments: %v", err), nil
	}
	read := t.store.ViewSkill
	if t.maintenance {
		read = t.store.ReadSkill
	}
	skill, err := read(strings.TrimSpace(a.Name))
	if err != nil {
		if errors.Is(err, ErrNoMatch) {
			names, _ := t.store.ListSkills()
			return marshal(map[string]any{
				"success": false,
				"error": fmt.Sprintf(
					"no skill named %q. %s only opens skills recorded in this project's memory (the names in the system prompt), not files in the workspace",
					a.Name, ToolSkillView),
				"available": skillNames(names),
			}), nil
		}
		return failure("%s", err.Error()), nil
	}
	if t.catalog != "" {
		return marshal(taskSkillViewResult{
			TaskRead: TaskSkillRead{Catalog: t.catalog, Name: skill.Name, Revision: skill.ContentDigest},
			Success:  true, Name: skill.Name, Description: skill.Description, Body: skill.Body,
		}), nil
	}
	return marshal(map[string]any{
		"success":     true,
		"name":        skill.Name,
		"description": skill.Description,
		"body":        skill.Body,
	}), nil
}

// ---------- skill_manage ----------

type skillManageTool struct {
	store    *Store
	onChange func(Change)
}

func (t *skillManageTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: ToolSkillManage,
		Desc: "Record a supported reusable procedure as one of this project's skills. " +
			memoryBoundary +
			"Do not store anything specific to one request. One subject is one skill. " +
			"Call skill_view on any index entry that might already cover the subject; " +
			"a create that collides is refused and names the existing skill — patch " +
			"that one, or merge the group (name is the skill to keep, sources are the others).",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"action": {Type: schema.String, Required: true,
				Desc: "create, patch, merge or delete",
				Enum: []string{"create", "patch", "merge", "delete"}},
			"name": {Type: schema.String, Required: true,
				Desc: "lower-case letters, digits and hyphens; naming the procedure, not the request"},
			"description": {Type: schema.String,
				Desc: "one line saying when to use this skill; required for create, optional for merge"},
			"content": {Type: schema.String,
				Desc: "the procedure in Markdown: preconditions, steps, verification and supported failure branches; required for create, optional for merge"},
			"old_text": {Type: schema.String, Desc: "for patch: the text to replace, unique in the body"},
			"new_text": {Type: schema.String, Desc: "for patch: what to put in its place"},
			"sources": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String},
				Desc: "for merge: names of skills to fold into name"},
		}),
	}, nil
}

func (t *skillManageTool) InvokableRun(_ context.Context, args string, _ ...tool.Option) (string, error) {
	var a struct {
		Action      string   `json:"action"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Content     string   `json:"content"`
		OldText     string   `json:"old_text"`
		NewText     string   `json:"new_text"`
		Sources     []string `json:"sources"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return failure("could not read the arguments: %v", err), nil
	}
	action := strings.ToLower(strings.TrimSpace(a.Action))
	name := ResolveSkillToolName(a.Name)

	switch action {
	case "create":
		skill, change, err := t.store.changeSkill(name, func() (Skill, error) {
			return t.store.writeSkillLocked(name, a.Description, a.Content, nil, nil)
		})
		if err != nil {
			var dup *DuplicateSkillError
			if errors.As(err, &dup) {
				names, _ := t.store.ListSkills()
				return marshal(map[string]any{
					"success":              false,
					"error":                dup.Error(),
					"existing":             dup.Name,
					"existing_description": dup.Description,
					"available":            skillNames(names),
				}), nil
			}
			return failure("%s", err.Error()), nil
		}
		change.Target, change.Action, change.Name = ToolSkillManage, action, skill.Name
		change.Text = clipText(skill.Description)
		t.onChange(change)
		return marshal(map[string]any{"success": true, "name": skill.Name}), nil
	case "patch":
		skill, change, err := t.store.changeSkill(name, func() (Skill, error) {
			return t.store.patchSkillLocked(name, a.OldText, a.NewText)
		})
		if err != nil {
			return failure("%s", err.Error()), nil
		}
		change.Target, change.Action, change.Name = ToolSkillManage, action, skill.Name
		change.Text = clipText(a.NewText)
		t.onChange(change)
		return marshal(map[string]any{"success": true, "name": skill.Name}), nil
	case "delete":
		_, change, err := t.store.changeSkill(name, func() (Skill, error) {
			return Skill{}, t.store.deleteSkillLocked(name)
		})
		if err != nil {
			return failure("%s", err.Error()), nil
		}
		change.Target, change.Action, change.Name = ToolSkillManage, action, name
		t.onChange(change)
		return marshal(map[string]any{"success": true, "name": name}), nil
	case "merge":
		skill, deleted, err := t.store.MergeSkills(name, a.Sources, a.Description, a.Content)
		if err != nil {
			var dup *DuplicateSkillError
			if errors.As(err, &dup) {
				names, _ := t.store.ListSkills()
				return marshal(map[string]any{
					"success":              false,
					"error":                dup.Error(),
					"existing":             dup.Name,
					"existing_description": dup.Description,
					"available":            skillNames(names),
				}), nil
			}
			return failure("%s", err.Error()), nil
		}
		t.onChange(Change{Target: ToolSkillManage, Action: action, Name: skill.Name,
			Text: clipText(strings.Join(deleted, ", "))})
		return marshal(map[string]any{"success": true, "name": skill.Name, "deleted": deleted}), nil
	default:
		return failure("unknown action %q; use create, patch, merge or delete", a.Action), nil
	}
}

// ---------- helpers ----------

// failure reports a refusal as a tool result rather than a Go error. A Go
// error ends the agent's turn; a result the model can read lets it correct
// itself and try again, which is the whole point of a self-curating store.
func failure(format string, args ...any) string {
	return marshal(map[string]any{"success": false, "error": fmt.Sprintf(format, args...)})
}

func usage(s Snapshot) string { return fmt.Sprintf("%d/%d", s.Chars, s.Limit) }

// clipText flattens a written note to one bounded line for the preview. The
// stored entry keeps its line breaks; only what is shown is squashed.
func clipText(s string) string {
	flat := strings.Join(strings.Fields(s), " ")
	r := []rune(flat)
	if len(r) <= changeTextMax {
		return flat
	}
	return strings.TrimSpace(string(r[:changeTextMax])) + "…"
}

func skillNames(list []SkillInfo) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, s.Name)
	}
	return out
}

func marshal(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return `{"success":false,"error":"could not encode the result"}`
	}
	return string(raw)
}
