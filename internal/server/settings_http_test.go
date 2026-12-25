package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/server"
)

// ---------- meta / settings ----------

func TestMetaTellsTheUIWhatItCanDo(t *testing.T) {
	h := newHarness(t)
	got := h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)

	if got["version"] != "test" || got["mode"] != server.ModeWeb {
		t.Fatalf("meta=%v", got)
	}
	if got["mock"] != true {
		t.Fatal("a mock build must say so, or a demo answer looks real")
	}
	// the scripted provider needs no setup, so the UI must not show a setup banner
	if got["configured"] != true {
		t.Fatal("a mock build is always configured")
	}
	caps, ok := got["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("no capabilities: %v", got)
	}
	// in a browser there is no file manager to open, so the UI hides the button
	if caps["reveal"] != false {
		t.Fatalf("web mode must not advertise reveal: %v", caps)
	}
	if caps["open_url"] != false {
		t.Fatalf("web mode must not advertise open_url: %v", caps)
	}
	if got["data_dir"] == "" {
		t.Fatal("meta should report the data directory for troubleshooting")
	}
	if got["locale"] != "system" {
		t.Fatalf("a fresh install follows the system language, got %v", got["locale"])
	}
	ui, _ := got["ui"].(map[string]any)
	if ui["font"] != "system" || ui["font_size"] != "ui" || ui["content_width"] != "comfortable" ||
		ui["palette"] != "zwai" {
		t.Fatalf("a fresh install keeps the current column, type and palette, got %v", got["ui"])
	}
	// the composer builds its thinking-level menu from this, so it must arrive
	levels, ok := got["reasoning_levels"].([]any)
	if !ok || len(levels) != 4 || levels[0] != "none" || levels[1] != "low" || levels[2] != "medium" || levels[3] != "high" {
		t.Fatalf("meta must offer off, low, medium and high thinking levels, got %v", got["reasoning_levels"])
	}
	swarm, ok := got["swarm"].(map[string]any)
	if !ok {
		t.Fatalf("no swarm limits: %v", got)
	}
	if swarm["manager_max_iterations"] != float64(200) || swarm["max_turns"] != float64(200) {
		t.Fatalf("the documented defaults are 200, got %v", swarm)
	}
}

func TestMetaReportsSchedulerTimezone(t *testing.T) {
	h := newHarness(t)
	got := h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)
	name, _ := got["timezone"].(string)
	if name == "" {
		t.Fatal("meta has no timezone")
	}

	now := time.Now()
	if name == now.Format("UTC-07:00") {
		return
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("meta timezone %q is neither a loadable zone nor the engine offset", name)
	}
	_, engineOffset := now.Zone()
	_, reportedOffset := now.In(loc).Zone()
	if engineOffset != reportedOffset {
		t.Fatalf("meta timezone %q has offset %d, engine uses %d", name, reportedOffset, engineOffset)
	}
}

