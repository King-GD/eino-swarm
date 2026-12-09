package config

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestReasoningDiscoveryRejectsStaleEndpointOrCapability(t *testing.T) {
	cfg := Default()
	original := cfg.Models.Providers[0]
	observation := ModelReasoningDiscovery{Before: original, Efforts: map[string][]string{"model": {"none"}}}
	apply := func(before Provider, wantError bool) {
		t.Helper()
		observation.Before = before
		if changed, err := cfg.ObserveModelReasoning(t.Context(), []ModelReasoningDiscovery{observation}); changed || (err != nil) != wantError {
			t.Fatalf("observed endpoint %+v: changed=%t err=%v", before, changed, err)
		}
	}
	removed := original
	removed.ID = "missing"
	apply(removed, true)
	replaced := original
	replaced.APIMode = APIModeResponses
	apply(replaced, true)
	observation.Before = original
	if changed, err := cfg.ObserveModelReasoning(t.Context(), []ModelReasoningDiscovery{observation}); err != nil || !changed {
		t.Fatalf("first observation changed=%t err=%v", changed, err)
	}
	apply(original, true)
	apply(cfg.Models.Providers[0], false)
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if changed, err := cfg.ObserveModelReasoning(ctx, nil); changed || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled discovery changed=%t err=%v", changed, err)
	}
}

func TestDiscoveredReasoningEffortsPreserveAnEmptyDeclarationOnDisk(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Models.Providers[0].ModelReasoningEfforts = map[string][]string{
		"supported": {"high", "none", "future"},
		"default":   {},
		"unknown":   nil,
		"":          {"none"},
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"supported": {"none", "high"}, "default": {}}
	got := reloaded.Models.Providers[0].ModelReasoningEfforts
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("saved declarations = %#v, want %#v", got, want)
	}
	snapshot := reloaded.Snapshot()
	snapshot.Models.Providers[0].ModelReasoningEfforts["supported"][0] = "medium"
	if !reflect.DeepEqual(got, want) {
		t.Fatal("editing a configuration snapshot mutated the live capabilities")
	}
	if SameModelSettings(reloaded.Models, snapshot.Models) {
		t.Fatal("a capability-only update must count as a model settings change")
	}
}
