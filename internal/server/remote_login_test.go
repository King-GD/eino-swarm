package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/server"
)

func configureLoginGateway(t *testing.T, h *harness, origin, mode string, enabled bool) {
	t.Helper()
	if err := h.app.Config.Update(func(cfg *config.Config) error {
		cfg.Remote.HubURL = origin
		cfg.Remote.AuthMode = mode
		cfg.Remote.Enabled = enabled
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAccountLoginHeadlessRoutesStillRefuseManualCredential(t *testing.T) {
	h := newHarness(t)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "not approved", http.StatusConflict) }))
	defer gateway.Close()
	configureLoginGateway(t, h, gateway.URL, config.RemoteAuthAccount, true)
	h.json(http.MethodPost, "/api/remote/login", map[string]any{}, http.StatusAccepted)
	h.json(http.MethodPut, "/api/remote/token", map[string]any{"token": "cannot-bypass-account-approval"}, http.StatusForbidden)
	if h.app.Config.HasHostToken() {
		t.Fatal("manual token bypassed account authorization")
	}
	h.json(http.MethodDelete, "/api/remote/login", nil, http.StatusOK)
	status := h.json(http.MethodGet, "/api/remote/status", nil, http.StatusOK)
	if status["auth_mode"] != "account" || status["login_available"] != true {
		t.Fatalf("unsafe capabilities: %v", status)
	}
}

func TestAccountLoginLocalLoginUsesStrictIntentAndSafeStatus(t *testing.T) {
	h := newHarness(t)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "not approved", http.StatusConflict) }))
	defer gateway.Close()
	configureLoginGateway(t, h, gateway.URL, config.RemoteAuthAccount, true)
	service, err := server.New(server.Options{Engine: h.app.Engine, Mode: server.ModeDesktop, OpenURL: func(string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	service.SetRemote(h.app.Remote)
	local := httptest.NewServer(service.Handler())
	defer local.Close()
	defer h.app.Remote.Stop()
	for _, body := range []string{`null`, `{"new_device":true}`, `{"new_device":true,"confirmed":false}`, `{"candidate_token":"must-not-enter-ui"}`, `{"open_browser":"true"}`, `{} {}`, `{`} {
		response, err := local.Client().Post(local.URL+"/api/remote/login", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("unsafe login intent accepted with %d", response.StatusCode)
		}
	}
	configureLoginGateway(t, h, gateway.URL, config.RemoteAuthIndependent, true)
	response, err := local.Client().Post(local.URL+"/api/remote/login", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusConflict {
		t.Fatal("legacy mode accepted account login")
	}
	configureLoginGateway(t, h, gateway.URL, config.RemoteAuthAccount, true)
	response, err = local.Client().Post(local.URL+"/api/remote/login", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("login was not accepted: %d %s", response.StatusCode, raw)
	}
	for _, private := range []string{"candidate_token", "device_code", "code_verifier", "pending-host-token"} {
		if strings.Contains(string(raw), private) {
			t.Fatal("private material appeared in local response")
		}
	}
	request, _ := http.NewRequest(http.MethodDelete, local.URL+"/api/remote/login", nil)
	cancelled, err := local.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelled.Body.Close()
	var status map[string]any
	if err := json.NewDecoder(cancelled.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if status["login_available"] != true || status["login"].(map[string]any)["state"] != "cancelled" {
		t.Fatal("cancel did not return safe current status")
	}
}

func TestAccountLoginCancelReturnsOriginalAccountThenAllowsLogout(t *testing.T) {
	h := newHarness(t)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/start"):
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/logout"):
			_, _ = io.WriteString(w, `{"data":{"logged_out":true}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gateway.Close()
	defer h.app.Remote.Stop()
	installHTTPLogoutAccount(t, h.app.Config, gateway.URL)
	h.json(http.MethodPost, "/api/remote/login", map[string]any{}, http.StatusAccepted)
	for _, method := range []string{http.MethodDelete, http.MethodGet} {
		path := "/api/remote/login"
		if method == http.MethodGet {
			path = "/api/remote/status"
		}
		status := h.json(method, path, nil, http.StatusOK)
		login := status["login"].(map[string]any)
		if status["has_token"] != true || login["state"] != "authorized" || login["username"] != "account" || login["user_code"] != nil {
			t.Fatalf("%s did not restore the account: %v", method, status)
		}
	}
	out := h.json(http.MethodPost, "/api/remote/logout", map[string]any{}, http.StatusOK)
	if out["has_token"] != false || out["login"].(map[string]any)["state"] != "signed_out" {
		t.Fatal("could not sign out after cancelling a replacement")
	}
}
