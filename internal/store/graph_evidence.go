package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

var errGraphToolPayloadEvidence = fmt.Errorf("%w: evidence cannot reference graph tool traffic; cite the original event", graph.ErrInvalid)

var errOwnToolReceiptUnavailable = fmt.Errorf("%w: own tool receipt unavailable", graph.ErrInvalid)

const graphSourceSelection = `copy the supporting ref numbers from read_graph({"sources":true}) into source_refs`

// graphEvidenceEvent verifies the citation belongs to this task.
func graphEvidenceEvent(tx *gorm.DB, caller GraphCaller, ev graph.Evidence) (turnID string, err error) {
	var event Event
	missing := fmt.Errorf("%w: evidence event is missing or outside this graph's scope", graph.ErrInvalid)
	if ev.ThreadID != caller.ThreadID {
		return "", missing
	}
	if err := tx.Select("turn_id", "work_record_payload").Take(&event, "thread_id = ? AND seq = ?", ev.ThreadID, ev.Seq).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", missing
		}
		return "", err
	}
	if event.WorkRecordPayload {
		return "", errGraphToolPayloadEvidence
	}
	if ev.TurnID != "" && ev.TurnID != event.TurnID {
		return "", fmt.Errorf("%w: evidence turn does not match its event", graph.ErrInvalid)
	}
	return event.TurnID, nil
}

// resolveGraphEvidence turns the caller's evidence claim into verified rows.
// Literal evidence is checked event by event. Source refs and legacy tool call
// IDs must resolve to this agent's own completed tool results.
func resolveGraphEvidence(tx *gorm.DB, caller GraphCaller, batch graph.Batch) ([]graph.Evidence, error) {
	if len(batch.SourceRefs) > 0 {
		return resolveGraphSourceRefs(tx, caller, batch.SourceRefs)
	}
	if caller.ToolEvidenceOnly {
		if len(batch.Evidence) > 0 {
			return nil, fmt.Errorf("%w: %s", graph.ErrInvalid, graphSourceSelection)
		}
		if len(batch.OwnToolCallIDs) > 0 {
			evidence, err := resolveOwnToolEvidence(tx, caller, batch.OwnToolCallIDs)
			if errors.Is(err, errOwnToolReceiptUnavailable) {
				return nil, fmt.Errorf("%w: %s", err, graphSourceSelection)
			}
			return evidence, err
		}
		sources, complete, err := graphEvidenceSources(tx, caller, nil)
		if err != nil {
			return nil, err
		}
		if !complete {
			return nil, fmt.Errorf("%w: %s", graph.ErrInvalid, graphSourceSelection)
		}
		if len(sources) != 1 {
			return nil, fmt.Errorf("%w: found %d recent eligible results. %s", graph.ErrInvalid, len(sources), graphSourceSelection)
		}
		return []graph.Evidence{sources[0].evidence}, nil
	}
	if batch.OwnToolCallIDs != nil {
		return resolveOwnToolEvidence(tx, caller, batch.OwnToolCallIDs)
	}
	if len(batch.Evidence) == 0 && batch.CiteOwnResults {
		return citeCallerToolResults(tx, caller)
	}
	var out []graph.Evidence
	seen := map[string]bool{}
	for _, ev := range batch.Evidence {
		if ev.URL == "" {
			turn, err := graphEvidenceEvent(tx, caller, ev)
			if err != nil {
				return nil, err
			}
			ev.TurnID = turn
		}
		if !seen[ev.Key()] {
			seen[ev.Key()] = true
			out = append(out, ev)
		}
	}
	return out, nil
}

func graphToolReceiptEvents(tx *gorm.DB, caller GraphCaller) *gorm.DB {
	query := tx.Model(&Event{}).Where("thread_id = ? AND agent_id = ? AND worker_generation = ?",
		caller.ThreadID, caller.AgentID, caller.Generation)
	if caller.ToolReceiptScope == "" {
		return query.Where("turn_id = ? AND COALESCE(tool_receipt_scope, '') = ''", caller.TurnID)
	}
	return query.Where("tool_receipt_scope <> '' AND tool_receipt_scope = ?", caller.ToolReceiptScope)
}

