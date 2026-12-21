package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBackupRoundTripsNonPortableNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix filename characters")
	}
	src := seed(t)
	root := src.cfg.ProjectWorkspaceDir(src.project.ID)
	names := []string{"a:b/empty:folder", `a:b/item\value`, "a%3Ab/item%5Cvalue", "a:b/item/value"}
	for _, name := range names {
		writeText(t, filepath.Join(root, name), name)
	}
	out := filepath.Join(t.TempDir(), "copy"+Extension)
	if _, err := Create(t.Context(), Options{DataDir: src.dir, Kind: KindProject, ProjectID: src.project.ID, Output: out}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if _, err := Restore(t.Context(), RestoreOptions{DataDir: dest, Path: out, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if got := readText(t, filepath.Join(dest, "projects", src.project.ID, "workspace", name)); got != name {
			t.Errorf("restored %q as %q", name, got)
		}
	}
}

func TestBackupRoundTripsCompressibleFiles(t *testing.T) {
	src := seed(t)
	body := strings.Repeat("x", 2<<20)
	writeText(t, filepath.Join(src.cfg.ProjectWorkspaceDir(src.project.ID), "padding"), body)
	out := filepath.Join(t.TempDir(), "copy"+Extension)
	if _, err := Create(t.Context(), Options{DataDir: src.dir, Kind: KindFull, Output: out}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if _, err := Restore(t.Context(), RestoreOptions{DataDir: dest, Path: out, Confirm: true, Replace: true}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dest, "projects", src.project.ID, "workspace", "padding"))
	if err != nil || !bytes.Equal(raw, []byte(body)) {
		t.Fatalf("compressible file did not survive: %v", err)
	}
}

func TestBackupCanReadItsOwnLargeArchive(t *testing.T) {
	// Exercise both boundaries with a small fixture.
	oldCount, oldBytes := maxZipEntries, maxArchiveBytes
	defer func() { maxZipEntries, maxArchiveBytes = oldCount, oldBytes }()
	src := seed(t)
	for _, limit := range []string{"entries", "bytes"} {
		t.Run(limit, func(t *testing.T) {
			maxZipEntries, maxArchiveBytes = oldCount, oldBytes
			if limit == "entries" {
				maxZipEntries = 10
			} else {
				maxArchiveBytes = 32 << 10
			}
			out := filepath.Join(t.TempDir(), "large"+Extension)
			if _, err := Create(t.Context(), Options{DataDir: src.dir, Kind: KindFull, Output: out}); err != nil {
				t.Fatal(err)
			}
			if _, err := Preview(t.Context(), t.TempDir(), nil, out); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBackupExtendedFormatStillValidatesPathsAndContents(t *testing.T) {
	raw := []byte("payload")
	for _, rel := range []string{"../folder:name", "/file:name", "a:b/../escape", "ordinary", "bad:\x00name"} {
		name := encodedFilesPrefix + base64.RawURLEncoding.EncodeToString([]byte(rel))
		m := Manifest{Kind: KindFull, Format: extendedFormat, SHA256: map[string]string{
			databaseName: hashOf(raw), "config.yaml": hashOf(raw), name: hashOf(raw),
		}}
		file := manifestZip(t, mustJSON(t, m), map[string][]byte{databaseName: raw, "config.yaml": raw, name: raw})
		if _, err := openArchive(file); !errors.Is(err, ErrInvalid) {
			t.Fatalf("encoded path %q: %v", rel, err)
		}
	}
	for _, format := range []int{FormatVersion, extendedFormat} {
		name := "files/projects/note"
		m := Manifest{Kind: KindFull, Format: format, SHA256: map[string]string{
			databaseName: hashOf(raw), "config.yaml": hashOf(raw), name: hashOf(raw),
		}}
		file := manifestZip(t, mustJSON(t, m), map[string][]byte{databaseName: raw, "config.yaml": raw, name: []byte("changed")})
		if _, err := Preview(t.Context(), t.TempDir(), nil, file); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "checksum") {
			t.Fatalf("preview missed corrupted file: %v", err)
		}
	}
}

func TestBackupExtendedLimits(t *testing.T) {
	entry := func(name string, size uint64) *zip.File {
		return &zip.File{FileHeader: zip.FileHeader{Name: name, CompressedSize64: size, UncompressedSize64: size}}
	}
	pipe := entry("files/projects/item", 0)
	pipe.SetMode(os.ModeNamedPipe | 0o600)
	bomb := entry("files/workspaces/x", 2<<20)
	bomb.CompressedSize64 = 128
	for _, f := range []*zip.File{pipe, bomb, entry("config.yaml", uint64(maxConfigBytes)+1),
		entry(manifestName, uint64(maxManifestBytes)+1), entry(databaseName, ^uint64(0))} {
		if _, err := validateHeaders([]*zip.File{f}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted unsafe header %s %d", f.Name, f.UncompressedSize64)
		}
	}
	large := entry(databaseName, uint64(maxExtendedBytes))
	if extended, err := validateHeaders([]*zip.File{large}); err != nil || !extended {
		t.Fatalf("extended boundary: %v %v", extended, err)
	}
	if _, err := validateHeaders([]*zip.File{large, entry("files/workspaces/extra", 1)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("uncompressed total beyond extended limit: %v", err)
	}
	if err := checkWrittenArchive(filepath.Join(t.TempDir(), "missing"), FormatVersion); err == nil {
		t.Fatal("accepted missing output")
	}
}

func TestBackupManifestCountsTowardsLimits(t *testing.T) {
	prev := maxArchiveBytes
	defer func() { maxArchiveBytes = prev }()
	maxArchiveBytes = 8
	items := []zipItem{{name: databaseName, body: []byte("db")}, {name: "config.yaml", body: []byte("config")}}
	out := filepath.Join(t.TempDir(), "archive"+Extension)
	m, err := writeArchive(t.Context(), out, items, Manifest{Kind: KindFull, Format: FormatVersion}, false)
	if err != nil || m.Format != extendedFormat {
		t.Fatalf("written format %d: %v", m.Format, err)
	}
	if err := checkWrittenArchive(out, FormatVersion); !errors.Is(err, ErrInvalid) {
		t.Fatalf("accepted large output as v1: %v", err)
	}
	arc, err := readArchive(out, true)
	if err != nil {
		t.Fatal(err)
	}
	defer arc.close()
	if _, err := os.Stat(arc.dbPath); !os.IsNotExist(err) {
		t.Fatalf("full preview materialized the database: %v", err)
	}
	m.Format = FormatVersion
	v1 := manifestZip(t, mustJSON(t, m), map[string][]byte{databaseName: []byte("db"), "config.yaml": []byte("config")})
	if _, err := openArchive(v1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("large v1 accepted: %v", err)
	}
}

func TestBackupCancelledOrInvalidWriteKeepsPreviousOutput(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "previous"+Extension)
	writeText(t, out, "saved")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := collectTree(ctx, filepath.Dir(dir), filepath.Base(dir), nil, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled walk: %v", err)
	}
	if _, err := writeArchive(ctx, out, []zipItem{{name: databaseName}}, Manifest{}, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled write: %v", err)
	}
	for _, name := range []string{"../escape", "unrecognized"} {
		if _, err := writeArchive(t.Context(), out, []zipItem{{name: name}}, Manifest{}, false); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid output %q: %v", name, err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || readText(t, out) != "saved" {
		t.Fatal("changed previous backup or left a temporary file")
	}
}

func TestBackupStreamsOrdinaryLargeFilesAndKeepsCopyErrors(t *testing.T) {
	data := make([]byte, 2<<20)
	random := rand.NewChaCha8([32]byte{})
	if _, err := random.Read(data); err != nil {
		t.Fatal(err)
	}
	if archiveMethod(bytes.NewReader(data), int64(len(data))) != zip.Deflate {
		t.Fatal("ordinary input stored without compression")
	}
	target := filepath.Join(t.TempDir(), "dest")
	if err := extractFile(target, io.MultiReader(bytes.NewReader(data), failingBackupRead{})); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("lost read failure: %v", err)
	}
	if err := extractFile(filepath.Join(target, "child"), bytes.NewReader(data)); err == nil {
		t.Fatal("copied through an ordinary file")
	}
}

type failingBackupRead struct{}

func (failingBackupRead) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestBackupDoesNotSkipPartialReadsOrOtherInputs(t *testing.T) {
	item := zipItem{name: "files/workspaces/th_files/data", path: "input"}
	for _, err := range []error{
		&os.PathError{Op: "read", Path: item.path, Err: os.ErrPermission},
		&os.PathError{Op: "open", Path: "output", Err: os.ErrPermission},
		&os.PathError{Op: "open", Path: item.path, Err: os.ErrNotExist},
	} {
		if _, ok := unreadableWorkspacePath(item, err); ok {
			t.Fatalf("allowed %v", err)
		}
	}
	item.name = databaseName
	if _, ok := unreadableWorkspacePath(item, &os.PathError{Op: "open", Path: item.path, Err: os.ErrPermission}); ok {
		t.Fatal("skipped database")
	}
	item.size, item.name = maxExtendedBytes+1, "files/workspaces/th_files/large"
	if _, err := writeArchive(t.Context(), filepath.Join(t.TempDir(), "out"), []zipItem{item}, Manifest{}, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too large: %v", err)
	}
}