// The API key must never come back out of the settings endpoint; the dialog
// only needs to know whether one is stored.
func TestSettingsNeverReturnsTheAPIKey(t *testing.T) {
	h := newHarness(t)
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "default",
			"providers": []map[string]any{{
				"id": "default", "label": "Main", "base_url": "http://endpoint.invalid/v1",
				"model": "m", "api_key": "super-secret", "timeout_seconds": 60,
			}},
		},
	}, http.StatusOK)

	resp := h.do(http.MethodGet, "/api/settings", nil)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(raw), "super-secret") {
		t.Fatalf("the api key leaked through the settings endpoint: %s", raw)
	}
	var out struct {
		Settings struct {
			Models struct {
				Providers []struct {
					ID        string `json:"id"`
					HasAPIKey bool   `json:"has_api_key"`
					Ready     bool   `json:"ready"`
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	p := out.Settings.Models.Providers[0]
	if !p.HasAPIKey || !p.Ready {
		t.Fatalf("the dialog cannot tell a key is stored: %+v", p)
	}

	// and the stored key survives a save that does not mention it
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "default",
			"providers": []map[string]any{{
				"id": "default", "label": "Renamed", "base_url": "http://endpoint.invalid/v1",
				"model": "m2", "timeout_seconds": 60,
			}},
		},
	}, http.StatusOK)
	prov, _ := h.app.Config.Provider("default")
	if prov.APIKey != "super-secret" {
		t.Fatalf("saving other fields wiped the api key: %q", prov.APIKey)
	}
	if prov.Model != "m2" {
		t.Fatalf("the model was not updated: %q", prov.Model)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "default",
			"providers": []map[string]any{{
				"id": "default", "label": "Renamed", "base_url": "http://endpoint.invalid/v1",
				"model": "m2", "catalog": []string{"m2", "m3"}, "timeout_seconds": 60,
			}},
		},
	}, http.StatusOK)
	prov, _ = h.app.Config.Provider("default")
	if len(prov.Catalog) != 2 || prov.Catalog[1] != "m3" {
		t.Fatalf("catalog not saved: %v", prov.Catalog)
	}
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "default",
			"providers": []map[string]any{{
				"id": "default", "label": "Renamed", "base_url": "http://endpoint.invalid/v1",
				"model": "m2", "timeout_seconds": 60,
			}},
		},
	}, http.StatusOK)
	prov, _ = h.app.Config.Provider("default")
	if len(prov.Catalog) != 2 {
		t.Fatalf("omitting catalog wiped it: %v", prov.Catalog)
	}

	// an explicit empty string clears it
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "default",
			"providers": []map[string]any{{
				"id": "default", "base_url": "http://endpoint.invalid/v1",
				"model": "m2", "api_key": "",
			}},
		},
	}, http.StatusOK)
	prov, _ = h.app.Config.Provider("default")
	if prov.APIKey != "" {
		t.Fatalf("an explicit empty key did not clear it: %q", prov.APIKey)
	}
}

func TestSettingsKeepsBothProvidersWhenANewRowReusesAnExistingID(t *testing.T) {
	h := newHarness(t)
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "provider-2",
			"providers": []map[string]any{
				{"id": "provider-2", "label": "First", "base_url": "http://first.invalid/v1", "model": "m1"},
				{"id": "provider-2", "label": "Second", "base_url": "http://second.invalid/v1", "model": "m2"},
			},
		},
	}, http.StatusOK)
	saved := h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)
	providers := saved["settings"].(map[string]any)["models"].(map[string]any)["providers"].([]any)
	if len(providers) != 2 {
		t.Fatalf("saving two endpoints kept %d providers: %v", len(providers), providers)
	}
	first := providers[0].(map[string]any)
	second := providers[1].(map[string]any)
	if first["id"] == second["id"] || first["base_url"] != "http://first.invalid/v1" || second["base_url"] != "http://second.invalid/v1" {
		t.Fatalf("duplicate ids overwrote an endpoint: %v", providers)
	}
}

func TestSwitchingAProviderOffHidesItFromTheComposer(t *testing.T) {
	h := newHarness(t)
	off := h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "default",
			"providers": []map[string]any{
				{"id": "default", "label": "Main", "base_url": "http://endpoint.invalid/v1", "model": "m", "timeout_seconds": 60},
				{"id": "debug", "label": "Debug", "base_url": "http://debug.invalid/v1", "model": "probe", "catalog": []string{"probe"}, "enabled": false},
			},
		},
	}, http.StatusOK)
	providers := off["settings"].(map[string]any)["models"].(map[string]any)["providers"].([]any)
	debug := providers[1].(map[string]any)
	if debug["enabled"] != false {
		t.Fatalf("settings must say the endpoint is off: %+v", debug)
	}
	if providers[0].(map[string]any)["enabled"] != true {
		t.Fatalf("the other endpoint stays on: %+v", providers[0])
	}

	listed := h.json(http.MethodGet, "/api/models", nil, http.StatusOK)
	for _, row := range listed["models"].([]any) {
		if row.(map[string]any)["provider_id"] == "debug" {
			t.Fatalf("composer listed a hidden endpoint: %+v", listed["models"])
		}
	}

	// A save that does not mention the switch must not turn it back on.
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "default",
			"providers": []map[string]any{
				{"id": "default", "label": "Main", "base_url": "http://endpoint.invalid/v1", "model": "m", "timeout_seconds": 60},
				{"id": "debug", "label": "Debug", "base_url": "http://debug.invalid/v1", "model": "probe"},
			},
		},
	}, http.StatusOK)
	prov, ok := h.app.Config.Provider("debug")
	if !ok || prov.Listed() {
		t.Fatalf("omitting the switch turned it back on: %+v", prov)
	}

	id := h.newThread()
	h.json(http.MethodPatch, "/api/threads/"+id, map[string]any{
		"provider_id": "debug", "model": "probe",
	}, http.StatusOK)
	th, err := h.app.Store.GetThread(id)
	if err != nil {
		t.Fatal(err)
	}
	if th.ProviderID != "debug" || th.Model != "probe" {
		t.Fatalf("a conversation already on a hidden endpoint must keep it: %+v", th)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{
			"default": "default",
			"providers": []map[string]any{
				{"id": "default", "label": "Main", "base_url": "http://endpoint.invalid/v1", "model": "m", "enabled": false},
			},
		},
	}, http.StatusOK)
	kept, ok := h.app.Config.DefaultProvider()
	if !ok || kept.Listed() {
		t.Fatal("the last endpoint must remain off when explicitly saved")
	}
	back := h.json(http.MethodGet, "/api/models", nil, http.StatusOK)
	if len(back["models"].([]any)) != 0 {
		t.Fatal("the composer listed a disabled endpoint")
	}
}