// A ref locates a result in the caller's scope. Local tools still need the
// validated call/result pair; cloud receipts resolve to their completed body.
func resolveGraphSourceRefs(tx *gorm.DB, caller GraphCaller, refs []int64) ([]graph.Evidence, error) {
	invalid := fmt.Errorf("%w: source_refs must be distinct eligible completed results. %s", graph.ErrInvalid, graphSourceSelection)
	if len(refs) == 0 {
		return []graph.Evidence{}, nil
	}
	if len(refs) > graph.MaxOwnToolCalls {
		return nil, invalid
	}
	seen := make(map[int64]bool, len(refs))
	for _, ref := range refs {
		if ref <= 0 || seen[ref] {
			return nil, invalid
		}
		seen[ref] = true
	}
	var events []Event
	if err := graphToolReceiptEvents(tx, caller).
		Where("seq IN ? AND work_record_payload = ? AND kind IN ?", refs, false, []string{"tool_result", "builtin_tool"}).
		Find(&events).Error; err != nil {
		return nil, fmt.Errorf("resolve graph source refs: %w", err)
	}
	if len(events) != len(refs) {
		return nil, invalid
	}
	bySeq := make(map[int64]Event, len(events))
	for _, event := range events {
		bySeq[event.Seq] = event
	}
	out := make([]graph.Evidence, 0, len(refs))
	var toolIDs []string
	toolSlots := make([]int, 0, len(refs))
	for i, ref := range refs {
		event := bySeq[ref]
		switch event.Kind {
		case "tool_result":
			if event.ToolCallID == "" {
				return nil, invalid
			}
			toolSlots = append(toolSlots, i)
			toolIDs = append(toolIDs, event.ToolCallID)
			out = append(out, graph.Evidence{})
		case "builtin_tool":
			if _, _, ok := graphBuiltinCitationBody(event); !ok {
				return nil, invalid
			}
			out = append(out, graph.Evidence{ThreadID: caller.ThreadID, TurnID: event.TurnID, Seq: event.Seq})
		default:
			return nil, invalid
		}
	}
	if len(toolIDs) > 0 {
		evidence, err := resolveOwnToolEvidence(tx, caller, toolIDs)
		if errors.Is(err, errOwnToolReceiptUnavailable) {
			return nil, invalid
		}
		if err != nil {
			return nil, err
		}
		if len(evidence) != len(toolIDs) {
			return nil, invalid
		}
		for i, slot := range toolSlots {
			out[slot] = evidence[i]
		}
	}
	return out, nil
}

// resolveOwnToolEvidence finds the completed tool results of the calling
// agent's own named calls. The host never trusts a model-authored sequence
// number for these: the call ids are looked up in the durable events.
func resolveOwnToolEvidence(tx *gorm.DB, caller GraphCaller, ids []string) ([]graph.Evidence, error) {
	if len(ids) == 0 {
		return []graph.Evidence{}, nil
	}
	if len(ids) > graph.MaxOwnToolCalls || strings.TrimSpace(caller.CurrentToolCallID) == "" {
		return nil, errOwnToolReceiptUnavailable
	}
	type toolPair struct {
		call, result int64
		resultTurnID string
		payload      bool
	}
	pairs := make(map[string]toolPair, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || id == caller.CurrentToolCallID {
			return nil, errOwnToolReceiptUnavailable
		}
		if _, dup := pairs[id]; dup {
			return nil, errOwnToolReceiptUnavailable
		}
		pairs[id] = toolPair{}
	}
	var events []struct {
		ToolCallID        string
		Kind              string
		Seq               int64
		TurnID            string
		WorkRecordPayload bool
	}
	query := graphToolReceiptEvents(tx, caller).Select("tool_call_id", "kind", "seq", "turn_id", "work_record_payload").
		Where("kind IN ? AND tool_call_id IN ?", []string{"tool_call", "tool_result"}, ids)
	// One extra row so duplicates cannot hide behind the limit.
	if err := query.Limit(2*len(ids) + 1).Find(&events).Error; err != nil {
		return nil, fmt.Errorf("resolve own tool evidence: %w", err)
	}
	if len(events) != 2*len(ids) {
		return nil, errOwnToolReceiptUnavailable
	}
	for _, ev := range events {
		pair := pairs[ev.ToolCallID]
		seq := &pair.result
		if ev.Kind == "tool_call" {
			seq = &pair.call
		} else {
			pair.resultTurnID, pair.payload = ev.TurnID, ev.WorkRecordPayload
		}
		if *seq != 0 || ev.Seq <= 0 || ev.TurnID == "" {
			return nil, errOwnToolReceiptUnavailable
		}
		*seq = ev.Seq
		pairs[ev.ToolCallID] = pair
	}
	out := make([]graph.Evidence, 0, len(ids))
	for _, id := range ids {
		pair := pairs[id]
		if pair.call == 0 || pair.result <= pair.call {
			return nil, errOwnToolReceiptUnavailable
		}
		if pair.payload {
			return nil, errGraphToolPayloadEvidence
		}
		out = append(out, graph.Evidence{ThreadID: caller.ThreadID, TurnID: pair.resultTurnID, Seq: pair.result})
	}
	return out, nil
}

