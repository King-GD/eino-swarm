package memory

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

func knowledgeParagraph(text string) RecallRecord {
	return RecallRecord{Source: KnowledgeFile + "#" + noteFingerprint(text)[:16], Text: text}
}

// Use the same paragraph boundaries as splitEntries. The heading offset is
// from topicHeadings on the same LF-normalized text. A title alone cannot
// tell a selected paragraph apart from a fenced example in a different one.
func headingParagraph(text string, offset int) (string, int) {
	start := 0
	if split := strings.LastIndex(text[:offset], "\n\n"); split >= 0 {
		start = split + 2
	}
	block, _, _ := strings.Cut(text[start:], "\n\n")
	return normalizeEntry(block), start + len(block)
}

// Require one literal heading and all its terms. A word fragment, two
// occurrences of the title in the document, or two requested topics make
// the intended scope ambiguous. Never expand across a subheading.
func namedSection(query, text string, terms map[string]bool) (string, string) {
	query = strings.ToLower(query)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	start, end := -1, len(text)
	var heading string
	for h := range topicHeadings(text) {
		if start >= 0 && h.offset < end {
			end = h.offset
		}
		title := strings.ToLower(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(h.line), "#")))
		if title == "" || !strings.Contains(query, title) {
			continue
		}
		if n := len(recallTerms(title)); n == 0 || recallScore(title, terms) != n {
			continue
		}
		if start >= 0 {
			return "", ""
		}
		heading = strings.TrimSpace(h.line)
		// The evidence check below looks for a standalone title record.
		if block, _ := headingParagraph(text, h.offset); block != heading {
			return "", ""
		}
		start = h.offset + len(h.line)
	}
	if start < 0 {
		return "", ""
	}
	return heading, text[start:end]
}

// Some conditions never repeat the title or a single term from the question.
// Only append paragraphs from a heading already in the ranked evidence.
// The original records, including any graph evidence, keep their exact bytes.
func fillNamedSection(body, query, text string, terms map[string]bool, budget int) string {
	remaining := budget - utf8.RuneCountInString(body)
	if remaining <= 0 || !strings.Contains(text, "#") {
		return body
	}
	heading, section := namedSection(query, text, terms)
	if heading == "" {
		return body
	}
	line, _ := json.Marshal(knowledgeParagraph(heading))
	if !strings.Contains(body, string(line)+"\n") {
		return body
	}
	var extra strings.Builder
	seen := make(map[string]bool)
	for _, paragraph := range splitEntries(section) {
		if seen[paragraph] || recallScore(paragraph, terms) > 0 {
			continue
		}
		seen[paragraph] = true
		line, _ := json.Marshal(knowledgeParagraph(paragraph))
		cost := utf8.RuneCount(line) + 1
		if cost <= remaining {
			extra.Write(line)
			extra.WriteByte('\n')
			remaining -= cost
		}
	}
	return body + extra.String()
}
