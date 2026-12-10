package main

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/app"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"gorm.io/gorm"
)

type indexedStartupEvidence struct {
	ReadyMS             int64                  `json:"ready_ms"`
	Progress            engine.RestoreProgress `json:"progress"`
	Backfill            int                    `json:"backfill_threads"`
	HistoryReads        int                    `json:"history_reads"`
	GraphPendingLookups int                    `json:"graph_pending_lookups"`
	Unexpected          []string               `json:"unexpected_history_queries,omitempty"`
}

// After recovery, automatic graph recording can check its pending index
// before the ready lease's observer freezes. This exact bounded lookup only
// projects IDs and sequences. Any additional projection counts as history I/O.
var indexedStartupGraphPendingLookup = normalizeIndexedStartupSQL(`
	SELECT t.id AS turn_id, t.thread_id, t.seq AS turn_seq, terminal.seq AS terminal_seq
	FROM turns t JOIN threads th ON th.id = t.thread_id
	JOIN events terminal ON terminal.id = (
		SELECT e.id FROM events e WHERE e.thread_id = t.thread_id AND e.turn_id = t.id
			AND e.kind = 'done' AND NOT e.work_record_payload AND e.agent_id = ?
		ORDER BY e.seq DESC LIMIT 1
	)
	WHERE t.graph_local_pending = 1 AND t.status = 'done' AND t.work_ledger
		AND NOT t.work_ledger_read_only AND NOT t.graph_replay AND NOT th.plan_mode
		AND (t.thread_id, t.seq) > (?, ?)
	ORDER BY t.thread_id, t.seq LIMIT 1`)

func normalizeIndexedStartupSQL(sql string) string {
	return strings.ToLower(strings.Join(strings.Fields(sql), " "))
}

// This probe observes real statements executed in the test child from
// listener publication through the committed ready lease.
type indexedStartupProbe struct {
	mu       sync.Mutex
	app      *app.App
	path     string
	allowed  map[string]bool
	evidence indexedStartupEvidence
	frozen   bool
}

func observeIndexedStartup(a *app.App) (*indexedStartupProbe, error) {
	path := os.Getenv("ZWAI_INDEXED_RESTORE_PROBE")
	if path == "" {
		return nil, nil
	}
	p := &indexedStartupProbe{app: a, path: path, allowed: map[string]bool{}}
	for _, scope := range strings.Fields(os.Getenv("ZWAI_INDEXED_RESTORE_WORK")) {
		p.allowed[scope] = true
	}
	cb := a.Store.DB().Callback()
	if err := cb.Query().After("gorm:query").Register("indexed_startup_observation", p.read); err != nil {
		return nil, err
	}
	if err := cb.Row().After("gorm:row").Register("indexed_startup_observation", p.read); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *indexedStartupProbe) read(db *gorm.DB) {
	sql := normalizeIndexedStartupSQL(db.Statement.SQL.String())
	table := db.Statement.Table
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.frozen || strings.HasPrefix(sql, "with evidence as") {
		return
	}
	if strings.Contains(sql, "from events indexed by idx_evt_thread_kind_seq") && strings.Contains(sql, "json_each") {
		p.evidence.Backfill++
		return
	}
	if sql == indexedStartupGraphPendingLookup {
		p.evidence.GraphPendingLookups++
		return
	}
	if table != "events" && table != "turns" && table != "messages" &&
		!strings.Contains(sql, "from events ") && !strings.Contains(sql, "from turns ") && !strings.Contains(sql, "from messages ") {
		return
	}
	p.evidence.HistoryReads++
	for _, arg := range db.Statement.Vars {
		if id, ok := arg.(string); ok && p.allowed[id] {
			return
		}
	}
	p.evidence.Unexpected = append(p.evidence.Unexpected, sql)
}

func (p *indexedStartupProbe) finish(elapsed time.Duration) error {
	p.mu.Lock()
	p.frozen = true
	p.evidence.ReadyMS = elapsed.Milliseconds()
	_, p.evidence.Progress = p.app.Engine.StartupStatus()
	body, err := json.Marshal(p.evidence)
	p.mu.Unlock()
	if err != nil {
		return err
	}
	return os.WriteFile(p.path, body, 0o600)
}
