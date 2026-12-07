package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/timing"
)

const (
	accountModelsToken    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	accountModelsSourceID = "gateway:0123456789abcdef0123456789abcdef"
)

// accountGateway is a loopback stand-in for the server's desktop model routes.
type accountGateway struct {
	t         *testing.T
	server    *httptest.Server
	mu        sync.Mutex
	bootstrap func(w http.ResponseWriter, r *http.Request)
	catalog   func(w http.ResponseWriter, r *http.Request)
	requests  []string
	auths     []string
	extra     func(w http.ResponseWriter, r *http.Request) bool
}

func newAccountGateway(t *testing.T) *accountGateway {
	g := &accountGateway{t: t}
	g.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.requests = append(g.requests, r.URL.RequestURI())
		g.auths = append(g.auths, r.Header.Get("Authorization"))
		bootstrap, catalog, extra := g.bootstrap, g.catalog, g.extra
		g.mu.Unlock()
		switch r.URL.Path {
		case "/client/desktop/v1/bootstrap":
			recorded := httptest.NewRecorder()
			bootstrap(recorded, r)
			var body map[string]any
			if recorded.Code == http.StatusOK && json.Unmarshal(recorded.Body.Bytes(), &body) == nil {
				if data, ok := body["data"].(map[string]any); ok {
					if _, present := data["capabilities_url"]; !present {
						data["capabilities_url"] = g.server.URL + "/client/models/v1/capabilities"
					}
					recorded.Body.Reset()
					_ = json.NewEncoder(recorded.Body).Encode(body)
				}
			}
			for key, values := range recorded.Header() {
				w.Header()[key] = values
			}
			w.WriteHeader(recorded.Code)
			_, _ = w.Write(recorded.Body.Bytes())
		case "/client/desktop/v1/models":
			catalog(w, r)
		default:
			if extra != nil && extra(w, r) {
				return
			}
			if r.URL.Path == "/client/models/v1/capabilities" {
				capabilities := map[string]provider.RoleCapability{}
				for _, role := range config.ModelRoles() {
					capabilities[role] = provider.RoleCapability{Supported: true, Available: true, Configurable: true, Endpoints: provider.ImplementedEndpoints(role)}
				}
				source := &provider.SourceCapabilities{Authorized: true, Available: true, Configurable: true, Capabilities: capabilities}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": provider.ClientCapabilities{Version: 1, ModelRolesVersion: 3, Sources: map[string]*provider.SourceCapabilities{"preset": source, "gateway": source}}})
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(g.server.Close)
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) { g.writeBootstrap(w, g.server.URL, true) }
	g.catalog = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"server-model","context_length":64000},{"id":"server-model-2"}]}`)
	}
	return g
}

func (g *accountGateway) writeBootstrap(w http.ResponseWriter, base string, access bool) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
		"user": map[string]any{"id": strings.Repeat("2", 32), "username": "Account", "display_name": "Account Name"}, "host_id": strings.Repeat("1", 32),
		"models": map[string]any{
			"source_id": accountModelsSourceID, "source_kind": "gateway", "label": "Server", "execution": "desktop",
			"api_base_url": base + "/client/desktop/v1", "catalog_url": base + "/client/desktop/v1/models", "api_access_enabled": access,
		},
	}})
}

func (g *accountGateway) seen() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.requests...)
}

func TestAccountBootstrapRequestsExpandedRolesWithoutChangingCatalogRequests(t *testing.T) {
	g := newAccountGateway(t)
	var bootstraps, catalogs atomic.Int32
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-AIGateway-Model-Roles") != "3" {
			t.Error("bootstrap did not negotiate the expanded role set")
		}
		bootstraps.Add(1)
		g.writeBootstrap(w, g.server.URL, true)
	}
	original := g.catalog
	g.catalog = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-AIGateway-Model-Roles") != "" {
			t.Error("bootstrap negotiation leaked to the model catalog")
		}
		catalogs.Add(1)
		original(w, r)
	}
	am, _, _ := accountModelsFixture(t, g)
	if state := am.Refresh(t.Context()); state.State != AccountReady || bootstraps.Load() != 1 || catalogs.Load() != 1 {
		t.Fatalf("refresh did not cross both HTTP adapters: %+v", state)
	}
}

func accountModelsFixture(t *testing.T, g *accountGateway) (*AccountModels, *provider.Pool, *config.Config) {
	t.Helper()
	return accountModelsFixtureWithClock(t, g, nil)
}

func accountModelsFixtureWithClock(t *testing.T, g *accountGateway, clock timing.Clock) (*AccountModels, *provider.Pool, *config.Config) {
	t.Helper()
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(next *config.Config) error {
		next.Remote.AuthMode = config.RemoteAuthAccount
		next.Remote.HubURL = g.server.URL
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	signInAccount(t, cfg, g.server.URL)
	pool := provider.NewWithBackoffClock(cfg, clock)
	return NewAccountModels(cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil))), pool, cfg
}

func signInAccount(t *testing.T, cfg *config.Config, origin string) {
	t.Helper()
	path, err := cfg.StageRemoteToken(accountModelsToken, origin, "test-public-key")
	if err != nil {
		t.Fatal(err)
	}
	err = cfg.ActivateRemoteToken(path, config.RemoteCredential{
		Token: accountModelsToken, Origin: origin, Authorized: true,
		HostID: strings.Repeat("1", 32), UserID: strings.Repeat("2", 32), Username: "Account", DisplayName: "Account Name",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func signOutAccount(t *testing.T, cfg *config.Config) {
	t.Helper()
	if err := os.Remove(filepath.Join(cfg.RemoteDir(), "host_token")); err != nil {
		t.Fatal(err)
	}
}

func TestSignedInAccountPublishesItsModelsToTheComposer(t *testing.T) {
	g := newAccountGateway(t)
	am, pool, _ := accountModelsFixture(t, g)
	if st := am.State(); st.State != AccountPending {
		t.Fatalf("a signed-in start must not claim signed_out before its first refresh: %+v", st)
	}

	st := am.Refresh(context.Background())
	if st.State != AccountReady || st.Models != 2 || st.Label != "Server" || st.Username != "Account" || st.DisplayName != "Account Name" {
		t.Fatalf("state: %+v", st)
	}
	list := pool.List()
	if len(list) < 2 || list[0].ProviderID != accountModelsSourceID || list[0].Source != provider.SourceAccount || list[0].ContextWindow != 64000 || list[0].Model != "server-model" {
		t.Fatalf("composer rows: %+v", list)
	}
	for i, auth := range g.auths {
		if auth != "Bearer "+accountModelsToken {
			t.Fatalf("request %d used credential %q", i, auth)
		}
	}
	for _, uri := range g.seen() {
		if strings.Contains(uri, "?") || strings.Contains(uri, accountModelsToken) {
			t.Fatalf("the credential or a query reached a URL: %s", uri)
		}
	}
	raw, _ := json.Marshal(am.State())
	if strings.Contains(string(raw), accountModelsToken) || strings.Contains(string(raw), g.server.URL) {
		t.Fatalf("state leaks the credential or endpoint: %s", raw)
	}
}

// The credential must never be sent to a host the credential does not belong
// to, whatever a (compromised or misconfigured) server claims.
func TestBootstrapPointingToAnotherOriginIsRefusedBeforeAnyCredentialIsSent(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("a foreign origin received a request")
	}))
	defer other.Close()
	for name, mutate := range map[string]func(map[string]any){
		"api_base_url": func(m map[string]any) { m["api_base_url"] = other.URL + "/client/desktop/v1" },
		"catalog_url":  func(m map[string]any) { m["catalog_url"] = other.URL + "/models" },
	} {
		t.Run(name, func(t *testing.T) {
			g := newAccountGateway(t)
			g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
				rec := httptest.NewRecorder()
				g.writeBootstrap(rec, g.server.URL, true)
				var body map[string]map[string]map[string]any
				_ = json.Unmarshal(rec.Body.Bytes(), &body)
				mutate(body["data"]["models"])
				_ = json.NewEncoder(w).Encode(body)
			}
			am, pool, _ := accountModelsFixture(t, g)
			st := am.Refresh(context.Background())
			if st.State != AccountUnavailable || st.Reason != AccountReasonUnsafe || pool.AccountSourceID() != "" {
				t.Fatalf("foreign endpoint accepted: %+v", st)
			}
		})
	}
}

func TestBootstrapWithUnexpectedIdentityIsRefused(t *testing.T) {
	for name, mutate := range map[string]func(map[string]any){
		"source id":   func(m map[string]any) { m["source_id"] = "gateway:not-hex" },
		"source id 2": func(m map[string]any) { m["source_id"] = "own-provider" },
		"kind":        func(m map[string]any) { m["source_kind"] = "provider" },
		"execution":   func(m map[string]any) { m["execution"] = "phone" },
	} {
		t.Run(name, func(t *testing.T) {
			g := newAccountGateway(t)
			g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
				rec := httptest.NewRecorder()
				g.writeBootstrap(rec, g.server.URL, true)
				var body map[string]map[string]map[string]any
				_ = json.Unmarshal(rec.Body.Bytes(), &body)
				mutate(body["data"]["models"])
				_ = json.NewEncoder(w).Encode(body)
			}
			am, pool, _ := accountModelsFixture(t, g)
			if st := am.Refresh(context.Background()); st.State != AccountUnavailable || pool.AccountSourceID() != "" {
				t.Fatalf("unexpected bootstrap identity accepted: %+v", st)
			}
		})
	}
}

func TestRedirectsNeverCarryTheCredentialElsewhere(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer other.Close()
	g := newAccountGateway(t)
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL+"/x", http.StatusFound) }
	am, pool, _ := accountModelsFixture(t, g)
	if st := am.Refresh(context.Background()); st.State != AccountUnavailable || hits.Load() != 0 || pool.AccountSourceID() != "" {
		t.Fatalf("redirect followed: %+v hits=%d", st, hits.Load())
	}
}

func TestSigningOutRemovesTheProjectionAndForgetsTheCredential(t *testing.T) {
	g := newAccountGateway(t)
	am, pool, cfg := accountModelsFixture(t, g)
	if st := am.Refresh(context.Background()); st.State != AccountReady {
		t.Fatalf("setup: %+v", st)
	}
	signOutAccount(t, cfg)
	before := len(g.seen())
	st := am.Refresh(context.Background())
	if st.State != AccountSignedOut || pool.AccountSourceID() != "" || len(g.seen()) != before {
		t.Fatalf("signed-out state=%+v source=%q requests=%d->%d", st, pool.AccountSourceID(), before, len(g.seen()))
	}
	if st.Label != "" || st.Username != "" || st.Models != 0 {
		t.Fatalf("a signed-out account kept its identity: %+v", st)
	}
}

func TestCredentialForAnotherServerDoesNotSignInHere(t *testing.T) {
	g := newAccountGateway(t)
	am, pool, cfg := accountModelsFixture(t, g)
	if err := cfg.Update(func(next *config.Config) error { next.Remote.HubURL = "https://another-server.invalid"; return nil }); err != nil {
		t.Fatal(err)
	}
	if st := am.Refresh(context.Background()); st.State != AccountSignedOut || len(g.seen()) != 0 || pool.AccountSourceID() != "" {
		t.Fatalf("a credential for another origin was used: %+v", st)
	}
}

func TestAnonymousModeHasNoAccount(t *testing.T) {
	g := newAccountGateway(t)
	am, _, cfg := accountModelsFixture(t, g)
	if err := cfg.Update(func(next *config.Config) error { next.Remote.AuthMode = config.RemoteAuthIndependent; return nil }); err != nil {
		t.Fatal(err)
	}
	if st := am.Refresh(context.Background()); st.State != AccountSignedOut || len(g.seen()) != 0 {
		t.Fatalf("anonymous pairing produced an account: %+v", st)
	}
}

func TestAccountWithoutModelAccessIsExplainedNotHidden(t *testing.T) {
	g := newAccountGateway(t)
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) { g.writeBootstrap(w, g.server.URL, false) }
	am, pool, _ := accountModelsFixture(t, g)
	st := am.Refresh(context.Background())
	if st.State != AccountNoAccess || st.Username != "Account" || pool.AccountSourceID() != "" {
		t.Fatalf("state: %+v", st)
	}
	for _, uri := range g.seen() {
		if strings.HasSuffix(uri, "/models") {
			t.Fatal("the catalog was requested for an account without access")
		}
	}
}

func TestCatalogRefusalMeansNoAccessAndAnEmptyCatalogToo(t *testing.T) {
	for name, handler := range map[string]func(http.ResponseWriter, *http.Request){
		"forbidden": func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"error":"x"}`, http.StatusForbidden) },
		"empty": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"object":"list","data":[]}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := newAccountGateway(t)
			g.catalog = handler
			am, pool, _ := accountModelsFixture(t, g)
			if st := am.Refresh(context.Background()); st.State != AccountNoAccess || pool.AccountSourceID() != "" {
				t.Fatalf("state: %+v", st)
			}
		})
	}
}

