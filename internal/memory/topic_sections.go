package memory

import (
	"iter"
	"strings"
)

type topicHeading struct {
	offset int
	level  int
	line   string
}

// Recognize ATX headings outside backtick and tilde fences. Preserve the exact
// source bytes, including line endings and any whitespace before the heading.
func topicHeadings(text string) iter.Seq[topicHeading] {
	return func(yield func(topicHeading) bool) {
		offset := 0
		fence := ""
		for line := range strings.SplitAfterSeq(text, "\n") {
			start := offset
			offset += len(line)
			content := strings.TrimLeft(line, " ")
			if len(line)-len(content) > 3 {
				continue
			}
			if fence != "" {
				if strings.HasPrefix(content, fence) && strings.TrimSpace(strings.TrimLeft(content, fence[:1])) == "" {
					fence = ""
				}
				continue
			}
			if strings.HasPrefix(content, "```") || strings.HasPrefix(content, "~~~") {
				rest := strings.TrimLeft(content, content[:1])
				if content[0] != '`' || !strings.Contains(rest, "`") {
					fence = content[:len(content)-len(rest)]
				}
				continue
			}
			rest := strings.TrimLeft(content, "#")
			level := len(content) - len(rest)
			if level > 0 && level <= 6 && (rest == "" || strings.ContainsAny(rest[:1], " \t\r\n")) {
				if !yield(topicHeading{start, level, line}) {
					return
				}
			}
		}
	}
}

// A title match includes descendants. Fall back to the directly containing
// section for body hits only when no title matches anywhere in the document.
func topicSections(text, query string) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		matches := func(s string) bool { return strings.Contains(strings.ToLower(s), query) }
		title := false
		for h := range topicHeadings(text) {
			if query == "" {
				if !yield(h.offset, h.line) {
					return
				}
			} else if matches(h.line) {
				title = true
				break
			}
		}
		if query == "" {
			return
		}
		start, level := 0, 0
		emit := func(end int) bool {
			section := text[start:end]
			if title && level == 0 || !title && !matches(section) {
				return true
			}
			return yield(start, section)
		}
		for h := range topicHeadings(text) {
			if level > 0 && h.level > level {
				continue
			}
			if !emit(h.offset) {
				return
			}
			start, level = h.offset, 0
			if title && matches(h.line) {
				level = h.level
			}
		}
		emit(len(text))
	}
}