func TestSettingsRejectsInvalidSubagentCapWithoutSaving(t *testing.T) {
	h := newHarness(t)
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"swarm": map[string]any{"max_concurrent": 2},
	}, http.StatusOK)
	before, err := os.ReadFile(h.app.Config.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{0, -1, 1.5} {
		h.json(http.MethodPut, "/api/settings", map[string]any{
			"swarm": map[string]any{"max_concurrent": value, "agent_timeout_seconds": 500},
		}, http.StatusBadRequest)
		after, err := os.ReadFile(h.app.Config.Path())
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) || h.app.Config.SwarmSnapshot().MaxConcurrent != 2 {
			t.Fatalf("bad cap %v changed saved settings", value)
		}
	}
	for _, fields := range []map[string]any{
		{"agent_timeout_seconds": 61},
		{"max_concurrent": nil, "agent_timeout_seconds": 62},
	} {
		h.json(http.MethodPut, "/api/settings", map[string]any{"swarm": fields}, http.StatusOK)
		if got := h.app.Config.SwarmSnapshot().MaxConcurrent; got != 2 {
			t.Fatalf("partial save changed the cap to %d", got)
		}
	}
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"swarm": map[string]any{"max_concurrent": 1},
	}, http.StatusOK)
	if got := h.app.Config.SwarmSnapshot().MaxConcurrent; got != 1 {
		t.Fatalf("minimum cap did not apply: %d", got)
	}
}

func TestSettingsPersistAndValidate(t *testing.T) {
	h := newHarness(t)
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"swarm": map[string]any{"max_concurrent": 3, "agent_timeout_seconds": 42,
			"max_turns": 9, "manager_max_iterations": 11, "progress_interval_seconds": 7,
			"delta_coalesce_ms": 16, "auto_title": true,
			"title_provider": "default", "title_model": "tiny",
			"auto_compact_tokens": 12000},
		"tools": map[string]any{"disabled": []string{"exec"}, "web_search_max_results": 5},
		"log":   map[string]any{"level": "debug"},
	}, http.StatusOK)

	if h.app.Config.Swarm.MaxConcurrent != 3 || h.app.Config.Swarm.AgentTimeoutSeconds != 42 {
		t.Fatalf("swarm settings not applied: %+v", h.app.Config.Swarm)
	}
	if h.app.Config.Swarm.ProgressIntervalSeconds != 7 {
		t.Fatalf("progress interval not applied: %+v", h.app.Config.Swarm)
	}
	if h.app.Config.Swarm.DeltaCoalesceMS != 16 {
		t.Fatalf("delta coalesce not applied: %+v", h.app.Config.Swarm)
	}
	if !h.app.Config.Swarm.AutoTitle {
		t.Fatal("auto_title not applied")
	}
	if h.app.Config.Swarm.ComposerPredictions {
		t.Fatal("an older swarm save omitted composer_predictions and turned the next step on")
	}
	if h.app.Config.Swarm.TitleProvider != "default" || h.app.Config.Swarm.TitleModel != "tiny" {
		t.Fatalf("title pin not applied: %+v", h.app.Config.Swarm)
	}
	if h.app.Config.Swarm.AutoCompactTokens != 12000 {
		t.Fatalf("auto-compact token budget not applied: %+v", h.app.Config.Swarm)
	}
	if !h.app.Config.Tools.IsDisabled("exec") {
		t.Fatal("tool toggle not applied")
	}
	// and they survive a restart, because they were written to the file
	raw, err := os.ReadFile(h.app.Config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "exec") {
		t.Fatalf("settings were not persisted to disk:\n%s", raw)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"models": map[string]any{"default": "x", "providers": []map[string]any{}},
	}, http.StatusBadRequest)
	resp := h.do(http.MethodPut, "/api/settings", "not an object")
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("garbage body accepted: %d", resp.StatusCode)
	}
}

