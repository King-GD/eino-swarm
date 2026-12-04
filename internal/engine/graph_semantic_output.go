package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

const graphSemanticMaxRelations = 8

type graphSemanticProposal struct {
	Source     int64                   `json:"source"`
	Facts      []graphSemanticFact     `json:"facts,omitempty"`
	LinkEdits  []graphSemanticLinkEdit `json:"link_edits,omitempty"`
	Todos      []graphSemanticTodo     `json:"todos,omitempty"`
	Subjects   []graph.SubjectInput    `json:"subjects,omitempty"`
	repairUsed bool
}

// A reference to an earlier proposal within the same request. The host
// replaces it with the actual ID and version after committing that proposal.
type graphSemanticTarget struct {
	Source int64 `json:"source"`
	Index  int   `json:"index"`
}

type graphSemanticFact struct {
	ID        string               `json:"id,omitempty"`
	Version   int64                `json:"version,omitempty"`
	Target    *graphSemanticTarget `json:"target,omitempty"`
	Status    string               `json:"status,omitempty"`
	From      graphSemanticEntity  `json:"from"`
	To        graphSemanticEntity  `json:"to"`
	Rel       string               `json:"rel,omitempty"`
	Detail    string               `json:"detail,omitempty"`
	Citations []graph.Citation     `json:"citations"`
	skip      bool
}

type graphSemanticLinkEdit struct {
	ID          string               `json:"id,omitempty"`
	Version     int64                `json:"version,omitempty"`
	Target      *graphSemanticTarget `json:"target,omitempty"`
	Status      string               `json:"status,omitempty"`
	Detail      string               `json:"detail,omitempty"`
	Citations   []graph.Citation     `json:"citations"`
	Replacement *graphSemanticFact   `json:"replacement,omitempty"`
	skip        bool
	untracked   bool
}

type graphSemanticTodo struct {
	graph.TodoInput
	Target      *graphSemanticTarget `json:"target,omitempty"`
	skip        bool
	reviewed    bool
	reviewBound bool
}

type graphSemanticEntity struct {
	Kind  string         `json:"kind"`
	Attrs map[string]any `json:"attrs"`
}

var errGraphSemanticEndpointEdit = fmt.Errorf("%w: retire the existing assertion and add a separate fact to change endpoints", graph.ErrInvalid)

