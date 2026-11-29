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
	"testing"
	"time"
)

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
	historical := seedPeerContinuation(t, b)
	model := fixturePeerContinuationModel(t, fixture.Devices["B"].ID, historical)
	defer model.Close()
	a := peerAcceptanceApp(t, fixture, "A", peerAppOptions{modelURL: model.URL, phone: true})
	source := seedLocalPeerConversation(t, a)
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
		result, err := peerNativeStatus(r.Context(), a, b, source.ID, historical)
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
	data := map[string]string{
		"gateway_origin": fixture.Origin, "status_url": probe.URL + "/status",
		"a_title": source.Title, "source_thread_id": source.ID, "source_device_id": aID,
		"b_project": peerSourceProject, "b_project_id": historical.project,
		"archived_title": peerSourceTitle, "archived_thread_id": historical.thread,
		"file_name": peerSourceName, "file_sha256": peerContentHash(peerSourceBytes), "original_file": peerSourceBytes,
		"result_name": peerResultName, "result_sha256": peerContentHash(continuationNote(peerSourceHistory, peerSourceBytes)),
		"result_text": continuationNote(peerSourceHistory, peerSourceBytes), "prompt": nativePeerPrompt, "answer": peerResultAnswer,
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
	ResultSHA256    string `json:"result_sha256"`
	ProjectFound    bool   `json:"project_found"`
	HistoryRead     bool   `json:"history_read"`
	ArchiveFound    bool   `json:"archive_found"`
	PhoneInput      bool   `json:"phone_input"`
	AnsweredLocally bool   `json:"answered_locally"`
	SourceUnchanged bool   `json:"source_unchanged"`
	PeerWrites      int    `json:"peer_writes"`
	TurnID          string `json:"turn_id"`
	TurnStatus      string `json:"turn_status"`
}

func peerNativeStatus(ctx context.Context, a, b *App, thread string, historical peerContinuationSource) (nativePeerStatus, error) {
	var result nativePeerStatus
	files, err := a.Store.ListAttachments(thread)
	if err != nil {
		return result, err
	}
	if len(files) == 1 && files[0].Name == peerSourceName {
		result.FileSHA256, err = peerTaskFileHash(a, thread, files[0].RelPath)
		if err != nil {
			return result, err
		}
	}
	result.ResultSHA256, err = peerTaskFileHash(a, thread, peerResultPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	turns, err := a.Store.ListTurns(thread)
	if err != nil {
		return result, err
	}
	if len(turns) == 1 {
		result.TurnID, result.TurnStatus = turns[0].ID, turns[0].Status
	}
	events, err := a.Store.ListEvents(thread, 0, 120)
	if err != nil {
		return result, err
	}
	for _, ev := range events {
		if ev.TurnID != result.TurnID {
			continue
		}
		switch ev.Kind {
		case "user_message":
			result.PhoneInput = result.PhoneInput || ev.Text == nativePeerPrompt
		case "agent_message":
			result.AnsweredLocally = result.AnsweredLocally || ev.Text == peerResultAnswer
		case "tool_result":
			var found peerTakeoverReceipt
			if json.Unmarshal([]byte(ev.Text), &found) == nil && found.DeviceName == "B" &&
				found.Project.ID == historical.project && found.Project.Name == peerSourceProject &&
				found.Task.ID == historical.thread && found.Task.ProjectID == historical.project {
				result.ProjectFound = true
				result.ArchiveFound = result.ArchiveFound || found.Task.Archived
				result.HistoryRead = result.HistoryRead || found.History.ThreadID == historical.thread && found.originalHistory() != ""
			}
		}
	}
	after, err := peerSourceChecksum(b, historical)
	if err != nil {
		return result, err
	}
	result.SourceUnchanged = after == historical.before
	records, err := b.Store.ListPeerRecords(ctx, 10)
	if err != nil {
		return result, err
	}
	result.PeerWrites = len(records)
	return result, nil
}

func peerTaskFileHash(app *App, thread, relative string) (string, error) {
	path, err := app.Engine.ResolveWorkspacePath(thread, relative)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return peerContentHash(string(raw)), nil
}

func peerContentHash(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}

// A takeover reads B's archived task without touching its durable state.
// Include all B threads to catch any unexpected new/delegated conversation.
func peerSourceChecksum(b *App, source peerContinuationSource) (string, error) {
	projects, err := b.Store.ListProjects()
	if err != nil {
		return "", err
	}
	threads, err := b.Store.ListThreads(true, "")
	if err != nil {
		return "", err
	}
	turns, err := b.Store.ListTurns(source.thread)
	if err != nil {
		return "", err
	}
	events, err := b.Store.ListEvents(source.thread, 0, 120)
	if err != nil {
		return "", err
	}
	attachments, err := b.Store.ListAttachments(source.thread)
	if err != nil {
		return "", err
	}
	hash, err := peerTaskFileHash(b, source.thread, source.file)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal([]any{projects, threads, turns, events, attachments, hash})
	if err != nil {
		return "", err
	}
	return peerContentHash(string(encoded)), nil
}
