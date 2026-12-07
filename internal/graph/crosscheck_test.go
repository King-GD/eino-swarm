package graph_test

import (
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestDomainNormalizationPreservesPublishedIdentities(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{" a.b.test. ", "a.b.test"},
		{"a_b.test", ""},
		{strings.Repeat("a", 64) + ".test", ""},
	} {
		got, err := graph.NormalizeDomain(test.input)
		if (err != nil) != (test.want == "") || (err == nil && got != test.want) {
			t.Errorf("NormalizeDomain(%q) = %q (%v), want %q", test.input, got, err, test.want)
		}
	}
}
