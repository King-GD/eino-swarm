package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

var errGraphUnobservedDirectory = fmt.Errorf("%w: a file locator alone does not establish a directory; cite a directory observation or keep the full path on the file", graph.ErrInvalid)

// Check only the selected bytes of a verified substantive source. A file
// locator or an unrelated excerpt in the same receipt cannot attest to a
// directory of its own.
func (w *graphWriter) citesExactDirectory(directory string, citations []graph.Citation) bool {
	for _, citation := range citations {
		source := w.citationCache[citation.SourceRef]
		if !source.settlement {
			continue
		}
		if graphQuotedDirectoryReceipt(source, citation, directory, "") {
			return true
		}
		for _, evidence := range w.evidence {
			if graphDirectoryInCitedLines(source, evidence, citation.Quote, directory) {
				return true
			}
		}
	}
	return false
}

// A complete listing can be cited as a whole. For an exec receipt, an offered
// stdout passage can carry the complete listing or directory statement.
func graphQuotedDirectoryReceipt(source verifiedGraphSource, citation graph.Citation, directory, member string) bool {
	if strings.TrimSpace(source.window.Text) == strings.TrimSpace(citation.Quote) &&
		graphDirectoryListing(citation.Quote, directory, member) {
		return graphCompleteCitationWindow(source)
	}
	for _, passage := range source.passages {
		if passage.ID == citation.Passage && passage.Label == "stdout" && passage.Text == citation.Quote {
			var decoded string
			return json.Unmarshal([]byte(citation.Quote), &decoded) == nil && graphCompleteCitationWindow(source) &&
				(graphDirectoryListing(decoded, directory, member) || member == "" && graphDirectoryStatement(decoded, directory))
		}
	}
	return false
}

func graphDirectoryListing(quote, directory, member string) bool {
	decoder := json.NewDecoder(strings.NewReader(quote))
	if opening, err := decoder.Token(); err != nil || opening != json.Delim('{') {
		return false
	}
	var path string
	seen := map[string]bool{}
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return false
		}
		field, ok := name.(string)
		if !ok || seen[field] {
			return false
		}
		seen[field] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return false
		}
		// An exec envelope can succeed while its stdout reports a failed
		// listing. Evaluate that listing's status fields independently.
		switch status := strings.ToLower(field); status {
		case "exists":
			if string(value) != "true" {
				return false
			}
		case "success", "ok", "error", "iserror", "failed", "status", "exit_code":
			if graphResultCannotSettle("{" + strconv.Quote(status) + ":" + string(value) + "}") {
				return false
			}
		}
		switch field {
		case "directory":
			if json.Unmarshal(value, &path) != nil {
				return false
			}
		case "entries":
			if len(value) == 0 || value[0] != '[' || (member != "" && !graphDirectoryListsMember(value, member)) {
				return false
			}
		}
	}
	if _, err := decoder.Token(); err != nil {
		return false
	}
	return decoder.Decode(new(json.RawMessage)) == io.EOF && seen["entries"] && graphLocatorPath(path) == directory
}

func graphDirectoryListsMember(raw json.RawMessage, member string) bool {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return false
	}
	matches := 0
	for _, entry := range entries {
		name := graphDirectoryEntryName(entry)
		if name == "" {
			return false
		}
		if name == member {
			matches++
		}
	}
	return matches == 1
}

func graphDirectoryEntryName(entry json.RawMessage) string {
	decoder := json.NewDecoder(bytes.NewReader(entry))
	if opening, err := decoder.Token(); err != nil || opening != json.Delim('{') {
		return ""
	}
	var name string
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		field, ok := token.(string)
		if err != nil || !ok || seen[field] {
			return ""
		}
		seen[field] = true
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return ""
		}
		if field == "name" && json.Unmarshal(value, &name) != nil {
			return ""
		}
	}
	return name
}

// Keep complete, affirmative directory statement forms. This is a path
// identity check, not an interpretation of arbitrary prose around a mention.
func graphDirectoryStatement(quote, directory string) bool {
	line := stripGraphDirectoryLineNumber(quote)
	if strings.ContainsAny(line, "\r\n") {
		return false
	}
	for _, suffix := range []string{": directory", " is a directory", " is a directory."} {
		if path, ok := strings.CutSuffix(line, suffix); ok && graphLocatorPath(path) == directory {
			return true
		}
	}
	line = strings.TrimSuffix(line, ".")
	if strings.HasPrefix(line, "The ") || strings.HasPrefix(line, "the ") {
		line = line[len("the "):]
	}
	label, statement, _ := strings.Cut(line, " ")
	if !strings.EqualFold(label, "directory") && !strings.EqualFold(label, "folder") {
		return false
	}
	if path, ok := strings.CutSuffix(statement, " exists"); ok && graphLocatorPath(path) == directory {
		return true
	}
	past := strings.LastIndex(statement, " was ")
	if past < 0 || graphLocatorPath(statement[:past]) != directory {
		return false
	}
	observed := strings.TrimPrefix(statement[past+len(" was "):], "independently ")
	observed = strings.TrimPrefix(observed, "successfully ")
	switch observed {
	case "confirmed", "created", "found", "inspected", "listed", "observed", "verified":
		return true
	default:
		return false
	}
}

// A selected window may omit the beginning or end of an original line. The
// surrounding bytes may delimit the quote, but cannot contribute proof.
func graphDirectoryInCitedLines(source verifiedGraphSource, evidence graph.Evidence, quote, directory string) bool {
	window, span := source.window, evidence.Span
	if span == nil || evidence.Seq != window.Seq || evidence.ThreadID != window.ThreadID ||
		evidence.TurnID != window.TurnID || span.EventSHA256 != source.digest {
		return false
	}
	start, end := span.Start-window.Start, span.End-window.Start
	if start < 0 || end <= start || end > len(window.Text) || window.Text[start:end] != quote {
		return false
	}
	lines := strings.Split(quote, "\n")
	for index, line := range lines {
		if !graphDirectoryStatement(line, directory) {
			continue
		}
		if index == 0 {
			lineStart := strings.LastIndexByte(window.Text[:start], '\n') + 1
			if (lineStart == 0 && window.Start != 0) || stripGraphDirectoryLineNumber(window.Text[lineStart:start]) != "" {
				continue
			}
		}
		if index == len(lines)-1 {
			tail, _, newline := strings.Cut(window.Text[end:], "\n")
			if strings.TrimSpace(tail) != "" || (!newline && !graphCompleteCitationWindow(source)) {
				continue
			}
		}
		return true
	}
	return false
}

func graphCompleteCitationWindow(source verifiedGraphSource) bool {
	return source.window.Start == 0 && graphTextSHA(source.window.Text) == source.digest
}

func stripGraphDirectoryLineNumber(text string) string {
	text = strings.TrimSpace(text)
	if line, rest, ok := strings.Cut(text, "|"); ok {
		if number, err := strconv.ParseUint(line, 10, 64); err == nil && number > 0 {
			return strings.TrimSpace(rest)
		}
	}
	return text
}
