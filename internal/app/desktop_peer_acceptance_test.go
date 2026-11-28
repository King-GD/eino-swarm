package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	attachment, err := b.Engine.SaveUpload(thread.ID, "historical-output.bin", func(file string) error {
		return os.WriteFile(file, payload, 0o600)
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
	peerJSON(t, a, bID, "projects", nil, false, &projects)
	if len(projects.Projects) != 1 || projects.Projects[0].ID != bProject.ID || projects.Projects[0].ID == aProject.ID {
		t.Fatalf("expected B's project: %+v", projects.Projects)
	}
	var archive struct {
		Tasks []struct {
			ID       string
			Archived bool
		}
	}
	peerJSON(t, a, bID, "tasks", map[string]any{"project_id": bProject.ID, "archive": "archived"}, false, &archive)
	if len(archive.Tasks) != 1 || archive.Tasks[0].ID != thread.ID || !archive.Tasks[0].Archived {
		t.Fatalf("expected the archived B task: %+v", archive.Tasks)
	}
	var history struct{ Events []struct{ Text string } }
	peerJSON(t, a, bID, "history", map[string]any{"thread_id": thread.ID}, false, &history)
	found := false
	for _, row := range history.Events {
		found = found || row.Text == "Evidence from the historical deployment"
	}
	if !found {
		t.Fatalf("source user request missing: %+v", history)
	}
	query := url.Values{"scope": {"task"}, "thread_id": {thread.ID}, "path": {attachment.RelPath}}
	fetch := httptest.NewRequest(http.MethodGet, "/api/peers/"+bID+"/file?"+query.Encode(), nil)
	got := httptest.NewRecorder()
	a.Server.Handler().ServeHTTP(got, fetch)
	if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), payload) {
		t.Fatalf("download status %d, got %d bytes", got.Code, got.Body.Len())
	}

	var encoded bytes.Buffer
	writer := multipart.NewWriter(&encoded)
	part, err := writer.CreateFormFile("files", "supporting-evidence.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	send := httptest.NewRequest(http.MethodPost, "/api/peers/"+bID+"/file", bytes.NewReader(encoded.Bytes()))
	send.Header.Set("Content-Type", writer.FormDataContentType())
	got = httptest.NewRecorder()
	a.Server.Handler().ServeHTTP(got, send)
	var sent struct{ Files []peerfiles.Transfer }
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &sent) != nil || len(sent.Files) != 1 {
		t.Fatalf("send status %d: %s", got.Code, got.Body.String())
	}
	task := map[string]any{"id": "acceptance-delegation", "title": "Read the supplied evidence", "text": "Summarize the attached file.",
		"project_id": bProject.ID, "attachments": sent.Files}
	var delegated struct{ ThreadID, TurnID string }
	// The response uses the public snake_case fields a renderer would consume.
	var receipt struct {
		ThreadID string `json:"thread_id"`
		TurnID   string `json:"turn_id"`
		Status   string `json:"status"`
	}
	peerJSON(t, a, bID, "delegate", task, true, &receipt)
	delegated.ThreadID, delegated.TurnID = receipt.ThreadID, receipt.TurnID
	peerJSON(t, a, bID, "delegate", task, true, &receipt)
	if delegated.TurnID == "" || delegated.ThreadID != receipt.ThreadID || delegated.TurnID != receipt.TurnID {
		t.Fatalf("delegation retried with a different execution: %+v then %+v", delegated, receipt)
	}
	files, err := b.Store.ListAttachments(delegated.ThreadID)
	if err != nil || len(files) != 1 {
		t.Fatalf("delegation attachments: %+v, %v", files, err)
	}
	remotePath, err := b.Engine.ResolveWorkspacePath(delegated.ThreadID, files[0].RelPath)
	if err != nil {
		t.Fatal(err)
	}
	real, err := os.ReadFile(remotePath)
	if err != nil || !bytes.Equal(real, payload) {
		t.Fatalf("received attachment bytes differ: %v", err)
	}

	peerJSON(t, a, bID, "message", map[string]any{"id": "acceptance-message", "thread_id": delegated.ThreadID, "text": "Please share the result."}, false, nil)
	rows, err := b.Store.ListPeerTaskMessages(context.Background(), delegated.ThreadID, 0, 10)
	if err != nil || len(rows) != 1 || rows[0].SourceDevice != aID {
		t.Fatalf("authenticated message source did not persist: %+v, %v", rows, err)
	}
	peerJSON(t, b, aID, "projects", nil, false, &projects)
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
		cfg.Remote.HubURL, cfg.Remote.AuthMode, cfg.Remote.PeersEnabled = fixture.Origin, config.RemoteAuthAccount, true
		cfg.Remote.Enabled = opts.phone
		cfg.Remote.PeerOrigin, cfg.Remote.PeerOwner = fixture.Origin, fixture.Owner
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

func peerJSON(t *testing.T, a *App, device, op string, payload any, confirmed bool, out any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"op": op, "payload": payload, "confirmed": confirmed})
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		body = []byte(fmt.Sprintf(`{"op":%q,"payload":{}}`, op))
	}
	req := httptest.NewRequest(http.MethodPost, "/api/peers/"+device+"/command", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	got := httptest.NewRecorder()
	a.Server.Handler().ServeHTTP(got, req)
	if got.Code != http.StatusOK {
		t.Fatalf("%s: HTTP %d: %s", op, got.Code, got.Body.String())
	}
	if out != nil && json.Unmarshal(got.Body.Bytes(), out) != nil {
		t.Fatalf("%s returned invalid JSON", op)
	}
}
