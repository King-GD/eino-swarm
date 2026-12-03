package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestModelTimeoutSettingsSurviveManagedSaveAndReload(t *testing.T) {
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Models.Providers[0].BaseURL = "https://local-only.invalid/v1"
	cfg.Models.Providers[0].Model = "local-only-model"
	cfg.Models.Providers[0].APIKey = "local-only-key"
	cfg.Models.Providers[0].FirstByteTimeoutSeconds = 19
	cfg.Models.AccountModel = "saved-account-selection"
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pool := provider.New(cfg)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(cfg, st, pool, log)
	defer eng.Shutdown()
	srv, err := New(Options{Engine: eng, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	source, err := provider.NewAccountProfile("gateway:0123456789abcdef0123456789abcdef", "https://gate.invalid/v1",
		"managed-session", provider.AccountProfile{Label: "Managed fixture"})
	if err != nil {
		t.Fatal(err)
	}
	pool.SetAccountSource(source)

	call := func(method, body string, wantStatus int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		srv.Handler().ServeHTTP(w, req)
		if w.Code != wantStatus {
			t.Fatalf("%s returned %d, want %d: %s", method, w.Code, wantStatus, w.Body.String())
		}
		return w
	}
	check := func(w *httptest.ResponseRecorder, want config.ModelTimeoutConfig) {
		t.Helper()
		var response struct {
			Settings struct {
				ModelTimeouts *config.ModelTimeoutConfig `json:"model_timeouts"`
				Models        struct {
					Providers []json.RawMessage `json:"providers"`
				} `json:"models"`
			} `json:"settings"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		got := response.Settings.ModelTimeouts
		if got == nil || *got != want || len(response.Settings.Models.Providers) != 0 {
			t.Fatalf("managed model view = %+v, want local limits %+v and no private providers", response.Settings, want)
		}
		for _, private := range []string{"local-only", "saved-account-selection", "managed-session"} {
			if strings.Contains(w.Body.String(), private) {
				t.Fatalf("settings leaked %q", private)
			}
		}
	}
	unset := config.ModelTimeoutConfig{}
	saved := config.ModelTimeoutConfig{FirstByteTimeoutSeconds: 90, StreamIdleTimeoutSeconds: 45}
	check(call(http.MethodGet, "", http.StatusOK), unset)
	check(call(http.MethodPut, `{"model_timeouts":{"first_byte_timeout_seconds":90,"stream_idle_timeout_seconds":45}}`, http.StatusOK), saved)
	check(call(http.MethodPut, `{"model_timeouts":{"first_byte_timeout_seconds":null},"ui":{"locale":"zh"}}`, http.StatusOK), saved)
	check(call(http.MethodPut, `{"model_timeouts":{"stream_idle_timeout_seconds":null}}`, http.StatusOK), saved)
	check(call(http.MethodPut, `{"model_timeouts":{}}`, http.StatusOK), saved)
	check(call(http.MethodPut, `{"model_timeouts":null}`, http.StatusOK), saved)
	for _, body := range []string{
		`{"model_timeouts":{"first_byte_timeout_seconds":-1},"ui":{"locale":"en"}}`,
		`{"model_timeouts":{"first_byte_timeout_seconds":9223372037},"ui":{"locale":"en"}}`,
		`{"model_timeouts":{"stream_idle_timeout_seconds":-1},"ui":{"locale":"en"}}`,
		`{"model_timeouts":{"stream_idle_timeout_seconds":9223372037},"ui":{"locale":"en"}}`,
		`{"model_timeouts":{"first_byte_timeout_seconds":1.5},"ui":{"locale":"en"}}`,
	} {
		call(http.MethodPut, body, http.StatusBadRequest)
	}
	call(http.MethodPut, `{"model_timeouts":{"first_byte_timeout_seconds":120},"models":{"account_model":"different"}}`, http.StatusForbidden)
	check(call(http.MethodGet, "", http.StatusOK), saved)

	// Save only the local transport preference. Even a managed save must leave
	// hidden selections valid for a future LOCAL session.
	disk, err := config.Load(cfg.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	row, ok := disk.Provider(config.DefaultProviderID)
	if !ok || row.Model != "local-only-model" || row.APIKey != "local-only-key" || row.FirstByteTimeoutSeconds != 19 ||
		disk.Models.AccountModel != "saved-account-selection" || disk.UI.Locale != "zh" {
		t.Fatalf("transport save changed a different preference: model %q, provider wait %d, locale %q",
			disk.Models.AccountModel, row.FirstByteTimeoutSeconds, disk.UI.Locale)
	}
	if got := disk.ModelTimeoutsSnapshot(); got != saved {
		t.Fatalf("reopened model limits = %+v, want %+v", got, saved)
	}
	firstReset := config.ModelTimeoutConfig{StreamIdleTimeoutSeconds: 45}
	check(call(http.MethodPut, `{"model_timeouts":{"first_byte_timeout_seconds":0}}`, http.StatusOK), firstReset)
	check(call(http.MethodPut, `{"model_timeouts":{"stream_idle_timeout_seconds":0}}`, http.StatusOK), unset)
	check(call(http.MethodGet, "", http.StatusOK), unset)
}
