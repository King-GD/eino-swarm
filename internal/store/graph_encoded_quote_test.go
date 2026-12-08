package store

import (
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphDecodedQuoteMustAddressOneExactJSONStringSpan(t *testing.T) {
	for _, tc := range []struct {
		name, body, quote, span string
	}{
		{"newlines and quotes", `{"stdout":"Started\nReport \"A\" is ready","ok":true}`, "Started\nReport \"A\"", `Started\nReport \"A\"`},
		{"surrounding whitespace", ` {"stdout": "Stage 2:\n排除故障"} `, "2:\n排除", `2:\n排除`},
		{"repeated exact string", `{"stdout":"Started\nReport","stderr":"Started\nReport"}`, "Started\nReport", ""},
		{"substring of an escape", `{"stdout":"Started\\nReport"}`, "\nReport", ""},
		{"unrelated text", `{"stdout":"Started\nReport"}`, "Started\nOther report", ""},
		{"object key", `{"Started\nReport":"value"}`, "Started\nReport", ""},
		{"incomplete receipt", `{"stdout":"Started\nReport",`, "Started\nReport", ""},
		{"not a string", `{"stdout":{"log":"Started\nReport"}}`, "Started\nReport", ""},
		{"plain quotation", `{"stdout":"Started"}`, "Started", ""},
		{"encoded bytes exceed quote budget", `{"stdout":"` + strings.Repeat(`\n`, graph.MaxCitationQuote) + `"}`, strings.Repeat("\n", graph.MaxCitationQuote), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, got := graphEncodedQuoteSpan(tc.body, tc.quote)
			if tc.span == "" {
				if start >= 0 {
					t.Fatalf("invalid quote selected bytes %q at %d", got, start)
				}
				return
			}
			if start != strings.Index(tc.body, tc.span) || got != tc.span {
				t.Fatalf("span=%q at %d, expected %q", got, start, tc.span)
			}
		})
	}
}
