package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const (
	graphReviewPrimaryChoices = 3
	graphReviewPrimaryUsed    = 2
	graphReviewPrimaryFull    = 320
	graphReviewPrimaryBytes   = 6 << 10
	graphReviewMaxBytes       = 64 << 10
)

const graphSemanticPrimaryReviewPrompt = `
For a new assertion with primary_proof, prefer its current-round original evidence when it establishes the exact assertion, including both directional roles, predicate and every material qualification. One proof may establish all elements, or two may establish them together. Use only the quoted words as proof and the adjacent context to identify restrictions and contradictions. If the primary proof supports a different predicate, direction or qualification, abstain. Return the selected primary proof ids as "proof":[id] or "proof":[id,id] on the supported decision. Each proof id belongs to its own candidate. When the offered passages lack the proof, omit proof and support the original recap only if the assertion explicitly attributes the claim as a report and the recap independently proves that report. Otherwise return unsupported. Unsupported decisions omit proof. The assertion and all of its fields remain fixed.`

type graphReviewPrimaryOffer struct {
	ID int `json:"id"`
	graphReviewExcerpt
	citation graph.Citation
	roles    uint8
}

type graphReviewVerdict struct {
	supported bool
	proof     []graph.Citation
}

func (s graphSemanticSource) primaryReviewOffers(owner string, candidate graphReviewCandidate) []graphReviewPrimaryOffer {
	claim := candidate.Assertion
	if candidate.Operation != "assert" || candidate.edit || claim == nil || len(claim.Evidence) == 0 ||
		(s.Kind != "done" && s.Kind != "agent_message") {
		return nil
	}
	for _, cited := range claim.Evidence {
		if cited.Kind != "done" && cited.Kind != "agent_message" {
			return nil
		}
	}
	from, fromOK := claim.From.(graphSemanticEntity)
	to, toOK := claim.To.(graphSemanticEntity)
	if !fromOK || !toOK || from.Kind == "file" || to.Kind == "file" {
		return nil
	}
	roles := [2][]string{graphReviewIdentityTerms(from), graphReviewIdentityTerms(to)}
	if len(roles[0]) == 0 || len(roles[1]) == 0 {
		return nil
	}
	windows := s.citationSources(owner)
	seen := make(map[string]bool)
	var offers []graphReviewPrimaryOffer
	for _, evidence := range s.Evidence {
		if evidence.turnID != s.turnID || evidence.Failed || !graphReviewPrimaryEvent(evidence) {
			continue
		}
		window := windows[evidence.Seq]
		for _, passage := range graphReviewPrimaryWindows(window, evidence) {
			matched := graphReviewMatchedRoles(passage.Text, roles)
			if matched == 0 || (evidence.Kind == "tool_result" && !graphReviewUsableToolProof(passage.Text)) {
				continue
			}
			start := passage.Start - window.Start
			adjacent := reviewQuoteContext(window.Text, start, start+len(passage.Text))
			key := passage.Text + "\x00" + adjacent
			if seen[key] {
				continue
			}
			seen[key] = true
			offers = append(offers, graphReviewPrimaryOffer{
				graphReviewExcerpt: graphReviewExcerpt{Quote: passage.Text, Kind: evidence.Kind, Tool: evidence.Tool, Context: adjacent},
				citation:           graph.Citation{SourceRef: evidence.Seq, Passage: passage.ID, Quote: passage.Text}, roles: matched,
			})
		}
	}
	return graphReviewRankPrimary(offers)
}

func graphReviewPrimaryWindows(window store.GraphCitationSource, evidence graphSemanticPassage) []store.GraphCitationPassage {
	parts := store.GraphCitationPassages(window, evidence.Seq)
	if !evidence.whole || window.Start != 0 || len(window.Text) == 0 || len(window.Text) > graphReviewPrimaryFull || !utf8.ValidString(window.Text) {
		return parts
	}
	if slices.ContainsFunc(parts, func(part store.GraphCitationPassage) bool {
		return part.Text == window.Text && part.Start == window.Start
	}) {
		return parts
	}
	// An entire short result preserves cross-sentence qualifications. It is
	// already a unique exact quote within its window, so needs no selector.
	return slices.Insert(parts, 0, store.GraphCitationPassage{Text: window.Text, Start: window.Start})
}

func graphReviewPrimaryEvent(evidence graphSemanticPassage) bool {
	switch evidence.Kind {
	case "user_message", "steer", "ask_user_answer":
		return true
	case "tool_result":
		return evidence.whole && graphReviewUsableToolProof(evidence.Text)
	default:
		return false
	}
}

func graphReviewUsableToolProof(text string) bool {
	return store.GraphSemanticSubstantiveToolText(graphReviewObservedToolText(text))
}