// An older Settings client can save the swarm section after the experiment
// was enabled in config.yaml or by another API client.
func TestSettingsPreservesReasoningOutputRecoveryChoice(t *testing.T) {
	h := newHarness(t)
	const key = "recover_reasoning_output_limit"
	const effortKey = "reasoning_output_recovery_effort"
	for _, step := range []struct {
		name        string
		put         map[string]any
		wantEnabled bool
		wantEffort  string
	}{
		{name: "default off"},
		{name: "explicit enable", put: map[string]any{key: true, effortKey: " LOW "}, wantEnabled: true, wantEffort: config.ReasoningLow},
		{name: "omitted", put: map[string]any{"max_concurrent": 3}, wantEnabled: true, wantEffort: config.ReasoningLow},
		{name: "null", put: map[string]any{key: nil, effortKey: nil}, wantEnabled: true, wantEffort: config.ReasoningLow},
		{name: "explicit disable", put: map[string]any{key: false, effortKey: ""}},
		{name: "invalid effort normalized", put: map[string]any{effortKey: "unknown"}},
	} {
		if step.put != nil {
			h.json(http.MethodPut, "/api/settings", map[string]any{"swarm": step.put}, http.StatusOK)
		}
		out := h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)
		swarm := out["settings"].(map[string]any)["swarm"].(map[string]any)
		got, exists := swarm[key]
		if exists != step.wantEnabled || (exists && got != true) {
			t.Errorf("%s: GET %s = %v (present %t), want enabled %t", step.name, key, got, exists, step.wantEnabled)
		}
		if got, exists := swarm[effortKey]; exists != (step.wantEffort != "") || (exists && got != step.wantEffort) {
			t.Errorf("%s: GET %s = %v (present %t), want %q", step.name, effortKey, got, exists, step.wantEffort)
		}
		reloaded, err := config.Load(h.app.Config.DataDir())
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.Swarm.ReasoningOutputRecoveryEffort != step.wantEffort {
			t.Errorf("%s: reloaded %s = %q, want %q", step.name, effortKey, reloaded.Swarm.ReasoningOutputRecoveryEffort, step.wantEffort)
		}
		if reloaded.Swarm.RecoverReasoningOutputLimit != step.wantEnabled {
			t.Errorf("%s: reloaded %s = %t, want %t", step.name, key, reloaded.Swarm.RecoverReasoningOutputLimit, step.wantEnabled)
		}
	}
}

func TestSettingsPreservesScheduleAnswerCheckChoices(t *testing.T) {
	h := newHarness(t)
	const enabled = "schedule_answer_check"
	const model = "schedule_answer_model"
	for _, step := range []struct {
		put         map[string]any
		wantEnabled bool
		wantModel   string
	}{
		{nil, true, config.ScheduleAnswerChat},
		{map[string]any{enabled: false, model: " DECISION "}, false, config.ScheduleAnswerDecision},
		{map[string]any{"max_concurrent": 3}, false, config.ScheduleAnswerDecision},
		{map[string]any{enabled: nil, model: nil}, false, config.ScheduleAnswerDecision},
		{map[string]any{enabled: true}, true, config.ScheduleAnswerDecision},
		{map[string]any{model: config.ScheduleAnswerAuto}, true, config.ScheduleAnswerAuto},
	} {
		if step.put != nil {
			h.json(http.MethodPut, "/api/settings", map[string]any{"swarm": step.put}, http.StatusOK)
		}
		out := h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)
		swarm := out["settings"].(map[string]any)["swarm"].(map[string]any)
		if swarm[enabled] != step.wantEnabled || swarm[model] != step.wantModel {
			t.Fatalf("after save %v, GET settings = %v/%v, want %t/%s", step.put, swarm[enabled], swarm[model], step.wantEnabled, step.wantModel)
		}
		reloaded, err := config.Load(h.app.Config.DataDir())
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.Swarm.ScheduleAnswerCheck != step.wantEnabled || reloaded.Swarm.ScheduleAnswerModel != step.wantModel {
			t.Fatalf("after save %v, disk settings = %v/%v, want %t/%s", step.put, reloaded.Swarm.ScheduleAnswerCheck, reloaded.Swarm.ScheduleAnswerModel, step.wantEnabled, step.wantModel)
		}
	}
}

