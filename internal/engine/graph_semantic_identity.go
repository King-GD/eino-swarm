package engine

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

// semanticEvidenceLabel normalizes an already quoted name without deriving
// an identifier from a description. It preserves existing catalog identities.
// A relation still needs independent review against that exact evidence.
func semanticEvidenceLabel(kind string, attrs map[string]any, citations []graph.Citation) {
	name, ok := attrs["name"].(string)
	if !ok || (kind != "other" && kind != "address") {
		return
	}
	if kind == "address" {
		if _, exists := attrs["address"]; exists {
			return
		}
	} else if !strings.ContainsRune(name, ' ') {
		return
	}
	words := strings.Fields(name)
	if len(words) < 2 || len(words) > 5 || utf8.RuneCountInString(name) > 64 || strings.Join(words, " ") != name {
		return
	}
	for _, word := range words {
		first, _ := utf8.DecodeRuneInString(word)
		if !unicode.IsUpper(first) && !unicode.IsDigit(first) {
			return
		}
		for _, r := range word {
			if !semanticLabelRune(r) {
				return
			}
		}
	}
	for _, citation := range citations {
		if !semanticQuoteContainsLabel(citation.Quote, name) {
			continue
		}
		if kind == "address" {
			delete(attrs, "name")
			attrs["address"] = name
		} else {
			attrs["name"] = strings.ToLower(strings.Join(words, "_"))
		}
		return
	}
}

func semanticLabelRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '-' || r == '_'
}

func semanticQuoteContainsLabel(quote, label string) bool {
	for {
		i := strings.Index(quote, label)
		if i < 0 {
			return false
		}
		before, _ := utf8.DecodeLastRuneInString(quote[:i])
		after, _ := utf8.DecodeRuneInString(quote[i+len(label):])
		if !semanticLabelRune(before) && !semanticLabelRune(after) {
			return true
		}
		quote = quote[i+len(label):]
	}
}
