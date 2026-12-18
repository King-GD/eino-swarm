package remote

import (
	"encoding/json"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// lastTurnWindow is a live-edge page: the latest turn, newest-capped
// at `cap`. First watch uses a short cap so the phone is not stuck
// packing a pursuing turn; `log` still pages watch_events.
// Threads with no turns fall back to a live-edge page of raw events.
func lastTurnWindow(st *store.Store, threadID string, cap int) ([]store.Event, bool, error) {
	if cap <= 0 {
		cap = config.DefaultRemoteWatchEvents
	}
	turnID, err := st.LatestTurnID(threadID)
	if err != nil {
		return nil, false, err
	}
	if turnID == "" {
		return st.ListTailEvents(threadID, 0, cap)
	}
	page, moreTurn, err := st.ListTailEventsByTurn(threadID, turnID, cap)
	if err != nil {
		return nil, false, err
	}
	if len(page) == 0 {
		// Last turn has no rows yet. Do not paint an older turn as if it were live.
		any, _, err := st.ListTailEvents(threadID, 0, 1)
		return nil, len(any) > 0, err
	}
	tail := page[len(page)-1].Seq
	extra, err := st.ListClientEvents(threadID, tail, cap)
	if err != nil {
		return nil, false, err
	}
	page = append(page, extra...)
	hasMore := moreTurn
	if !hasMore && page[0].Seq > 1 {
		hasMore = true
	}
	if len(page) > cap {
		page = page[len(page)-cap:]
		hasMore = true
	}
	return page, hasMore, nil
}

func handleLog(eng *engine.Engine, cfg config.RemoteConfig, req Request, path, sessionID string) Response {
	tid := strings.TrimSpace(req.ThreadID)
	if tid == "" {
		return fail(req.ID, path, sessionID, "bad_request", "thread_id required")
	}
	if _, err := eng.Store().GetThread(tid); err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	if req.WorkFrom != 0 || req.WorkThrough != 0 {
		return readHistoryWork(eng.Store(), cfg, req, tid, path, sessionID)
	}
	before := req.Before
	limit := watchEvents(cfg)
	if before <= 0 {
		window, _, err := lastTurnWindow(eng.Store(), tid, limit)
		if err != nil {
			return fail(req.ID, path, sessionID, "", fmtErr(err))
		}
		if len(window) == 0 {
			page, more, err := eng.Store().ListTailEvents(tid, 0, limit)
			if err != nil {
				return fail(req.ID, path, sessionID, "", fmtErr(err))
			}
			return packLogEvents(req.ID, path, sessionID, tid, page, more, cfg)
		}
		before = window[0].Seq
	}
	if req.CompactHistory {
		return compactPhoneHistory(eng.Store(), cfg, req.ID, tid, path, sessionID, before)
	}
	var page []store.Event
	hasMore := true
	for hasMore {
		var err error
		page, hasMore, err = eng.Store().ListTailEvents(tid, before, limit)
		if err != nil {
			return fail(req.ID, path, sessionID, "", fmtErr(err))
		}
		if len(page) == 0 || hasPhoneContent(page) {
			break
		}
		before = page[0].Seq
	}
	return packLogEvents(req.ID, path, sessionID, tid, page, hasMore, cfg)
}

// A tool result without its call cannot paint a row. The phone also hides
// subagent-management calls, which can span thousands of stored events.
// Keep scanning locally so one Earlier tap reaches actual conversation text.
func hasPhoneContent(events []store.Event) bool {
	for _, ev := range events {
		if !shouldPush(ev.Kind) || ev.Kind == "tool_result" || ev.Kind == "workers_collection_declined" || ev.Kind == "worker_progress" || ev.Kind == "engine_restart_checkpoint" || ev.Kind == engine.KindDesktopRecovery {
			continue
		}
		if ev.Kind == "model_retry" && !phoneRetryNoticeVisible(ev.Text) {
			continue
		}
		if ev.Kind == "model_backoff" && phoneAnswerBackoffTraceOnly(ev.Text) {
			continue
		}
		if ev.Kind == "max_iterations" || ev.Kind == "max_iterations_continued" || ev.Kind == "compacted" {
			if ev.Kind == "max_iterations" {
				var pause map[string]any
				if json.Unmarshal([]byte(ev.Text), &pause) == nil {
					// Match the phone's pause decoder so Earlier stops exactly on
					// events it can paint, including legacy caps without extend_by.
					reason, hasReason := pause["reason"]
					limit, validLimit := pause["limit"].(float64)
					extend, hasExtend := pause["extend_by"]
					extension, validExtend := extend.(float64)
					if reason == "workers_uncollected" ||
						(reason == "classification_deferred" || !hasReason || reason == "iterations") && validLimit && limit >= 0 && (!hasExtend || validExtend && extension > 0) {
						return true
					}
				}
			}
			body := strings.TrimSpace(ev.Text)
			if strings.HasPrefix(body, "{") || strings.HasPrefix(body, "[") {
				continue
			}
		}
		if ev.Kind == "tool_call" {
			name, _, _ := strings.Cut(strings.TrimSpace(ev.Text), "(")
			if name == "spawn_agent" || name == "close_agent" {
				continue
			}
		}
		return true
	}
	return false
}

// Keep Earlier from stopping on a page of format diagnostics. Live watch still
// advances through these sequences, and Trace keeps the durable event.
func phoneAnswerBackoffTraceOnly(text string) bool {
	var body map[string]any
	if json.Unmarshal([]byte(text), &body) != nil {
		return false
	}
	_, hasCandidate := body["candidate_id"].(string)
	if body["scope"] != "schedule_answer" && !hasCandidate {
		return false
	}
	switch body["code"] {
	case "classification_invalid":
		return true
	case "classification_deferred":
		last, _ := body["last_failure"].(map[string]any)
		detail := body["detail"]
		return detail == "invalid" || detail == "security_guard" || detail == "forbidden" || detail == "content_filter" ||
			detail == nil && last["code"] == "classification_invalid"
	default:
		return false
	}
}

// Keep this protocol enum aligned with mobile's modelRetryNotice. Unknown
// envelopes render no phone block and must not strand Earlier on an empty page.
func phoneRetryNoticeVisible(text string) bool {
	var payload struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal([]byte(text), &payload) != nil {
		return false
	}
	switch payload.Reason {
	case "workers_uncollected", "schedule_claim_unverified", "scheduled_tool_prose", "context_overflow", "invalid_tool_json", "rate_limited",
		"model_unavailable", "model_response_invalid", "model_transport", "model_idle":
		return true
	default:
		return false
	}
}

func packLogEvents(id, path, sessionID, threadID string, events []store.Event, more bool, cfg config.RemoteConfig) Response {
	resp := okBase(id, path, sessionID)
	resp.ThreadID = threadID
	resp.More = more
	if len(events) > 0 {
		// Oldest seq of this store page. Empty (filtered) pages still need
		// a cursor so the phone can ask again instead of killing hasMore.
		resp.Seq = events[0].Seq
	}
	views := make([]EventView, 0, len(events))
	for _, ev := range events {
		if !shouldPush(ev.Kind) {
			continue
		}
		views = append(views, eventView(ev, cfg))
	}
	for len(views) > 0 {
		resp.Events = views
		raw, err := json.Marshal(resp)
		if err != nil {
			resp.Events = nil
			return resp
		}
		if len(raw) <= plaintextBudget() {
			return resp
		}
		views = views[1:]
		resp.More = true
	}
	resp.Events = views
	return resp
}
