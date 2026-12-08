package search

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Search ranks conversations. Keyword search always runs. When embeddings are
// on, the query is vectorised and fused with FTS via reciprocal rank fusion.
// A failed embedding call falls back to keywords rather than failing the palette.
func (s *Service) Search(ctx context.Context, q string, limit int) (Result, error) {
	return s.SearchFromConversation(ctx, q, limit, "")
}

// SearchFromConversation uses the selected conversation's vector space when
// invoked from that conversation. The keyword search still covers the library.
func (s *Service) SearchFromConversation(ctx context.Context, q string, limit int, sourceID string) (Result, error) {
	q = strings.TrimSpace(q)
	limit = clampLimit(limit)
	res := Result{Query: q, Hits: []Hit{}}
	if q == "" {
		return res, nil
	}
	fts, err := s.store.SearchThreadsContext(ctx, q, limit)
	if err != nil {
		return res, err
	}
	providerID, model, on := s.threadEmbeddingChoice(sourceID)
	if !on {
		res.Hits = clipHits(mergeHits(fts, nil, nil), limit)
		return res, nil
	}
	vecs, err := s.embed.Embed(ctx, providerID, model, []string{q})
	if errors.Is(ctx.Err(), context.Canceled) {
		return res, ctx.Err()
	}
	if err != nil || len(vecs) != 1 || len(vecs[0]) == 0 {
		if ctx.Err() == nil {
			s.log.Warn("embedding the query failed; falling back to keywords", "err", err)
		}
		res.Hits = clipHits(mergeHits(fts, nil, nil), limit)
		return res, nil
	}
	sem, err := s.store.SearchSimilarChunksContext(ctx, embeddingIndexKey(providerID, model), vecs[0], limit)
	if err != nil {
		return res, err
	}
	titles := map[string]string{}
	for _, h := range sem {
		th, err := s.store.GetThreadContext(ctx, h.ThreadID)
		if err != nil {
			continue
		}
		titles[h.ThreadID] = th.Title
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	res.Embedding = true
	res.Hits = clipHits(mergeHits(fts, sem, titles), limit)
	return res, nil
}

func clipHits(hits []Hit, limit int) []Hit {
	if len(hits) > limit {
		return hits[:limit]
	}
	return hits
}

func (s *Service) embedThread(ctx context.Context, id string) error {
	th, err := s.store.GetThread(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	providerID, model, on := s.threadEmbeddingChoice(th.ProviderID)
	indexKey := embeddingIndexKey(providerID, model)
	if !on {
		if _, supported := s.embed.(conversationEmbedder); supported {
			return s.store.DeleteOtherThreadSearchModels(id, "")
		}
		return nil
	}
	msgs, err := s.store.ListMessages(id)
	if err != nil {
		return err
	}
	parts := passagesFor(th, msgs)
	keep := make([]string, 0, len(parts))
	pending := make([]passage, 0, len(parts))
	for _, p := range parts {
		keep = append(keep, p.Key)
		existing, err := s.store.SearchChunkByKey(id, p.Key, indexKey)
		if err == nil && existing.TextHash == p.Hash && len(existing.Vector) > 0 {
			continue
		}
		pending = append(pending, p)
	}
	if len(pending) > 0 {
		texts := make([]string, len(pending))
		for i, p := range pending {
			texts[i] = p.Text
		}
		vecs, err := s.embed.Embed(ctx, providerID, model, texts)
		if err != nil {
			return err
		}
		if len(vecs) != len(pending) {
			return fmt.Errorf("search: embedder returned %d vectors for %d passages", len(vecs), len(pending))
		}
		for i, p := range pending {
			if err := s.store.UpsertSearchChunk(store.SearchChunk{
				ThreadID: id,
				ChunkKey: p.Key,
				Model:    indexKey,
				TextHash: p.Hash,
				Dim:      len(vecs[i]),
				Vector:   store.EncodeVector(vecs[i]),
			}); err != nil {
				return err
			}
		}
	}
	if err := s.store.DeleteSearchChunksNotIn(id, indexKey, keep); err != nil {
		return err
	}
	return s.store.DeleteOtherThreadSearchModels(id, indexKey)
}
