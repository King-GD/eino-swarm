package peerresource

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

const (
	defaultPageSize = 24
	maxPageSize     = 64
	pageByteLimit   = 40 << 10
	historyPreview  = 768
	historyChunk    = 6 << 10
)

type pageRequest struct {
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

type projectPage struct {
	Projects   []projectView `json:"projects"`
	NextCursor string        `json:"next_cursor,omitempty"`
}

type projectView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Service) projects(ctx context.Context, req pageRequest) (projectPage, error) {
	if !optionalID(req.Cursor, 64) {
		return projectPage{}, badRequest("invalid project cursor")
	}
	limit, err := pageLimit(req.Limit)
	if err != nil {
		return projectPage{}, err
	}
	reply := projectPage{Projects: []projectView{}}
	q := s.store.DB().WithContext(ctx).Model(&store.Project{}).Select("id, substr(name, 1, 400) AS name")
	if req.Cursor != "" {
		q = q.Where("id > ?", req.Cursor)
	}
	if err := q.Order("id ASC").Limit(limit + 1).Find(&reply.Projects).Error; err != nil {
		return reply, fmt.Errorf("list peer projects: %w", err)
	}
	reply.Projects, reply.NextCursor = fitPage(reply.Projects, limit, func(row projectView) string { return row.ID })
	return reply, nil
}

const lastTaskStatus = `COALESCE((SELECT status FROM turns WHERE turns.thread_id = threads.id ORDER BY turns.seq DESC LIMIT 1), 'idle')`

type tasksRequest struct {
	Status string `json:"status"`
	pageRequest
	ProjectID string `json:"project_id"`
	Archive   string `json:"archive"`
	Query     string `json:"query"`
}

type taskPage struct {
	Tasks      []taskView `json:"tasks"`
	NextCursor string     `json:"next_cursor,omitempty"`
}

type taskView struct {
	Status       string    `json:"status"`
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id,omitempty"`
	Title        string    `json:"title"`
	Archived     bool      `json:"archived"`
	LastActiveAt time.Time `json:"last_active_at"`
}

type taskCursor struct {
	Status  string    `json:"status"`
	Device  string    `json:"device"`
	Project string    `json:"project"`
	Archive string    `json:"archive"`
	Query   string    `json:"query,omitempty"`
	At      time.Time `json:"at"`
	ID      string    `json:"id"`
}

func (s *Service) tasks(ctx context.Context, source string, req tasksRequest) (taskPage, error) {
	req.Query = strings.TrimSpace(req.Query)
	if !optionalID(req.ProjectID, 64) || len(req.Query) > 256 || strings.ContainsRune(req.Query, 0) {
		return taskPage{}, badRequest("invalid task filter")
	}
	limit, err := pageLimit(req.Limit)
	if err != nil {
		return taskPage{}, err
	}
	if req.Archive == "" {
		req.Archive = "active"
	}
	q := s.store.DB().WithContext(ctx).Model(&store.Thread{}).
		Select("id, project_id, substr(title, 1, 400) AS title, archived, last_active_at, " + lastTaskStatus + " AS status")
	switch req.Archive {
	case "active", "archived":
		q = q.Where("archived = ?", req.Archive == "archived")
	case "all":
	default:
		return taskPage{}, badRequest("invalid archive filter")
	}
	if req.ProjectID != "" {
		q = q.Where("project_id = ?", req.ProjectID)
	}
	switch req.Status {
	case "":
	case "idle", store.TurnRunning, store.TurnDone, store.TurnError, store.TurnCancelled:
		q = q.Where(lastTaskStatus+" = ?", req.Status)
	default:
		return taskPage{}, badRequest("invalid task status")
	}
	if req.Query != "" {
		q = q.Where("instr(lower(COALESCE(title, '')), lower(?)) > 0", req.Query)
	}
	if req.Cursor != "" {
		after, err := parseTaskCursor(req.Cursor, source, req)
		if err != nil {
			return taskPage{}, err
		}
		q = q.Where("last_active_at < ? OR (last_active_at = ? AND id < ?)", after.At, after.At, after.ID)
	}
	reply := taskPage{Tasks: []taskView{}}
	if err := q.Order("last_active_at DESC, id DESC").Limit(limit + 1).Find(&reply.Tasks).Error; err != nil {
		return reply, fmt.Errorf("list peer tasks: %w", err)
	}
	reply.Tasks, reply.NextCursor = fitPage(reply.Tasks, limit, func(row taskView) string {
		cursor, _ := json.Marshal(taskCursor{Device: source, Project: req.ProjectID, Archive: req.Archive, Query: req.Query, Status: req.Status, At: row.LastActiveAt, ID: row.ID})
		return base64.RawURLEncoding.EncodeToString(cursor)
	})
	return reply, nil
}

