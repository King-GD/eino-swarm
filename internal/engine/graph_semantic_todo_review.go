package engine

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const graphSemanticTodoReviewPrompt = `
For settle_action, read action.title, action.status and action.result together. Current_action identifies a tracked action. If action_origin is present, require its own quoted original human request to establish the same action. Current_action and action_origin give no proof of a new disposition. Require current quoted evidence about the same action, including any material limits and claimed result. For done, require either a successful original tool result or explicit original human confirmation establishing that the exact action was completed. Each required step needs proof. Evidence for an underlying event does not by itself establish a separate update, delivery or recording of that event. A receipt for different work, a generic success or an assistant's completion report cannot settle it. For failed, require evidence of the exact attempt and its failure or explicit blocker. For superseded, require evidence that the exact action was explicitly canceled or replaced, including any claimed replacement. A request, plan, related activity or change of subject is insufficient. If the proposed action changes the target identity or the cited quote does not prove the disposition and result, return unsupported. Use only the candidate's evidence, with context to check ambiguity or restrictions.`

var errGraphTodoOriginUnavailable = errors.New("the earlier proposed action was rejected")

type graphReviewAction struct {
	Title  string `json:"title"`
	Status string `json:"status"`
	Result string `json:"result,omitempty"`
	About  string `json:"about,omitempty"`
}

func terminalGraphTodoStatus(status string) bool {
	return status == graph.TodoDone || status == graph.TodoFailed || status == graph.TodoSuperseded
}

func (a graphSemanticTodo) needsTerminalReview(status string) bool {
	if a.Status != "" {
		return terminalGraphTodoStatus(a.Status)
	}
	return terminalGraphTodoStatus(status) && (strings.TrimSpace(a.Title) != "" || strings.TrimSpace(a.Result) != "" || a.About != "")
}

func (a graphSemanticTodo) withCurrent(current *graphReviewAction) graphReviewAction {
	action := graphReviewAction{Status: graph.TodoOpen}
	if current != nil {
		action = *current
	}
	if title := strings.TrimSpace(a.Title); title != "" {
		action.Title = title
	}
	if a.Status != "" {
		action.Status = a.Status
	}
	if result := strings.TrimSpace(a.Result); result != "" {
		action.Result = result
	}
	if a.About != "" {
		action.About = a.About
	}
	return action
}

// An earlier slot identifies only its own proposed action. The write stage
// binds that slot to its committed ID and version, if it was accepted.
func (a graphSemanticTodo) reviewCurrent(source int64, state *graphSemanticState, proposed map[int64]graphSemanticProposal) (*graphReviewAction, []graphSemanticTarget, error) {
	if a.Target != nil {
		target := *a.Target
		prior := proposed[target.Source].Todos
		if a.ID != "" || a.Version != 0 || target.Source >= source || target.Index < 0 || target.Index >= len(prior) {
			return nil, nil, fmt.Errorf("%w: terminal action needs an earlier proposed slot", graph.ErrInvalid)
		}
		previous := prior[target.Index]
		if previous.skip {
			return nil, nil, errGraphTodoOriginUnavailable
		}
		current, dependencies, err := previous.reviewCurrent(target.Source, state, proposed)
		if err != nil {
			return nil, nil, err
		}
		action := previous.withCurrent(current)
		return &action, append(dependencies, target), nil
	}
	if a.ID != "" || a.Version != 0 {
		i := slices.IndexFunc(state.Todos, func(item graphSemanticKnownItem) bool { return item.ID == a.ID && item.Version == a.Version })
		if i < 0 {
			return nil, nil, fmt.Errorf("%w: terminal action needs an offered id and version", graph.ErrInvalid)
		}
		item := state.Todos[i]
		action := item.reviewAction
		return &action, nil, nil
	}
	return nil, nil, nil
}

