package graph_test

import (
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestDomainNormalizationPreservesPublishedIdentities(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"Example.COM.", "example.com"},
		{"bücher.example", "xn--bcher-kva.example"},
		{"a.b.test", "a.b.test"},
		{"localhost", ""},
		{"192.0.2.7", ""},
		{"-a.test", ""},
		{"a_b.test", ""},
		{"x.test.", "x.test"},
		{" y.test ", "y.test"},
		{strings.Repeat("a", 64) + ".test", ""},
	} {
		got, err := graph.NormalizeDomain(test.input)
		if (err != nil) != (test.want == "") || (err == nil && got != test.want) {
			t.Errorf("NormalizeDomain(%q) = %q (%v), want %q", test.input, got, err, test.want)
		}
	}
}
