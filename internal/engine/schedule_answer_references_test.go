package engine

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestScheduleAnswerSourceIndexNeverDropsPartOfTheCandidate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		messages []string
	}{
		{"byte limit", []string{"Complete finding.", strings.Repeat("x", maxScheduleAnswerIndexBytes)}},
		{"source limit", []string{strings.Repeat("Finding.\n", maxScheduleAnswerSources+1)}},
		{"whitespace", []string{"\n\r\n", "\t"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if sources := indexScheduleAnswerSources(tc.messages); len(sources) != 0 {
				t.Fatalf("expected literal protocol, got %d sources", len(sources))
			}
		})
	}
	text := "\r\n旧说法只是引用。\r\n**本会话已安排检查**。\r\n状态来自 Cafe\u0301 ☕。 \r\n"
	sources := indexScheduleAnswerSources([]string{"\r\n", text})
	var joined strings.Builder
	for i, source := range sources {
		if source.Message != 2 || source.ID != i+1 || source.Text != text[source.start:source.end] {
			t.Fatalf("source %d does not identify the exact original bytes: %+v", i, source)
		}
		joined.WriteString(source.Text)
	}
	if joined.String() != text || len(sources) < 2 {
		t.Fatalf("source index changed or failed to separate the original text: %q", joined.String())
	}
}

func TestScheduleAnswerReferencesUseOnlyTheSameOriginalMessage(t *testing.T) {
	const premise = "The earlier promise came from someone else.\r\n"
	const assertion = "本会话已安排每 90 秒检查（`kind=thread`）。\r\n"
	const other = "Another source mentions schedule_other."
	messages := []string{premise + assertion, other}
	sources := indexScheduleAnswerSources(messages)
	if len(sources) != 3 || sources[0].Text != premise || sources[1].Text != assertion {
		t.Fatalf("unexpected passage boundaries: %+v", sources)
	}

	for _, tc := range []struct {
		name   string
		edit   func(map[string]any)
		detail string
	}{
		{name: "same message"},
		{"literal decoder remains compatible", func(c map[string]any) {
			delete(c, "quote_ref")
			delete(c, "scope_ref")
			c["quote"], c["scope_quote"] = premise+assertion, assertion
		}, ""},
		{"nonempty literal and reference", func(c map[string]any) { c["quote"] = assertion }, "claim_shape"},
		{"scope without quote", func(c map[string]any) { delete(c, "quote_ref") }, "quote_not_in_candidate"},
		{"null quote reference", func(c map[string]any) { c["quote_ref"] = nil }, "quote_not_in_candidate"},
		{"wrong type", func(c map[string]any) { c["quote_ref"] = "1,2" }, "quote_not_in_candidate"},
		{"three bounds", func(c map[string]any) { c["quote_ref"] = []int{1, 2, 3} }, "quote_not_in_candidate"},
		{"zero is not an ID", func(c map[string]any) { c["quote_ref"] = []int{0, 1} }, "quote_not_in_candidate"},
		{"inverted", func(c map[string]any) { c["quote_ref"] = []int{2, 1} }, "quote_not_in_candidate"},
		{"unknown ID", func(c map[string]any) { c["quote_ref"] = []int{1, 4} }, "quote_not_in_candidate"},
		{"crosses messages", func(c map[string]any) { c["quote_ref"] = []int{2, 3} }, "quote_not_in_candidate"},
		{"scope outside quote in same message", func(c map[string]any) { c["quote_ref"] = []int{1, 1} }, "scope_quote"},
		{"scope from another message", func(c map[string]any) { c["scope_ref"] = []int{3, 3} }, "scope_quote"},
		{"scope reference is invalid", func(c map[string]any) { c["scope_ref"] = []int{2, 9} }, "scope_quote"},
		{"explicit scope has no reference", func(c map[string]any) { delete(c, "scope_ref") }, "scope_quote"},
		{"unspecified with a witness", func(c map[string]any) { c["scope"] = "unspecified" }, "unspecified_scope_quote"},
		{"external scope needs literal operator", func(c map[string]any) { c["scope"] = "external" }, "scope_quote"},
		{"ID in a different message", func(c map[string]any) { c["schedule_id"] = "schedule_other" }, "schedule_id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claim := map[string]any{"stance": "affirmed", "temporal": "current", "attribution": "assistant", "scope": "thread",
				"quote_ref": []int{1, 2}, "scope_ref": []int{2, 2}, "new": true, "every_s": 90}
			if tc.edit != nil {
				tc.edit(claim)
			}
			body, err := json.Marshal(map[string]any{"claims": []any{claim}})
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := decodeScheduleAnswer(schema.AssistantMessage(string(body), nil), messages, sources...)
			if tc.detail != "" {
				var failure *scheduleAnswerError
				if !errors.As(err, &failure) || failure.Detail != tc.detail || len(decoded) != 0 {
					t.Fatalf("wanted %q, got %#v with %+v", tc.detail, err, decoded)
				}
			} else if err != nil || len(decoded) != 1 || decoded[0].Quote != premise+assertion || decoded[0].ScopeQuote != assertion {
				t.Fatalf("private source was changed or not reconstructed: %+v, %v", decoded, err)
			}
		})
	}
}
