package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ErrNotFound is returned instead of gorm's sentinel so callers do not have to
// import gorm to tell "missing" from "broken".
var ErrNotFound = errors.New("store: not found")

// ErrTurnNotFailed means a reopen found the row in some other status. The
// update is conditional so a second retry cannot clear a turn that moved on.
var ErrTurnNotFailed = errors.New("store: the turn is not failed")

// Store owns the SQLite database.
//
// Sequence numbers are handed out from an in-memory counter per thread, seeded
// from the table on first use. One process owns the database file (this is a
// desktop app), so that is both correct and far cheaper than a MAX(seq) query
// per event — and events arrive once per streamed token.
type Store struct {
	db          *gorm.DB
	graphReader *sql.DB

	mu          sync.Mutex
	evtSeq      map[string]int64
	msgSeq      map[string]int64
	turnSeq     map[string]int64
	followupSeq map[string]int64
	inMemory    bool
}

// Open opens (creating if needed) the database at path and migrates it. A path
// of ":memory:" opens a private in-memory database, which is what tests use.
func Open(path string) (*Store, error) {
	dsn := path
	inMemory := path == ":memory:"
	if inMemory {
		dsn = "file::memory:?cache=shared"
	} else {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("store: create db dir: %w", err)
		}
		// WAL keeps the UI's reads from blocking on a write-heavy streaming
		// turn; busy_timeout absorbs the brief overlap when one does.
		dsn = path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	}

	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger:                 logger.Default.LogMode(logger.Silent),
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("store: sql db: %w", err)
	}
	// One writer connection. SQLite serializes writers; a GORM pool of N turns a
	// turn still flushing events into SQLITE_BUSY on rewind/truncate. This
	// process is the only client of the file.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	s := &Store{
		db:          db,
		evtSeq:      map[string]int64{},
		msgSeq:      map[string]int64{},
		turnSeq:     map[string]int64{},
		followupSeq: map[string]int64{},
		inMemory:    inMemory,
	}
	if err := s.dropThreadOwnership(); err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(&Project{}, &InstructionVersion{}, &Thread{}, &Message{}, &Turn{}, &Event{}, &LLMCall{}, &Attachment{}, &Followup{}, &Schedule{}, &ScheduleRun{}, &RemoteDevice{}, &PeerRecord{}, &PeerDraft{}, &ThreadWakeDecision{}, &ComposerDraft{}, &ComposerDraftBlob{}, &PendingScheduleAnswer{}, &TaskPanelRow{}, &TaskPanelMutation{}, &TaskPanelChangeRow{}, &ProjectDistillation{}, &ProjectDistillationSource{}, &GraphSubject{}, &GraphSubjectKey{}, &GraphLink{}, &GraphTodo{}, &GraphRevision{}, &SideChatRow{}); err != nil {
		return nil, fmt.Errorf("store: migrate: %w", err)
	}
	if err := installInstructionGuard(db); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("store: protect project instructions: %w", err)
	}
	if err := dropWikiSourceScanTriggers(db); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("store: drop wiki scan triggers: %w", err)
	}
	if err := backfillTaskPanelObservations(db); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("store: backfill task panel observations: %w", err)
	}
	if err := s.ensureThreadOwnership(); err != nil {
		return nil, err
	}
	if err := s.ensureSearch(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	// Pre-Nuwa inserts omitted the nullable project_id column. Concrete values
	// (including the empty string) are already ownership snapshots.
	if err := db.Exec(`UPDATE turns
		SET project_id = COALESCE((SELECT project_id FROM threads WHERE threads.id = turns.thread_id), '')
		WHERE project_id IS NULL`).Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("store: backfill turn project owners: %w", err)
	}
	if err := ensureStartupRecovery(db); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("store: initialize startup recovery index: %w", err)
	}
	if !inMemory {
		// URI mode=ro also prevents a late reader from creating a missing database.
		absolute, err := filepath.Abs(path)
		if err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
		file := &url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(absolute), "/"), RawQuery: "mode=ro&_pragma=query_only(1)"}
		s.graphReader, err = sql.Open(sqlite.DriverName, file.String())
		if err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
		s.graphReader.SetMaxOpenConns(1)
	}
	return s, nil
}

