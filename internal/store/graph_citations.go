package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// GraphCitationSource is the exact original-event window offered by a host
// to semantic replay. Start is a UTF-8 byte offset. The model only selects
// its handle and literal text, never the owner, offsets or receipt scope.
type GraphCitationSource struct {
	ThreadID string
	TurnID   string
	Seq      int64
	Start    int
	Text     string
}

type verifiedGraphSource struct {
	window     GraphCitationSource
	digest     string
	settlement bool
	passages   []GraphCitationPassage
}

func graphTextSHA(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func sameGraphEvidence(a, b []graph.Evidence) bool {
	return slices.EqualFunc(a, b, func(a, b graph.Evidence) bool {
		if (a.Span == nil) != (b.Span == nil) || (a.Span != nil && *a.Span != *b.Span) {
			return false
		}
		a.Span, b.Span = nil, nil
		return a == b
	})
}

func (w *graphWriter) selectItemEvidence(citations []graph.Citation) error {
	if !w.strictEvidence {
		return nil
	}
	if len(citations) == 0 || len(citations) > graph.MaxOwnToolCalls {
		return fmt.Errorf("%w: supply 1 to %d exact citations for this item", graph.ErrInvalid, graph.MaxOwnToolCalls)
	}
	w.evidence = nil
	w.settlementSource = false
	if w.citationCache == nil {
		w.citationCache = map[int64]verifiedGraphSource{}
	}
	for _, citation := range citations {
		if len(citation.Quote) > graph.MaxCitationQuote || strings.TrimSpace(citation.Quote) == "" || !utf8.ValidString(citation.Quote) {
			return fmt.Errorf("%w: a citation needs one nonempty UTF-8 quote of at most %d bytes", graph.ErrInvalid, graph.MaxCitationQuote)
		}
		source, ok := w.citationCache[citation.SourceRef]
		if !ok {
			var err error
			source, err = w.verifyCitationSource(citation.SourceRef)
			if err != nil {
				return err
			}
			w.citationCache[citation.SourceRef] = source
		}
		windowText, windowStart := source.window.Text, source.window.Start
		if citation.Passage != "" {
			if source.passages == nil {
				source.passages = GraphCitationPassages(source.window, citation.SourceRef)
				w.citationCache[citation.SourceRef] = source
			}
			match := slices.IndexFunc(source.passages, func(p GraphCitationPassage) bool { return p.ID == citation.Passage })
			if match < 0 {
				return fmt.Errorf("%w: the passage was not offered for this citation source", graph.ErrInvalid)
			}
			selected := source.passages[match]
			windowText, windowStart = selected.Text, selected.Start
		}
		start := strings.Index(windowText, citation.Quote)
		if start < 0 || strings.Contains(windowText[start+1:], citation.Quote) {
			return fmt.Errorf("%w: a quote must occur exactly once in source ref %d's selected window; read_graph with sources=true and source_ref=%d offers passages for selecting a unique exact quote", graph.ErrInvalid, citation.SourceRef, citation.SourceRef)
		}
		start += windowStart
		w.evidence = append(w.evidence, graph.Evidence{
			ThreadID: source.window.ThreadID, TurnID: source.window.TurnID, Seq: source.window.Seq,
			Span: &graph.EvidenceSpan{Start: start, End: start + len(citation.Quote), SHA256: graphTextSHA(citation.Quote), EventSHA256: source.digest},
		})
		w.settlementSource = w.settlementSource || (source.settlement && substantiveGraphResult(citation.Quote))
	}
	w.evidence = unionEvidence(nil, w.evidence)
	return nil
}

// GraphSemanticHumanEvidenceKind identifies direct human inputs offered in the
// semantic timeline, independently of tool results and assistant recaps.
func GraphSemanticHumanEvidenceKind(kind string) bool {
	return kind == "user_message" || kind == "steer" || kind == "ask_user_answer"
}

// GraphSemanticSubstantiveToolText reports whether a complete result or quoted
// value avoids known failure receipts and bare acknowledgements.
func GraphSemanticSubstantiveToolText(text string) bool {
	return substantiveGraphResult(text) && !graphResultStatusCannotSettle(text) && !graphResultCannotSettle(text)
}

// Bare acknowledgements describe the call, including when a tool wraps them
// in JSON or the cited excerpt quotes only one of the result fields.
func substantiveGraphResult(quote string) bool {
	text := strings.TrimSpace(quote)
	if strings.HasPrefix(text, `"`) {
		var value string
		if json.Unmarshal([]byte(text), &value) == nil {
			return substantiveGraphText(value)
		}
		text = "{" + text + "}"
	}
	if strings.HasPrefix(text, "{") {
		var fields map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &fields) == nil {
			for name, raw := range fields {
				switch name {
				case "ok", "success", "status", "exit_code", "exit_status", "done", "completed", "failed", "isError", "error":
					continue
				case "stdout", "stderr", "message", "text", "output", "result":
					var value string
					if json.Unmarshal(raw, &value) == nil && !substantiveGraphText(value) {
						continue
					}
				}
				return true
			}
			return false
		}
	}
	return substantiveGraphText(quote)
}

func substantiveGraphText(text string) bool {
	text = strings.ToLower(strings.Trim(strings.TrimSpace(text), ".!。！"))
	switch text {
	case "", "ok", "success", "done", "completed", "passed", "exit code 0", "exit status 0", "成功", "完成", "已完成":
		return false
	}
	return !graphResultStatusCannotSettle(text)
}

