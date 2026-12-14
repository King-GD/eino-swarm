package tools

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// Text directives belong to the reader. Never forward them as part of a cloud
// request. A single literal is supported, without ranges or context selectors.
func cloudPageTarget(raw string) (string, string) {
	base, fragment, ok := strings.Cut(raw, "#")
	if !ok {
		return raw, ""
	}
	anchor, directive, ok := strings.Cut(fragment, ":~:")
	if !ok {
		return raw, ""
	}
	if anchor != "" {
		base += "#" + anchor
	}
	encoded, ok := strings.CutPrefix(directive, "text=")
	if !ok || strings.ContainsAny(encoded, ",&#") {
		return base, ""
	}
	term, err := url.PathUnescape(encoded)
	if err != nil || !utf8.ValidString(term) || strings.TrimSpace(term) == "" || strings.ContainsAny(term, "\x00\r\n") {
		return base, ""
	}
	return base, term
}

// Keep the normal result budget. For a hit inside the omitted middle, also
// retain the page opening and closing so attribution and caveats can survive.
func focusCloudPage(body, term string, limit int) string {
	if term == "" || limit <= 0 || len(body) <= limit {
		return body
	}
	at := strings.Index(body, term)
	if at < 0 || utf8.RuneCountInString(body) <= limit {
		return body
	}
	start := utf8.RuneCountInString(body[:at])
	size := utf8.RuneCountInString(term)
	const cut = "\n\n[tool result truncated: intervening text omitted]\n\n"
	budget := limit - 2*len(cut)
	if budget < 2*size {
		return body
	}
	page := []rune(body)
	if start+size <= limit*2/3 || start >= len(page)-(limit-limit*2/3) {
		return body
	}
	// Prioritize nearby attribution and corrections over distant page chrome.
	window := budget - budget/3
	head := min((budget-window)/2, start)
	tail := min(budget-window-head, len(page)-start-size)
	left := min(max(head, start-(window-size)/2), len(page)-tail-window)
	return string(page[:head]) + cut + string(page[left:left+window]) + cut + string(page[len(page)-tail:])
}
