package store

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SearchChunk is one embedded passage of a conversation. Vectors are
// little-endian float32 so a model change is a different row, not a reshape.
type SearchChunk struct {
	ID       uint   `gorm:"primaryKey"`
	ThreadID string `gorm:"uniqueIndex:uid_search_chunk;size:64"`
	ChunkKey string `gorm:"uniqueIndex:uid_search_chunk;size:128"`
	Model    string `gorm:"uniqueIndex:uid_search_chunk;size:200"`
	TextHash string `gorm:"size:64"`
	Dim      int
	Vector   []byte
}

func (SearchChunk) TableName() string { return "search_chunks" }

// ChunkHit is one passage scored against a query vector.
type ChunkHit struct {
	ThreadID string
	ChunkKey string
	Score    float64
}

// UpsertSearchChunk stores or replaces one passage vector.
func (s *Store) UpsertSearchChunk(c SearchChunk) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if _, err := getThread(tx, c.ThreadID); err != nil {
			return err
		}
		return upsertSearchChunk(tx, c)
	})
}

func upsertSearchChunk(tx *gorm.DB, c SearchChunk) error {
	err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "thread_id"}, {Name: "chunk_key"}, {Name: "model"}},
		DoUpdates: clause.AssignmentColumns([]string{"text_hash", "dim", "vector"}),
	}).Create(&c).Error
	if err != nil {
		return fmt.Errorf("store: write search chunk: %w", err)
	}
	return nil
}

// CommitSearchChunks applies an embedding result and prunes stale passages in
// one transaction. A request that outlives deletion cannot recreate vectors.
func (s *Store) CommitSearchChunks(ctx context.Context, threadID, model string, keep []string, chunks []SearchChunk) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := getThread(tx, threadID); err != nil {
			return err
		}
		for _, chunk := range chunks {
			chunk.ThreadID, chunk.Model = threadID, model
			if err := upsertSearchChunk(tx, chunk); err != nil {
				return err
			}
		}
		if err := deleteSearchChunksNotIn(tx, threadID, model, keep); err != nil {
			return err
		}
		return tx.Where("thread_id = ? AND model <> ?", threadID, model).Delete(&SearchChunk{}).Error
	})
}

func (s *Store) pruneOrphanSearchChunks() error {
	if err := s.db.Where("NOT EXISTS (SELECT 1 FROM threads WHERE threads.id = search_chunks.thread_id)").
		Delete(&SearchChunk{}).Error; err != nil {
		return fmt.Errorf("store: prune orphaned search chunks: %w", err)
	}
	return nil
}

// SearchChunkByKey loads the cached vector for one passage and model.
func (s *Store) SearchChunkByKey(threadID, chunkKey, model string) (*SearchChunk, error) {
	var c SearchChunk
	err := s.db.Where("thread_id = ? AND chunk_key = ? AND model = ?", threadID, chunkKey, model).
		First(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get search chunk: %w", err)
	}
	return &c, nil
}

// ListSearchChunksForModel returns every live (non-archived) vector for ranking.
func (s *Store) ListSearchChunksForModel(model string) ([]SearchChunk, error) {
	return s.listSearchChunksForModel(context.Background(), model)
}

func (s *Store) listSearchChunksForModel(ctx context.Context, model string) ([]SearchChunk, error) {
	var out []SearchChunk
	err := s.db.WithContext(ctx).Raw(`
		SELECT c.id, c.thread_id, c.chunk_key, c.model, c.text_hash, c.dim, c.vector
		FROM search_chunks c
		JOIN threads t ON t.id = c.thread_id
		WHERE c.model = ? AND t.archived = ?`, model, false).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list search chunks: %w", err)
	}
	return out, nil
}

// SearchSimilarChunks ranks passages by cosine similarity. Higher is better.
func (s *Store) SearchSimilarChunks(model string, query []float32, limit int) ([]ChunkHit, error) {
	return s.SearchSimilarChunksContext(context.Background(), model, query, limit)
}

// SearchSimilarChunksContext lets ranking stop when the query is superseded.
func (s *Store) SearchSimilarChunksContext(ctx context.Context, model string, query []float32, limit int) ([]ChunkHit, error) {
	if len(query) == 0 {
		return nil, nil
	}
	limit = clampSearchLimit(limit)
	chunks, err := s.listSearchChunksForModel(ctx, model)
	if err != nil {
		return nil, err
	}
	best := map[string]ChunkHit{}
	for _, c := range chunks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		vec := DecodeVector(c.Vector)
		if len(vec) != len(query) {
			continue
		}
		score := float64(Cosine(query, vec))
		prev, ok := best[c.ThreadID]
		if !ok || score > prev.Score {
			best[c.ThreadID] = ChunkHit{ThreadID: c.ThreadID, ChunkKey: c.ChunkKey, Score: score}
		}
	}
	out := make([]ChunkHit, 0, len(best))
	for _, v := range best {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// EncodeVector packs float32s little-endian.
func EncodeVector(v []float32) []byte {
	out := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(x))
	}
	return out
}

// DecodeVector unpacks EncodeVector's layout. Odd trailing bytes are dropped.
func DecodeVector(b []byte) []float32 {
	n := len(b) / 4
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

// Cosine is 0 when either vector is empty or zero.
func Cosine(a, b []float32) float32 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		av, bv := float64(a[i]), float64(b[i])
		dot += av * bv
		na += av * av
		nb += bv * bv
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return float32(dot / (math.Sqrt(na) * math.Sqrt(nb)))
}