// An older server has no desktop model routes. That is a state to explain, not
// a failure that breaks the rest of the app.
func TestServerWithoutDesktopModelsIsReportedAsUnsupported(t *testing.T) {
	g := newAccountGateway(t)
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	am, pool, _ := accountModelsFixture(t, g)
	if st := am.Refresh(context.Background()); st.State != AccountUnavailable || st.Reason != AccountReasonUnsupported || pool.AccountSourceID() != "" {
		t.Fatalf("state: %+v", st)
	}
}

func TestRevokedDeviceAsksForANewLogin(t *testing.T) {
	g := newAccountGateway(t)
	am, pool, _ := accountModelsFixture(t, g)
	if st := am.Refresh(context.Background()); st.State != AccountReady {
		t.Fatalf("setup: %+v", st)
	}
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{}`, http.StatusUnauthorized) }
	st := am.Refresh(context.Background())
	if st.State != AccountSignedOut || st.Reason != AccountReasonRejected || pool.AccountSourceID() != "" {
		t.Fatalf("a rejected credential kept its models: %+v", st)
	}
}

// A brief outage must not take working models away mid-conversation, but a
// first load that fails has nothing to fall back to.
func TestTransientFailureKeepsWorkingModelsOnlyWhenThereAreSome(t *testing.T) {
	g := newAccountGateway(t)
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", http.StatusBadGateway) }
	am, pool, _ := accountModelsFixture(t, g)
	if st := am.Refresh(context.Background()); st.State != AccountUnavailable || st.Reason != AccountReasonGateway || pool.AccountSourceID() != "" {
		t.Fatalf("first load: %+v", st)
	}
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) { g.writeBootstrap(w, g.server.URL, true) }
	if st := am.Refresh(context.Background()); st.State != AccountReady {
		t.Fatalf("recovery: %+v", st)
	}
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", http.StatusBadGateway) }
	st := am.Refresh(context.Background())
	if st.State != AccountReady || pool.AccountSourceID() != accountModelsSourceID || pool.ModelPolicy().Ready {
		t.Fatalf("outage lost identity or retained permission: %+v", st)
	}
}

func TestUnreachableServerIsReportedAsANetworkProblem(t *testing.T) {
	g := newAccountGateway(t)
	am, _, _ := accountModelsFixture(t, g)
	g.server.Close()
	if st := am.Refresh(context.Background()); st.State != AccountUnavailable || st.Reason != AccountReasonNetwork {
		t.Fatalf("state: %+v", st)
	}
}

func TestOversizedServerResponsesAreRefused(t *testing.T) {
	g := newAccountGateway(t)
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":"`+strings.Repeat("x", 2<<20)+`"}`)
	}
	am, _, _ := accountModelsFixture(t, g)
	if st := am.Refresh(context.Background()); st.State != AccountUnavailable {
		t.Fatalf("an unbounded response was accepted: %+v", st)
	}
}