func (s graphSemanticSource) currentTodoProof(owner, status string, citations []graph.Citation) ([]graphReviewExcerpt, error) {
	citations = s.expandPassageCitations(citations)
	excerpts, err := s.graphReviewExcerpts(owner, citations)
	if err != nil {
		return nil, err
	}
	current := excerpts[:0]
	hasCompletionResult := false
	for i, cite := range citations {
		if s.checkItemCitations([]graph.Citation{cite}) != nil {
			continue
		}
		excerpt := excerpts[i]
		var canComplete bool
		switch {
		case store.GraphSemanticHumanEvidenceKind(excerpt.Kind):
			canComplete = store.GraphSemanticSubstantiveToolText(excerpt.Quote)
		case excerpt.Kind == "tool_result":
			var observed bool
			observed, canComplete = s.todoReceiptDisposition(cite.SourceRef, excerpt.Quote)
			if !observed {
				continue
			}
		default:
			continue
		}
		current = append(current, excerpt)
		hasCompletionResult = hasCompletionResult || (!excerpt.Failed && canComplete)
	}
	if len(current) == 0 || (status == graph.TodoDone && !hasCompletionResult) {
		return nil, fmt.Errorf("%w: a terminal action needs an exact current tool result or direct human confirmation", graph.ErrInvalid)
	}
	return current, nil
}

func (s graphSemanticSource) todoReceiptDisposition(ref int64, quote string) (observed, canComplete bool) {
	i := slices.IndexFunc(s.Evidence, func(p graphSemanticPassage) bool { return p.Seq == ref })
	if i < 0 || graphReviewObservedToolText(quote) == "" {
		return false, false
	}
	receipt := s.Evidence[i]
	if receipt.whole && graphReviewObservedToolText(receipt.Text) == "" {
		return false, false
	}
	// A complete receipt can disclose a missing or failed outcome that a
	// narrower literal quote does not include.
	return true, graphReviewUsableToolProof(quote) && (!receipt.whole || graphReviewUsableToolProof(receipt.Text))
}

// A same-group closure traces a newly opened action through the exact
// citations that will be persisted in OriginEvidence for its earliest slot.
func graphEarlierTodoOrigin(owner string, dependencies []graphSemanticTarget, proposed map[int64]graphSemanticProposal,
	rounds map[int64]graphSemanticSource) ([]graphReviewExcerpt, bool) {
	if len(dependencies) == 0 {
		return nil, true
	}
	first := dependencies[0]
	todo := proposed[first.Source].Todos[first.Index]
	if todo.ID != "" {
		return nil, true
	}
	source := rounds[first.Source]
	citations := source.expandPassageCitations(todo.Citations)
	excerpts, err := source.graphReviewExcerpts(owner, citations)
	if err != nil {
		return nil, false
	}
	var origin []graphReviewExcerpt
	for i, citation := range citations {
		excerpt := excerpts[i]
		if store.GraphSemanticHumanEvidenceKind(excerpt.Kind) && !excerpt.Failed &&
			source.checkItemCitations([]graph.Citation{citation}) == nil {
			origin = append(origin, excerpt)
		}
	}
	return origin, len(origin) != 0
}

