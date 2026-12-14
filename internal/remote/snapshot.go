package remote

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func truncate(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.Join(strings.Fields(s), " ")
}

func listProjects(eng *engine.Engine) ([]ProjectView, error) {
	ps, err := eng.Store().ListProjects()
	if err != nil {
		return nil, err
	}
	out := make([]ProjectView, 0, len(ps))
	for _, p := range ps {
		out = append(out, ProjectView{ID: p.ID, Name: p.Name})
	}
	return out, nil
}

func sortedThreads(eng *engine.Engine) ([]store.Thread, error) {
	all, err := eng.Store().ListThreadsWithScheduleSources(false, "")
	if err != nil {
		return nil, err
	}
	sortInboxByActivity(all)
	return all, nil
}

func sortInboxByActivity(all []store.Thread) {
	// Preview pages and metadata-only checks must address the same cursor
	// order even if SQLite returns equal timestamps in a different order.
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if !a.LastActiveAt.Equal(b.LastActiveAt) {
			return a.LastActiveAt.After(b.LastActiveAt)
		}
		if a.SortRank != b.SortRank {
			return a.SortRank < b.SortRank
		}
		return a.ID < b.ID
	})
}

func pageThreads(all []store.Thread, cursor string, limit int) (page []store.Thread, next string, more bool) {
	if limit <= 0 {
		limit = config.DefaultRemoteThreadLimit
	}
	start := 0
	if cursor != "" {
		if raw, err := base64.RawURLEncoding.DecodeString(cursor); err == nil {
			want := string(raw)
			for i, th := range all {
				if th.ID == want {
					start = i + 1
					break
				}
			}
		}
	}
	if start > len(all) {
		start = len(all)
	}
	end := start + limit
	if end > len(all) {
		end = len(all)
	}
	page = all[start:end]
	if end < len(all) && len(page) > 0 {
		more = true
		next = encodeCursor(page[len(page)-1].ID)
	}
	return page, next, more
}

// runningIDs is the In progress roster. Those rows already have a home;
// they must not also consume thread_limit or Recents starves to leftovers.
func runningIDs(rows []RunningView) map[string]struct{} {
	ids := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		if r.ThreadID == "" {
			continue
		}
		ids[r.ThreadID] = struct{}{}
	}
	return ids
}

func excludeLiveThreads(all []store.Thread, live map[string]struct{}) []store.Thread {
	if len(live) == 0 {
		return all
	}
	out := make([]store.Thread, 0, len(all))
	for _, th := range all {
		if _, ok := live[th.ID]; ok {
			continue
		}
		out = append(out, th)
	}
	return out
}

func threadView(eng *engine.Engine, th store.Thread, cfg config.RemoteConfig) ThreadView {
	st := eng.Status(th.ID)
	title := strings.TrimSpace(th.Title)
	return ThreadView{
		ScheduleSource: th.ScheduleSource,
		Unread:         th.CompletedSeq > th.ReadCompletedSeq,
		CompletedSeq:   th.CompletedSeq,
		ID:             th.ID,
		Title:          title,
		ProjectID:      th.ProjectID,
		WebExecution:   th.WebExecution,
		Running:        st.Running,
		Waiting:        st.Waiting,
		LastActiveAt:   th.LastActiveAt,
		Summary:        threadSummary(eng, th.ID, summaryChars(cfg)),
	}
}

// previewReadPage bounds each local read; paging still finds older visible prose.
const previewReadPage = 24

func threadSummary(eng *engine.Engine, threadID string, chars int) string {
	var before int64
	for {
		turns, err := eng.Store().ListSummaryTurns(threadID, before, previewReadPage)
		if err != nil || len(turns) == 0 {
			return ""
		}
		if summary := summaryFromTurns(turns, chars); summary != "" {
			return summary
		}
		before = turns[0].Seq
	}
}

func runningViews(eng *engine.Engine, cfg config.RemoteConfig) []RunningView {
	ids := eng.Running()
	waiting := eng.Waiting()
	if len(ids) == 0 && len(waiting) == 0 {
		return nil
	}
	chars := summaryChars(cfg)
	seen := make(map[string]int, len(ids)+len(waiting))
	out := make([]RunningView, 0, len(ids)+len(waiting))
	for _, id := range ids {
		th, err := eng.Store().GetThreadWithScheduleSource(id)
		if err != nil {
			continue
		}
		seen[id] = len(out)
		out = append(out, runningView(eng, th, chars))
	}
	for _, id := range waiting {
		if i, ok := seen[id]; ok {
			out[i].Waiting = true
			continue
		}
		th, err := eng.Store().GetThreadWithScheduleSource(id)
		if err != nil {
			continue
		}
		v := runningView(eng, th, chars)
		v.Waiting = true
		out = append(out, v)
	}
	return out
}

func runningView(eng *engine.Engine, th *store.Thread, chars int) RunningView {
	st := eng.Status(th.ID)
	v := RunningView{
		ScheduleSource:   th.ScheduleSource,
		ThreadID:         th.ID,
		Title:            strings.TrimSpace(th.Title),
		TurnID:           st.TurnID,
		GraphReplayMode:  st.GraphReplayMode,
		AskUser:          st.AwaitingAnswer,
		AwaitingContinue: st.AwaitingContinue,
		ContinuePauseID:  st.ContinuePauseID,
		LastActiveAt:     th.LastActiveAt,
		ProjectID:        th.ProjectID,
	}
	if st.AwaitingAnswer {
		v.Action = "ask_user"
		return v
	}
	if st.TurnID == "" {
		// A parked wait is an In progress row with no live turn. Without a
		// line it is a title and a badge, which says nothing about what is
		// being waited on; the thread's own summary does.
		v.Action = threadSummary(eng, th.ID, chars)
		return v
	}
	var before int64
	for {
		evts, err := eng.Store().ListTailEventsByKinds(th.ID, st.TurnID, []string{"agent_message", "delta", "tool_call"}, before, previewReadPage)
		if err != nil || len(evts) == 0 {
			return v
		}
		if action := runningPreview(evts, st.TurnID); action != "" {
			v.Action = clipPreview(action, chars)
			return v
		}
		before = evts[0].Seq
	}
}

