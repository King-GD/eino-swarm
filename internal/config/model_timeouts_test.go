package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestModelTimeoutsLoadAndRejectDurationOverflow(t *testing.T) {
	max := strconv.FormatInt(maxTimeoutSeconds, 10)
	overflow := strconv.FormatInt(maxTimeoutSeconds+1, 10)
	for _, tc := range []struct {
		name, source string
		want         ModelTimeoutConfig
		invalid      bool
	}{
		{name: "old config", source: "models: {}\n"},
		{name: "reset", source: "model_timeouts: {first_byte_timeout_seconds: 0, stream_idle_timeout_seconds: 0}\n"},
		{name: "unset", source: "model_timeouts: null\n"},
		{name: "separate values", source: "model_timeouts: {first_byte_timeout_seconds: 5, stream_idle_timeout_seconds: 120}\n",
			want: ModelTimeoutConfig{FirstByteTimeoutSeconds: 5, StreamIdleTimeoutSeconds: 120}},
		{name: "maximum", source: "model_timeouts: {first_byte_timeout_seconds: " + max + "}\n",
			want: ModelTimeoutConfig{FirstByteTimeoutSeconds: int(maxTimeoutSeconds)}},
		{name: "negative first byte", source: "model_timeouts: {first_byte_timeout_seconds: -1}\n", invalid: true},
		{name: "negative idle", source: "model_timeouts: {stream_idle_timeout_seconds: -1}\n", invalid: true},
		{name: "first byte overflow", source: "model_timeouts: {first_byte_timeout_seconds: " + overflow + "}\n", invalid: true},
		{name: "idle overflow", source: "model_timeouts: {stream_idle_timeout_seconds: " + overflow + "}\n", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(tc.source), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(dir)
			if tc.invalid {
				if !errors.Is(err, ErrTimeoutSettings) {
					t.Fatalf("invalid local limits returned %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.ModelTimeoutsSnapshot(); got != tc.want {
				t.Fatalf("limits = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPhoneTimeoutSettingsExposeConfiguredAndEffectiveFirstByte(t *testing.T) {
	cfg := Default()
	cfg.Models.Providers[0].FirstByteTimeoutSeconds = 19
	cfg.Models.Providers[0].TimeoutSeconds = 21
	for _, tc := range []struct {
		name      string
		limits    ModelTimeoutConfig
		effective int
	}{
		{name: "no override", effective: 19},
		{name: "shared first byte", limits: ModelTimeoutConfig{FirstByteTimeoutSeconds: 90}, effective: 90},
		{name: "shared idle", limits: ModelTimeoutConfig{StreamIdleTimeoutSeconds: 11}, effective: 19},
		{name: "both clocks", limits: ModelTimeoutConfig{FirstByteTimeoutSeconds: 90, StreamIdleTimeoutSeconds: 11}, effective: 90},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.ModelTimeouts = tc.limits
			settings := cfg.Timeouts()
			row := settings.Providers[0]
			if row.FirstByteTimeoutSeconds != 19 || row.EffectiveFirstByteTimeoutSeconds != tc.effective || row.TimeoutSeconds != 21 {
				t.Fatalf("provider configuration or effective initial wait = %+v", row)
			}
			raw, err := json.Marshal(settings)
			if err != nil {
				t.Fatal(err)
			}
			var view map[string]json.RawMessage
			if err := json.Unmarshal(raw, &view); err != nil {
				t.Fatal(err)
			}
			overrides, shown := view["model_timeouts"]
			if tc.limits == (ModelTimeoutConfig{}) {
				if shown {
					t.Fatalf("inherited waits must use the old wire shape: %s", raw)
				}
				return
			}
			var got ModelTimeoutConfig
			if err := json.Unmarshal(overrides, &got); err != nil || got != tc.limits {
				t.Fatalf("active overrides = %+v, err = %v", got, err)
			}
		})
	}
}
