package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
	"github.com/LubyRuffy/eino-swarm/internal/peerfiles"
)

type peerFixtureDevice struct {
	ID      string `json:"id"`
	Token   string `json:"token"`
	HostPub string `json:"host_pub"`
	Private string `json:"host_private"`
}

type peerGatewayFixture struct {
	Origin  string                               `json:"origin"`
	Owner   string                               `json:"owner_id"`
	Mobile  struct{ Token, Pub, Private string } `json:"mobile"`
	Devices map[string]peerFixtureDevice         `json:"devices"`
}

func TestDesktopPeerThroughGateway(t *testing.T) {
	path := os.Getenv("ZWAI_TEST_PEER_GATEWAY_FILE")
	if path == "" {
		t.Skip("set ZWAI_TEST_PEER_GATEWAY_FILE to an isolated Gateway test fixture")
	}
	value, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture peerGatewayFixture
	if err := json.Unmarshal(value, &fixture); err != nil {
		t.Fatal(err)
	}
	a := peerAcceptanceApp(t, fixture, "A")
	b := peerAcceptanceApp(t, fixture, "B")
	aID, bID := fixture.Devices["A"].ID, fixture.Devices["B"].ID

	aProject, err := a.Engine.CreateProject("Shared title", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	bProject, err := b.Engine.CreateProject("Shared title", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := b.Engine.CreateThread("Historical task", "", bProject.ID)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := b.Engine.StartTurn(thread.ID, "Evidence from the historical deployment")
	if err != nil {
		t.Fatal(err)
	}
	awaitPeer(t, func() bool {
		stored, err := b.Store.GetTurn(turn.ID)
		return err == nil && (stored.Status == "completed" || stored.Status == "done")
	})
	if err := b.Engine.SetThreadArchived(thread.ID, true); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte{0, 255, 14, 55, 72}, 21000)
	attachment, err := b.Engine.SaveUpload(thread.ID, "historical-output.bin", func(file io.Writer) error {
		_, err := file.Write(payload)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	awaitPeer(t, func() bool {
		var aStatus, bStatus desktoppair.Status
		aStatus, _ = a.Peers.Status(context.Background())
		bStatus, _ = b.Peers.Status(context.Background())
		return otherDeviceOnline(aStatus, bID) && otherDeviceOnline(bStatus, aID)
	})
	var projects struct{ Projects []struct{ ID, Name string } }
	peerJSON(t, a, bID, "projects", nil, &projects)
	if len(projects.Projects) != 1 || projects.Projects[0].ID != bProject.ID || projects.Projects[0].ID == aProject.ID {
		t.Fatalf("expected B's project: %+v", projects.Projects)
	}
	var archive struct {
		Tasks []struct {
			ID       string
			Archived bool
		}
	}
	peerJSON(t, a, bID, "tasks", map[string]any{"project_id": bProject.ID, "archive": "archived"}, &archive)
	if len(archive.Tasks) != 1 || archive.Tasks[0].ID != thread.ID || !archive.Tasks[0].Archived {
		t.Fatalf("expected the archived B task: %+v", archive.Tasks)
	}
	var history struct{ Events []struct{ Text string } }
	peerJSON(t, a, bID, "history", map[string]any{"thread_id": thread.ID}, &history)
	found := false
	for _, row := range history.Events {
		found = found || row.Text == "Evidence from the historical deployment"
	}
	if !found {
		t.Fatalf("source user request missing: %+v", history)
	}
	ctx := t.Context()
	session, err := a.Peers.Open(ctx, bID)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	var downloaded bytes.Buffer
	ref := peerfiles.Ref{Scope: "task", ThreadID: thread.ID, Path: attachment.RelPath}
	if got, err := peerfiles.Fetch(ctx, session, ref, &downloaded); err != nil || got.Name != attachment.Name || !bytes.Equal(downloaded.Bytes(), payload) {
		t.Fatalf("peer fetch failed: %v, %d bytes", err, downloaded.Len())
	}
	for _, op := range []string{"delegate", "delegation", "message", "file_offer", "file_put"} {
		if err := session.Call(ctx, op, map[string]string{"id": "old-write"}, nil); desktoppair.Code(err) != "unsupported" {
			t.Fatalf("%s reached B instead of being refused: %v", op, err)
		}
	}
	if err := session.Call(ctx, "files", peerfiles.Ref{Scope: "inbox"}, nil); desktoppair.Code(err) != "bad_request" {
		t.Fatalf("read escaped task and project scope: %v", err)
	}
	if records, err := b.Store.ListPeerRecords(ctx, 10); err != nil || len(records) != 0 {
		t.Fatalf("read session changed B: %v, %+v", err, records)
	}

	peerJSON(t, b, aID, "projects", nil, &projects)
	if len(projects.Projects) != 1 || projects.Projects[0].ID != aProject.ID {
		t.Fatalf("reverse connection did not return A's project: %+v", projects.Projects)
	}
}

type peerAppOptions struct {
	modelURL string
	phone    bool
}

func peerAcceptanceApp(t *testing.T, fixture peerGatewayFixture, on string, overrides ...peerAppOptions) *App {
	var opts peerAppOptions
	if len(overrides) > 0 {
		opts = overrides[0]
	}
	t.Helper()
	device, ok := fixture.Devices[on]
	if !ok || strings.TrimSpace(fixture.Origin) == "" {
		t.Fatal("invalid Gateway fixture")
	}
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(cfg *config.Config) error {
		cfg.Remote.HubURL, cfg.Remote.AuthMode = fixture.Origin, config.RemoteAuthAccount
		cfg.Remote.Enabled = opts.phone
		if opts.modelURL != "" {
			cfg.Product.Mode = config.ProductModeLocal
			cfg.Models.Default = "peer-test-model"
			cfg.Models.Providers = []config.Provider{{ID: "peer-test-model", BaseURL: opts.modelURL, Model: "peer-test-model"}}
			cfg.Swarm.AutoTitle = false
			cfg.Memory.AutoReview = false
		}
		cfg.Remote.DisplayName = on
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	priv, err := base64.RawURLEncoding.DecodeString(device.Private)
	if err != nil {
		t.Fatal("invalid fixture identity")
	}
	if err := cfg.WriteRemoteIdentity(priv); err != nil {
		t.Fatal(err)
	}
	pending, err := cfg.StageRemoteToken(device.Token, fixture.Origin, device.HostPub)
	if err != nil {
		t.Fatal(err)
	}
	cred := config.RemoteCredential{Token: device.Token, Origin: fixture.Origin, Authorized: true, HostID: device.ID, UserID: fixture.Owner}
	if err := cfg.ActivateRemoteToken(pending, cred); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{DataDir: dir, Addr: "127.0.0.1:0", Mock: opts.modelURL == "", NoAssets: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		a.Shutdown(ctx)
	})
	return a
}

func otherDeviceOnline(status desktoppair.Status, id string) bool {
	for _, device := range status.Devices {
		if device.ID == id && device.Online {
			return status.Online
		}
	}
	return false
}

func awaitPeer(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("condition did not settle")
}

func peerJSON(t *testing.T, a *App, device, op string, payload any, out any) {
	t.Helper()
	if payload == nil {
		payload = struct{}{}
	}
	session, err := a.Peers.Open(t.Context(), device)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Call(t.Context(), op, payload, out); err != nil {
		t.Fatalf("%s: %v", op, err)
	}
}

func TestDesktopPeerHasNoUserFacingHTTPRoutes(t *testing.T) {
	a, err := New(Options{DataDir: t.TempDir(), Mock: true, NoAssets: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown(context.Background()) })

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/peers"},
		{http.MethodPost, "/api/peers/b/command"},
		{http.MethodPut, "/api/peers/settings"},
		{http.MethodPost, "/api/peers/drafts/example/approve"},
	} {
		got := httptest.NewRecorder()
		a.Server.Handler().ServeHTTP(got, httptest.NewRequest(route.method, route.path, nil))
		if got.Code != http.StatusNotFound {
			t.Errorf("%s %s is still reachable: HTTP %d", route.method, route.path, got.Code)
		}
	}
}