// graphRead keeps the Store's callbacks and schema metadata. The session owns
// its statement and config, so changing the pool cannot redirect a writer.
// A private in-memory database only exists on its original connection.
func (s *Store) graphRead(ctx context.Context) *gorm.DB {
	db := s.db.WithContext(ctx)
	if s.graphReader != nil {
		db.ConnPool = s.graphReader
		db.Statement.ConnPool = s.graphReader
	}
	return db
}

// DB exposes the gorm handle for callers that need a query this API does not
// cover (the trace command, mainly).
func (s *Store) DB() *gorm.DB { return s.db }

// Close releases both pools.
func (s *Store) Close() error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	if s.graphReader != nil {
		return errors.Join(s.graphReader.Close(), sqlDB.Close())
	}
	return sqlDB.Close()
}

// ResetSequences drops cached per-conversation counters. A restore replaces
// the rows those counters were based on; the next message has to read the
// database again or it can reuse a sequence the restored transcript already
// has.
func (s *Store) ResetSequences() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.evtSeq = map[string]int64{}
	s.msgSeq = map[string]int64{}
	s.turnSeq = map[string]int64{}
	s.followupSeq = map[string]int64{}
}

// RebuildSearch recreates keyword documents and prunes orphaned vectors that
// may have been copied by a restore.
func (s *Store) RebuildSearch() error {
	if err := s.pruneOrphanSearchChunks(); err != nil {
		return err
	}
	return s.rebuildAllSearch()
}

// nextSeq hands out the next sequence number for key in counters, seeding the
// counter from the database the first time a key is seen.
func (s *Store) nextSeq(counters map[string]int64, key string, seed func() int64) int64 {
	s.mu.Lock()
	cur, ok := counters[key]
	if !ok {
		s.mu.Unlock()
		cur = seed()
		s.mu.Lock()
		if existing, raced := counters[key]; raced {
			cur = existing
		}
	}
	cur++
	counters[key] = cur
	s.mu.Unlock()
	return cur
}

func (s *Store) maxSeq(model any, column, threadID string) int64 {
	var max *int64
	s.db.Model(model).Where("thread_id = ?", threadID).Select("MAX(" + column + ")").Scan(&max)
	if max == nil {
		return 0
	}
	return *max
}

// ---------- threads ----------

// CreateThread inserts a new conversation, filling in the id and timestamps.
func (s *Store) CreateThread(t *Thread) error {
	if err := insertThreadRow(s.db, t); err != nil {
		return err
	}
	if err := s.IndexThread(t.ID); err != nil {
		return err
	}
	return s.bumpProject(t.ProjectID)
}

func insertThreadRow(db *gorm.DB, t *Thread) error {
	if t.ID == "" {
		t.ID = NewID("th_")
	}
	now := time.Now().UTC()
	t.CreatedAt, t.UpdatedAt, t.LastActiveAt = now, now, now
	result := db.Create(t)
	if result.Error != nil {
		return fmt.Errorf("store: create thread: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("store: create thread wrote %d rows", result.RowsAffected)
	}
	return nil
}

// GetThread loads one conversation.
func (s *Store) GetThread(id string) (*Thread, error) {
	return s.GetThreadContext(context.Background(), id)
}

// GetThreadContext loads one conversation with cancellable connection acquisition.
func (s *Store) GetThreadContext(ctx context.Context, id string) (*Thread, error) {
	return getThread(s.db.WithContext(ctx), id)
}

// ThreadPlanMode is read at worker model and tool boundaries. Avoid reading
// a potentially large plan body, briefing and goal for each tool call.
func (s *Store) ThreadPlanMode(ctx context.Context, id string) (bool, error) {
	th, err := getThread(s.db.WithContext(ctx).Select("plan_mode"), id)
	if err != nil {
		return false, err
	}
	return th.PlanMode, nil
}

func getThread(db *gorm.DB, id string) (*Thread, error) {
	var t Thread
	err := db.First(&t, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get thread: %w", err)
	}
	return &t, nil
}

// ListThreads returns conversations in sidebar order. Rank 0 is never
// dragged: those rows interleave by last activity with ranked rows, so a
// stale unranked conversation cannot sit above one that just ran.
func (s *Store) ListThreads(includeArchived bool, projectID string) ([]Thread, error) {
	return s.ListThreadsContext(context.Background(), includeArchived, projectID)
}

// ListThreadsContext returns the same sidebar order with cancellable reads.
func (s *Store) ListThreadsContext(ctx context.Context, includeArchived bool, projectID string) ([]Thread, error) {
	q := s.db.WithContext(ctx).Order("sort_rank asc, last_active_at desc")
	if !includeArchived {
		q = q.Where("archived = ?", false)
	}
	if projectID = strings.TrimSpace(projectID); projectID != "" {
		q = q.Where("project_id = ?", projectID)
	}
	var out []Thread
	if err := q.Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list threads: %w", err)
	}
	return interleaveByTime(out, func(th Thread) int { return th.SortRank }, func(th Thread) time.Time { return th.LastActiveAt }), nil
}