// Logout can finish while a refresh is waiting on the server. Publishing that
// late answer would resurrect models for an account that is already gone.
// The fetch can return after the credential has already changed, and the
// change can also land in the gap after the fetch observed it. Either way the
// old catalog must not be what a reader sees, including the caller of logout.
func TestACredentialThatLeavesBeforePublishIsNotApplied(t *testing.T) {
	g := newAccountGateway(t)
	am, pool, cfg := accountModelsFixture(t, g)
	am.beforePublish = func() { signOutAccount(t, cfg) }
	st := am.Refresh(context.Background())
	if st.State != AccountSignedOut || pool.AccountSourceID() != "" {
		t.Fatalf("published a catalog after its credential was gone: %+v id=%s", st, pool.AccountSourceID())
	}
}

func TestSealDropsACatalogWhoseCredentialIsAlreadyGone(t *testing.T) {
	g := newAccountGateway(t)
	am, pool, cfg := accountModelsFixture(t, g)
	if st := am.Refresh(context.Background()); st.State != AccountReady || pool.AccountSourceID() == "" {
		t.Fatalf("setup: %+v", st)
	}
	signOutAccount(t, cfg)
	if pool.AccountSourceID() == "" {
		t.Fatal("setup removed the catalog before seal")
	}
	am.Seal()
	if st := am.State(); st.State != AccountSignedOut || pool.AccountSourceID() != "" {
		t.Fatalf("seal left %+v id=%s", st, pool.AccountSourceID())
	}
	// A newer sign-in must not inherit the previous catalog either.
	signInAccount(t, cfg, g.server.URL)
	am.Seal()
	if st := am.State(); st.State != AccountPending || pool.AccountSourceID() != "" {
		t.Fatalf("a new sign-in kept the previous catalog: %+v id=%s", st, pool.AccountSourceID())
	}
}