// A language switch is a PUT of only ui, so it must not wipe swarm settings,
// and GET /api/meta must report the pin so the next load paints Chinese
// before Settings is opened.
func TestLocaleRoundTripsThroughSettingsAndMeta(t *testing.T) {
	h := newHarness(t)
	before := h.app.Config.Swarm.MaxConcurrent
	out := h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{"locale": "zh"},
	}, http.StatusOK)
	settings, _ := out["settings"].(map[string]any)
	ui, _ := settings["ui"].(map[string]any)
	if ui["locale"] != "zh" {
		t.Fatalf("settings did not echo the language: %v", out)
	}
	if h.app.Config.UI.Locale != "zh" {
		t.Fatalf("locale not stored: %+v", h.app.Config.UI)
	}
	if h.app.Config.Swarm.MaxConcurrent != before {
		t.Fatalf("a language PUT must not rewrite swarm: %+v", h.app.Config.Swarm)
	}
	meta := h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)
	if meta["locale"] != "zh" {
		t.Fatalf("meta must report the pin so boot can apply it: %v", meta["locale"])
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{"locale": "nope"},
	}, http.StatusOK)
	if h.app.Config.UI.Locale != "system" {
		t.Fatalf("junk must become system, got %q", h.app.Config.UI.Locale)
	}
}

func TestRemoteDisplayNameRoundTripsThroughSettings(t *testing.T) {
	h := newHarness(t)
	got := h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)
	settings, _ := got["settings"].(map[string]any)
	remote, _ := settings["remote"].(map[string]any)
	seeded, _ := remote["display_name"].(string)
	if strings.TrimSpace(seeded) == "" {
		t.Fatal("GET must seed a computer name so the phone chip is not a hash")
	}
	for _, leak := range []string{"Office", "MacBook Pro", "iMac", "codex-apps"} {
		if seeded == leak {
			t.Fatalf("seeded name must not be a sample label %q", leak)
		}
	}
	out := h.json(http.MethodPut, "/api/settings", map[string]any{
		"remote": map[string]any{
			"enabled":       false,
			"hub_url":       "",
			"display_name":  "Lab bench",
			"thread_limit":  5,
			"summary_chars": 280,
			"open_turns":    6,
			"event_chars":   4000,
			"watch_events":  80,
			"keep_awake":    true,
		},
	}, http.StatusOK)
	settings, _ = out["settings"].(map[string]any)
	remote, _ = settings["remote"].(map[string]any)
	if remote["display_name"] != "Lab bench" {
		t.Fatalf("settings did not echo the computer name: %v", remote)
	}
	if h.app.Config.Remote.DisplayName != "Lab bench" {
		t.Fatalf("display name not stored: %+v", h.app.Config.Remote)
	}
}