// UpdateThread applies a field patch to one conversation and refreshes
// UpdatedAt. Unknown ids report ErrNotFound rather than silently doing nothing.
func (s *Store) UpdateThread(id string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	fields["updated_at"] = time.Now().UTC()
	res := s.db.Model(&Thread{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return fmt.Errorf("store: update thread: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	if _, ok := fields["title"]; ok {
		return s.IndexThread(id)
	}
	if _, ok := fields["goal"]; ok {
		return s.IndexThread(id)
	}
	return nil
}

// ApplyAutoTitle sets the title only while the conversation is still
// machine-named. A user rename in between is a no-op (ok=false), not an
// error: the namer lost the race and must not clobber the sidebar.
func (s *Store) ApplyAutoTitle(id, title string) (bool, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return false, nil
	}
	fields := map[string]any{
		"title":      title,
		"title_auto": false,
		"updated_at": time.Now().UTC(),
	}
	res := s.db.Model(&Thread{}).Where("id = ? AND title_auto = ?", id, true).Updates(fields)
	if res.Error != nil {
		return false, fmt.Errorf("store: apply auto title: %w", res.Error)
	}
	ok := res.RowsAffected > 0
	if ok {
		if err := s.IndexThread(id); err != nil {
			return false, err
		}
	}
	return ok, nil
}

// TouchThread marks a conversation as just active so it sorts to the top of
// the auto-ordered rows. A project it belongs to is bumped the same way, so
// the project list follows last use rather than creation.
func (s *Store) TouchThread(id string) error {
	now := time.Now().UTC()
	if err := s.UpdateThread(id, map[string]any{"last_active_at": now}); err != nil {
		return err
	}
	th, err := s.GetThread(id)
	if err != nil {
		return err
	}
	return s.bumpProject(th.ProjectID)
}

// DeleteThread removes a conversation and everything attached to it. Wakes
// that targeted it are cancelled; standalone jobs that only originated here
// stay. The workspace directory is the caller's to delete: the store owns
// rows, not files.
func (s *Store) DeleteThread(id string) error {
	if _, err := s.GetThread(id); err != nil {
		return err
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := deleteTaskPanels(tx, id); err != nil {
			return err
		}
		checks, err := deleteLegacyRows(tx, "", []string{id})
		if err != nil {
			return err
		}
		if err := deleteGraphOwners(tx, []string{id}); err != nil {
			return err
		}
		if err := cancelWakesForThread(tx, id); err != nil {
			return err
		}
		if err := deleteComposerDraftScopes(tx, []string{"thread:" + id}); err != nil {
			return err
		}
		if err := tombstonePeerRecords(tx, "", []string{id}); err != nil {
			return err
		}
		if err := deleteSearchForThread(tx, id); err != nil {
			return err
		}
		for _, m := range []any{&Message{}, &Turn{}, &Event{}, &LLMCall{}, &Attachment{}, &Followup{}, &ThreadWakeDecision{}, &PendingScheduleAnswer{}, &PeerDraft{}, &SideChatRow{}} {
			if err := tx.Where("thread_id = ?", id).Delete(m).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("id = ?", id).Delete(&Thread{}).Error; err != nil {
			return err
		}
		return verifyDeletion(tx, append(checks,
			deletionCheck{"threads", "id = ?", []any{id}},
			deletionCheck{"side_chats", "thread_id = ?", []any{id}},
		))
	})
	if err != nil {
		return fmt.Errorf("store: delete thread: %w", err)
	}
	s.forgetThreadSeqs(id)
	return nil
}

// ---------- messages ----------

// AppendMessages stores transcript entries in order, assigning sequence
// numbers so a later read reproduces exactly this ordering.
func (s *Store) AppendMessages(threadID, turnID string, msgs []Message) error {
	if len(msgs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	for i := range msgs {
		msgs[i].ThreadID = threadID
		msgs[i].TurnID = turnID
		msgs[i].CreatedAt = now
		msgs[i].Seq = s.nextSeq(s.msgSeq, threadID, func() int64 {
			return s.maxSeq(&Message{}, "seq", threadID)
		})
	}
	if err := s.threadWriteErr(threadID, s.db.Create(&msgs).Error); err != nil {
		return fmt.Errorf("store: append messages: %w", err)
	}
	return s.IndexThread(threadID)
}

// DeleteMessageByEventSeq drops the one transcript row tagged with that
// timeline seq. Retracting unread steering uses it so replay does not keep
// a caption the manager was told to forget.
func (s *Store) DeleteMessageByEventSeq(threadID string, eventSeq int64) error {
	if eventSeq <= 0 {
		return nil
	}
	res := s.db.Where("thread_id = ? AND event_seq = ?", threadID, eventSeq).Delete(&Message{})
	if res.Error != nil {
		return fmt.Errorf("store: delete message by event seq: %w", res.Error)
	}
	return nil
}

// ReviseSteerMessage replaces the replay caption of one unread steer.
// Images on the row stay. The search index is rebuilt so ⌘K stops offering
// the caption the model will no longer see. seq 0 is refused: a legacy
// untagged row cannot be told apart from a different steer with the same words.
func (s *Store) ReviseSteerMessage(threadID string, eventSeq int64, caption string) error {
	if eventSeq <= 0 {
		return fmt.Errorf("store: a steer revision needs the event seq")
	}
	res := s.db.Model(&Message{}).
		Where("thread_id = ? AND event_seq = ? AND role = ?", threadID, eventSeq, "user").
		Update("content", caption)
	if res.Error != nil {
		return fmt.Errorf("store: revise steer message: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return s.IndexThread(threadID)
}

// DeleteSteerMessage drops the replay row for a retracted steer. Newer
// rows are tagged with event_seq; pre-upgrade rows have event_seq 0 and
// match on the [steer] caption instead.
func (s *Store) DeleteSteerMessage(threadID string, eventSeq int64, caption string) error {
	if err := s.DeleteMessageByEventSeq(threadID, eventSeq); err != nil {
		return err
	}
	cap := strings.TrimSpace(caption)
	if cap != "" {
		if !strings.HasPrefix(cap, "[steer]") {
			cap = "[steer] " + cap
		}
		res := s.db.Where("thread_id = ? AND event_seq = 0 AND role = ? AND content = ?",
			threadID, "user", cap).Delete(&Message{})
		if res.Error != nil {
			return fmt.Errorf("store: delete steer message: %w", res.Error)
		}
	}
	// ⌘K reads search_docs, not messages. Drop the row and leave the
	// index alone and a retracted steer still pops up in the palette.
	return s.IndexThread(threadID)
}

// ListMessages returns a conversation's transcript in order.
func (s *Store) ListMessages(threadID string) ([]Message, error) {
	var out []Message
	if err := s.db.Where("thread_id = ?", threadID).Order("seq asc").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list messages: %w", err)
	}
	return out, nil
}

// ---------- turns ----------

// CreateTurn opens a new turn in the running state.
func (s *Store) CreateTurn(t *Turn) error {
	s.initTurn(t)
	if err := s.threadWriteErr(t.ThreadID, s.db.Create(t).Error); err != nil {
		return fmt.Errorf("store: create turn: %w", err)
	}
	return nil
}

func (s *Store) initTurn(t *Turn) {
	if t.ID == "" {
		t.ID = NewID("tn_")
	}
	if t.Status == "" {
		t.Status = TurnRunning
	}
	t.StartedAt = time.Now().UTC()
	t.Seq = s.nextSeq(s.turnSeq, t.ThreadID, func() int64 {
		return s.maxSeq(&Turn{}, "seq", t.ThreadID)
	})
}

// FinishTurn closes a turn and discards its private candidate prose atomically.
// A failed terminal write retains the complete recovery payload.
func (s *Store) FinishTurn(id, status, final, errText string) error {
	t, err := s.GetTurn(id)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Turn{}).Where("id = ?", id).Updates(map[string]any{
			"status":      status,
			"final":       final,
			"error":       errText,
			"ended_at":    now,
			"duration_ms": now.Sub(t.StartedAt).Milliseconds(),
		})
		if res.Error != nil {
			return fmt.Errorf("store: update turn: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		var candidates int64
		if err := tx.Model(&PendingScheduleAnswer{}).Where("turn_id = ?", id).Count(&candidates).Error; err != nil {
			return fmt.Errorf("store: read terminal schedule answer payloads: %w", err)
		}
		cleared := tx.Model(&PendingScheduleAnswer{}).Where("turn_id = ?", id).Updates(map[string]any{
			"payload": "",
			"state":   gorm.Expr("CASE WHEN state IN ('pending', 'deferred') THEN 'rejected' ELSE state END"),
		})
		if err := requireScheduleAnswerWrite(cleared, candidates); err != nil {
			return fmt.Errorf("store: clear terminal schedule answer payload: %w", err)
		}
		return nil
	})
}

// KindFailureContinued begins another attempt on the same failed turn.
const KindFailureContinued = "failure_continued"

// ReopenFailedTurn commits the retry boundary with the running row. A crash
// before the manager starts must leave either the old failure or both writes.
func (s *Store) ReopenFailedTurn(threadID, id string, startedAt time.Time, notice string) (*Turn, Event, error) {
	ev := Event{ThreadID: threadID, TurnID: id, Kind: KindFailureContinued, AgentID: swarm.DefaultManagerID, Text: notice}
	var reopened Turn
	err := s.appendEvent(s.db, &ev, func(db *gorm.DB, event *Event) error {
		return db.Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&Turn{}).Where("id = ? AND thread_id = ? AND status = ?", id, threadID, TurnError).
				Updates(map[string]any{
					"status": TurnRunning, "error": "", "final": "",
					"ended_at": gorm.Expr("NULL"), "started_at": startedAt.UTC(),
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				var n int64
				if err := tx.Model(&Turn{}).Where("id = ? AND thread_id = ?", id, threadID).Count(&n).Error; err != nil {
					return err
				}
				if n == 0 {
					return ErrNotFound
				}
				return ErrTurnNotFailed
			}
			if err := insertTimelineEvent(tx, event); err != nil {
				return err
			}
			// Read the row back with its marker. An AFTER INSERT trigger can
			// remove or change the marker despite a successful insert.
			return tx.Joins("JOIN events AS ev ON ev.turn_id = turns.id AND ev.thread_id = turns.thread_id").
				Where("turns.id = ? AND turns.thread_id = ? AND turns.status = ?", id, threadID, TurnRunning).
				Where("ev.id = ? AND ev.seq = ? AND ev.kind = ? AND ev.agent_id = ? AND ev.text = ?",
					event.ID, event.Seq, event.Kind, event.AgentID, event.Text).
				First(&reopened).Error
		})
	})
	if err != nil {
		return nil, Event{}, fmt.Errorf("store: reopen turn: %w", err)
	}
	return &reopened, ev, nil
}

