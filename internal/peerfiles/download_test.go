package peerfiles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func sourceFixture(t *testing.T) (*Service, Ref, []byte) {
	t.Helper()
	service := newPeerFileService(t)
	project, err := service.engine.CreateProject("Source", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	ref := Ref{Scope: "project", ProjectID: project.ID, Path: "payload.bin"}
	body := append(bytes.Repeat([]byte("a"), ChunkBytes), []byte("tail")...)
	if err := os.WriteFile(filepath.Join(service.engine.ProjectWorkdir(project), ref.Path), body, 0o600); err != nil {
		t.Fatal(err)
	}
	return service, ref, body
}

func TestPeerReadRefusesChangedSnapshotsAndPreservesReplacements(t *testing.T) {
	for _, fault := range []string{"overwrite", "later-block", "substitute", "link", "restart", "expired", "short", "missing"} {
		t.Run(fault, func(t *testing.T) {
			service, ref, body := sourceFixture(t)
			snap, err := service.openTransfer(t.Context(), sender, ref)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(service.base, "downloads", sender+"-"+snap.ID)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			chunk := Chunk{ID: snap.ID}
			reader := service
			switch fault {
			case "overwrite", "later-block":
				if fault == "later-block" {
					chunk.Offset = ChunkBytes - 1
					body[ChunkBytes] = 'x'
				} else {
					body[0] = 'x'
				}
				if err := os.WriteFile(path, body, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			case "substitute", "link":
				if err := os.Rename(path, path+".saved"); err != nil {
					t.Fatal(err)
				}
				if fault == "substitute" {
					err = os.WriteFile(path, body, 0o600)
				} else {
					err = os.Symlink(path+".saved", path)
				}
			case "restart":
				reader = New(service.engine)
			case "expired":
				old := time.Now().Add(-2 * stageTTL)
				err = os.Chtimes(path, old, old)
			case "short":
				err = os.Truncate(path, 1)
			case "missing":
				err = os.Remove(path)
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, err := reader.readChunk(sender, chunk); err == nil || len(got.Data) != 0 {
				t.Errorf("returned %d bytes after %s", len(got.Data), fault)
			}
			_ = reader.release(sender, snap.ID)
			if fault == "link" || fault == "substitute" || fault == "restart" {
				if _, err := os.Lstat(path); err != nil {
					t.Errorf("release removed a file without its original identity: %v", err)
				}
			}
		})
	}
}

func TestDesktopReadRefusesLinkedManagedParents(t *testing.T) {
	for _, part := range []string{"project", "peer-files", "downloads"} {
		t.Run(part, func(t *testing.T) {
			service, ref, body := sourceFixture(t)
			target := t.TempDir()
			parent := service.base
			if part == "project" {
				parent = service.engine.Config().ProjectWorkspaceDir(ref.ProjectID)
				if err := os.Rename(parent, parent+".saved"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(target, ref.Path), body, 0o600); err != nil {
					t.Fatal(err)
				}
			} else if part == "downloads" {
				if err := os.MkdirAll(parent, 0o700); err != nil {
					t.Fatal(err)
				}
				parent = filepath.Join(parent, part)
			}
			if err := os.Symlink(target, parent); err != nil {
				t.Fatal(err)
			}
			if part == "project" {
				if _, err := service.List(Ref{Scope: ref.Scope, ProjectID: ref.ProjectID}); err == nil {
					t.Error("listed through a replaced managed project root")
				}
			}
			if _, err := service.openTransfer(t.Context(), sender, ref); err == nil {
				t.Error("prepared through a linked managed directory")
			}
			if entries, err := os.ReadDir(target); err != nil || (part != "project" && len(entries) != 0) {
				t.Errorf("unrelated directory changed: %d, %v", len(entries), err)
			}
		})
	}
}

func TestPeerSnapshotReadsUnalignedRangesAndReleasesOnlyItsOwnFile(t *testing.T) {
	service, ref, body := sourceFixture(t)
	snap, err := service.openTransfer(t.Context(), sender, ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.release(unrelatedSender, snap.ID); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int64{0, 1, ChunkBytes - 1, ChunkBytes, snap.Size} {
		got, err := service.readChunk(sender, Chunk{ID: snap.ID, Offset: offset})
		if err != nil || got.Offset != offset || !bytes.Equal(got.Data, body[offset:min(offset+ChunkBytes, snap.Size)]) {
			t.Fatalf("wrong snapshot bytes at %d: %v", offset, err)
		}
	}
	for _, req := range []Chunk{{ID: snap.ID, Offset: -1}, {ID: snap.ID, Offset: snap.Size + 1}, {ID: "wrong"}, {ID: snap.ID, Data: []byte("invalid")}} {
		if _, err := service.readChunk(sender, req); err == nil {
			t.Error("accepted invalid chunk request")
		}
	}
	for range 2 {
		if err := service.release(sender, snap.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Lstat(filepath.Join(service.base, "downloads", sender+"-"+snap.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("release left the snapshot: %v", err)
	}
}

type onSnapshotRead struct {
	context.Context
	once   sync.Once
	change func()
}

func (ctx *onSnapshotRead) Err() error {
	ctx.once.Do(ctx.change)
	return ctx.Context.Err()
}

func TestPeerSnapshotRefusalReleasesTheStageButNeverAReplacement(t *testing.T) {
	for _, stage := range []string{"cancel", "source", "replaced"} {
		t.Run(stage, func(t *testing.T) {
			service, ref, _ := sourceFixture(t)
			dir := filepath.Join(service.base, "downloads")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			change := &onSnapshotRead{Context: ctx, change: func() {
				switch stage {
				case "cancel":
					cancel()
				case "source":
					file := filepath.Join(service.engine.Config().ProjectWorkspaceDir(ref.ProjectID), ref.Path)
					if err := os.Truncate(file, 2); err != nil {
						t.Fatal(err)
					}
				case "replaced":
					entries, err := os.ReadDir(dir)
					if err != nil || len(entries) != 1 {
						t.Fatalf("missing staging file: %v", err)
					}
					file := filepath.Join(dir, entries[0].Name())
					if err := os.Rename(file, file+".saved"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(file, []byte("replacement"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}}
			if snap, err := service.openTransfer(change, sender, ref); err == nil || snap.ID != "" || (stage == "cancel" && !errors.Is(err, context.Canceled)) {
				t.Errorf("published invalid snapshot %v, err=%v", snap.ID != "", err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(service.downloads) != 0 || (stage != "replaced" && len(entries) != 0) {
				t.Fatalf("refusal left %d entries and %d receipts: %v", len(entries), len(service.downloads), err)
			}
			if stage == "replaced" {
				if len(entries) != 2 {
					t.Fatalf("expected replacement to survive: %d", len(entries))
				}
				if data, err := os.ReadFile(filepath.Join(dir, entries[0].Name())); err != nil || string(data) != "replacement" {
					t.Errorf("wrong replacement contents: %v", err)
				}
			}
		})
	}
}

func TestPeerSnapshotBudgetRecoversExpiredSlotsWithoutRemovingOtherFiles(t *testing.T) {
	service, ref, _ := sourceFixture(t)
	if _, err := service.openTransfer(t.Context(), "invalid", ref); err == nil {
		t.Fatal("invalid device was admitted")
	}
	if err := service.release(sender, "invalid"); err == nil {
		t.Fatal("invalid release was accepted")
	}
	snap, err := service.openTransfer(t.Context(), sender, ref)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(service.base, "downloads")
	unrelated := filepath.Join(dir, "unrelated")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * stageTTL)
	if err := os.Chtimes(unrelated, old, old); err != nil {
		t.Fatal(err)
	}
	for index := 1; index < maxDownloads; index++ {
		if err := os.WriteFile(filepath.Join(dir, sender+"-"+fmt.Sprintf("%064x", index)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.openTransfer(t.Context(), sender, ref); err == nil {
		t.Fatal("ignored download limit")
	}
	name := sender + "-" + snap.ID
	service.downloads[name].expiry = old
	if _, err := service.readChunk(sender, Chunk{ID: snap.ID}); err == nil {
		t.Fatal("ignored the original lifetime")
	}
	if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil {
		t.Fatal(err)
	}
	later, err := service.openTransfer(t.Context(), sender, ref)
	if err != nil || len(service.downloads) != 1 || later.ID == snap.ID {
		t.Fatalf("expired slot was not recovered: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("removed an unrelated file: %v", err)
	}
	if err := os.Rename(dir, dir+".saved"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.readChunk(sender, Chunk{ID: later.ID}); err == nil {
		t.Fatal("a missing stage was recreated")
	}
	if err := service.release(sender, later.ID); err == nil || len(service.downloads) != 0 {
		t.Fatal("lost failed cleanup or kept a live receipt")
	}
}

func TestPeerSnapshotsFailClosedOnIncompleteFileReads(t *testing.T) {
	service, ref, body := sourceFixture(t)
	file, err := service.Open(ref)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := verifyDownload(ctx, file, info, info.Size(), sha(string(body))); !errors.Is(err, context.Canceled) {
		t.Fatalf("verification lost cancellation: %v", err)
	}
	if _, err := verifyDownload(t.Context(), file, info, info.Size()+1, sha(string(body))); err == nil {
		t.Fatal("verified incomplete source")
	}
	if _, err := verifyDownload(t.Context(), file, info, info.Size(), sha("wrong")); err == nil {
		t.Fatal("verified digest mismatch")
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyDownload(t.Context(), file, info, 0, sha("")); err == nil {
		t.Fatal("verified closed source")
	}
	root, err := service.downloadRoot(true)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := service.createDownload(root, strings.Repeat("a", 64)); err == nil {
		t.Fatal("created through closed directory")
	}
	if err := removeSnapshot(root, ref.Path, info); err == nil {
		t.Fatal("ignored directory inspection failure")
	}
}

func TestPeerSnapshotConcurrentReadsRespectReleaseAndDeviceOwnership(t *testing.T) {
	service, ref, body := sourceFixture(t)
	ready, resume := make(chan string, 1), make(chan struct{})
	ctx := &onSnapshotRead{Context: t.Context(), change: func() {
		entries, err := os.ReadDir(filepath.Join(service.base, "downloads"))
		if err != nil || len(entries) != 1 {
			ready <- ""
			return
		}
		ready <- strings.TrimPrefix(entries[0].Name(), sender+"-")
		<-resume
	}}
	opened := make(chan error, 1)
	go func() {
		_, err := service.openTransfer(ctx, sender, ref)
		opened <- err
	}()
	var id string
	select {
	case id = <-ready:
	case err := <-opened:
		t.Fatalf("copy was not entered: %v", err)
	}
	if _, err := service.readChunk(sender, Chunk{ID: id}); err == nil {
		t.Error("transfer became readable before verification")
	}
	close(resume)
	if err := <-opened; err != nil || !isDigest(id) {
		t.Fatalf("preparing snapshot: %v", err)
	}
	const readers = 32
	start := make(chan struct{})
	results := make(chan error, readers)
	for index := range readers {
		go func() {
			<-start
			device := sender
			if index%2 != 0 {
				device = unrelatedSender
			}
			got, err := service.readChunk(device, Chunk{ID: id, Offset: 1})
			if err == nil && (device != sender || !bytes.Equal(got.Data, body[1:ChunkBytes+1])) {
				results <- errors.New("read wrong device or byte range")
				return
			}
			if err != nil && len(got.Data) != 0 {
				results <- errors.New("refusal returned data")
				return
			}
			results <- nil
		}()
	}
	close(start)
	if err := service.release(sender, id); err != nil {
		t.Error(err)
	}
	for range readers {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if _, err := service.readChunk(sender, Chunk{ID: id}); err == nil {
		t.Fatal("released file remained available")
	}
}
