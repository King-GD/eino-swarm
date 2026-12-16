package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Missing YAML keys inherit the default, while a deliberate opt-out must
// survive every save, including an update to a different preference.
func TestRelevantContextDefaultsOnAndPreservesAnExplicitOptOut(t *testing.T) {
	for _, name := range []string{"OPENAI_BASE_URL", "OPENAI_API_KEY", "OPENAI_MODEL"} {
		t.Setenv(name, "")
	}
	for _, tc := range []struct {
		name, yaml string
		on, memory bool
	}{
		{"new installation", "", true, true},
		{"legacy without section", "ui: {}\n", true, true},
		{"legacy without switch", "memory:\n  enabled: true\n", true, true},
		{"explicit on", "memory:\n  relevant_context: true\n", true, true},
		{"explicit off", "memory:\n  relevant_context: false\n", false, true},
		{"global opt out", "memory:\n  enabled: false\n", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.yaml != "" {
				if err := os.WriteFile(filepath.Join(dir, FileName), []byte(tc.yaml), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			load := func() *Config {
				t.Helper()
				c, err := Load(dir)
				if err != nil {
					t.Fatal(err)
				}
				if c.Memory.RelevantContext != tc.on || c.Memory.Enabled != tc.memory {
					t.Fatalf("memory=%t relevant_context=%t, want %t and %t", c.Memory.Enabled, c.Memory.RelevantContext, tc.memory, tc.on)
				}
				return c
			}
			cfg := load()
			if err := cfg.Update(func(c *Config) error {
				c.Memory.AutoReview = false
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if load().Memory.AutoReview {
				t.Fatal("unrelated preference was not saved")
			}
		})
	}
}
