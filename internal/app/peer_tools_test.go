package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
	"github.com/LubyRuffy/eino-swarm/internal/peerfiles"
)

type attachmentSession struct {
	service *peerfiles.Service
	source  string
}

func (session attachmentSession) Call(ctx context.Context, op string, input, output any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	result, err := desktopPeerSource(nil, session.service)(ctx, session.source, op, raw)
	if err != nil || output == nil {
		return err
	}
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, output)
}

func TestDesktopPullStoresOnlyTheVerifiedAttachment(t *testing.T) {
	app, err := New(Options{DataDir: t.TempDir(), NoAssets: true, Mock: true, HostUpdateTrial: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown(context.Background())
	input, err := app.Engine.CreateThread("Origin", "", "")
	if err != nil {
		t.Fatal(err)
	}
	output, err := app.Engine.CreateThread("Destination", "", "")
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte{1, 0, 255}, peerfiles.ChunkBytes)
	if err := os.WriteFile(filepath.Join(app.Engine.TaskFileDir(input.ID), "source.bin"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	session := attachmentSession{peerfiles.New(app.Engine), strings.Repeat("a", 32)}
	for _, op := range []string{"files", "file_open", "file_offer", "file_put"} {
		if err := session.Call(t.Context(), op, peerfiles.Ref{Scope: "inbox", Path: "other"}, nil); err == nil {
			t.Errorf("source admitted %s for the inbox", op)
		}
	}
	tool := desktopPeerTool{engine: app.Engine, threadID: output.ID}
	ref := peerfiles.Ref{Scope: "task", ThreadID: input.ID, Path: "source.bin"}
	if _, err := tool.pull(t.Context(), session, session.source, ref); err != nil {
		t.Fatal(err)
	}
	records, err := app.Store.ListAttachments(output.ID)
	if err != nil || len(records) != 1 || records[0].Name != "source.bin" {
		t.Fatalf("unexpected receipts: %+v, %v", records, err)
	}
	if data, err := os.ReadFile(filepath.Join(app.Engine.TaskFileDir(output.ID), records[0].RelPath)); err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("published bytes: %d, %v", len(data), err)
	}
	tool.threadID = "missing"
	if _, err := tool.pull(t.Context(), session, session.source, ref); err == nil {
		t.Fatal("published into a missing destination")
	}
	ref.Path = "missing"
	if _, err := tool.pull(t.Context(), session, session.source, ref); err == nil {
		t.Fatal("published a missing source")
	}
}

func TestChangedPeerSpoolCannotUseAnEarlierReceipt(t *testing.T) {
	body := strings.NewReader("first")
	size, digest, err := peerfiles.Digest(t.Context(), io.Discard, body, 10)
	if err != nil {
		t.Fatal(err)
	}
	receipt := peerfiles.Transfer{Size: size, SHA256: digest}
	for _, changed := range []string{"other", "less", "longer"} {
		if err := copyPeerAttachment(t.Context(), io.Discard, strings.NewReader(changed), receipt); err == nil {
			t.Fatalf("accepted %d substituted bytes", len(changed))
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := copyPeerAttachment(cancelled, io.Discard, body, receipt); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}
	file, err := os.CreateTemp(t.TempDir(), "transfer")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := copyPeerAttachment(t.Context(), io.Discard, file, receipt); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("lost seek failure: %v", err)
	}
}

func TestDesktopPeerTakeoverSelectsOnlyOneOnlineExactDevice(t *testing.T) {
	status := desktoppair.Status{Online: true, Devices: []desktoppair.Device{
		{ID: "one", Name: "Studio", Online: true},
		{ID: "two", Name: "Studio"},
		{ID: "sub", Name: "Studio Lab", Online: true},
		{ID: "other", Name: "Travel", Online: true},
	}}
	for _, tt := range []struct{ id, name, want, failure string }{
		{"", "", "", "bad_request"},
		{"", "studio", "", "conflict"},
		{"one", "studio", "one", ""},
		{"one", "Travel", "", "not_found"},
		{"two", "", "", "offline"},
		{"", "Lab", "", "not_found"},
		{"", "Studio Lab", "sub", ""},
	} {
		device, err := takeoverDevice(status, tt.id, tt.name)
		if tt.failure != "" {
			if device.ID != "" || desktoppair.Code(err) != tt.failure {
				t.Errorf("resolve %q %q: got %q, %v", tt.id, tt.name, device.ID, err)
			}
		} else if err != nil || device.ID != tt.want {
			t.Errorf("resolve %q %q: got %q, %v", tt.id, tt.name, device.ID, err)
		}
	}
	if _, err := takeoverDevice(desktoppair.Status{State: "connecting"}, "", "Studio"); desktoppair.Code(err) != "connecting" {
		t.Fatalf("connection state lost: %v", err)
	}
}
