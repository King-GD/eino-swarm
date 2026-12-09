package store

import (
	"slices"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// markGraphEvidence validates old identities and new exact passages in the
// graph's own read transaction. Legacy event references do not load bodies.
func markGraphEvidence(tx *gorm.DB, view *GraphView) error {
	type receipt struct {
		Seq    int64
		TurnID string
		Kind   string
		Text   string
	}
	streams := make([][]graph.Evidence, 0, len(view.Subjects)+len(view.Links)+2*len(view.Todos))
	for i := range view.Subjects {
		streams = append(streams, view.Subjects[i].Evidence)
	}
	for i := range view.Links {
		link := &view.Links[i]
		streams = append(streams, link.Evidence)
		for j := range link.History {
			streams = append(streams, link.History[j].Evidence)
		}
	}
	for i := range view.Todos {
		streams = append(streams, view.Todos[i].Evidence, view.Todos[i].OriginEvidence)
	}
	type requested struct {
		span   bool
		actual *receipt
		digest string
	}
	wanted := map[string]map[int64]requested{}
	for _, stream := range streams {
		for _, e := range stream {
			if e.URL != "" {
				continue
			}
			if wanted[e.ThreadID] == nil {
				wanted[e.ThreadID] = map[int64]requested{}
			}
			entry := wanted[e.ThreadID][e.Seq]
			entry.span = entry.span || e.Span != nil
			wanted[e.ThreadID][e.Seq] = entry
		}
	}
	for thread, seqs := range wanted {
		list := make([]int64, 0, len(seqs))
		for seq := range seqs {
			list = append(list, seq)
		}
		// Large graph pages can exceed SQLite's parameter limit.
		for chunk := range slices.Chunk(list, 500) {
			var withSpan []int64
			for _, seq := range chunk {
				if seqs[seq].span {
					withSpan = append(withSpan, seq)
				}
			}
			query := tx.Model(&Event{}).Where("thread_id = ? AND seq IN ?", thread, chunk)
			if len(withSpan) == 0 {
				query = query.Select("seq", "turn_id")
			} else {
				query = query.Select("seq, turn_id, kind, CASE WHEN seq IN ? THEN text ELSE '' END AS text", withSpan)
			}
			var found []receipt
			if err := query.Find(&found).Error; err != nil {
				return err
			}
			for i := range found {
				entry := seqs[found[i].Seq]
				entry.actual = &found[i]
				if entry.span {
					body := entry.actual.Text
					if found[i].Kind == "builtin_tool" {
						if _, citation, ok := graphBuiltinCitationBody(Event{
							Kind: found[i].Kind, Text: body, Seq: found[i].Seq, TurnID: found[i].TurnID,
						}); ok {
							body = citation
						}
					}
					entry.digest = graphTextSHA(body)
					entry.actual.Text = body
				}
				seqs[found[i].Seq] = entry
			}
		}
	}
	for _, stream := range streams {
		for i := range stream {
			e := &stream[i]
			if e.URL != "" {
				continue
			}
			entry := wanted[e.ThreadID][e.Seq]
			e.Unavailable = entry.actual == nil || (e.TurnID != "" && entry.actual.TurnID != e.TurnID)
			if e.Span != nil && !e.Unavailable {
				s, body := e.Span, entry.actual.Text
				e.Unavailable = entry.digest != s.EventSHA256 || s.Start < 0 || s.End <= s.Start || s.End > len(body) ||
					graphTextSHA(body[s.Start:s.End]) != s.SHA256
			}
		}
	}
	return nil
}
