package engine

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Reserve the first slots for unambiguous choices in the answer. A declined
// prediction stays declined. The remaining suggestions keep their model order.
func prioritizePredictionChoices(final string, suggestions []string) []string {
	if len(suggestions) == 0 {
		return nil
	}
	choices := closingPredictionChoices(final)
	if len(choices) == 0 {
		return suggestions
	}
	if len(choices) == predictionMaxSuggestions {
		return choices
	}
	// A model may wrap a label in a longer request. ASCII boundaries keep
	// short labels from matching inside words while allowing unspaced CJK.
	labels := make([]string, len(choices))
	for i, choice := range choices {
		labels[i] = regexp.QuoteMeta(strings.TrimRight(choice, "。.!！"))
	}
	repeated := regexp.MustCompile(`(?i)(?:^|\W)(?:` + strings.Join(labels, "|") + `)(?:$|\W)`)
	out := choices
	for _, suggestion := range suggestions {
		if !repeated.MatchString(suggestion) {
			out = append(out, suggestion)
			if len(out) == predictionMaxSuggestions {
				break
			}
		}
	}
	return out
}

const stepHeading = `(?i)^(?:#{1,6}\s+)?(?:下一步|接下来|后续|next steps?\b)`

var (
	stepList        = regexp.MustCompile(stepHeading + `(?:建议|选项)?\s*[:：]?$`)
	stepQuestion    = regexp.MustCompile(stepHeading + `[^:：?？。!！]{0,32}[:：]\s*(.+)[?？]$`)
	stepBullet      = regexp.MustCompile(`^(?:[-*+•]|[1-9][0-9]?[.)、])\s+(.+)$`)
	stepAlternative = regexp.MustCompile(`(?i)\s*[,，、]?\s*(?:还是|或者|\s或\s|\bor\b)\s*`)
)

// Only promote a closing list under an explicit next-step heading, or a
// labelled question with alternatives. Leave prose to the prediction model.
// A slash within an option belongs to its name.
func closingPredictionChoices(final string) []string {
	var options []string
	var fence string
	var list bool
	for line := range strings.SplitSeq(final, "\n") {
		indented := strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if fence != "" {
			if strings.HasPrefix(line, fence) {
				fence = ""
			}
			continue
		}
		if list {
			if m := stepBullet.FindStringSubmatch(line); m != nil {
				options = append(options, m[1])
				continue
			}
		}
		// Any further paragraph supersedes an earlier offer.
		options, list = nil, false
		if indented {
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:3]
			continue
		}
		line = strings.ReplaceAll(line, "**", "")
		if stepList.MatchString(line) {
			list = true
			continue
		}
		if m := stepQuestion.FindStringSubmatch(line); m != nil {
			// An ordinary comma can connect an action to its condition.
			parts := stepAlternative.Split(m[1], -1)
			if len(parts) > 1 {
				options = append(strings.Split(parts[0], "、"), parts[1:]...)
			}
		}
	}
	return cleanPredictionChoices(options)
}

func cleanPredictionChoices(options []string) []string {
	var choices []string
	seen := make(map[string]bool)
	for _, option := range options {
		option = strings.TrimSpace(strings.ReplaceAll(option, "**", ""))
		// Never truncate a qualification or turn copied text into a command.
		if utf8.RuneCountInString(option) > predictionMaxRunes || strings.ContainsAny(option, "[]<>`？?") {
			return nil
		}
		text := sanitizePredictionLine(option)
		if text == "" || strings.HasPrefix(text, "/") {
			return nil
		}
		key := strings.ToLower(text)
		if !seen[key] {
			choices = append(choices, text)
			seen[key] = true
			if len(choices) == predictionMaxSuggestions {
				break
			}
		}
	}
	return choices
}
