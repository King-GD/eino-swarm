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

// GraphCitationError offers the same bounded choices as a scoped source read.
// Only the calling model receives the excerpts. Error strings and logs must
// not include evidence text.
type GraphCitationError struct {
	SourceRef int64
	Passages  []GraphCitationPassage `json:"-"`
	AlsoCheck []GraphCitationIssue   `json:"-"`
	index     int
	reason    string
	cause     error
}

func (e *GraphCitationError) Error() string { return e.cause.Error() }
func (e *GraphCitationError) Unwrap() error { return e.cause }

func (w *graphWriter) citationRefusal(index int, ref int64, source verifiedGraphSource, reason string) error {
	if !w.caller.ToolEvidenceOnly {
		return fmt.Errorf("%w: %s", graph.ErrInvalid, reason)
	}
	return &GraphCitationError{
		SourceRef: ref, index: index, reason: reason,
		Passages: graphToolCitationPassages(source.window, ref),
		cause: fmt.Errorf(`%w: citations[%d]: %s. Choose a supporting passage from this result or read_graph({"sources":true,"source_ref":%d}). Copy only its passage ID into the citation. Omit an unsupported item`,
			graph.ErrInvalid, index, reason, ref),
	}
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
	for i, citation := range citations {
		ref, passage := citation.SourceRef, citation.Passage
		if w.caller.ToolEvidenceOnly {
			embedded, legacy, err := graph.ToolPassageReference(passage)
			if err != nil {
				return nil, fmt.Errorf("citations[%d]: %w", i, err)
			}
			if embedded != 0 {
				if ref != 0 && ref != embedded {
					return nil, fmt.Errorf("%w: citations[%d]: the passage and source_ref identify different results", graph.ErrInvalid, i)
				}
				ref, passage = embedded, legacy
			}
		}
		source, ok := w.citationCache[ref]
		if !ok {
			var err error
			source, err = w.verifyCitationSource(ref)
			if err != nil {
				return nil, fmt.Errorf("citations[%d]: %w", i, err)
			}
			w.citationCache[ref] = source
		}
		useWholePassage := w.caller.ToolEvidenceOnly && citation.Quote == "" && citation.Passage != ""
		if !useWholePassage && (len(citation.Quote) > graph.MaxCitationQuote || strings.TrimSpace(citation.Quote) == "" || !utf8.ValidString(citation.Quote)) {
			return nil, w.citationRefusal(i, ref, source, fmt.Sprintf("supply an offered passage or a nonempty exact UTF-8 quote of at most %d bytes", graph.MaxCitationQuote))
		}
		windowText, windowStart := source.window.Text, source.window.Start
		if passage != "" {
			if source.passages == nil {
				source.passages = GraphCitationPassages(source.window, ref)
				w.citationCache[ref] = source
			}
			match := slices.IndexFunc(source.passages, func(p GraphCitationPassage) bool { return p.ID == passage })
			if match < 0 {
				return nil, w.citationRefusal(i, ref, source, "the passage was not offered for this citation source")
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
				reason := fmt.Sprintf("a quote must occur exactly once in source ref %d's selected window", ref)
				if w.caller.ToolEvidenceOnly {
					if start < 0 {
						reason += " (exact text not found)"
					} else {
						reason += " (text occurs more than once)"
					}
				}
				return nil, w.citationRefusal(i, ref, source, reason)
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
	return substantiveGraphResult(text) && !unfinishedToolStatus(text) && !ToolResultCannotSettle(text)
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
	return !unfinishedToolStatus(text)
}

// SubstantiveSessionMemoryText reports whether assembled hosted analysis text
// is worth keeping in a conversation briefing.
func SubstantiveSessionMemoryText(text string) bool {
	return substantiveGraphText(text)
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
			if w.caller.ToolEvidenceOnly && errors.Is(err, graph.ErrInvalid) {
				return verified, fmt.Errorf(`%w: source ref %d is unavailable. Use read_graph({"sources":true}) to find an eligible result. Cite its offered passage or supply source_ref and an exact quote in the item's citations`, graph.ErrInvalid, ref)
			}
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
	if event.Kind == "tool_result" && event.Err == "" && !ToolResultCannotSettle(event.Text) {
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
		if _, body, ok := graphBuiltinCitationBody(event); ok && !ToolResultCannotSettle(body) {
			verified.settlement = !semantic
		}
	}
	return verified, nil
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

func (w *graphWriter) latestEvidenceSeq(prior ...[]graph.Evidence) int64 {
	var latest int64
	for _, citations := range prior {
		for _, evidence := range citations {
			if evidence.ThreadID == w.owner() {
				latest = max(latest, evidence.Seq)
			}
		}
	}
	return latest
}

func (w *graphWriter) requireNewerEvidence(prior ...[]graph.Evidence) error {
	latest := w.latestEvidenceSeq(prior...)
	if w.hasNewerEvidence(latest) {
		return nil
	}
	if w.caller.ToolEvidenceOnly && w.caller.RequireItemCitations && latest > 0 {
		return fmt.Errorf("%w: a correction needs newer evidence from this task. Cite a supporting result newer than source ref %d", graph.ErrConflict, latest)
	}
	return fmt.Errorf("%w: a correction needs newer evidence from this task", graph.ErrConflict)
}

func (w *graphWriter) hasNewerEvidence(after int64) bool {
	return slices.ContainsFunc(w.evidence, func(citation graph.Evidence) bool {
		return citation.ThreadID == w.owner() && citation.Seq > after
	})
}