func TestRefreshFinishingAfterSignOutPublishesNothing(t *testing.T) {
	g := newAccountGateway(t)
	entered, release := make(chan struct{}), make(chan struct{})
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		g.writeBootstrap(w, g.server.URL, true)
	}
	am, pool, cfg := accountModelsFixture(t, g)
	done := make(chan AccountModelsState, 1)
	go func() { done <- am.Refresh(context.Background()) }()
	<-entered
	signOutAccount(t, cfg)
	close(release)
	st := <-done
	if st.State != AccountSignedOut || pool.AccountSourceID() != "" {
		t.Fatalf("a late response resurrected the account: %+v", st)
	}
}

func TestCancelledRefreshLeavesTheLastStateAlone(t *testing.T) {
	g := newAccountGateway(t)
	am, pool, _ := accountModelsFixture(t, g)
	if st := am.Refresh(context.Background()); st.State != AccountReady {
		t.Fatalf("setup: %+v", st)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if st := am.Refresh(ctx); st.State != AccountReady || pool.AccountSourceID() != accountModelsSourceID {
		t.Fatalf("cancellation changed the account: %+v", st)
	}
}

func TestBackgroundLoopRefreshesOnTriggerAndPeriodically(t *testing.T) {
	g := newAccountGateway(t)
	var bootstraps atomic.Int32
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
		bootstraps.Add(1)
		g.writeBootstrap(w, g.server.URL, true)
	}
	am, _, cfg := accountModelsFixture(t, g)
	am.interval = 20 * time.Millisecond
	am.Start()
	am.Start() // idempotent
	waitFor(t, func() bool { return am.State().State == AccountReady && bootstraps.Load() >= 3 }, "periodic refresh")

	signOutAccount(t, cfg)
	am.Trigger()
	waitFor(t, func() bool { return am.State().State == AccountSignedOut }, "triggered refresh after sign-out")
	am.Stop()
	am.Stop() // safe twice
	calls := bootstraps.Load()
	time.Sleep(80 * time.Millisecond)
	if bootstraps.Load() != calls {
		t.Fatal("the loop kept running after Stop")
	}
	am.Start()
	defer am.Stop()
	signInAccount(t, cfg, g.server.URL)
	am.Trigger()
	waitFor(t, func() bool { return am.State().State == AccountReady }, "restart after Stop")
}