func (w *graphWriter) verifyCitationSource(ref int64) (verifiedGraphSource, error) {
	var verified verifiedGraphSource
	var event Event
	semantic := w.caller.CitationSources != nil && !w.caller.ToolEvidenceOnly
	if semantic {
		window, ok := w.caller.CitationSources[ref]
		if !ok || window.ThreadID != w.owner() || window.TurnID == "" || window.Seq <= 0 {
			return verified, fmt.Errorf("%w: citation was not offered for this task", graph.ErrInvalid)
		}
		verified.window = window
	} else {
		resolved, err := resolveGraphSourceRefs(w.tx, w.caller, []int64{ref})
		if err != nil {
			return verified, err
		}
		source := resolved[0]
		verified.window = GraphCitationSource{ThreadID: source.ThreadID, TurnID: source.TurnID, Seq: source.Seq}
	}
	window := &verified.window
	if err := w.tx.Take(&event, "thread_id = ? AND turn_id = ? AND seq = ?", window.ThreadID, window.TurnID, window.Seq).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return verified, fmt.Errorf("%w: citation event is no longer available", graph.ErrInvalid)
		}
		return verified, err
	}
	if event.WorkRecordPayload {
		return verified, errGraphToolPayloadEvidence
	}
	if semantic {
		if err := w.verifyCitationTurn(event.TurnID); err != nil {
			return verified, err
		}
		if window.Start < 0 || window.Start > len(event.Text) || len(window.Text) > len(event.Text)-window.Start ||
			event.Text[window.Start:window.Start+len(window.Text)] != window.Text || !utf8.ValidString(window.Text) {
			return verified, fmt.Errorf("%w: the original evidence window changed", graph.ErrConflict)
		}
	} else {
		window.Text = event.Text
	}
	verified.digest = graphTextSHA(event.Text)
	if semantic && w.caller.SemanticSettlementTurnID != "" {
		if event.TurnID != w.caller.SemanticSettlementTurnID {
			return verified, nil
		}
		if event.Err == "" && GraphSemanticHumanEvidenceKind(event.Kind) {
			verified.settlement = true
			return verified, nil
		}
	}
	if event.Kind == "tool_result" && event.Err == "" && !graphResultCannotSettle(event.Text) {
		verified.settlement = !semantic
		if semantic && event.ToolCallID != "" {
			// Match the actual call/result scope, even when the evidence was
			// obtained by history replay rather than the ordinary tool menu.
			caller := GraphCaller{ThreadID: event.ThreadID, TurnID: event.TurnID, AgentID: event.AgentID,
				Generation: event.WorkerGeneration, ToolReceiptScope: event.ToolReceiptScope, CurrentToolCallID: w.caller.TurnID}
			receipt, err := resolveGraphSourceRefs(w.tx, caller, []int64{event.Seq})
			if err != nil && !errors.Is(err, graph.ErrInvalid) {
				return verified, err
			}
			verified.settlement = len(receipt) == 1 && receipt[0].TurnID == event.TurnID && receipt[0].Seq == event.Seq
		}
	}
	return verified, nil
}

// Tools can return an unfinished or failed receipt without setting Event.Err.
// Such a receipt still supports evidence of the attempt.
func graphResultCannotSettle(body string) bool {
	body = strings.TrimSpace(body)
	if strings.HasPrefix(strings.ToLower(body), "error:") {
		return true
	}
	if !strings.HasPrefix(body, "{") {
		return false
	}
	var parsed struct {
		Error    json.RawMessage `json:"error"`
		IsError  bool            `json:"isError"`
		Success  *bool           `json:"success"`
		OK       *bool           `json:"ok"`
		Status   string          `json:"status"`
		Failed   bool            `json:"failed"`
		ExitCode int             `json:"exit_code"`
	}
	if json.Unmarshal([]byte(body), &parsed) != nil {
		return false
	}
	if parsed.IsError || parsed.Failed || parsed.ExitCode != 0 || (parsed.Success != nil && !*parsed.Success) || (parsed.OK != nil && !*parsed.OK) {
		return true
	}
	if graphResultStatusCannotSettle(parsed.Status) {
		return true
	}
	switch string(parsed.Error) {
	case "", "null", `""`, "false", "0":
		return false
	default:
		return true
	}
}

func graphResultStatusCannotSettle(status string) bool {
	status = strings.ToLower(strings.TrimSpace(status))
	status = strings.ReplaceAll(strings.ReplaceAll(status, "-", "_"), " ", "_")
	switch status {
	case "error", "failed", "cancelled", "canceled", "pending", "running", "unknown", "timed_out", "stalled", "cleanup_failed",
		"in_progress", "partial", "incomplete", "started", "queued", "blocked", "aborted", "timeout":
		return true
	default:
		return false
	}
}

func (w *graphWriter) verifyCitationTurn(turnID string) error {
	var source Turn
	err := w.tx.Select("id", "status", "graph_replay").Where(`id = ? AND thread_id = ? AND seq <
		(SELECT seq FROM turns WHERE id = ? AND thread_id = ?)`, turnID, w.owner(), w.caller.TurnID, w.owner()).Take(&source).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err != nil || source.GraphReplay || (source.Status != TurnDone && source.Status != TurnError && source.Status != TurnCancelled) {
		return fmt.Errorf("%w: semantic citations require a prior terminal source turn", graph.ErrInvalid)
	}
	return nil
}

func (w *graphWriter) requireNewerEvidence(prior ...[]graph.Evidence) error {
	var latest int64
	for _, citations := range prior {
		for _, evidence := range citations {
			if evidence.ThreadID == w.owner() {
				latest = max(latest, evidence.Seq)
			}
		}
	}
	if w.hasNewerEvidence(latest) {
		return nil
	}
	return fmt.Errorf("%w: a correction needs newer evidence from this task", graph.ErrConflict)
}

func (w *graphWriter) hasNewerEvidence(after int64) bool {
	return slices.ContainsFunc(w.evidence, func(citation graph.Evidence) bool {
		return citation.ThreadID == w.owner() && citation.Seq > after
	})
}
