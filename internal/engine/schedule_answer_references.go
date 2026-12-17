package engine

import (
	"encoding/json"
	"strings"

	"github.com/rivo/uniseg"
)

// Send a complete index or keep the original literal-quote protocol. A partial
// index could direct the classifier away from a claim later in the candidate.
const (
	maxScheduleAnswerIndexBytes = 32 << 10
	maxScheduleAnswerSources    = 384
)

type scheduleAnswerInput struct {
	ScheduledTask *string                `json:"scheduled_task,omitempty"`
	Messages      []string               `json:"messages"`
	Now           string                 `json:"now"`
	Sources       []scheduleAnswerSource `json:"sources,omitempty"`
	QuoteProtocol string                 `json:"quote_protocol,omitempty"`
}

type scheduleAnswerSource struct {
	ID      int    `json:"id"`
	Message int    `json:"message"`
	Text    string `json:"text"`
	start   int
	end     int
}

func indexScheduleAnswerSources(messages []string) []scheduleAnswerSource {
	remainingBytes := maxScheduleAnswerIndexBytes
	var sources []scheduleAnswerSource
	for index, message := range messages {
		remainingBytes -= len(message)
		if remainingBytes < 0 {
			return nil
		}
		state, firstSource := -1, len(sources)
		for rest := message; rest != ""; {
			var sentence string
			start := len(message) - len(rest)
			sentence, rest, state = uniseg.FirstSentenceInString(rest, state)
			end := len(message) - len(rest)
			if strings.TrimSpace(sentence) == "" {
				// Sentence segmentation can separate whitespace, including the
				// LF of CRLF. Keep it on the adjacent source as original bytes.
				if len(sources) > firstSource {
					previous := &sources[len(sources)-1]
					previous.end, previous.Text = end, message[previous.start:end]
				}
				continue
			}
			if len(sources) == maxScheduleAnswerSources {
				return nil
			}
			if len(sources) == firstSource {
				start = 0
			}
			sources = append(sources, scheduleAnswerSource{
				ID: len(sources) + 1, Message: index + 1, Text: message[start:end],
				start: start, end: end,
			})
		}
	}
	return sources
}

func (entry *scheduleAnswerExtraction) resolveReferences(messages []string, sources []scheduleAnswerSource) string {
	if entry.QuoteRef == nil && entry.ScopeRef == nil {
		return ""
	}
	if entry.Quote != "" || entry.ScopeQuote != "" {
		return "claim_shape"
	}
	first, last, ok := scheduleAnswerReference(entry.QuoteRef, sources)
	if !ok {
		return "quote_not_in_candidate"
	}
	// A sentence reference can anchor a local destination. Older external items
	// still require a literal operator witness before being excluded from matching.
	if entry.Scope == "external" {
		return "scope_quote"
	}
	message := messages[sources[first].Message-1]
	entry.Quote = message[sources[first].start:sources[last].end]
	if entry.ScopeRef != nil {
		scopeFirst, scopeLast, ok := scheduleAnswerReference(entry.ScopeRef, sources)
		if !ok || scopeFirst < first || scopeLast > last {
			return "scope_quote"
		}
		entry.ScopeQuote = message[sources[scopeFirst].start:sources[scopeLast].end]
	}
	return ""
}

func scheduleAnswerReference(raw json.RawMessage, sources []scheduleAnswerSource) (first, last int, ok bool) {
	var bounds []int
	if json.Unmarshal(raw, &bounds) != nil || len(bounds) != 2 || bounds[0] < 1 || bounds[1] < bounds[0] || bounds[1] > len(sources) {
		return 0, 0, false
	}
	first, last = bounds[0]-1, bounds[1]-1
	return first, last, sources[first].Message == sources[last].Message
}