func graphBatchFromProposal(source graphSemanticSource, proposal graphSemanticProposal, state *graphSemanticState, committed map[int64]graph.Result) (graph.Batch, error) {
	if proposal.activeRelationCount() > graphSemanticMaxRelations || len(proposal.Subjects) > 8 || len(proposal.Todos) > 8 {
		return graph.Batch{}, fmt.Errorf("%w: too many graph changes for one source", graph.ErrInvalid)
	}
	batch := graph.Batch{StrictEvidence: true}
	catalog := graph.MustDefault()
	for i, fact := range proposal.Facts {
		if fact.skip {
			continue
		}
		fact.Citations = source.expandPassageCitations(fact.Citations)
		if err := source.checkItemCitations(fact.Citations); err != nil {
			return graph.Batch{}, fmt.Errorf("fact %d: %w", i+1, err)
		}
		id, version, err := graphSemanticLinkTarget(fact, state, committed, source.Seq)
		if err != nil {
			return graph.Batch{}, fmt.Errorf("fact %d: %w", i+1, err)
		}
		if id == "" {
			source.appendSemanticFact(&batch, fact, fmt.Sprintf("fact%d", i))
			continue
		}
		if fact.From.Kind != "" || fact.To.Kind != "" || len(fact.From.Attrs) > 0 || len(fact.To.Attrs) > 0 {
			return graph.Batch{}, errGraphSemanticEndpointEdit
		}
		batch.Links = append(batch.Links, graph.LinkInput{ID: id, Version: version, Status: fact.Status, Rel: fact.Rel,
			Attrs: graphSemanticDetail(fact.Detail), Citations: fact.Citations})
	}
	for i, edit := range proposal.LinkEdits {
		if edit.skip {
			continue
		}
		edit.Citations = source.expandPassageCitations(edit.Citations)
		id, version, err := graphSemanticLinkTarget(edit.targetFact(), state, committed, source.Seq)
		if err != nil || id == "" {
			return graph.Batch{}, fmt.Errorf("link edit %d: %w", i+1, graph.ErrInvalid)
		}
		if err := source.checkItemCitations(edit.Citations); err != nil {
			return graph.Batch{}, fmt.Errorf("link edit %d: %w", i+1, err)
		}
		if edit.Replacement != nil {
			replacement := *edit.Replacement
			if edit.Status != graph.LinkSuperseded || replacement.ID != "" || replacement.Version != 0 || replacement.Target != nil {
				return graph.Batch{}, fmt.Errorf("%w: a replacement needs a superseded edit and a new fact", graph.ErrInvalid)
			}
			replacement.Citations = source.expandPassageCitations(replacement.Citations)
			if err := source.checkItemCitations(replacement.Citations); err != nil {
				return graph.Batch{}, fmt.Errorf("link edit %d replacement: %w", i+1, err)
			}
			source.appendSemanticFact(&batch, replacement, fmt.Sprintf("replacement%d", i))
		}
		batch.LinkEdits = append(batch.LinkEdits, graph.LinkEditInput{ID: id, Version: version, Status: edit.Status,
			Attrs: graphSemanticDetail(edit.Detail), Citations: edit.Citations})
	}
	for _, subject := range proposal.Subjects {
		subject.Citations = source.expandPassageCitations(subject.Citations)
		if err := source.checkItemCitations(subject.Citations); err != nil {
			return graph.Batch{}, err
		}
		if subject.ID == "" {
			if err := validateStandaloneSubjectShape(subject); err != nil {
				return graph.Batch{}, err
			}
			batch.Subjects = append(batch.Subjects, source.canonicalSemanticSubject(subject))
			continue
		}
		known := slices.IndexFunc(state.Subjects, func(item graphSemanticKnownItem) bool { return item.ID == subject.ID })
		if known < 0 || state.Subjects[known].Version != subject.Version || subject.Ref != "" {
			return graph.Batch{}, fmt.Errorf("%w: a subject correction requires an offered id and version", graph.ErrInvalid)
		}
		subject.Kind = state.Subjects[known].Kind
		subject.Attrs, _ = catalog.PublicAttrs(subject.Kind, subject.Attrs)
		batch.Subjects = append(batch.Subjects, subject)
	}
	for i, action := range proposal.Todos {
		if action.skip {
			continue
		}
		action.Citations = source.expandPassageCitations(action.Citations)
		if err := source.checkItemCitations(action.Citations); err != nil {
			return graph.Batch{}, fmt.Errorf("action %d: %w", i+1, err)
		}
		id, version, err := graphSemanticTodoTarget(action, state, committed, source.Seq)
		if err != nil {
			return graph.Batch{}, fmt.Errorf("action %d: %w", i+1, err)
		}
		priorStatus := ""
		if action.Target != nil {
			priorStatus = committed[action.Target.Source].Todos[action.Target.Index].Status
		} else if id != "" {
			known := slices.IndexFunc(state.Todos, func(item graphSemanticKnownItem) bool { return item.ID == id })
			priorStatus = state.Todos[known].Status
		}
		if action.needsTerminalReview(priorStatus) && (id == "" || !action.reviewed) {
			return graph.Batch{}, fmt.Errorf("%w: terminal action needs a tracked target and a supported review", graph.ErrInvalid)
		}
		todo := action.TodoInput
		todo.ID, todo.Version = id, version
		if id == "" && (todo.Status == "" || todo.Status == graph.TodoOpen || todo.Status == graph.TodoDoing) {
			todo.About = semanticNewTodoAbout(todo.About, state, batch.Subjects)
		}
		batch.Todos = append(batch.Todos, todo)
	}
	normalizeGraphAddressLiterals(batch.Subjects)
	return batch, nil
}

func semanticNewTodoAbout(about string, state *graphSemanticState, subjects []graph.SubjectInput) string {
	if about == "" {
		return ""
	}
	// Preserve only exact references already in the proposal or offered for
	// this owner. The store resolves them again inside the write transaction.
	if slices.ContainsFunc(subjects, func(subject graph.SubjectInput) bool { return subject.Ref == about }) ||
		(state != nil && slices.ContainsFunc(state.Subjects, func(subject graphSemanticKnownItem) bool { return subject.ID == about })) {
		return about
	}
	return ""
}

func (p graphSemanticProposal) activeRelationCount() int {
	count := 0
	for _, fact := range p.Facts {
		if !fact.skip {
			count++
		}
	}
	for _, edit := range p.LinkEdits {
		if !edit.skip {
			count++
		}
	}
	return count
}

func (edit graphSemanticLinkEdit) targetFact() graphSemanticFact {
	return graphSemanticFact{ID: edit.ID, Version: edit.Version, Target: edit.Target, Status: edit.Status, Detail: edit.Detail, Citations: edit.Citations}
}

func graphSemanticDetail(detail string) map[string]any {
	if detail == "" {
		return nil
	}
	return map[string]any{"detail": detail}
}

func (s graphSemanticSource) appendSemanticFact(batch *graph.Batch, fact graphSemanticFact, ref string) {
	from, to := s.semanticEndpoints(fact)
	left, right := ref+"from", ref+"to"
	batch.Subjects = append(batch.Subjects,
		graph.SubjectInput{Ref: left, Kind: from.Kind, Attrs: from.Attrs, Citations: fact.Citations},
		graph.SubjectInput{Ref: right, Kind: to.Kind, Attrs: to.Attrs, Citations: fact.Citations})
	batch.Links = append(batch.Links, graph.LinkInput{From: left, To: right, Rel: fact.Rel, Status: fact.Status,
		Attrs: graphSemanticDetail(fact.Detail), Citations: fact.Citations})
}