func (s *Store) applyTurnUpdate(id string, fields map[string]any) error {
	res := s.db.Model(&Turn{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return fmt.Errorf("store: update turn: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateTurn patches one turn. Quiet scheduled fires stamp this after
// FinishTurn so Trace still has the row while the transcript hides it.
func (s *Store) UpdateTurn(id string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	if quiet, _ := fields["quiet"].(bool); quiet {
		return s.suppressTurnCompletion(id, fields)
	}
	return s.applyTurnUpdate(id, fields)
}

// GetTurn loads one turn.
func (s *Store) GetTurn(id string) (*Turn, error) {
	return s.GetTurnContext(context.Background(), id)
}

// GetTurnContext loads one turn with cancellable connection acquisition.
func (s *Store) GetTurnContext(ctx context.Context, id string) (*Turn, error) {
	var t Turn
	err := s.db.WithContext(ctx).First(&t, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get turn: %w", err)
	}
	return &t, nil
}

// ListTurns returns a conversation's turns in order.
func (s *Store) ListTurns(threadID string) ([]Turn, error) {
	return s.ListTurnsContext(context.Background(), threadID)
}

// ListTurnsContext returns the same ordered turns with cancellable reads.
func (s *Store) ListTurnsContext(ctx context.Context, threadID string) ([]Turn, error) {
	var out []Turn
	if err := s.db.WithContext(ctx).Where("thread_id = ?", threadID).Order("seq asc").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list turns: %w", err)
	}
	return out, nil
}

// ListRunningTurns returns every turn still marked running, oldest first.
// A previous process that died leaves these behind; startup resumes them.
func (s *Store) ListRunningTurns() ([]Turn, error) {
	var out []Turn
	if err := s.db.Where("status = ?", TurnRunning).Order("started_at asc").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list running turns: %w", err)
	}
	return out, nil
}

// MarkStaleTurnsCancelled bulk-cancels every running turn. Startup no longer
// calls this — it resumes those turns — but the method stays for tests and
// for a deliberate wipe.
func (s *Store) MarkStaleTurnsCancelled() (int64, error) {
	now := time.Now().UTC()
	res := s.db.Model(&Turn{}).Where("status = ?", TurnRunning).Updates(map[string]any{
		"status":   TurnCancelled,
		"error":    "interrupted by shutdown",
		"ended_at": now,
	})
	if res.Error != nil {
		return 0, fmt.Errorf("store: close stale turns: %w", res.Error)
	}
	return res.RowsAffected, nil
}

// ---------- events ----------

// AppendEvent stores one timeline event, assigning its per-thread sequence
// number. A refused write leaves Seq zero for callers that forward live output.
func (s *Store) AppendEvent(e *Event) error {
	return s.appendEvent(s.db, e, s.appendCompletionEvent)
}

// AppendEventContext stores an event using the caller's cancellation context.
// The existing cold-cache sequence lookup does not use ctx.
func (s *Store) AppendEventContext(ctx context.Context, e *Event) error {
	return s.appendEvent(s.db.WithContext(ctx), e, s.appendCompletionEvent)
}

func (s *Store) appendEvent(db *gorm.DB, e *Event, insert func(*gorm.DB, *Event) error) error {
	seq, err := s.nextEventSeq(e.ThreadID)
	if err != nil {
		e.Seq, e.Completion = 0, false
		return fmt.Errorf("store: seed event sequence: %w", err)
	}
	e.Seq = seq
	e.CreatedAt = time.Now().UTC()
	if err := s.threadWriteErr(e.ThreadID, insert(db, e)); err != nil {
		e.Seq, e.Completion = 0, false
		return fmt.Errorf("store: append event: %w", err)
	}
	return nil
}

// ListEvents returns a thread's events with Seq greater than since, oldest
// first. limit <= 0 means no limit. This is the replay a reconnecting SSE
// client asks for.
func (s *Store) ListEvents(threadID string, since int64, limit int) ([]Event, error) {
	q := s.db.Where("thread_id = ? AND seq > ?", threadID, since).Order("seq asc")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var out []Event
	if err := q.Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list events: %w", err)
	}
	return out, nil
}

// ListTailEvents returns the newest events before `before` (before <= 0 means
// from the end), oldest first. hasMore is true when older rows still exist —
// a reconnecting UI asks for a viewport of the live edge, then pages up.
func (s *Store) ListTailEvents(threadID string, before int64, limit int) ([]Event, bool, error) {
	return s.listTail(threadID, "", before, limit)
}

// ListTailEventsByTurn is ListTailEvents scoped to one turn. The phone
// opens on the last turn without loading that turn's entire timeline.
func (s *Store) ListTailEventsByTurn(threadID, turnID string, limit int) ([]Event, bool, error) {
	return s.listTail(threadID, turnID, 0, limit)
}

func (s *Store) listTail(threadID, turnID string, before int64, limit int) ([]Event, bool, error) {
	if limit <= 0 {
		return []Event{}, false, nil
	}
	q := s.db.Where("thread_id = ?", threadID)
	if turnID != "" {
		q = q.Where("turn_id = ?", turnID)
	}
	if before > 0 {
		q = q.Where("seq < ?", before)
	}
	var newest []Event
	// The same projection as the message history page. A viewport that
	// selected checkpoint text would read every recovery payload in it.
	if err := q.Select(ClientEventColumns).Order("seq desc").Limit(limit + 1).Find(&newest).Error; err != nil {
		return nil, false, fmt.Errorf("store: list tail events: %w", err)
	}
	hasMore := len(newest) > limit
	if hasMore {
		newest = newest[:limit]
	}
	out := make([]Event, len(newest))
	for i, ev := range newest {
		out[len(newest)-1-i] = ev
	}
	return out, hasMore, nil
}

// ListEventsByTurn returns one turn's timeline, oldest first.
func (s *Store) ListEventsByTurn(threadID, turnID string) ([]Event, error) {
	var out []Event
	err := s.db.Where("thread_id = ? AND turn_id = ?", threadID, turnID).
		Order("seq asc").Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list events by turn: %w", err)
	}
	return out, nil
}

