package store

import (
	"errors"
	"fmt"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

// GraphCitationIssue is a further selection problem in an already refused
// batch. Excerpts are offered once per verified source, in the model reply only.
type GraphCitationIssue struct {
	Path      string                 `json:"path"`
	Reason    string                 `json:"reason"`
	SourceRef int64                  `json:"source_ref"`
	Passages  []GraphCitationPassage `json:"passages,omitempty"`
}

// Keep the first error and transaction outcome. Only after a refusal, check
// nearby selectors with the same receipt scope and cache. No later mutation,
// version check or settlement runs in this diagnostic pass.
func (w *graphWriter) itemCitationError(batch graph.Batch, collection string, index int, err error) error {
	result := fmt.Errorf("%s[%d]: %w", collection, index, err)
	var first *GraphCitationError
	if !w.caller.RequireItemCitations || !errors.As(err, &first) {
		return result
	}
	if collection == "todos" {
		if hint := w.todoCitationHint(batch.Todos[index], first.SourceRef); hint != "" {
			result = fmt.Errorf("%w%s", result, hint)
		}
	}
	const maxAdditionalIssues = 3
	left := graph.MaxOwnToolCalls
	seen := map[int64]bool{first.SourceRef: true}
	probe := graphWriter{tx: w.tx, ownerID: w.ownerID, caller: w.caller, strictEvidence: true, citationCache: w.citationCache}
	groups := []struct {
		name  string
		count int
		at    func(int) []graph.Citation
	}{
		{"subjects", len(batch.Subjects), func(i int) []graph.Citation { return batch.Subjects[i].Citations }},
		{"todos", len(batch.Todos), func(i int) []graph.Citation { return batch.Todos[i].Citations }},
		{"links", len(batch.Links), func(i int) []graph.Citation { return batch.Links[i].Citations }},
		{"link_edits", len(batch.LinkEdits), func(i int) []graph.Citation { return batch.LinkEdits[i].Citations }},
	}
	// Only inspect the remaining citations, in the writer's application order.
	started := false
	for _, group := range groups {
		start := 0
		if !started {
			if group.name != collection {
				continue
			}
			started = true
			start = index
		}
		for i := start; i < group.count && left > 0; i++ {
			items := group.at(i)
			offset := 0
			if group.name == collection && i == index {
				offset = first.index + 1
			}
			if len(items) == 0 || len(items) > graph.MaxOwnToolCalls {
				left--
				continue
			}
			for j := offset; j < len(items) && left > 0; j++ {
				left--
				_, issueErr := probe.selectItemEvidence(items[j : j+1])
				var issue *GraphCitationError
				if !errors.As(issueErr, &issue) {
					if issueErr != nil && !errors.Is(issueErr, graph.ErrInvalid) {
						return result
					}
					continue
				}
				item := GraphCitationIssue{
					Path:   fmt.Sprintf("%s[%d].citations[%d]", group.name, i, j),
					Reason: issue.reason, SourceRef: issue.SourceRef,
				}
				if group.name == "todos" {
					item.Reason += w.todoCitationHint(batch.Todos[i], issue.SourceRef)
				}
				if !seen[issue.SourceRef] {
					item.Passages = issue.Passages
					seen[issue.SourceRef] = true
				}
				first.AlsoCheck = append(first.AlsoCheck, item)
				if len(first.AlsoCheck) == maxAdditionalIssues {
					return result
				}
			}
		}
	}
	return result
}

// A more precise passage from an older result cannot establish a later
// status change by itself. Only the saved task's own evidence sets the floor.
func (w *graphWriter) todoCitationHint(in graph.TodoInput, ref int64) string {
	if in.ID == "" || in.Status == "" {
		return ""
	}
	var row GraphTodo
	if err := w.tx.Select("status", "origin_evidence", "evidence").Take(&row, "id = ? AND owner_id = ?", in.ID, w.owner()).Error; err != nil || row.Status == in.Status {
		return ""
	}
	latest := w.latestEvidenceSeq(row.OriginEvidence, row.Evidence)
	if ref > latest {
		return ""
	}
	return fmt.Sprintf(". This result alone cannot prove the status change. Include a supporting result newer than source ref %d", latest)
}