func (s graphSemanticSource) semanticEndpoints(fact graphSemanticFact) (graphSemanticEntity, graphSemanticEntity) {
	citations := s.expandPassageCitations(fact.Citations)
	canonical := func(endpoint graphSemanticEntity) graphSemanticEntity {
		attrs, _ := graph.MustDefault().PublicAttrs(endpoint.Kind, endpoint.Attrs)
		semanticEvidenceLabel(endpoint.Kind, attrs, citations)
		s.resolveFileCitation(endpoint.Kind, attrs, citations)
		subjects := []graph.SubjectInput{{Kind: endpoint.Kind, Attrs: attrs}}
		normalizeGraphAddressLiterals(subjects)
		return graphSemanticEntity{Kind: subjects[0].Kind, Attrs: subjects[0].Attrs}
	}
	return canonical(fact.From), canonical(fact.To)
}

func (endpoint graphSemanticEntity) classifyRepository() graphSemanticEntity {
	subject := graph.ClassifyRepositorySubject(graph.SubjectInput{Kind: endpoint.Kind, Attrs: endpoint.Attrs})
	return graphSemanticEntity{Kind: subject.Kind, Attrs: subject.Attrs}
}

// Accept a relative alias only when a cited paired receipt supplies both
// that exact argument and the file actually observed by the tool. The
// current workspace or a matching basename are not evidence for identity.
func (s graphSemanticSource) resolveFileCitation(kind string, attrs map[string]any, citations []graph.Citation) {
	name, ok := attrs["path"].(string)
	if !ok || name == "" || kind != "file" {
		return
	}
	resolved := ""
	for _, passage := range s.Evidence {
		if passage.FilePath == "" || (name != passage.FilePath && name != passage.fileArg) ||
			!slices.ContainsFunc(citations, func(c graph.Citation) bool { return c.SourceRef == passage.Seq }) {
			continue
		}
		if resolved != "" && resolved != passage.FilePath {
			return
		}
		resolved = passage.FilePath
	}
	if resolved != "" {
		attrs["path"] = resolved
	}
}

func (s graphSemanticSource) checkItemCitations(citations []graph.Citation) error {
	if len(citations) == 0 {
		return fmt.Errorf("%w: each assertion or action requires a source excerpt", graph.ErrInvalid)
	}
	current := false
	for _, cite := range citations {
		match := func(p graphSemanticPassage) bool { return p.Seq == cite.SourceRef }
		if (cite.SourceRef == s.Seq && s.Text != "") || slices.ContainsFunc(s.Evidence, match) {
			current = true
		} else if !slices.ContainsFunc(s.Prior, match) {
			return fmt.Errorf("%w: citation is outside this source's offered timeline", graph.ErrInvalid)
		}
		if strings.TrimSpace(cite.Quote) == "" {
			return fmt.Errorf("%w: a citation needs a literal excerpt from the original event", graph.ErrInvalid)
		}
	}
	if !current {
		return fmt.Errorf("%w: earlier context alone cannot establish a new change", graph.ErrInvalid)
	}
	return nil
}

func graphSemanticLinkTarget(fact graphSemanticFact, state *graphSemanticState, committed map[int64]graph.Result, current int64) (string, int64, error) {
	if fact.Target != nil {
		target := *fact.Target
		previous := committed[target.Source].Links
		if fact.ID != "" || fact.Version != 0 || target.Source >= current || target.Index < 0 || target.Index >= len(previous) || previous[target.Index].ID == "" {
			return "", 0, fmt.Errorf("%w: link target is not an earlier committed proposal", graph.ErrInvalid)
		}
		return previous[target.Index].ID, max(previous[target.Index].Version, 1), nil
	}
	if fact.ID != "" || fact.Version != 0 {
		if !slices.ContainsFunc(state.Links, func(item graphSemanticKnownLink) bool { return item.ID == fact.ID && item.Version == fact.Version }) {
			return "", 0, fmt.Errorf("%w: link correction requires an offered id and version", graph.ErrInvalid)
		}
	}
	return fact.ID, fact.Version, nil
}

func graphSemanticTodoTarget(action graphSemanticTodo, state *graphSemanticState, committed map[int64]graph.Result, current int64) (string, int64, error) {
	if action.Target != nil {
		target := *action.Target
		previous := committed[target.Source].Todos
		if action.ID != "" || action.Version != 0 || target.Source >= current || target.Index < 0 || target.Index >= len(previous) ||
			previous[target.Index].ID == "" || previous[target.Index].Version <= 0 {
			return "", 0, fmt.Errorf("%w: action target is not an earlier committed proposal", graph.ErrInvalid)
		}
		return previous[target.Index].ID, previous[target.Index].Version, nil
	}
	if action.ID != "" || action.Version != 0 {
		if !slices.ContainsFunc(state.Todos, func(item graphSemanticKnownItem) bool { return item.ID == action.ID && item.Version == action.Version }) {
			return "", 0, fmt.Errorf("%w: action update requires an offered id and version", graph.ErrInvalid)
		}
	}
	return action.ID, action.Version, nil
}
