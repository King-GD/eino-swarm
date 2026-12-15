package engine

import (
	"context"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type topicSource struct {
	ThreadID string    `json:"thread_id"`
	Seq      int64     `json:"seq"`
	Kind     string    `json:"kind"`
	At       time.Time `json:"at"`
}

type topicSources struct {
	Action      string        `json:"last_review_action,omitempty"`
	Current     []topicSource `json:"current_edit,omitempty"`
	Previous    []topicSource `json:"previous_edit,omitempty"`
	Unavailable int           `json:"unavailable,omitempty"`
	Partial     bool          `json:"partial,omitempty"`
}

// Return locators for the two most recent edits only. A locator identifies
// an event at review time, not its effective wording after a steer revision.
// Never turn a copied ledger into a cross-project history index.
func (e *Engine) topicHistory(projectID string) func(context.Context, memory.NoteRecord) any {
	return func(ctx context.Context, n memory.NoteRecord) any {
		versions := n.Versions()
		if len(versions) == 0 {
			return nil
		}
		out := topicSources{Action: versions[0].Action, Partial: len(versions) > 2}
		var refs []store.HistoryReference
		var sources []memory.NoteSource
		current := 0
		for i, v := range versions[:min(2, len(versions))] {
			// Keep enough space within the topic tool's per-note JSON budget.
			limit := min(len(v.Sources), 3)
			if i == 0 {
				current = limit
			}
			out.Partial = out.Partial || v.Truncated || len(v.Sources) > limit
			for _, src := range v.Sources[:limit] {
				refs = append(refs, store.HistoryReference{Kind: "event", ThreadID: src.ThreadID, Seq: src.Seq})
				sources = append(sources, src)
			}
		}
		ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
		rows, err := e.store.ReadProjectHistoryIdentities(ctx, projectID, refs)
		if err != nil {
			out.Unavailable = len(refs)
			return out
		}
		for i, row := range rows {
			src := sources[i]
			if row == nil || row.RowID != src.RowID || row.TurnID != src.TurnID || !row.CreatedAt.Valid || !src.At.Equal(row.CreatedAt.Time) || row.EventKind != src.Kind {
				out.Unavailable++
				continue
			}
			ref := topicSource{src.ThreadID, src.Seq, src.Kind, src.At}
			if i < current {
				out.Current = append(out.Current, ref)
			} else {
				out.Previous = append(out.Previous, ref)
			}
		}
		return out
	}
}