// rosterEventKinds reconstruct the Agents tab. The live-edge log page is a
// viewport of recent tools; these kinds otherwise fall out of that window
// and the panel claims there are no sub-agents.
var rosterEventKinds = []string{"spawned", "finished", "cleanup", "workers_retained", "error"}

// ListRosterEvents returns worker lifecycles and failure ownership, oldest first.
// Opening a long conversation paints one viewport of tools; the roster is
// these few rows, not that window.
func (s *Store) ListRosterEvents(threadID string) ([]Event, error) {
	var out []Event
	err := s.db.Where("thread_id = ? AND kind IN ?", threadID, rosterEventKinds).
		Order("seq asc").Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list roster events: %w", err)
	}
	return out, nil
}

// ListAgentEvents returns one worker's stored rows, oldest first. The live-edge
// log page is a viewport of recent tools; opening a worker whose spawn fell
// out of that window needs these rows, not the whole conversation.
func (s *Store) ListAgentEvents(threadID, agentID string) ([]Event, error) {
	if agentID == "" {
		return nil, nil
	}
	var out []Event
	err := s.db.Select(ClientEventColumns).Where("thread_id = ? AND agent_id = ?", threadID, agentID).
		Order("seq asc").Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list agent events: %w", err)
	}
	return out, nil
}