func (s graphSemanticSource) reviewTodoCandidates(owner string, p *graphSemanticProposal, state *graphSemanticState,
	proposed map[int64]graphSemanticProposal, rounds map[int64]graphSemanticSource) ([]graphReviewCandidate, error) {
	var candidates []graphReviewCandidate
	var incomplete error
	for i := range p.Todos {
		a := &p.Todos[i]
		if a.skip || a.Status == graph.TodoOpen || a.Status == graph.TodoDoing ||
			(a.Status == "" && !a.needsTerminalReview(graph.TodoDone)) {
			continue
		}
		current, dependencies, err := a.reviewCurrent(s.Seq, state, proposed)
		status := ""
		if current != nil {
			status = current.Status
		}
		if !a.needsTerminalReview(status) {
			continue
		}
		action := a.withCurrent(current)
		candidate := graphReviewCandidate{Operation: "settle_action", Action: &action, CurrentAction: current, source: s.Seq, index: i}
		switch {
		case errors.Is(err, errGraphTodoOriginUnavailable):
			candidate.rejection = "unavailable_action_origin"
		case err == nil && current == nil:
			candidate.rejection = "untracked_action"
		case err == nil:
			if origin, supported := graphEarlierTodoOrigin(owner, dependencies, proposed, rounds); supported {
				candidate.ActionOrigin = origin
			} else {
				candidate.rejection = "unverified_action_origin"
			}
		}
		if candidate.rejection != "" {
			a.skip = true
			candidates = append(candidates, candidate)
			continue
		}
		var excerpts []graphReviewExcerpt
		if err == nil {
			switch {
			case action.Title == "":
				err = fmt.Errorf("%w: terminal action is missing its title", graph.ErrInvalid)
			case action.Status == graph.TodoSuperseded && current.Status != action.Status && strings.TrimSpace(a.Result) == "":
				err = fmt.Errorf("%w: supersession needs the existing action and its explicit disposition", graph.ErrInvalid)
			case action.Status == graph.TodoFailed && action.Result == "":
				err = fmt.Errorf("%w: a failed action needs its result", graph.ErrInvalid)
			default:
				excerpts, err = s.currentTodoProof(owner, action.Status, a.Citations)
			}
		}
		if err != nil {
			a.skip = true
			incomplete = errors.Join(incomplete, &graphEnrichmentIncomplete{seq: s.Seq, cause: err})
			continue
		}
		for _, target := range dependencies {
			proposed[target.Source].Todos[target.Index].reviewBound = true
		}
		candidate.Evidence = excerpts
		candidates = append(candidates, candidate)
	}
	return candidates, incomplete
}

func (p graphSemanticProposal) reuseTodoReview(repair *graphSemanticProposal) bool {
	protected := slices.ContainsFunc(p.Todos, func(a graphSemanticTodo) bool {
		return a.reviewBound || a.reviewed || a.skip
	})
	if !protected {
		// An unreviewed write repair may still repair an open or doing action.
		// The batch boundary also checks inherited status against committed rows.
		return !slices.ContainsFunc(repair.Todos, func(a graphSemanticTodo) bool { return terminalGraphTodoStatus(a.Status) })
	}
	if len(p.Todos) != len(repair.Todos) {
		return false
	}
	for i, todo := range p.Todos {
		repaired := &repair.Todos[i]
		switch {
		case todo.skip:
			*repaired = todo
		case todo.reviewed || todo.reviewBound:
			repaired.reviewed, repaired.reviewBound = todo.reviewed, todo.reviewBound
			if !reflect.DeepEqual(todo, *repaired) {
				return false
			}
		case terminalGraphTodoStatus(repaired.Status):
			return false
		}
	}
	return true
}

func (p *graphSemanticProposal) skipUnavailableTodoTargets(committed map[int64]graph.Result) {
	for i := range p.Todos {
		if t := p.Todos[i].Target; t != nil && t.Source < p.Source && t.Index >= 0 {
			previous := committed[t.Source].Todos
			if t.Index < len(previous) && previous[t.Index].ID == "" {
				p.Todos[i].skip = true
			}
		}
	}
	// An order constraint may point to a sibling that abstained. Removing
	// the dependent item avoids resolving its ref as a different action ID.
	omitted := make(map[string]bool)
	for {
		changed := false
		for i := range p.Todos {
			a := &p.Todos[i]
			if !a.skip && omitted[a.Before] {
				a.skip, changed = true, true
			}
			if a.skip && a.Ref != "" && !omitted[a.Ref] {
				omitted[a.Ref], changed = true, true
			}
		}
		if !changed {
			return
		}
	}
}

func (p graphSemanticProposal) mapTodoResults(todos []graph.TodoResult) []graph.TodoResult {
	results := make([]graph.TodoResult, len(p.Todos))
	next := 0
	for i, todo := range p.Todos {
		if !todo.skip {
			results[i] = todos[next]
			next++
		}
	}
	return results
}