func openDetail(eng *engine.Engine, threadID string, cfg config.RemoteConfig) (*ThreadDetail, error) {
	th, err := eng.Store().GetThread(threadID)
	if err != nil {
		return nil, err
	}
	d := threadDetail(eng, th, cfg)
	n := cfg.OpenTurns
	if n <= 0 {
		n = config.DefaultRemoteOpenTurns
	}
	done, err := eng.Store().ListCompletedTurnPreviews(th.ID, n)
	if err != nil {
		return nil, err
	}
	for _, t := range done {
		text := t.Final
		if text == "" {
			text = t.UserText
		}
		d.Turns = append(d.Turns, TurnView{
			ID:           t.ID,
			Seq:          t.Seq,
			Status:       t.Status,
			Text:         truncate(oneLine(text), cfg.SummaryChars),
			UserText:     truncate(oneLine(t.UserText), cfg.SummaryChars),
			WebExecution: t.WebExecution,
			Quiet:        t.Quiet,
		})
	}
	return d, nil
}

func threadDetail(eng *engine.Engine, th *store.Thread, cfg config.RemoteConfig) *ThreadDetail {
	st := eng.Status(th.ID)
	d := &ThreadDetail{
		GoalVerification: eng.GoalVerificationProgress(context.Background(), th),
		Unread:           th.CompletedSeq > th.ReadCompletedSeq,
		CompletedSeq:     th.CompletedSeq,
		ID:               th.ID,
		ProjectID:        th.ProjectID,
		Title:            strings.TrimSpace(th.Title),
		Goal:             th.Goal,
		GoalOn:           strings.TrimSpace(th.Goal) != "",
		GoalComplete:     th.GoalComplete,
		GoalBlocked:      th.GoalBlocked,
		GoalBlockReason:  truncate(oneLine(th.GoalBlockReason), summaryChars(cfg)),
		GoalCapped:       th.GoalCapped,
		GoalIdle:         th.GoalIdle,
		GoalPauseReason:  th.GoalPauseReason,
		PlanOn:           th.PlanMode,
		ProviderID:       th.ProviderID,
		Model:            th.Model,
		Reasoning:        th.ReasoningEffort,
		WebExecution:     th.WebExecution,
		Waiting:          st.Waiting,
		Wake:             wakeView(eng, th.ID, cfg),
	}
	if th.GoalStartedAt != nil && !th.GoalStartedAt.IsZero() {
		d.GoalStartedAt = th.GoalStartedAt.UTC().Format(time.RFC3339)
	}
	if st.Running {
		rv := runningView(eng, th, summaryChars(cfg))
		d.Running = &rv
	}
	return d
}

func wakeView(eng *engine.Engine, threadID string, cfg config.RemoteConfig) *WakeView {
	row, err := eng.Store().ActiveThreadWake(threadID)
	if err != nil || row == nil {
		return nil
	}
	v := &WakeView{
		ID:     row.ID,
		Title:  strings.TrimSpace(row.Title),
		Prompt: truncate(oneLine(row.Prompt), summaryChars(cfg)),
	}
	if !row.NextRunAt.IsZero() {
		v.NextRunAt = row.NextRunAt.UTC().Format(time.RFC3339)
	}
	if row.LastRunAt != nil && !row.LastRunAt.IsZero() {
		v.LastRunAt = row.LastRunAt.UTC().Format(time.RFC3339)
	}
	return v
}

func watchRuntimeStatus(eng *engine.Engine, threadID string, cfg config.RemoteConfig) *WatchStatus {
	st := eng.Status(threadID)
	ws := &WatchStatus{
		Running:          st.Running,
		TurnID:           st.TurnID,
		GraphReplayMode:  st.GraphReplayMode,
		AwaitingAnswer:   st.AwaitingAnswer,
		AwaitingContinue: st.AwaitingContinue,
		ContinuePauseID:  st.ContinuePauseID,
		Waiting:          st.Waiting,
	}
	if st.Waiting {
		ws.Wake = wakeView(eng, threadID, cfg)
	}
	return ws
}

func watchStatus(eng *engine.Engine, threadID string, cfg config.RemoteConfig) *WatchStatus {
	ws := watchRuntimeStatus(eng, threadID, cfg)
	if rows, snapshot, err := eng.ReadFollowupSnapshot(threadID); err == nil {
		ws.Followups = followupViews(rows)
		ws.FollowupSnapshot = &snapshot
	}
	return ws
}

func fail(id, path, sessionID, code, msg string) Response {
	return Response{
		V: ProtocolV, ID: id, Path: path, SessionID: sessionID,
		Error: msg, Code: code,
	}
}

func okBase(id, path, sessionID string) Response {
	return Response{V: ProtocolV, ID: id, OK: true, Path: path, SessionID: sessionID}
}

func encodeCursor(id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(id))
}

func fmtErr(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprint(err)
}
