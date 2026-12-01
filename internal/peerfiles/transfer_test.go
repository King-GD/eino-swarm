package peerfiles

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const sender = "1234567890abcdef1234567890abcdef"
const unrelatedSender = "abcdef1234567890abcdef1234567890"

func newPeerFileService(t *testing.T) *Service {
	t.Helper()
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	eng := engine.New(cfg, st, provider.NewMock(cfg), nil)
	t.Cleanup(func() { eng.Shutdown(); _ = st.Close() })
	return New(eng)
}

func TestPeerTransferResumesAndVerifiesExistingReceipt(t *testing.T) {
	ctx := context.Background()
	service := newPeerFileService(t)
	body := bytes.Repeat([]byte{0, 17, 255}, ChunkBytes)
	_, hash, err := Digest(ctx, io.Discard, bytes.NewReader(body), MaxBatchBytes)
	if err != nil {
		t.Fatal(err)
	}
	request := Transfer{Name: "sample.txt", Size: int64(len(body)), SHA256: hash}
	request.ID = TransferID(request.Name, request.SHA256, request.Size)
	first, err := service.offer(ctx, sender, request)
	if err != nil || first.Done || first.Offset != 0 {
		t.Fatalf("first offer %+v, %v", first, err)
	}
	first, err = service.put(ctx, sender, Put{Transfer: request, Data: body[:ChunkBytes]})
	if err != nil || first.Done || first.Offset != ChunkBytes {
		t.Fatalf("first durable offset %+v, %v", first, err)
	}
	page, err := service.List(Ref{Scope: "inbox"})
	if err != nil || len(page.Files) != 0 {
		t.Fatalf("partial upload became visible %+v, %v", page, err)
	}
	reopened := New(service.engine)
	session := localSession{service: reopened, source: sender}
	complete, err := Push(ctx, session, request, bytes.NewReader(body))
	if err != nil || !complete.Done || complete.Size != int64(len(body)) || complete.Offset != complete.Size {
		t.Fatalf("resume failed %+v, %v", complete, err)
	}
	attachment := store.PeerAttachment{ID: complete.ID, Path: complete.Path, Name: complete.Name, Size: complete.Size, SHA256: complete.SHA256}
	if file, err := reopened.OpenReceived(ctx, unrelatedSender, attachment); err == nil {
		file.Close()
		t.Fatal("another device could claim the uploaded bytes")
	}
	file, err := reopened.OpenReceived(ctx, sender, attachment)
	if err != nil {
		t.Fatal(err)
	}
	downloaded, err := io.ReadAll(file)
	_ = file.Close()
	if err != nil || !bytes.Equal(downloaded, body) {
		t.Fatal("the file did not retain its original contents")
	}
	again, err := Push(ctx, session, request, bytes.NewReader(body))
	if err != nil || again.Path != complete.Path {
		t.Fatalf("lost acknowledgement duplicated the file: %+v, %v", again, err)
	}
	_, final := reopened.uploadPaths(sender, request)
	if err := os.WriteFile(final, bytes.Repeat([]byte{3}, len(body)), 0o600); err != nil {
		t.Fatal(err)
	}
	if received, err := reopened.offer(ctx, sender, request); err == nil || received.Done {
		t.Fatal("a same-size replacement earned a delivery receipt")
	}
}

func TestPeerFetchUsesAFixedSnapshotAndRejectsAliases(t *testing.T) {
	ctx := context.Background()
	service := newPeerFileService(t)
	projectDir := t.TempDir()
	project, err := service.engine.CreateProject("Log archive", "", projectDir, false)
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(projectDir, "example.txt")
	if err := os.WriteFile(filename, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	ref := Ref{Scope: "project", ProjectID: project.ID, Path: "example.txt"}
	snap, err := service.openTransfer(ctx, sender, ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte("later"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := service.readChunk(sender, Chunk{ID: snap.ID})
	if err != nil || string(got.Data) != "first" {
		t.Fatalf("snapshot changed after in-place rewrite: %q, %v", got.Data, err)
	}
	if _, err := service.readChunk(unrelatedSender, Chunk{ID: snap.ID}); err == nil {
		t.Fatal("another device read the first device's snapshot")
	}
	if err := service.release(sender, snap.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.readChunk(sender, Chunk{ID: snap.ID}); err == nil {
		t.Fatal("released snapshot could still be read")
	}

	if err := os.Mkdir(filepath.Join(projectDir, ".private"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".private", "example.txt"), []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".private", filepath.Join(projectDir, "alias")); err != nil {
		t.Skipf("symlink fixture unavailable: %v", err)
	}
	for _, value := range []string{"alias/example.txt", ".private/example.txt", "../example.txt", "C:\\example.txt", "./example.txt"} {
		ref.Path = value
		if file, err := service.Open(ref); err == nil {
			file.Close()
			t.Errorf("accepted a disallowed pathname %q", value)
		}
	}
}

func TestPeerFetchChecksHashBeforePublishing(t *testing.T) {
	s := newPeerFileService(t)
	ctx := context.Background()
	projectDir := t.TempDir()
	p, err := s.engine.CreateProject("Artifact", "", projectDir, false)
	if err != nil {
		t.Fatal(err)
	}
	contents := strings.Repeat("data", ChunkBytes+1)
	if err := os.WriteFile(filepath.Join(projectDir, "payload.txt"), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	ref := Ref{Scope: "project", ProjectID: p.ID, Path: "payload.txt"}
	session := localSession{service: s, source: sender}
	var dst bytes.Buffer
	if got, err := Fetch(ctx, session, ref, &dst); err != nil || got.Name != "payload.txt" || dst.String() != contents {
		t.Fatalf("multi-chunk transfer failed: %+v, %v", got, err)
	}
	dst.Reset()
	session.alter = true
	if _, err := Fetch(ctx, session, ref, &dst); err == nil {
		t.Fatal("modified bytes passed the received checksum")
	}
}

type localSession struct {
	service *Service
	source  string
	alter   bool
}

func (s localSession) Call(ctx context.Context, op string, in any, out any) error {
	request, _ := json.Marshal(in)
	result, _, err := s.service.Handle(ctx, s.source, op, request)
	if err != nil || out == nil {
		return err
	}
	if s.alter && op == "file_chunk" {
		chunk := result.(Chunk)
		chunk.Data[0] ^= 1
		result = chunk
	}
	evidence, _ := json.Marshal(result)
	return json.Unmarshal(evidence, out)
}
