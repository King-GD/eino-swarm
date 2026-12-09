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

func (w *graphWriter) selectItemEvidence(citations []graph.Citation) ([]graph.Citation, error) {
	if !w.strictEvidence {
		return citations, nil
	}
	if len(citations) == 0 || len(citations) > graph.MaxOwnToolCalls {
		if w.caller.ToolEvidenceOnly {
			return nil, fmt.Errorf(`%w: supply 1 to %d exact citations for this item. Copy an offered ID into citations: [{"passage":"..."}], or omit this item until it has evidence`, graph.ErrInvalid, graph.MaxOwnToolCalls)
		}
		return nil, fmt.Errorf("%w: supply 1 to %d exact citations for this item", graph.ErrInvalid, graph.MaxOwnToolCalls)
	}
	w.evidence = nil
	w.settlementSource = false
	if w.citationCache == nil {
		w.citationCache = map[int64]verifiedGraphSource{}
	}
	// Directory witnesses consume these exact resolved citations as well as
	// the stored spans. Keep the caller's batch unchanged for its receipt.
	resolved := make([]graph.Citation, 0, len(citations))
	for _, citation := range citations {
		ref, passage := citation.SourceRef, citation.Passage
		if w.caller.ToolEvidenceOnly {
			embedded, legacy, err := graph.ToolPassageReference(passage)
			if err != nil {
				return nil, err
			}
			if embedded != 0 {
				if ref != 0 && ref != embedded {
					return nil, fmt.Errorf("%w: the passage and source_ref identify different results", graph.ErrInvalid)
				}
				ref, passage = embedded, legacy
			}
		}
		useWholePassage := w.caller.ToolEvidenceOnly && citation.Quote == "" && citation.Passage != ""
		if !useWholePassage && (len(citation.Quote) > graph.MaxCitationQuote || strings.TrimSpace(citation.Quote) == "" || !utf8.ValidString(citation.Quote)) {
			return nil, fmt.Errorf("%w: supply an offered passage or a nonempty exact UTF-8 quote of at most %d bytes", graph.ErrInvalid, graph.MaxCitationQuote)
		}
		source, ok := w.citationCache[ref]
		if !ok {
			var err error
			source, err = w.verifyCitationSource(ref)
			if err != nil {
				return nil, err
			}
			w.citationCache[ref] = source
		}
		windowText, windowStart := source.window.Text, source.window.Start
		if passage != "" {
			if source.passages == nil {
				source.passages = GraphCitationPassages(source.window, ref)
				w.citationCache[ref] = source
			}
			match := slices.IndexFunc(source.passages, func(p GraphCitationPassage) bool { return p.ID == passage })
			if match < 0 {
				return nil, fmt.Errorf("%w: the passage was not offered for this citation source", graph.ErrInvalid)
			}
			selected := source.passages[match]
			windowText, windowStart = selected.Text, selected.Start
		}
		quote, evidenceText, start := citation.Quote, citation.Quote, 0
		if useWholePassage {
			quote, evidenceText = windowText, windowText
		} else {
			start = strings.Index(windowText, quote)
			if start < 0 && w.caller.ToolEvidenceOnly && passage == "" {
				start, quote = graphEncodedQuoteSpan(windowText, quote)
			}
			if start < 0 || strings.Contains(windowText[start+1:], quote) {
				if w.caller.ToolEvidenceOnly {
					return nil, fmt.Errorf(`%w: a quote must occur exactly once in source ref %d's selected window. Call read_graph with {"sources":true,"source_ref":%d} and cite only the offered passage ID if it supports this item`, graph.ErrInvalid, ref, ref)
				}
				return nil, fmt.Errorf("%w: a quote must occur exactly once in source ref %d's selected window", graph.ErrInvalid, ref)
			}
		}
		start += windowStart
		w.evidence = append(w.evidence, graph.Evidence{
			ThreadID: source.window.ThreadID, TurnID: source.window.TurnID, Seq: source.window.Seq,
			Span: &graph.EvidenceSpan{Start: start, End: start + len(quote), SHA256: graphTextSHA(quote), EventSHA256: source.digest},
		})
		w.settlementSource = w.settlementSource || (source.settlement && substantiveGraphResult(evidenceText))
		resolved = append(resolved, graph.Citation{SourceRef: ref, Quote: quote, Passage: passage})
	}
	w.evidence = unionEvidence(nil, w.evidence)
	return resolved, nil
}

// A model may copy the decoded contents of a JSON result field. Recover
// only its exact encoded bytes, inside one top-level string value.
func graphEncodedQuoteSpan(text, quote string) (int, string) {
	raw, _ := json.Marshal(quote)
	encoded := string(raw[1 : len(raw)-1])
	if encoded == quote || len(encoded) > graph.MaxCitationQuote {
		return -1, quote
	}
	start := strings.Index(text, encoded)
	if start < 0 || strings.Contains(text[start+1:], encoded) {
		return -1, quote
	}
	inString := false
	valid := graphJSONCitationPassages(text, func(_ string, offset int, value string) {
		relative := start - offset
		// A valid string prefix proves the match starts at a character
		// boundary, including when the previous character was escaped.
		if value[0] == '"' && relative > 0 && relative+len(encoded) < len(value) &&
			json.Valid([]byte(value[:relative]+`"`)) {
			inString = true
		}
	})
	if !valid || !inString {
		return -1, quote
	}
	return start, encoded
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
		if event.Kind == "builtin_tool" {
			if _, body, ok := graphBuiltinCitationBody(event); ok {
				window.Text = body
			} else {
				return verified, fmt.Errorf("%w: source_refs must be distinct eligible completed results. %s", graph.ErrInvalid, graphSourceSelection)
			}
		}
	}
	// Semantic windows keep offsets into the original event. Ordinary hosted
	// citations digest the extracted result body that markGraphEvidence reloads.
	verified.digest = graphTextSHA(event.Text)
	if !semantic && event.Kind == "builtin_tool" {
		verified.digest = graphTextSHA(window.Text)
	}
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
	if event.Kind == "builtin_tool" && event.Err == "" {
		if _, body, ok := graphBuiltinCitationBody(event); ok && !graphResultCannotSettle(body) {
			verified.settlement = !semantic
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
