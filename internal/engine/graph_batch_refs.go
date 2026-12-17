package engine

import (
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func reservedGraphEndpoint(value string) bool {
	return strings.HasPrefix(value, "sj_") || strings.HasPrefix(value, "td_") ||
		strings.HasPrefix(value, "lk_") || strings.HasPrefix(value, "ref:")
}

// A model sometimes uses the literal identity attribute at both ends of an
// edge instead of assigning refs. Only the current batch can establish that
// equivalence. Never search saved rows by display name or use part of a key.
func bindGraphBatchIdentities(batch *graph.Batch) (map[string]bool, bool) {
	if len(batch.Subjects) == 0 || len(batch.Links)+len(batch.Todos) == 0 {
		return nil, false
	}
	candidates := make(map[string]int)
	declared := make(map[string]bool)
	owner := make(map[string]int)
	catalog := graph.MustDefault()
	for i, s := range batch.Subjects {
		declared[s.Ref] = true
		// Even a partial update without a kind can mention the same name.
		// It cannot nominate an endpoint, but it can make one ambiguous.
		for _, raw := range s.Attrs {
			if text, ok := raw.(string); ok {
				if prior, exists := owner[text]; exists && prior != i {
					owner[text] = -1
				} else {
					owner[text] = i
				}
			}
		}
		kind := catalog.Kind(s.Kind)
		if kind == nil || s.ID != "" || reservedGraphEndpoint(s.Ref) {
			continue
		}
		clean, err := kind.Clean(s.Attrs)
		if err != nil {
			continue
		}
		keys, err := kind.IdentityKeys(clean)
		if err != nil {
			continue
		}
		for _, key := range kind.Keys {
			if len(key.Parts) != 1 || !slices.ContainsFunc(keys, func(k graph.KeyValue) bool { return k.Name == key.Name }) {
				continue
			}
			attr := kind.Attr(key.Parts[0])
			if attr.Secret || attr.StripUserinfoTo != "" {
				continue
			}
			value, _ := s.Attrs[attr.Name].(string)
			if value == "" || clean[attr.Name] != value {
				continue
			}
			candidates[value] = i
		}
	}
	inferred := make(map[string]bool)
	changed := false
	bind := func(endpoint string) string {
		i, ok := candidates[endpoint]
		if !ok || owner[endpoint] != i || declared[endpoint] || reservedGraphEndpoint(endpoint) {
			return endpoint
		}
		subject := &batch.Subjects[i]
		if subject.Ref == "" {
			subject.Ref = endpoint
			inferred[endpoint] = true
		}
		changed = true
		return subject.Ref
	}
	for i := range batch.Links {
		link := &batch.Links[i]
		if link.ID == "" {
			link.From, link.To = bind(link.From), bind(link.To)
		}
	}
	for i := range batch.Todos {
		batch.Todos[i].About = bind(batch.Todos[i].About)
	}
	return inferred, changed
}
