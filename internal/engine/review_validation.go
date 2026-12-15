package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/cloudwego/eino/components/tool"
)

type reviewValidationIssue struct {
	index int
	code  string
	err   error
}

// Preflight never invokes a skill writer. Notes are simulated only in the
// disposable draft, including operations with bad evidence, so independent
// capacity and matching errors are not hidden behind citation repair.
func (t *reviewBatchTool) validateProposal(ctx context.Context, operations []reviewOperation, draft *memory.NotesDraft) ([]reviewEvidence, []reviewValidationIssue) {
	var issues []reviewValidationIssue
	evidence := make([]reviewEvidence, 0, len(operations))
	noteTool := memory.Tools(draft.Store, nil)[0].(tool.InvokableTool)
	for i, op := range operations {
		conflictingText := false
		if op.Target == memory.ToolMemory && op.Action != "remove" {
			if op.Content != "" && op.NewText != "" && op.Content != op.NewText {
				issues = append(issues, reviewValidationIssue{i, "validation", errors.New("conflicting replacement text fields")})
				conflictingText = true
			}
			if op.Content == "" {
				op.Content = op.NewText
			}
			op.NewText = ""
			operations[i] = op
		}
		if err := t.validateOperation(op); err != nil {
			issues = append(issues, reviewValidationIssue{i, "validation", err})
			continue
		}
		seqs, quotes, err := validateReviewEvidence(op, t.sources, t.humanOnly)
		if err != nil {
			issues = append(issues, reviewValidationIssue{i, "evidence", err})
		}
		if conflictingText {
			// Citation validity is independent of which text field wins;
			// numeric and draft checks need an unambiguous candidate.
			continue
		}
		if op.Target == memory.ToolMemory {
			current, readErr := draft.Store.Read()
			if readErr != nil {
				issues = append(issues, reviewValidationIssue{i, "storage", readErr})
				continue
			}
			refs := make([]memory.NoteSource, 0, len(seqs))
			for _, handle := range seqs {
				ev := t.sources[handle]
				refs = append(refs, memory.NoteSource{ThreadID: ev.ThreadID, TurnID: ev.TurnID, Seq: ev.Seq, RowID: ev.ID, Kind: ev.Kind, At: ev.CreatedAt.UTC()})
			}
			previous := reviewSelectedNote(current, op)
			action := op.Action
			if action == "supplement" || action == "exception" {
				// Use the normal replacement path for matching, budget, and overlap.
				// An invalid or ambiguous selector is still rejected by that path.
				combined, err := previous.WithAddition(op.Content)
				if err != nil {
					issues = append(issues, reviewValidationIssue{i, "validation", err})
					continue
				}
				op.Content, op.Action = combined, "replace"
			}
			if previous.Text != "" && (op.Action == "remove" || op.Content != previous.Text) && previous.Supersedes(refs) {
				issues = append(issues, reviewValidationIssue{i, "stale_evidence", errors.New("The cited events predate the evidence for the current note. Keep this note and omit the outdated edit. Do not re-add an obsolete rule or cite an unrelated newer event.")})
				continue
			}
			if op.Action != "remove" {
				if err := validateReviewNumbers(op.Content, quotes, previous.Text); err != nil {
					issues = append(issues, reviewValidationIssue{i, "numeric", err})
				}
			}
			if err := invokeReviewOperation(ctx, noteTool, op); err != nil {
				issues = append(issues, reviewValidationIssue{i, "storage", err})
			} else if op.Action != "remove" {
				draft.BindReview(current, refs, action)
			}
		}
		evidence = append(evidence, reviewEvidence{Target: op.Target, Action: operations[i].Action, Name: op.Name, Sources: seqs})
	}
	return evidence, issues
}

func (t *reviewBatchTool) refuseIssues(number int, issues []reviewValidationIssue, operations []reviewOperation) string {
	var result map[string]any
	if t.deduplicateFeedback {
		result = map[string]any{"success": false}
	}
	all := make([]map[string]any, 0, len(issues))
	shownSources := map[int64]bool{}
	for _, issue := range issues {
		var repair *reviewRepairError
		if errors.As(issue.err, &repair) {
			if citations, ok := repair.feedback["invalid_evidence"].([]reviewEvidenceIssue); ok {
				for i := range citations {
					if shownSources[citations[i].Seq] {
						citations[i].SourceText = ""
					} else if citations[i].SourceText != "" {
						shownSources[citations[i].Seq] = true
					}
				}
			}
		}
		fields := t.refusal(number, issue.index, issue.code, issue.err, operations)
		if t.deduplicateFeedback {
			// refusal supplies the same false status and repeats error in note.
			delete(fields, "success")
			delete(fields, "note")
		} else if result == nil {
			// Keep the original first-refusal fields for existing tool clients.
			result = make(map[string]any, len(fields)+2)
			for key, value := range fields {
				result[key] = value
			}
		}
		all = append(all, fields)
	}
	result["issues"] = all
	result["instruction"] = "Repair every listed issue in the complete changes array before resubmitting. No notes or skills from this proposal were saved. Repeated source_text is shown only on its first issue for that seq. Numeric checks use only verified quotes and the uniquely replaced old note. A failed note operation leaves the preview draft unchanged, so repair dependent operations together. On capacity issues automatically shorten or consolidate only related notes, preserving supported facts, scope, conditions, negation and exact numeric spelling. Release related space before adding; never truncate text, delete unrelated notes, raise limits or hide a blocked write with an empty batch."
	raw, _ := json.Marshal(result)
	return string(raw)
}

// Only the unique, currently selected draft entry can authorize retained
// numeric spelling or establish that a review is out of order.
func reviewSelectedNote(current memory.Snapshot, op reviewOperation) memory.NoteRecord {
	selector := strings.TrimSpace(op.OldText)
	if op.Action == "add" || selector == "" {
		return memory.NoteRecord{}
	}
	var selected memory.NoteRecord
	for _, entry := range current.Records {
		if strings.Contains(entry.Text, selector) {
			if selected.ID != "" {
				return memory.NoteRecord{}
			}
			selected = entry
		}
	}
	return selected
}