// ListTurnEvents returns one turn's events, oldest first — the trace view.
func (s *Store) ListTurnEvents(turnID string) ([]Event, error) {
	var out []Event
	if err := s.db.Where("turn_id = ?", turnID).Order("seq asc").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list turn events: %w", err)
	}
	return out, nil
}

// ---------- llm calls ----------

// AppendLLMCall records one model request.
func (s *Store) AppendLLMCall(c *LLMCall) error {
	c.CreatedAt = time.Now().UTC()
	if err := s.threadWriteErr(c.ThreadID, s.db.Create(c).Error); err != nil {
		return fmt.Errorf("store: append llm call: %w", err)
	}
	return nil
}

// ListLLMCalls returns one turn's model requests, oldest first.
func (s *Store) ListLLMCalls(turnID string) ([]LLMCall, error) {
	var out []LLMCall
	if err := s.db.Where("turn_id = ?", turnID).Order("id asc").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list llm calls: %w", err)
	}
	return out, nil
}

// ---------- attachments ----------

// AddAttachment records an uploaded file.
func (s *Store) AddAttachment(a *Attachment) error {
	a.CreatedAt = time.Now().UTC()
	if err := s.threadWriteErr(a.ThreadID, s.db.Create(a).Error); err != nil {
		return fmt.Errorf("store: add attachment: %w", err)
	}
	return nil
}

