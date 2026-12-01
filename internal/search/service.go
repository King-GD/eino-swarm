package search

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const (
	DefaultLimit = 20
	MaxLimit     = 50
)

// Bounded wakeup buffer. Overflow lives in `overflow` so a first-enable
// backfill of a big library is not silently dropped until the next Reload.
var queueSize = 256

// Embedder turns texts into vectors. The provider pool is the production
// implementation; tests pin known vectors.
type Embedder interface {
	Embed(ctx context.Context, providerID, model string, texts []string) ([][]float32, error)
}

// Result is what GET /api/search returns.
type Result struct {
	Query     string `json:"query"`
	Embedding bool   `json:"embedding"`
	Hits      []Hit  `json:"hits"`
}

// Service is keyword search always, semantic search when the user pinned a
// model. Indexing embeddings is a background queue so a turn is not blocked
// on /embeddings.
type Service struct {
	store *store.Store
	embed Embedder
	cfg   *config.Config
	log   *slog.Logger

	mu       sync.Mutex
	reloadMu sync.Mutex
	started  bool
	queue    chan string
	overflow map[string]struct{}
	stop     chan struct{}
	wg       sync.WaitGroup
	inflight sync.WaitGroup
	pin      string
}

// New builds a service. Start the worker with Start.
func New(st *store.Store, embed Embedder, cfg *config.Config, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		store:    st,
		embed:    embed,
		cfg:      cfg,
		log:      log,
		queue:    make(chan string, queueSize),
		overflow: make(map[string]struct{}),
		stop:     make(chan struct{}),
	}
}

// Start backfills and drains embeddings on the owned background worker.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.stop:
		return
	default:
	}
	if s.started {
		return
	}
	s.started = true
	s.wg.Add(1)
	s.inflight.Add(1)
	go s.loop()
}

// Stop finishes the embed already running, then drops anything still
// queued. Call before closing the store.
func (s *Service) Stop() {
	s.mu.Lock()
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Service) loop() {
	defer s.wg.Done()
	s.Reload()
	s.inflight.Done()
	for {
		s.promoteOverflow()
		select {
		case <-s.stop:
			s.abandonQueued()
			return
		case id := <-s.queue:
			if err := s.embedThread(context.Background(), id); err != nil {
				s.log.Warn("could not embed a conversation", "thread", id, "err", err)
			}
			s.inflight.Done()
		}
	}
}

// Index refreshes keyword search (cheap) and queues embeddings when enabled.
func (s *Service) Index(threadID string) {
	if strings.TrimSpace(threadID) == "" {
		return
	}
	if err := s.store.IndexThread(threadID); err != nil {
		s.log.Warn("could not index a conversation", "thread", threadID, "err", err)
	}
	if s.semantic() || s.hasConversationEmbeddings() {
		s.enqueue(threadID)
	}
}

// Remove is a no-op for rows: DeleteThread already dropped the index. It
// exists so the engine can talk to one interface.
func (s *Service) Remove(threadID string) {}

// Reload reapplies the live pin: a model change drops old vectors and
// backfills. Removing the model leaves keyword search running.
func (s *Service) Reload() {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	if !started {
		return
	}
	select {
	case <-s.stop:
		return
	default:
	}
	_, model, enabled := s.embeddingChoice()
	if !enabled && !s.hasConversationEmbeddings() {
		s.mu.Lock()
		s.pin = ""
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	changed := s.pin != model
	s.pin = model
	s.mu.Unlock()
	if changed && !s.hasConversationEmbeddings() {
		if err := s.store.DeleteSearchChunksNotModel(model); err != nil {
			s.log.Warn("could not drop stale embedding vectors", "err", err)
		}
	}
	ids, err := s.store.ListThreadIDs()
	if err != nil {
		s.log.Warn("could not list conversations to embed", "err", err)
		return
	}
	for _, id := range ids {
		s.enqueue(id)
	}
}

func (s *Service) semantic() bool {
	_, _, on := s.embeddingChoice()
	return on
}

type conversationEmbedder interface {
	ConversationEmbedding(string) (string, string, bool, bool)
}

func (s *Service) hasConversationEmbeddings() bool {
	chooser, supported := s.embed.(interface{ HasConversationEmbeddings() bool })
	return supported && chooser.HasConversationEmbeddings()
}

func (s *Service) threadEmbeddingChoice(sourceID string) (string, string, bool) {
	if chooser, ok := s.embed.(conversationEmbedder); ok && strings.HasPrefix(sourceID, config.AccountSourcePrefix) {
		id, name, enabled, _ := chooser.ConversationEmbedding(sourceID)
		return id, name, enabled && id != "" && name != ""
	}
	return s.embeddingChoice()
}

// Source and model together identify the vector space. Two published sources
// can have the same model name while serving different embeddings.
func embeddingIndexKey(providerID, model string) string {
	if strings.HasPrefix(providerID, config.AccountSourcePrefix) {
		return providerID + "/" + model
	}
	return model
}

// embeddingChoice is the endpoint semantic search may call. A FOFA install
// whose server published roles uses the embedding role and ignores the local
// embedding settings. Other installs keep the saved search settings.
func (s *Service) embeddingChoice() (providerID, model string, on bool) {
	if s == nil || s.cfg == nil || s.embed == nil {
		return "", "", false
	}
	{
		if chooser, ok := s.embed.(interface {
			AccountEmbedding() (string, string, bool, bool)
		}); ok {
			id, name, enabled, configured := chooser.AccountEmbedding()
			if configured {
				if !enabled || id == "" || name == "" {
					return "", "", false
				}
				return id, name, true
			}
		}
	}
	settings, defaultProvider := s.cfg.SearchSnapshot()
	if !settings.SemanticEnabled() {
		return "", "", false
	}
	return settings.ResolveProvider(defaultProvider), strings.TrimSpace(settings.EmbeddingModel), true
}

func (s *Service) enqueue(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return
	}
	select {
	case <-s.stop:
		return
	default:
	}
	s.inflight.Add(1)
	select {
	case s.queue <- id:
	default:
		if _, ok := s.overflow[id]; ok {
			s.inflight.Done()
		} else {
			s.overflow[id] = struct{}{}
		}
	}
}

func (s *Service) promoteOverflow() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.overflow {
		select {
		case s.queue <- id:
			delete(s.overflow, id)
		default:
			return
		}
	}
}

func (s *Service) abandonQueued() {
	s.mu.Lock()
	for id := range s.overflow {
		delete(s.overflow, id)
		s.inflight.Done()
	}
	s.mu.Unlock()
	for {
		select {
		case <-s.queue:
			s.inflight.Done()
		default:
			return
		}
	}
}

func clampLimit(n int) int {
	if n <= 0 {
		return DefaultLimit
	}
	if n > MaxLimit {
		return MaxLimit
	}
	return n
}

// WaitIdle is for tests: drain the queue without shutting the worker down.
func (s *Service) WaitIdle() {
	s.inflight.Wait()
}
