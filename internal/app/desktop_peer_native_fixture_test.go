package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"time"

	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const nativePeerPrompt = "Find Previous desk work in B's archived tasks, read its history, fetch its baseline report, and prepare a delegation for me to review."

// TestDesktopPeerNativeFixture supplies actual isolated engines to packaged
// UI tests. Only the local model's responses are scripted.
func TestDesktopPeerNativeFixture(t *testing.T) {
	receipt := os.Getenv("ZWAI_TEST_PEER_NATIVE_RECEIPT")
	if receipt == "" {
		t.Skip("set ZWAI_TEST_PEER_NATIVE_RECEIPT to a private output path")
	}
	private, err := os.ReadFile(os.Getenv("ZWAI_TEST_PEER_MOBILE_GATEWAY_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture peerGatewayFixture
	if err := json.Unmarshal(private, &fixture); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(receipt) != "fixture.json" {
		t.Fatal("the private fixture receipt must be named fixture.json")
	}
	b := peerAcceptanceApp(t, fixture, "B")
	historical, err := b.Engine.CreateThread("Previous desk work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := b.Engine.StartTurn(historical.ID, "The source context contains the confirmed baseline.")
	if err != nil {
		t.Fatal(err)
	}
	awaitPeer(t, func() bool {
		current, err := b.Store.GetTurn(turn.ID)
		return err == nil && current.Status == store.TurnDone
	})
	if err := b.Engine.SetThreadArchived(historical.ID, true); err != nil {
		t.Fatal(err)
	}
	content := []byte("This report belongs to the previous desktop session.\n")
	file, err := b.Engine.SaveUpload(historical.ID, "baseline.txt", func(dest string) error {
		return os.WriteFile(dest, content, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	model := fixturePeerModel(t, fixture.Devices["B"].ID, historical.ID, file.RelPath)
	defer model.Close()
	a := peerAcceptanceApp(t, fixture, "A", peerAppOptions{modelURL: model.URL, phone: true})
	source, err := a.Engine.CreateThread("Phone-directed work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	aID := fixture.Devices["A"].ID
	awaitPeer(t, func() bool {
		status, _ := a.Peers.Status(t.Context())
		return a.Remote.Status().Online && otherDeviceOnline(status, fixture.Devices["B"].ID)
	})
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/status" {
			http.NotFound(w, r)
			return
		}
		result, err := peerNativeStatus(r.Context(), a, b, source.ID, aID)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			t.Error(err)
		}
	}))
	defer probe.Close()
	hash := sha256.Sum256(content)
	data := map[string]string{
		"gateway_origin": fixture.Origin, "status_url": probe.URL + "/status",
		"a_title": source.Title, "source_thread_id": source.ID, "source_device_id": aID,
		"archived_title": historical.Title, "archived_thread_id": historical.ID,
		"file_name": file.Name, "file_sha256": hex.EncodeToString(hash[:]), "prompt": nativePeerPrompt,
		"delegation_title": "Review earlier evidence", "delegation_text": "Review the previously retrieved material.",
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(receipt, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(encoded)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		t.Fatal(err)
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if _, err := os.Stat(receipt + ".stop"); err == nil {
				return
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		case <-t.Context().Done():
			return
		}
	}
}

type nativePeerStatus struct {
	FileSHA256      string `json:"file_sha256"`
	HistoryRead     bool   `json:"history_read"`
	ArchiveFound    bool   `json:"archive_found"`
	DraftCount      int    `json:"draft_count"`
	DraftSent       bool   `json:"draft_sent"`
	DelegationCount int    `json:"delegation_count"`
	TurnID          string `json:"turn_id"`
	TurnStatus      string `json:"turn_status"`
}

func peerNativeStatus(ctx context.Context, a, b *App, thread, device string) (nativePeerStatus, error) {
	var result nativePeerStatus
	files, err := a.Store.ListAttachments(thread)
	if err != nil {
		return result, err
	}
	if len(files) == 1 {
		path, err := a.Engine.ResolveWorkspacePath(thread, files[0].RelPath)
		if err != nil {
			return result, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return result, err
		}
		digest := sha256.Sum256(data)
		result.FileSHA256 = hex.EncodeToString(digest[:])
	}
	events, err := a.Store.ListEvents(thread, 0, 100)
	if err != nil {
		return result, err
	}
	for _, ev := range events {
		if ev.Kind != "tool_result" {
			continue
		}
		var data struct {
			Tasks  []struct{ Archived bool }
			Events []struct{ Text string }
		}
		if json.Unmarshal([]byte(ev.Text), &data) != nil {
			continue
		}
		for _, task := range data.Tasks {
			result.ArchiveFound = result.ArchiveFound || task.Archived
		}
		for _, row := range data.Events {
			result.HistoryRead = result.HistoryRead || row.Text == "The source context contains the confirmed baseline."
		}
	}
	drafts, err := a.Store.ListPeerDrafts(ctx, thread)
	if err != nil {
		return result, err
	}
	result.DraftCount = len(drafts)
	if len(drafts) == 1 {
		result.DraftSent = drafts[0].SentAt != nil
	}
	records, err := b.Store.ListPeerRecords(ctx, 10)
	if err != nil {
		return result, err
	}
	for _, row := range records {
		if row.SourceDevice != device || row.SourceThreadID != thread || row.Op != store.PeerDelegation {
			continue
		}
		result.DelegationCount++
		result.TurnID = row.TurnID
		if row.TurnID == "" {
			continue
		}
		turn, err := b.Store.GetTurnContext(ctx, row.TurnID)
		if err != nil {
			return result, err
		}
		result.TurnStatus = turn.Status
	}
	return result, nil
}