// Font, size and column width ride the same ui object as locale. A
// language-only PUT must not reset them; GET /api/meta must report them so
// the next load paints before Settings is opened.
func TestUIChromeRoundTripsThroughSettingsAndMeta(t *testing.T) {
	h := newHarness(t)
	before := h.app.Config.Swarm.MaxConcurrent
	out := h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{
			"font":          "serif",
			"font_size":     "large",
			"content_width": "full",
		},
	}, http.StatusOK)
	settings, _ := out["settings"].(map[string]any)
	ui, _ := settings["ui"].(map[string]any)
	if ui["font"] != "serif" || ui["font_size"] != "large" || ui["content_width"] != "full" {
		t.Fatalf("settings did not echo chrome: %v", out)
	}
	if ui["locale"] != "system" {
		t.Fatalf("a font PUT must keep the language: %v", ui)
	}
	if ui["palette"] != "zwai" {
		t.Fatalf("a font PUT must keep the default palette: %v", ui)
	}
	if h.app.Config.UI.Font != "serif" || h.app.Config.UI.FontSize != "large" ||
		h.app.Config.UI.ContentWidth != "full" {
		t.Fatalf("chrome not stored: %+v", h.app.Config.UI)
	}
	if h.app.Config.Swarm.MaxConcurrent != before {
		t.Fatalf("a chrome PUT must not rewrite swarm: %+v", h.app.Config.Swarm)
	}

	meta := h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)
	metaUI, _ := meta["ui"].(map[string]any)
	if metaUI["font"] != "serif" || metaUI["font_size"] != "large" ||
		metaUI["content_width"] != "full" {
		t.Fatalf("meta must report chrome so boot can apply it: %v", meta["ui"])
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{"locale": "zh"},
	}, http.StatusOK)
	if h.app.Config.UI.Locale != "zh" {
		t.Fatalf("locale not stored: %+v", h.app.Config.UI)
	}
	if h.app.Config.UI.Font != "serif" || h.app.Config.UI.ContentWidth != "full" {
		t.Fatalf("a language PUT must not reset chrome: %+v", h.app.Config.UI)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{"font": "nope", "content_width": "wide"},
	}, http.StatusOK)
	if h.app.Config.UI.Font != "system" {
		t.Fatalf("junk font must become system, got %q", h.app.Config.UI.Font)
	}
	if h.app.Config.UI.ContentWidth != "comfortable" {
		t.Fatalf("junk width must become comfortable, got %q", h.app.Config.UI.ContentWidth)
	}
	if h.app.Config.UI.Locale != "zh" {
		t.Fatalf("a font PUT must keep the language: %+v", h.app.Config.UI)
	}
	if h.app.Config.UI.TranscriptMode != "user" {
		t.Fatalf("missing transcript mode must default to user, got %q", h.app.Config.UI.TranscriptMode)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{"transcript_mode": "developer"},
	}, http.StatusOK)
	if h.app.Config.UI.TranscriptMode != "developer" {
		t.Fatalf("transcript mode not stored: %+v", h.app.Config.UI)
	}
	if h.app.Config.UI.Locale != "zh" || h.app.Config.UI.Font != "system" {
		t.Fatalf("a transcript-mode PUT must keep chrome: %+v", h.app.Config.UI)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{"transcript_mode": "verbose"},
	}, http.StatusOK)
	if h.app.Config.UI.TranscriptMode != "user" {
		t.Fatalf("junk transcript mode must become user, got %q", h.app.Config.UI.TranscriptMode)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{"palette": "fofa"},
	}, http.StatusOK)
	if h.app.Config.UI.Palette != "fofa" {
		t.Fatalf("palette not stored: %+v", h.app.Config.UI)
	}
	if h.app.Config.UI.Locale != "zh" || h.app.Config.UI.TranscriptMode != "user" {
		t.Fatalf("a palette PUT must keep chrome: %+v", h.app.Config.UI)
	}
	meta = h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)
	metaUI, _ = meta["ui"].(map[string]any)
	if metaUI["palette"] != "fofa" {
		t.Fatalf("meta must report palette so boot can apply it: %v", meta["ui"])
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"ui": map[string]any{"palette": "codex"},
	}, http.StatusOK)
	if h.app.Config.UI.Palette != "zwai" {
		t.Fatalf("junk palette must become zwai, got %q", h.app.Config.UI.Palette)
	}
}

