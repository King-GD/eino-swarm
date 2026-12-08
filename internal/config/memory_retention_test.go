package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNoteRetentionDefaultsAndRepairs(t *testing.T) {
	for _, tc := range []struct {
		name, yaml string
		want       NoteRetentionPolicy
	}{
		{"legacy config", "memory:\n  auto_review: true\n", NoteRetentionPolicy{InactiveDays: DefaultNotePruneDays}},
		{"enabled", "memory:\n  auto_prune_notes: true\n  note_prune_inactive_days: 7\n  note_prune_max_uses: 3\n", NoteRetentionPolicy{Enabled: true, InactiveDays: 7, MaxUses: 3}},
		{"memory off", "memory:\n  enabled: false\n  auto_prune_notes: true\n", NoteRetentionPolicy{InactiveDays: DefaultNotePruneDays}},
		{"invalid thresholds", "memory:\n  auto_prune_notes: true\n  note_prune_inactive_days: -5\n  note_prune_max_uses: -2\n", NoteRetentionPolicy{Enabled: true, InactiveDays: DefaultNotePruneDays}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			memory := cfg.MemorySnapshot()
			if got := memory.NoteRetention(); got != tc.want || memory.NotePruneInactiveDays != tc.want.InactiveDays || memory.NotePruneMaxUses != tc.want.MaxUses {
				t.Fatalf("retention policy=%+v stored=%+v, want %+v", got, memory, tc.want)
			}
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			reloaded, err := Load(dir)
			if err != nil || reloaded.MemorySnapshot() != memory {
				t.Fatalf("memory config changed after reload: %v, %v", reloaded, err)
			}
		})
	}
}