// ListAttachments returns a conversation's uploads, newest first.
func (s *Store) ListAttachments(threadID string) ([]Attachment, error) {
	var out []Attachment
	if err := s.db.Where("thread_id = ?", threadID).Order("id desc").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list attachments: %w", err)
	}
	return out, nil
}

// DeleteAttachmentByPath drops the record for a workspace-relative path.
func (s *Store) DeleteAttachmentByPath(threadID, relPath string) error {
	if err := s.db.Where("thread_id = ? AND rel_path = ?", threadID, relPath).
		Delete(&Attachment{}).Error; err != nil {
		return fmt.Errorf("store: delete attachment: %w", err)
	}
	return nil
}

// BindAttachmentTurn records that a previously uploaded file belongs to this
// turn, so a later send can tell this request's files from leftovers.
func (s *Store) BindAttachmentTurn(threadID, relPath, turnID string) error {
	return bindAttachmentTurn(s.db, threadID, relPath, turnID)
}

func bindAttachmentTurn(db *gorm.DB, threadID, relPath, turnID string) error {
	res := db.Model(&Attachment{}).
		Where("thread_id = ? AND rel_path = ?", threadID, relPath).
		Update("turn_id", turnID)
	if res.Error != nil {
		return fmt.Errorf("store: bind attachment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("store: bind attachment: no such upload")
	}
	return nil
}