func TestModelsAndToolsEndpoints(t *testing.T) {
	h := newHarness(t)
	models := h.json(http.MethodGet, "/api/models", nil, http.StatusOK)
	if len(models["models"].([]any)) == 0 {
		t.Fatal("no models listed")
	}
	if models["default"] == "" {
		t.Fatal("no default model reported")
	}

	tools := h.json(http.MethodGet, "/api/tools", nil, http.StatusOK)
	catalog := tools["catalog"].([]any)
	enabled := tools["enabled"].([]any)
	if len(catalog) != 8 {
		t.Fatalf("the tool catalog has %d entries", len(catalog))
	}
	for _, item := range catalog {
		name, _ := item.(map[string]any)["name"].(string)
		switch name {
		case "ls", "tree", "glob", "grep":
			t.Fatalf("settings still lists %s", name)
		}
	}
	if len(enabled) == 0 || len(enabled) > len(catalog) {
		t.Fatalf("enabled=%d catalog=%d", len(enabled), len(catalog))
	}
	first := catalog[0].(map[string]any)
	for _, field := range []string{"name", "title", "summary", "group"} {
		if first[field] == nil || first[field] == "" {
			t.Fatalf("catalog entries must be renderable: %v", first)
		}
	}

	listed := models["models"].([]any)[0].(map[string]any)
	for _, field := range []string{"id", "provider_id", "model"} {
		if listed[field] == nil || listed[field] == "" {
			t.Fatalf("selectable models must be addressable: %v", listed)
		}
	}
	discovered := h.json(http.MethodPost, "/api/models/discover",
		map[string]any{"provider_id": "default"}, http.StatusOK)
	names := discovered["models"].([]any)
	if len(names) == 0 {
		t.Fatal("offline discover must still return a catalog")
	}
	h.json(http.MethodPost, "/api/models/discover",
		map[string]any{"provider_id": "nope"}, http.StatusBadRequest)
	// a row that has not been saved yet still lists against the URL in the form
	unsaved := h.json(http.MethodPost, "/api/models/discover",
		map[string]any{"provider_id": "nope", "base_url": "http://endpoint.invalid/v1"},
		http.StatusOK)
	if len(unsaved["models"].([]any)) == 0 {
		t.Fatal("discover against an unsaved URL returned nothing")
	}
}

// Personality is install-wide: a PUT must persist it, an omitted section
// must keep it, and an empty string must clear it.
func TestPersonalitySettingsRoundTrip(t *testing.T) {
	h := newHarness(t)
	got := h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)["settings"].(map[string]any)
	persona, ok := got["personality"].(map[string]any)
	if !ok {
		t.Fatalf("settings do not include personality: %v", got)
	}
	if persona["instructions"] != "" {
		t.Fatalf("a fresh install has no personality, got %v", persona)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"personality": map[string]any{"instructions": "prefer compact replies"},
	}, http.StatusOK)
	reread := h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)["settings"].(map[string]any)["personality"].(map[string]any)
	if reread["instructions"] != "prefer compact replies" {
		t.Fatalf("personality not persisted: %v", reread)
	}

	before := h.app.Config.Swarm.MaxConcurrent
	h.json(http.MethodPut, "/api/settings", map[string]any{
		"swarm": map[string]any{"max_concurrent": before},
	}, http.StatusOK)
	kept := h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)["settings"].(map[string]any)["personality"].(map[string]any)
	if kept["instructions"] != "prefer compact replies" {
		t.Fatalf("omitting personality wiped it: %v", kept)
	}

	h.json(http.MethodPut, "/api/settings", map[string]any{
		"personality": map[string]any{"instructions": ""},
	}, http.StatusOK)
	cleared := h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)["settings"].(map[string]any)["personality"].(map[string]any)
	if cleared["instructions"] != "" {
		t.Fatalf("empty instructions did not clear personality: %v", cleared)
	}
}

// A tab that read /api/meta before another window saved a theme must not
// overwrite that choice with its old localStorage value.
func TestThemeMigrationKeepsAThemeAlreadyStored(t *testing.T) {
	h := newHarness(t)
	theme := func(out map[string]any) any {
		settings, _ := out["settings"].(map[string]any)
		ui, _ := settings["ui"].(map[string]any)
		return ui["theme"]
	}
	migrate := map[string]any{"ui": map[string]any{"theme": "light", "theme_if_unset": true}}
	if got := theme(h.json(http.MethodPut, "/api/settings", migrate, http.StatusOK)); got != "light" {
		t.Fatalf("a migration into an unset theme must store it: %v", got)
	}
	h.json(http.MethodPut, "/api/settings", map[string]any{"ui": map[string]any{"theme": "dark"}}, http.StatusOK)
	if got := theme(h.json(http.MethodPut, "/api/settings", migrate, http.StatusOK)); got != "dark" {
		t.Fatalf("a migration must not replace an explicit choice: %v", got)
	}
	if h.app.Config.UI.Theme != "dark" {
		t.Fatalf("stored theme: %q", h.app.Config.UI.Theme)
	}
}
