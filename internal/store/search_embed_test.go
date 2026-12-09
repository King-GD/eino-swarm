package store

import (
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func TestCosineIsOneForIdenticalVectorsAndZeroForEmpty(t *testing.T) {
	if Cosine(nil, []float32{1}) != 0 || Cosine([]float32{1}, nil) != 0 {
		t.Fatal("empty vectors must score 0")
	}
	if Cosine([]float32{1, 0}, []float32{1}) != 0 {
		t.Fatal("mismatched length must score 0")
	}
	if got := Cosine([]float32{1, 0}, []float32{1, 0}); math.Abs(float64(got-1)) > 1e-6 {
		t.Fatalf("identical cosine=%v", got)
	}
	if got := Cosine([]float32{1, 0}, []float32{0, 1}); math.Abs(float64(got)) > 1e-6 {
		t.Fatalf("orthogonal cosine=%v", got)
	}
}

func TestEncodeVectorRoundTrips(t *testing.T) {
	in := []float32{0, -1.5, 2}
	got := DecodeVector(EncodeVector(in))
	if len(got) != 3 || got[1] != in[1] || got[2] != in[2] {
		t.Fatalf("round trip %+v → %+v", in, got)
	}
	if DecodeVector([]byte{1, 2, 3}) != nil && len(DecodeVector([]byte{1, 2, 3})) != 0 {
		// 3 bytes is not a full float32; the leftover is dropped.
	}
	if n := len(DecodeVector([]byte{1, 2, 3})); n != 0 {
		t.Fatalf("trailing junk must be dropped, got %d", n)
	}
}

func TestSearchSimilarChunksRanksTheCloserThread(t *testing.T) {
	s := open(t)
	near := &Thread{Title: "near", ProviderID: "p"}
	far := &Thread{Title: "far", ProviderID: "p"}
	if err := s.CreateThread(near); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateThread(far); err != nil {
		t.Fatal(err)
	}
	model := "named-embed"
	if err := s.UpsertSearchChunk(SearchChunk{
		ThreadID: near.ID, ChunkKey: "title", Model: model, TextHash: "a",
		Dim: 2, Vector: EncodeVector([]float32{1, 0}),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSearchChunk(SearchChunk{
		ThreadID: far.ID, ChunkKey: "title", Model: model, TextHash: "b",
		Dim: 2, Vector: EncodeVector([]float32{0, 1}),
	}); err != nil {
		t.Fatal(err)
	}
	hits, err := s.SearchSimilarChunks(model, []float32{1, 0}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) < 2 || hits[0].ThreadID != near.ID {
		t.Fatalf("want the aligned vector first, got %+v", hits)
	}
	if hits[0].Score <= hits[1].Score {
		t.Fatalf("cosine order inverted: %+v", hits)
	}
}

func TestUpsertSearchChunkSkipsReembedWhenHashMatchesOnRead(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "alpha", ProviderID: "p"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	c := SearchChunk{
		ThreadID: th.ID, ChunkKey: "title", Model: "named-embed",
		TextHash: "same", Dim: 1, Vector: EncodeVector([]float32{1}),
	}
	if err := s.UpsertSearchChunk(c); err != nil {
		t.Fatal(err)
	}
	c.Vector = EncodeVector([]float32{2})
	if err := s.UpsertSearchChunk(c); err != nil {
		t.Fatal(err)
	}
	got, err := s.SearchChunkByKey(th.ID, "title", "named-embed")
	if err != nil {
		t.Fatal(err)
	}
	vec := DecodeVector(got.Vector)
	if len(vec) != 1 || vec[0] != 2 {
		t.Fatalf("upsert did not replace the vector: %+v", vec)
	}
	if _, err := s.SearchChunkByKey(th.ID, "missing", "named-embed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestDeleteThreadDropsEmbeddingChunks(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "alpha", ProviderID: "p"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSearchChunk(SearchChunk{
		ThreadID: th.ID, ChunkKey: "title", Model: "named-embed",
		TextHash: "a", Dim: 1, Vector: EncodeVector([]float32{1}),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteThread(th.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchChunkByKey(th.ID, "title", "named-embed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("chunk survived delete: %v", err)
	}
}

func TestDeleteSearchChunksNotInDropsStalePassages(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "alpha", ProviderID: "p"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	model := "named-embed"
	for _, key := range []string{"title", "msg:1", "msg:2"} {
		if err := s.UpsertSearchChunk(SearchChunk{
			ThreadID: th.ID, ChunkKey: key, Model: model,
			TextHash: key, Dim: 1, Vector: EncodeVector([]float32{1}),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteSearchChunksNotIn(th.ID, model, []string{"title"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchChunkByKey(th.ID, "title", model); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchChunkByKey(th.ID, "msg:1", model); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale passage survived: %v", err)
	}
}

func TestDeleteSearchChunksNotModelDropsTheOldPin(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "alpha", ProviderID: "p"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSearchChunk(SearchChunk{
		ThreadID: th.ID, ChunkKey: "title", Model: "old-embed",
		TextHash: "a", Dim: 1, Vector: EncodeVector([]float32{1}),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSearchChunk(SearchChunk{
		ThreadID: th.ID, ChunkKey: "title", Model: "named-embed",
		TextHash: "b", Dim: 1, Vector: EncodeVector([]float32{1}),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSearchChunksNotModel("named-embed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchChunkByKey(th.ID, "title", "old-embed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old pin survived: %v", err)
	}
	if _, err := s.SearchChunkByKey(th.ID, "title", "named-embed"); err != nil {
		t.Fatal(err)
	}
}

func TestSearchSimilarChunksSkipsMismatchedDimensions(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "alpha", ProviderID: "p"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSearchChunk(SearchChunk{
		ThreadID: th.ID, ChunkKey: "title", Model: "named-embed",
		TextHash: "a", Dim: 3, Vector: EncodeVector([]float32{1, 0, 0}),
	}); err != nil {
		t.Fatal(err)
	}
	hits, err := s.SearchSimilarChunks("named-embed", []float32{1, 0}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("mismatched dim must not rank: %+v", hits)
	}
	empty, err := s.SearchSimilarChunks("named-embed", nil, 10)
	if err != nil || empty != nil {
		t.Fatalf("empty query: %v %+v", err, empty)
	}
}

func TestCosineZeroVectorIsZero(t *testing.T) {
	if Cosine([]float32{0, 0}, []float32{1, 0}) != 0 {
		t.Fatal("a zero vector has no direction")
	}
}

func TestDeleteSearchChunksNotInWithEmptyKeepDropsTheThread(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "alpha", ProviderID: "p"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	model := "named-embed"
	if err := s.UpsertSearchChunk(SearchChunk{
		ThreadID: th.ID, ChunkKey: "title", Model: model,
		TextHash: "a", Dim: 1, Vector: EncodeVector([]float32{1}),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSearchChunksNotIn(th.ID, model, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchChunkByKey(th.ID, "title", model); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty keep must drop every passage: %v", err)
	}
}

func TestOpeningALegacyDatabasePrunesOnlyOrphanedVectors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	live := Thread{Title: "Retained", ProviderID: "p"}
	if err := old.CreateThread(&live); err != nil {
		old.Close()
		t.Fatal(err)
	}
	for _, threadID := range []string{live.ID, "deleted"} {
		row := SearchChunk{ThreadID: threadID, ChunkKey: "title", Model: "embedding", Dim: 1, Vector: EncodeVector([]float32{1})}
		if err := old.db.Create(&row).Error; err != nil {
			old.Close()
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if _, err := reopened.SearchChunkByKey("deleted", "title", "embedding"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy orphan remains, err=%v", err)
	}
	if _, err := reopened.SearchChunkByKey(live.ID, "title", "embedding"); err != nil {
		t.Fatalf("pruning removed the live conversation's vector: %v", err)
	}
}

func TestEmbeddingCommitKeepsThePriorIndexOnWriteFailure(t *testing.T) {
	st := open(t)
	thread := Thread{Title: "Current", ProviderID: "p"}
	if err := st.CreateThread(&thread); err != nil {
		t.Fatal(err)
	}
	old := SearchChunk{ThreadID: thread.ID, ChunkKey: "title", Model: "old", Dim: 1, Vector: EncodeVector([]float32{1})}
	if err := st.UpsertSearchChunk(old); err != nil {
		t.Fatal(err)
	}
	if err := st.db.Exec(`CREATE TRIGGER refuse_search_passage BEFORE INSERT ON search_chunks
		WHEN NEW.chunk_key = 'second' BEGIN SELECT RAISE(ABORT, 'fixture search write refused'); END`).Error; err != nil {
		t.Fatal(err)
	}

	first := SearchChunk{ChunkKey: "title", Dim: 1, Vector: EncodeVector([]float32{2})}
	second := SearchChunk{ChunkKey: "second", Dim: 1, Vector: EncodeVector([]float32{3})}
	chunks := []SearchChunk{first, second}
	keep := []string{"title", "second"}
	err := st.CommitSearchChunks(t.Context(), thread.ID, "new", keep, chunks)
	if err == nil || !strings.Contains(err.Error(), "fixture search write refused") {
		t.Fatalf("commit did not preserve the write failure: %v", err)
	}
	if _, err := st.SearchChunkByKey(thread.ID, "title", "new"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("first new vector survived rollback: %v", err)
	}
	if _, err := st.SearchChunkByKey(thread.ID, "title", "old"); err != nil {
		t.Fatalf("failed refresh discarded the previous index: %v", err)
	}
	if err := st.db.Exec("DROP TRIGGER refuse_search_passage").Error; err != nil {
		t.Fatal(err)
	}
	if err := st.CommitSearchChunks(t.Context(), thread.ID, "new", keep, chunks); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SearchChunkByKey(thread.ID, "title", "old"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("successful refresh retained old model vectors: %v", err)
	}
	for _, key := range keep {
		if _, err := st.SearchChunkByKey(thread.ID, key, "new"); err != nil {
			t.Fatalf("missing committed vector %s: %v", key, err)
		}
	}
}