func TestNilAccountModelsReportsSignedOut(t *testing.T) {
	var am *AccountModels
	if st := am.State(); st.State != AccountSignedOut {
		t.Fatalf("%+v", st)
	}
	am.Trigger()
	am.Start()
	am.Stop()
	if st := am.Refresh(context.Background()); st.State != AccountSignedOut {
		t.Fatalf("%+v", st)
	}
}

func waitFor(t *testing.T, ok func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(fmt.Sprintf("timed out waiting for %s", what))
}

// The credential may only travel to URLs on the origin it was issued for; each
// way of smuggling it elsewhere (another host, userinfo, query, fragment, a
// non-absolute path) must be refused.
func TestAccountURLsMustStayOnTheCredentialOrigin(t *testing.T) {
	const origin = "https://gateway.example"
	for raw, want := range map[string]bool{
		origin + "/client/desktop/v1":                   true,
		" " + origin + "/client/desktop/v1/models ":     true,
		"https://other.example/client/desktop/v1":       false,
		"http://gateway.example/client/desktop/v1":      false,
		"https://user@gateway.example/client/v1":        false,
		origin + "/client/desktop/v1?next=elsewhere":    false,
		origin + "/client/desktop/v1#fragment":          false,
		origin:                                          false,
		"mailto:someone@gateway.example":                false,
		"/client/desktop/v1":                            false,
		"https://gateway.example:444/client/desktop/v1": false,
	} {
		if got := sameOriginURL(raw, origin); got != want {
			t.Errorf("sameOriginURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestAccountStatusErrorNamesTheHTTPStatus(t *testing.T) {
	if msg := (&accountStatusError{code: 502}).Error(); !strings.Contains(msg, "502") {
		t.Fatalf("message %q hides the status", msg)
	}
}

// Settings counts every server type, the embedding picker reads the embedding
// names, and the composer only receives models a conversation can start on.
func TestTypedCatalogPublishesKindsAndHidesThemFromTheComposer(t *testing.T) {
	g := newAccountGateway(t)
	g.catalog = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[
			{"id":"embed-a","model_type":"embedding"},
			{"id":"chat-a","model_type":"chat"},
			{"id":"ocr-a","model_type":"ocr"},
			{"id":"dec-a","model_type":"decisions"},
			{"id":"other-a","model_type":"rerank"},
			{"id":"chat-b"}
		]}`)
	}
	am, pool, cfg := accountModelsFixture(t, g)
	if err := cfg.Update(func(next *config.Config) error {
		next.Models.AccountModel = "chat-b"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	st := am.Refresh(context.Background())
	if st.State != AccountReady || st.Models != 6 || st.SourceID != accountModelsSourceID || st.Kinds == nil {
		t.Fatalf("state %+v", st)
	}
	k := st.Kinds
	if k.Chat != 1 || k.Embedding != 1 || k.OCR != 1 || k.Decisions != 1 || k.Other != 1 || k.Unclassified != 1 || strings.Join(k.EmbeddingModels, ",") != "embed-a" {
		t.Fatalf("kinds %+v", k)
	}
	var listed []string
	var chosen string
	for _, row := range pool.List() {
		if row.Source != provider.SourceAccount {
			continue
		}
		listed = append(listed, row.Model)
		if row.Default {
			chosen = row.Model
		}
	}
	if strings.Join(listed, ",") != "chat-a,chat-b" || chosen != "chat-b" {
		t.Fatalf("composer listed %v chosen %q", listed, chosen)
	}
	raw, _ := json.Marshal(st)
	if strings.Contains(string(raw), g.server.URL) || strings.Contains(string(raw), accountModelsToken) {
		t.Fatalf("kinds leaked the endpoint or credential: %s", raw)
	}
}

func TestAccountPictureFollowsTheBootstrapAndKeepsASavedAddress(t *testing.T) {
	g := newAccountGateway(t)
	const savedPicture = "https://images.fofa.info/saved.png"
	const nextPicture = "https://images.fofa.info/next.png?v=1"
	am, _, cfg := accountModelsFixture(t, g)
	credential, err := cfg.ReadRemoteCredential()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.RememberRemoteAvatarURL(credential.Origin, credential.Token, credential.UserID, savedPicture); err != nil {
		t.Fatal(err)
	}
	userID := strings.Repeat("2", 32)
	write := func(avatar, id string) {
		t.Helper()
		g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"user":    map[string]any{"id": id, "username": "Account", "display_name": "Account Name", "avatar_url": avatar, "email": "private@example.test", "key": "private-nosec-key"},
				"host_id": strings.Repeat("1", 32),
				"models": map[string]any{
					"source_id": accountModelsSourceID, "source_kind": "gateway", "label": "Server", "execution": "desktop",
					"api_base_url": g.server.URL + "/client/desktop/v1", "catalog_url": g.server.URL + "/client/desktop/v1/models", "api_access_enabled": true,
				},
			}})
		}
	}
	write("", userID)
	st := am.Refresh(context.Background())
	if st.State != AccountReady || st.AvatarURL != savedPicture {
		t.Fatalf("omitted avatar cleared the saved picture: %+v", st)
	}
	write("javascript:alert(1)", userID)
	st = am.Refresh(context.Background())
	if st.AvatarURL != savedPicture {
		t.Fatalf("unsafe avatar replaced the saved picture: %q", st.AvatarURL)
	}
	write(nextPicture, strings.Repeat("9", 32))
	st = am.Refresh(context.Background())
	if st.AvatarURL != savedPicture {
		t.Fatalf("another account picture was adopted: %q", st.AvatarURL)
	}
	write(nextPicture, userID)
	st = am.Refresh(context.Background())
	if st.AvatarURL != nextPicture {
		t.Fatalf("new public avatar = %q", st.AvatarURL)
	}
	raw, _ := json.Marshal(st)
	if strings.Contains(string(raw), "private@") || strings.Contains(string(raw), "private-nosec-key") || strings.Contains(string(raw), "javascript:") {
		t.Fatalf("account secret or rejected address entered model state: %s", raw)
	}
	stored, err := cfg.ReadRemoteCredential()
	if err != nil || stored.AvatarURL != nextPicture || stored.Token != credential.Token {
		t.Fatalf("saved picture = %+v %v", stored, err)
	}
	restarted := NewAccountModels(cfg, provider.New(cfg), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if restarted.State().AvatarURL != nextPicture {
		t.Fatalf("restart lost the picture: %+v", restarted.State())
	}
}

func TestFOFARolesUseFixedNamesAndStayReadOnly(t *testing.T) {
	g := newAccountGateway(t)
	roles := []map[string]any{
		{"id": "conversation", "enabled": true, "label": "对话"},
		{"id": "title", "enabled": false, "label": "对话命名"},
		{"id": "compact", "enabled": true, "label": "压缩"},
		{"id": "embedding", "enabled": true, "label": "嵌入"},
		{"id": "ocr", "enabled": false, "label": "OCR"},
		{"id": "decisions", "enabled": true, "label": "决策"},
	}
	g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"user": map[string]any{"id": strings.Repeat("2", 32), "username": "Account"},
			"models": map[string]any{
				"source_id": accountModelsSourceID, "source_kind": "gateway", "label": "Server", "execution": "desktop",
				"api_base_url": g.server.URL + "/client/desktop/v1", "catalog_url": g.server.URL + "/client/desktop/v1/models",
				"api_access_enabled": true, "roles": roles,
			},
		}})
	}
	am, pool, cfg := accountModelsFixture(t, g)
	st := am.Refresh(context.Background())
	if st.State != AccountReady || st.Models != 1 || len(st.Roles) != 6 || st.Roles[0].ID != "conversation" || !st.Roles[0].Enabled || st.Roles[1].Enabled || st.Roles[5].Label != "决策" {
		t.Fatalf("roles = %+v", st)
	}
	for _, uri := range g.seen() {
		if uri == "/client/desktop/v1/models" {
			t.Fatal("role mode still read the public model catalog")
		}
	}
	name, _, ok := pool.ConversationDefault(accountModelsSourceID)
	if !ok || name != "conversation" {
		t.Fatalf("conversation model = %q ok=%v", name, ok)
	}
	if enabled, configured := pool.AccountRole(accountModelsSourceID, "title"); !configured || enabled {
		t.Fatalf("title role = enabled %v configured %v", enabled, configured)
	}
	roles = append(roles,
		map[string]any{"id": "transcription", "enabled": false, "label": "语音识别"},
		map[string]any{"id": "speech", "enabled": true, "label": "语音合成"},
		map[string]any{"id": "image", "enabled": true, "label": "图片生成"},
		map[string]any{"id": "translation", "enabled": true, "label": "翻译"},
		map[string]any{"id": "naming", "enabled": true, "label": "命名"},
	)
	st = am.Refresh(context.Background())
	if st.State != AccountReady || len(st.Roles) != 10 || st.Roles[6].ID != "transcription" || st.Roles[6].Enabled || st.Roles[7].ID != "speech" || !st.Roles[7].Enabled || st.Roles[7].Label != "语音合成" || st.Roles[8].ID != "image" || !st.Roles[8].Enabled || st.Roles[8].Label != "图片生成" || st.Roles[9].ID != "translation" || !st.Roles[9].Enabled || st.Roles[9].Label != "翻译" {
		t.Fatalf("speech and image roles = %+v", st.Roles)
	}
	for _, role := range st.Roles {
		if role.ID == "naming" {
			t.Fatal("retired naming role was kept")
		}
	}
	if name, _, ok := pool.ConversationDefault(accountModelsSourceID); !ok || name != "conversation" {
		t.Fatalf("conversation model after extra roles = %q ok=%v", name, ok)
	}
	if id, model, enabled, configured := pool.AccountEmbedding(); !configured || !enabled || id != accountModelsSourceID || model != "embedding" {
		t.Fatalf("embedding = %s %s %v %v", id, model, enabled, configured)
	}
	if err := cfg.Update(func(next *config.Config) error {
		next.Product.Mode = config.ProductModeLocal
		if len(next.Models.Providers) == 0 {
			t.Fatal("fixture has no personal provider")
		}
		next.Models.Providers[0].Model = "personal-model"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	am.Refresh(context.Background())
	if pool.AccountSourceID() != "" || pool.OfficialOnly() {
		t.Fatal("LOCAL treated the managed projection as the only model")
	}
	var accountModel string
	personal := 0
	for _, row := range pool.List() {
		if row.Source == provider.SourceAccount {
			accountModel = row.Model
			continue
		}
		personal++
	}
	if accountModel != "conversation" || personal == 0 {
		t.Fatalf("LOCAL list account=%q personal=%d", accountModel, personal)
	}

}
