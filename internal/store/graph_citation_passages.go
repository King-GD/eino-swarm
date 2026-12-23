package store

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

const (
	graphPassageBytes      = 320
	graphPassageLegacy     = 6
	graphPassageLimit      = 12
	graphPassageTextBudget = graphPassageBytes * graphPassageLegacy
)

// GraphCitationPassage is an optional selector for a quote that would
// otherwise be ambiguous within its offered source.
type GraphCitationPassage struct {
	ID    string `json:"passage"`
	Text  string `json:"text"`
	Label string `json:"label,omitempty"`
	Start int    `json:"-"`
}

// GraphSourcePassages reveals bounded excerpts only for the explicitly
// selected result that the ordinary caller is allowed to cite.
func (s *Store) GraphSourcePassages(ctx context.Context, caller GraphCaller, ref int64) ([]GraphCitationPassage, error) {
	if ref <= 0 {
		return nil, fmt.Errorf("%w: source_ref must be a positive receipt reference", graph.ErrInvalid)
	}
	caller.ToolEvidenceOnly = true
	var passages []GraphCitationPassage
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		w := graphWriter{tx: tx, ownerID: caller.ThreadID, caller: caller}
		source, err := w.verifyCitationSource(ref)
		if err != nil {
			return err
		}
		passages = graphToolCitationPassages(source.window, ref)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return passages, nil
}

func graphToolCitationPassages(source GraphCitationSource, ref int64) []GraphCitationPassage {
	passages := GraphCitationPassages(source, ref)
	for i := range passages {
		passages[i].ID = fmt.Sprintf("%d:%s", ref, passages[i].ID)
	}
	return passages
}

// GraphCitationPassages deterministically offers separate text windows for
// plain sentences and text-bearing JSON fields of one source. The write path
// recreates the same choices after it verifies the event and receipt scope.
func GraphCitationPassages(source GraphCitationSource, sourceRef int64) []GraphCitationPassage {
	if source.ThreadID == "" || source.TurnID == "" || source.Seq <= 0 || source.Start < 0 || sourceRef == 0 || !utf8.ValidString(source.Text) {
		return nil
	}
	sourceKey := fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%d\x00%s", source.ThreadID, source.TurnID, source.Seq, sourceRef, source.Start, graphTextSHA(source.Text))
	var out []GraphCitationPassage
	add := func(label string, start int, text string) {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			return
		}
		start += strings.Index(text, trimmed)
		for len(trimmed) > 0 {
			end := min(len(trimmed), graphPassageBytes)
			for end < len(trimmed) && !utf8.RuneStart(trimmed[end]) {
				end--
			}
			digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d", sourceKey, start, start+end)))
			passage := GraphCitationPassage{
				ID: "p_" + base64.RawURLEncoding.EncodeToString(digest[:12]), Text: trimmed[:end], Label: label, Start: source.Start + start,
			}
			if len(out) == graphPassageLimit {
				out[len(out)-1] = passage // Leave a recent choice for long results.
			} else {
				out = append(out, passage)
			}
			start, trimmed = start+end, trimmed[end:]
		}
	}
	if !graphJSONCitationPassages(source.Text, add) || len(out) == 0 {
		out = nil
		start := 0
		for end, ch := range source.Text {
			next := end + utf8.RuneLen(ch)
			if ch == '\n' || strings.ContainsRune("。！？", ch) ||
				(strings.ContainsRune(".?!", ch) && next < len(source.Text) && graphCitationWhitespace(source.Text[next:])) {
				add("", start, source.Text[start:next])
				start = next
			}
		}
		add("", start, source.Text[start:])
	}
	return budgetGraphPassages(out)
}

// Keep the first choices and the last choice that previous versions offered.
// Add intervening short passages when they fit the existing text budget.
func budgetGraphPassages(passages []GraphCitationPassage) []GraphCitationPassage {
	if len(passages) <= graphPassageLegacy {
		return passages
	}
	last := passages[len(passages)-1]
	left := graphPassageTextBudget - len(last.Text)
	for _, passage := range passages[:graphPassageLegacy-1] {
		left -= len(passage.Text)
	}
	out := passages[:graphPassageLegacy-1]
	for _, passage := range passages[graphPassageLegacy-1 : len(passages)-1] {
		if n := len(passage.Text); n <= left {
			out = append(out, passage)
			left -= n
		}
	}
	return append(out, last)
}

func graphCitationWhitespace(text string) bool {
	next, _ := utf8.DecodeRuneInString(text)
	return unicode.IsSpace(next)
}

// JSON strings stay escaped exactly as they appeared in the stored result.
// The field label identifies which occurrence the writer selected.
func graphJSONCitationPassages(text string, add func(string, int, string)) bool {
	if !strings.HasPrefix(strings.TrimSpace(text), "{") {
		return false
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	if _, err := decoder.Token(); err != nil {
		return false
	}
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return false
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return false
		}
		if len(raw) < 3 || !strings.ContainsRune(`"[{`, rune(raw[0])) {
			continue
		}
		label, _ := name.(string)
		if len(label) > 80 {
			label = ""
		}
		add(label, int(decoder.InputOffset())-len(raw), string(raw))
	}
	if _, err := decoder.Token(); err != nil {
		return false
	}
	return decoder.Decode(new(json.RawMessage)) == io.EOF
}

const maxGraphPassageBodyBytes = 32 * 1024

// Spend the former four-result allowance in request order (newest first).
// A short result leaves room for earlier evidence. Never truncate or remap a
// selector, and never expand providers' out-of-scope or unpaired results.
func offerGraphModelPassages(sources []GraphEvidenceSource, calls []string, body func(string) string) {
	const priorResults = 4
	bytesLeft, choicesLeft := priorResults*graphPassageTextBudget, priorResults*graphPassageLimit
	scanLeft := priorResults * maxGraphPassageBodyBytes
	byCall := make(map[string]*GraphEvidenceSource, len(sources))
	for i := range sources {
		if id := sources[i].ToolCallID; id != "" {
			byCall[id] = &sources[i]
		}
	}
	for _, id := range calls {
		source := byCall[id]
		if source == nil {
			continue
		}
		delete(byCall, id)
		if bytesLeft == 0 || choicesLeft == 0 {
			break
		}
		text := body(id)
		if text == "" || len(text) > scanLeft {
			continue
		}
		scanLeft -= len(text)
		window := GraphCitationSource{ThreadID: source.evidence.ThreadID, TurnID: source.evidence.TurnID, Seq: source.Ref, Text: text}
		for _, part := range graphToolCitationPassages(window, source.Ref) {
			if choicesLeft == 0 || len(part.Text) > bytesLeft {
				break
			}
			source.Passages = append(source.Passages, part)
			bytesLeft -= len(part.Text)
			choicesLeft--
		}
	}
}