// Recovery markers describe a missing or interrupted model/tool receipt.
// A substantive error from the actual tool may still prove a failed attempt.
func graphReviewObservedToolText(text string) string {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, `"`) {
		var literal string
		if json.Unmarshal([]byte(text), &literal) == nil {
			text = strings.TrimSpace(literal)
		}
	}
	switch text {
	case swarm.HandoffUnknownToolResult, swarm.InterruptedToolResult, resumeToolStopped, microcompactPlaceholder, context.Canceled.Error():
		return ""
	default:
		return text
	}
}

func graphReviewIdentityTerms(endpoint graphSemanticEntity) []string {
	kind := graph.MustDefault().Kind(endpoint.Kind)
	if kind == nil {
		return nil
	}
	attrs, _ := kind.Clean(endpoint.Attrs)
	keys, _ := kind.IdentityKeys(attrs)
	var terms []string
	for _, key := range keys {
		if term := graphReviewSearchText(key.Value); term != " " {
			terms = append(terms, term)
		}
	}
	return terms
}

func graphReviewSearchText(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	if len(words) == 0 {
		return " "
	}
	return " " + strings.Join(words, " ") + " "
}

func graphReviewMatchedRoles(text string, roles [2][]string) uint8 {
	haystack := graphReviewSearchText(text)
	var matched uint8
	for i, terms := range roles {
		for _, term := range terms {
			if strings.Contains(haystack, term) || (strings.IndexFunc(term, func(r rune) bool {
				return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
			}) >= 0 && strings.Contains(haystack, strings.TrimSpace(term))) {
				matched |= 1 << i
				break
			}
		}
	}
	return matched
}

func graphReviewRankPrimary(offers []graphReviewPrimaryOffer) []graphReviewPrimaryOffer {
	slices.SortStableFunc(offers, func(a, b graphReviewPrimaryOffer) int {
		return bits.OnesCount8(b.roles) - bits.OnesCount8(a.roles)
	})
	if len(offers) <= graphReviewPrimaryChoices {
		return offers
	}
	selected := offers[:graphReviewPrimaryChoices]
	covered := selected[0].roles | selected[1].roles | selected[2].roles
	if covered != 3 {
		if other := slices.IndexFunc(offers[graphReviewPrimaryChoices:], func(offer graphReviewPrimaryOffer) bool {
			return offer.roles&^covered != 0
		}); other >= 0 {
			selected[len(selected)-1] = offers[graphReviewPrimaryChoices+other]
		}
	}
	return selected
}

// Supplemental evidence uses only spare review packet space. The group budget
// includes quoted context and the encoded structure as sent to the model.
func graphReviewPackPrimary(candidates []graphReviewCandidate) ([]byte, bool, error) {
	offers := make([][]graphReviewPrimaryOffer, len(candidates))
	for i := range candidates {
		offers[i], candidates[i].PrimaryProof = candidates[i].PrimaryProof, nil
	}
	base, err := json.Marshal(candidates)
	if err != nil || len(base) > graphReviewMaxBytes {
		return base, false, err
	}
	remaining := min(graphReviewMaxBytes-len(base), graphReviewPrimaryBytes)
	next := 1
	for rank := 0; rank < graphReviewPrimaryChoices; rank++ {
		for i := range candidates {
			if rank >= len(offers[i]) {
				continue
			}
			offer := offers[i][rank]
			offer.ID = next
			encoded, err := json.Marshal(offer)
			if err != nil {
				return nil, false, err
			}
			separator := 1
			if len(candidates[i].PrimaryProof) == 0 {
				separator = len(`,"primary_proof":[]`)
			}
			cost := len(encoded) + separator
			if cost > remaining {
				continue
			}
			candidates[i].PrimaryProof = append(candidates[i].PrimaryProof, offer)
			remaining -= cost
			next++
		}
	}
	if next == 1 {
		return base, false, nil
	}
	input, err := json.Marshal(candidates)
	return input, true, err
}

func graphReviewResolvePrimary(candidate graphReviewCandidate, decision graphReviewDecision) ([]graph.Citation, error) {
	if len(decision.Proof) == 0 {
		return nil, nil
	}
	invalid := fmt.Errorf("%w: invalid relationship review proof selection", graph.ErrInvalid)
	var ids []int
	if decision.Verdict != "supported" || candidate.Operation != "assert" || candidate.edit ||
		json.Unmarshal(decision.Proof, &ids) != nil || len(ids) < 1 || len(ids) > graphReviewPrimaryUsed {
		return nil, invalid
	}
	var citations []graph.Citation
	for i, id := range ids {
		match := slices.IndexFunc(candidate.PrimaryProof, func(proof graphReviewPrimaryOffer) bool { return proof.ID == id })
		if id <= 0 || match < 0 || slices.Contains(ids[:i], id) {
			return nil, invalid
		}
		citations = append(citations, candidate.PrimaryProof[match].citation)
	}
	return citations, nil
}
