package update

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
)

// A PE header is sufficient for the structural checks. Version probes and
// mapped-image replacement have separate process tests.
func windowsPE(t *testing.T, arch string, subsystem uint16, version string) []byte {
	t.Helper()
	dos := make([]byte, 128)
	copy(dos, "MZ")
	binary.LittleEndian.PutUint32(dos[60:], uint32(len(dos)))
	var buf bytes.Buffer
	buf.Write(dos)
	buf.WriteString("PE\x00\x00")
	optional := pe.OptionalHeader64{Magic: 0x20b, Subsystem: subsystem, NumberOfRvaAndSizes: 16}
	header := pe.FileHeader{Machine: map[string]uint16{"arm64": pe.IMAGE_FILE_MACHINE_ARM64, "amd64": pe.IMAGE_FILE_MACHINE_AMD64}[arch], Characteristics: pe.IMAGE_FILE_EXECUTABLE_IMAGE, SizeOfOptionalHeader: uint16(binary.Size(optional))}
	for _, part := range []any{header, optional} {
		if err := binary.Write(&buf, binary.LittleEndian, part); err != nil {
			t.Fatal(err)
		}
	}
	buf.WriteString(version)
	return buf.Bytes()
}

func windowsArchive(t *testing.T, body []byte, mode os.FileMode, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, name := range names {
		hdr := &zip.FileHeader{Name: name, Method: zip.Store}
		hdr.SetMode(mode)
		f, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func extractWindowsArchiveAt(source, target string) error {
	archive, err := os.Open(source)
	if err != nil {
		return err
	}
	defer archive.Close()
	staged, err := extractWindowsExecutable(archive, target, "arm64", "1.2.4")
	if err != nil {
		return err
	}
	return staged.file.Close()
}

func protectStagedWindowsFixture(t *testing.T, path string, body []byte) *windowsStaged {
	t.Helper()
	file, err := atomicfile.OpenProtected(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return &windowsStaged{file: file, build: windowsBuildAtFile(file, "1.2.4"), digest: sha256.Sum256(body)}
}

func TestWindowsArchiveRejectsOtherFilesArchitecturesAndExecutableKinds(t *testing.T) {
	const gui = pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
	good := windowsPE(t, "arm64", gui, "1.2.4")
	archive := func(body []byte) []byte { return windowsArchive(t, body, 0755, "zwai.exe") }
	zipBytes := archive(good)
	oversized := bytes.Clone(zipBytes)
	offset := bytes.Index(oversized, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint32(oversized[offset+24:], maxZipBytes+1)
	invalidCRC := bytes.Clone(zipBytes)
	invalidCRC[bytes.Index(invalidCRC, good)+len(good)-1] ^= 1
	dll := bytes.Clone(good)
	binary.LittleEndian.PutUint16(dll[128+4+18:], pe.IMAGE_FILE_EXECUTABLE_IMAGE|pe.IMAGE_FILE_DLL)
	for _, tc := range []struct {
		name    string
		payload []byte
	}{
		{"not zip", []byte("not an archive")}, {"empty archive", windowsArchive(t, nil, 0755)},
		{"empty file", archive(nil)}, {"oversized executable", oversized}, {"damaged body", invalidCRC},
		{"two files", windowsArchive(t, good, 0755, "zwai.exe", "readme")},
		{"duplicate", windowsArchive(t, good, 0755, "zwai.exe", "zwai.exe")},
		{"traversal", windowsArchive(t, good, 0755, "../zwai.exe")},
		{"backslash", windowsArchive(t, good, 0755, `..\zwai.exe`)},
		{"directory prefix", windowsArchive(t, good, 0755, "release/zwai.exe")},
		{"alternate stream", windowsArchive(t, good, 0755, "zwai.exe:data")},
		{"symlink", windowsArchive(t, good, os.ModeSymlink|0755, "zwai.exe")},
		{"bad header", archive([]byte("wrong"))}, {"truncated PE", archive([]byte("MZ"))},
		{"dll", archive(dll)}, {"other architecture", archive(windowsPE(t, "amd64", gui, "1.2.4"))},
		{"console", archive(windowsPE(t, "arm64", pe.IMAGE_SUBSYSTEM_WINDOWS_CUI, "1.2.4"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source, target := filepath.Join(dir, "release.zip"), filepath.Join(dir, "stage")
			if err := os.WriteFile(source, tc.payload, 0600); err != nil {
				t.Fatal(err)
			}
			if err := extractWindowsArchiveAt(source, target); err == nil {
				t.Fatal("accepted malformed Windows release")
			}
			if _, err := os.Lstat(filepath.Join(dir, "zwai.exe")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("archive entry chose its own path: %v", err)
			}
		})
	}
	dir := t.TempDir()
	source, target := filepath.Join(dir, "release.zip"), filepath.Join(dir, "stage")
	if err := verifyWindowsPE(target, "arm64"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, zipBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := extractWindowsArchiveAt(source, target); err != nil {
		t.Fatal(err)
	}
	if err := extractWindowsArchiveAt(source, target); !errors.Is(err, os.ErrExist) {
		t.Fatalf("clobbered stage: %v", err)
	}
	body, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(body, good) {
		t.Fatalf("staged bytes changed: %v", err)
	}
}
