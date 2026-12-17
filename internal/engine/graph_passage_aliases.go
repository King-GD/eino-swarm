package engine

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// A manager run shares the table across its model requests and graph tools.
// A short selector is only an index into full, already offered selectors. It
// never establishes evidence on its own, and the table holds no passage text.
type graphPassageAliases struct {
	mu   sync.Mutex
	full map[string]string
}

type graphPassageAliasesKey struct{}

func passageAliases(ctx context.Context) *graphPassageAliases {
	a, _ := ctx.Value(graphPassageAliasesKey{}).(*graphPassageAliases)
	return a
}

const maxGraphPassageAliases = 4096

// Keep the source prefix and shorten the mixed-case digest to nine digits.
// Derive them from the full selector, not the position within a result.
func shortGraphPassage(id string) string {
	ref, _, _ := strings.Cut(id, ":")
	sum := sha256.Sum256([]byte(id))
	return fmt.Sprintf("%s:p_%09d", ref, binary.BigEndian.Uint64(sum[:8])%1_000_000_000)
}

func (a *graphPassageAliases) offer(passages []store.GraphCitationPassage) {
	if a == nil || len(passages) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.full == nil {
		a.full = make(map[string]string)
	}
	shortIDs := make([]string, len(passages))
	for i, passage := range passages {
		short := shortGraphPassage(passage.ID)
		previous, exists := a.full[short]
		if exists && previous != passage.ID {
			// Never rebind an offered ID, even if a source changes.
			a.full[short] = ""
			continue
		}
		if !exists && len(a.full) >= maxGraphPassageAliases {
			continue
		}
		a.full[short] = passage.ID
		shortIDs[i] = short
	}
	// A later member of this same offer can invalidate an earlier alias.
	for i, short := range shortIDs {
		if short != "" && a.full[short] == passages[i].ID {
			passages[i].ID = short
		}
	}
}

// Re-expand only exact table hits. The store verifies the original selector,
// including the source scope, event bytes and selected range. An unknown
// selector still passes through the ordinary refusal or legacy replay path.
func (a *graphPassageAliases) expand(batch *graph.Batch) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	expand := func(citations []graph.Citation) {
		for i, c := range citations {
			if full := a.full[c.Passage]; full != "" {
				citations[i].Passage = full
			}
		}
	}
	for _, subject := range batch.Subjects {
		expand(subject.Citations)
	}
	for _, link := range batch.Links {
		expand(link.Citations)
	}
	for _, edit := range batch.LinkEdits {
		expand(edit.Citations)
	}
	for _, todo := range batch.Todos {
		expand(todo.Citations)
	}
}