// citeCallerToolResults cites the caller's own completed tool results in this
// turn, newest first, skipping graph-tool traffic and the call in progress.
// An empty list is not an error: a settled claim with nothing to cite is
// still refused by the settlement check.
func citeCallerToolResults(tx *gorm.DB, caller GraphCaller) ([]graph.Evidence, error) {
	sources, _, err := graphEvidenceSources(tx, caller, nil)
	if err != nil {
		return nil, err
	}
	out := make([]graph.Evidence, 0, len(sources))
	for _, source := range sources {
		out = append(out, source.evidence)
	}
	return out, nil
}

// GraphEvidenceSource identifies a completed tool result without exposing its payload.
type GraphEvidenceSource struct {
	Ref     int64  `json:"ref"`
	Tool    string `json:"tool,omitempty"`
	CallSeq int64  `json:"call_seq"`
	// ToolCallID matches the original tool message in a model request.
	ToolCallID string `json:"-"`
	// Passages are prepared only for the requested tool results in a model input.
	Passages []GraphCitationPassage `json:"-"`

	evidence graph.Evidence
}

// GraphEvidenceSources lists recent receipts the current graph caller can cite.
func (s *Store) GraphEvidenceSources(ctx context.Context, caller GraphCaller) ([]GraphEvidenceSource, error) {
	sources, _, err := graphEvidenceSources(s.db.WithContext(ctx), caller, nil)
	return sources, err
}

// GraphModelEvidenceSources also reports whether a call whose result is in the
// input is still awaiting a durable receipt.
func (s *Store) GraphModelEvidenceSources(ctx context.Context, caller GraphCaller, visible func(string) bool, passageCalls ...string) ([]GraphEvidenceSource, bool, error) {
	pending := false
	sources, _, err := graphEvidenceSources(s.db.WithContext(ctx), caller, func(id string) {
		pending = pending || visible(id)
	}, passageCalls...)
	return sources, pending, err
}

func graphEvidenceSources(tx *gorm.DB, caller GraphCaller, observePending func(string), passageCalls ...string) ([]GraphEvidenceSource, bool, error) {
	type row struct {
		ToolCallID        string
		Kind              string
		Seq               int64
		TurnID            string
		WorkRecordPayload bool
		CallHead          string
		PassageBody       string
	}
	var events []row
	const columns = "tool_call_id, kind, seq, turn_id, work_record_payload, CASE WHEN kind = 'tool_call' THEN substr(text, 1, 128) ELSE '' END AS call_head"
	query := graphToolReceiptEvents(tx, caller).
		Where("kind IN ? AND tool_call_id <> ''", []string{"tool_call", "tool_result"})
	if len(passageCalls) > 0 {
		const maxPassageBodyBytes = 32 * 1024
		query = query.Select(columns+", CASE WHEN kind = 'tool_result' AND work_record_payload = 0 AND tool_call_id IN ? AND length(CAST(text AS BLOB)) <= ? THEN text ELSE '' END AS passage_body", passageCalls, maxPassageBodyBytes)
	} else {
		query = query.Select(columns)
	}
	if caller.CurrentToolCallID != "" {
		query = query.Where("tool_call_id <> ?", caller.CurrentToolCallID)
	}
	const eventLimit = 200
	if err := query.Order("seq DESC").Limit(eventLimit + 1).Find(&events).Error; err != nil {
		return nil, false, fmt.Errorf("cite own tool results: %w", err)
	}
	complete := len(events) <= eventLimit
	if !complete {
		events = events[:eventLimit]
	}
	type pair struct {
		call, result int64
		turn         string
		tool         string
		callPayload  bool
		payload      bool
		bad          bool
		passageBody  string
	}
	pairs := map[string]*pair{}
	order := make([]string, 0, len(events))
	for _, ev := range events {
		p := pairs[ev.ToolCallID]
		if p == nil {
			p = &pair{}
			pairs[ev.ToolCallID] = p
			order = append(order, ev.ToolCallID)
		}
		if ev.Seq <= 0 || ev.TurnID == "" {
			p.bad = true
			continue
		}
		if ev.Kind == "tool_call" {
			if p.call != 0 {
				p.bad = true
				continue
			}
			p.call, p.callPayload = ev.Seq, ev.WorkRecordPayload
			if name, _, ok := strings.Cut(ev.CallHead, "("); ok {
				p.tool = name
			}
		} else {
			if p.result != 0 {
				p.bad = true
				continue
			}
			p.result, p.turn, p.payload = ev.Seq, ev.TurnID, ev.WorkRecordPayload
			p.passageBody = ev.PassageBody
		}
	}
	out := make([]GraphEvidenceSource, 0, graph.MaxOwnToolCalls)
	for _, id := range order {
		p := pairs[id]
		if observePending != nil && !p.bad && p.call > 0 && p.result == 0 && !p.callPayload {
			observePending(id)
		}
		if p.bad || p.call == 0 || p.result <= p.call || p.payload {
			continue
		}
		source := GraphEvidenceSource{
			Ref: p.result, Tool: p.tool, CallSeq: p.call, ToolCallID: id,
			evidence: graph.Evidence{ThreadID: caller.ThreadID, TurnID: p.turn, Seq: p.result},
		}
		if p.passageBody != "" {
			source.Passages = graphToolCitationPassages(GraphCitationSource{ThreadID: caller.ThreadID, TurnID: p.turn, Seq: p.result, Text: p.passageBody}, p.result)
		}
		out = append(out, source)
		if len(out) == graph.MaxOwnToolCalls {
			break
		}
	}
	builtin, err := graphBuiltinEvidenceSources(tx, caller)
	if err != nil {
		return nil, false, err
	}
	out = mergeGraphEvidenceSources(out, builtin)
	return out, complete, nil
}

