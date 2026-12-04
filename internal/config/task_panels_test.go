package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTaskPanelSettingsLoadLegacyEASMWithoutItsBindings(t *testing.T) {
	dir := t.TempDir()
	const saved = `task_panels:
  concurrency: 3
  easm:
    server_id: legacy-panel-fixture
    tools:
      stats: legacy_stats
    max_clouds: 4
`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	panels := cfg.Snapshot().TaskPanels
	if panels.Concurrency != 3 || panels.FOFAClient != "fofa" {
		t.Fatalf("active settings were lost: %+v", panels)
	}
	body, err := json.Marshal(panels)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["easm"]; exists {
		t.Fatal("retired EASM settings are still exposed")
	}
}

func TestTaskPanelDefaultsAreDetachedAndLimitsAreValidated(t *testing.T) {
	p := (TaskPanelConfig{}).WithDefaults()
	if err := p.Validate(); err != nil || !*p.Enabled || p.FOFAClient != "fofa" || p.Concurrency != 16 {
		t.Fatalf("defaults=%+v err=%v", p, err)
	}
	c := &Config{TaskPanels: p}
	snapshot := c.Snapshot()
	*snapshot.TaskPanels.Enabled = false
	if !*c.TaskPanels.Enabled {
		t.Fatal("snapshot changed live settings")
	}
	for _, edit := range []func(*TaskPanelConfig){
		func(p *TaskPanelConfig) { p.FOFAClient = "" }, func(p *TaskPanelConfig) { p.MaxAssets = -1 },
		func(p *TaskPanelConfig) { p.BatchSize = p.MaxAssets + 1 }, func(p *TaskPanelConfig) { p.Concurrency = 257 },
		func(p *TaskPanelConfig) { p.TimeoutSeconds = 301 }, func(p *TaskPanelConfig) { p.FlushIntervalMS = 1 },
		func(p *TaskPanelConfig) { p.MaxUpdateBytes = 1 }, func(p *TaskPanelConfig) { p.MaxStateBytes = 100 },
	} {
		bad := p
		edit(&bad)
		if bad.Validate() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	clone := p.WithDefaults()
	*clone.Enabled = false
	if !*p.Enabled {
		t.Fatal("defaults shares switch")
	}
}