func parseTaskCursor(value, source string, req tasksRequest) (taskCursor, error) {
	var cur taskCursor
	if len(value) > 4096 {
		return cur, badRequest("invalid task cursor")
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || json.Unmarshal(raw, &cur) != nil || cur.At.IsZero() || !validID(cur.ID, 64) ||
		cur.Device != source || cur.Project != req.ProjectID || cur.Archive != req.Archive || cur.Query != req.Query || cur.Status != req.Status {
		return cur, badRequest("invalid task cursor")
	}
	return cur, nil
}

func pageLimit(limit int) (int, error) {
	if limit == 0 {
		return defaultPageSize, nil
	}
	if limit < 0 || limit > maxPageSize {
		return 0, badRequest("invalid page size")
	}
	return limit, nil
}

func fitPage[T any](rows []T, limit int, cursor func(T) string) ([]T, string) {
	budget := pageByteLimit
	for i, row := range rows {
		raw, _ := json.Marshal(row)
		if i == limit || i > 0 && len(raw)+1 > budget {
			return rows[:i], cursor(rows[i-1])
		}
		budget -= len(raw) + 1
	}
	return rows, ""
}

type historyRequest struct {
	ThreadID string `json:"thread_id"`
	Before   int64  `json:"before"`
	Limit    int    `json:"limit"`
	Seq      int64  `json:"seq"`
	EventID  uint   `json:"event_id"`
	Offset   int    `json:"offset"`
}

type historyEvent struct {
	ID           uint      `json:"event_id"`
	Seq          int64     `json:"seq"`
	TurnID       string    `json:"turn_id,omitempty"`
	Kind         string    `json:"kind"`
	Text         string    `json:"text"`
	CreatedAt    time.Time `json:"created_at"`
	ContentBytes int       `json:"content_bytes"`
	NextOffset   int       `json:"next_offset,omitempty"`
}

type historyPage struct {
	ThreadID   string         `json:"thread_id"`
	Events     []historyEvent `json:"events"`
	NextBefore int64          `json:"next_before,omitempty"`
}

type historyRow struct {
	ID           uint
	Seq          int64
	TurnID       string
	Kind         string
	Text         string
	CreatedAt    time.Time
	ContentBytes int
}

func (s *Service) history(ctx context.Context, req historyRequest) (historyPage, error) {
	if !validID(req.ThreadID, 64) || req.Before < 0 || req.Seq < 0 || req.Offset < 0 ||
		req.Offset == math.MaxInt || (req.Seq == 0) != (req.EventID == 0) ||
		req.Offset != 0 && req.Seq == 0 || req.Seq != 0 && (req.Before != 0 || req.Limit != 0) {
		return historyPage{}, badRequest("invalid history cursor")
	}
	if _, err := s.store.GetThreadContext(ctx, req.ThreadID); err != nil {
		return historyPage{}, err
	}
	return readHistory(s.store.DB().WithContext(ctx), req)
}

func readHistory(db *gorm.DB, req historyRequest) (historyPage, error) {
	// Project only visible text. Private checkpoints, tool arguments and model
	// trace stay local even when a caller guesses their event identity.
	q := db.Model(&store.Event{}).
		Where("thread_id = ? AND kind IN ? AND COALESCE(agent_id, '') IN ?",
			req.ThreadID, []string{"user_message", "steer", "agent_message"}, []string{"", swarm.DefaultManagerID})
	const columns = "id, seq, turn_id, kind, created_at, length(CAST(text AS BLOB)) AS content_bytes, "
	if req.Seq != 0 {
		var row historyRow
		got := q.Select(columns+"substr(CAST(text AS BLOB), ?, ?) AS text", req.Offset+1, historyChunk+utf8.UTFMax).
			Where("seq = ? AND id = ?", req.Seq, req.EventID).Limit(1).Find(&row)
		if got.Error != nil {
			return historyPage{}, fmt.Errorf("read peer history event: %w", got.Error)
		}
		if got.RowsAffected == 0 {
			return historyPage{}, store.ErrNotFound
		}
		if req.Offset > row.ContentBytes || len(row.Text) > 0 && !utf8.RuneStart(row.Text[0]) {
			return historyPage{}, badRequest("invalid history offset")
		}
		return historyPage{ThreadID: req.ThreadID, Events: []historyEvent{historyPart(row, req.Offset, historyChunk)}}, nil
	}
	limit, err := pageLimit(req.Limit)
	if err != nil {
		return historyPage{}, err
	}
	if req.Before != 0 {
		q = q.Where("seq < ?", req.Before)
	}
	var rows []historyRow
	// Read only the required prefix and one complete UTF-8 lookahead so large
	// text bodies cannot inflate the server allocation for a page.
	if err := q.Select(columns+"substr(CAST(text AS BLOB), 1, ?) AS text", historyPreview+utf8.UTFMax).
		Order("seq DESC").Limit(limit + 1).Find(&rows).Error; err != nil {
		return historyPage{}, fmt.Errorf("list peer history: %w", err)
	}
	reply := historyPage{ThreadID: req.ThreadID, Events: []historyEvent{}}
	for _, row := range rows {
		reply.Events = append(reply.Events, historyPart(row, 0, historyPreview))
	}
	reply.Events, _ = fitPage(reply.Events, limit, func(historyEvent) string { return "" })
	if len(reply.Events) < len(rows) {
		reply.NextBefore = reply.Events[len(reply.Events)-1].Seq
	}
	slices.Reverse(reply.Events)
	return reply, nil
}

func historyPart(row historyRow, offset, maximum int) historyEvent {
	end := min(maximum, len(row.Text))
	for end < len(row.Text) && !utf8.RuneStart(row.Text[end]) {
		end--
	}
	view := historyEvent{
		ID: row.ID, Seq: row.Seq, TurnID: row.TurnID, Kind: row.Kind, Text: row.Text[:end],
		CreatedAt: row.CreatedAt, ContentBytes: row.ContentBytes,
	}
	if offset+end < row.ContentBytes {
		view.NextOffset = offset + end
	}
	return view
}