func graphBuiltinEvidenceSources(tx *gorm.DB, caller GraphCaller) ([]GraphEvidenceSource, error) {
	var events []Event
	const eventLimit = 200
	if err := graphToolReceiptEvents(tx, caller).
		Where("kind = ? AND work_record_payload = ?", "builtin_tool", false).
		Order("seq DESC").Limit(eventLimit).Find(&events).Error; err != nil {
		return nil, fmt.Errorf("cite cloud tool results: %w", err)
	}
	type pair struct {
		call, result int64
		turn, tool   string
		body         string
		bad          bool
	}
	pairs := map[string]*pair{}
	order := make([]string, 0, len(events))
	for _, event := range events {
		info, ok := graphBuiltinCitationInfo(event)
		if !ok {
			continue
		}
		p := pairs[info.Key]
		if p == nil {
			p = &pair{}
			pairs[info.Key] = p
			order = append(order, info.Key)
		}
		if info.Result {
			if p.result != 0 || event.Seq <= 0 || info.Body == "" {
				p.bad = true
				continue
			}
			p.result, p.turn, p.tool, p.body = event.Seq, event.TurnID, info.Tool, info.Body
			if p.call == 0 {
				p.call = event.Seq
			}
			continue
		}
		if info.Call {
			if p.call != 0 && p.call != event.Seq {
				// Prefer the earliest lifecycle marker as call_seq.
				if event.Seq < p.call {
					p.call = event.Seq
				}
				continue
			}
			if p.call == 0 {
				p.call = event.Seq
			}
			if p.tool == "" {
				p.tool = info.Tool
			}
		}
	}
	out := make([]GraphEvidenceSource, 0, graph.MaxOwnToolCalls)
	for _, key := range order {
		p := pairs[key]
		if p.bad || p.result == 0 || p.call == 0 || p.result < p.call || p.body == "" {
			continue
		}
		out = append(out, GraphEvidenceSource{
			Ref: p.result, Tool: p.tool, CallSeq: p.call,
			evidence: graph.Evidence{ThreadID: caller.ThreadID, TurnID: p.turn, Seq: p.result},
		})
		if len(out) == graph.MaxOwnToolCalls {
			break
		}
	}
	return out, nil
}

func mergeGraphEvidenceSources(local, builtin []GraphEvidenceSource) []GraphEvidenceSource {
	if len(builtin) == 0 {
		return local
	}
	if len(local) == 0 {
		if len(builtin) > graph.MaxOwnToolCalls {
			return builtin[:graph.MaxOwnToolCalls]
		}
		return builtin
	}
	out := make([]GraphEvidenceSource, 0, len(local)+len(builtin))
	i, j := 0, 0
	for len(out) < graph.MaxOwnToolCalls && (i < len(local) || j < len(builtin)) {
		switch {
		case i >= len(local):
			out = append(out, builtin[j])
			j++
		case j >= len(builtin):
			out = append(out, local[i])
			i++
		case local[i].Ref >= builtin[j].Ref:
			out = append(out, local[i])
			i++
		default:
			out = append(out, builtin[j])
			j++
		}
	}
	return out
}

// unionEvidence appends new receipts, keeping the newest MaxEvidence entries.
// A different turn at a reused event sequence is a distinct receipt.
func unionEvidence(current, additions []graph.Evidence) []graph.Evidence {
	type identity struct{ locator, turnID string }
	key := func(ev graph.Evidence) identity {
		k := identity{locator: ev.Key()}
		if ev.URL == "" {
			k.turnID = ev.TurnID
		}
		return k
	}
	seen := make(map[identity]bool, len(current))
	out := append([]graph.Evidence(nil), current...)
	for _, ev := range current {
		seen[key(ev)] = true
	}
	for _, ev := range additions {
		k := key(ev)
		if !seen[k] {
			seen[k] = true
			out = append(out, ev)
		}
	}
	if len(out) > graph.MaxEvidence {
		out = out[len(out)-graph.MaxEvidence:]
	}
	return out
}
