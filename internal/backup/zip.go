package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const maxCompressRatio = 200

// Tests lower the v1 boundaries to exercise automatic format selection.
var (
	maxZipEntries   = 100000
	maxArchiveBytes = int64(64 << 30)
)

// zipBombMinUncompressed avoids treating a tiny, highly compressible file as
// an attack. Tests lower it; production stays at 1 MiB.
var zipBombMinUncompressed int64 = 1 << 20

func safeZipPath(name string) (string, error) {
	if name == "" || strings.Contains(name, `\`) || strings.Contains(name, ":") || strings.HasPrefix(name, "/") {
		return "", invalidf("path %q", name)
	}
	if name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, "/../") || strings.HasSuffix(name, "/..") {
		return "", invalidf("path %q", name)
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", invalidf("path %q", name)
	}
	return clean, nil
}

func validateHeaders(files []*zip.File) (bool, error) {
	extended := len(files) > maxZipEntries
	if len(files) == 0 || len(files) > maxExtendedEntries {
		return false, invalidf("entry count")
	}
	seen := make(map[string]struct{}, len(files))
	var total int64
	for _, f := range files {
		name, err := safeZipPath(f.Name)
		if err != nil {
			return false, err
		}
		if _, ok := seen[name]; ok {
			return false, invalidf("duplicate path %s", name)
		}
		seen[name] = struct{}{}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return false, invalidf("symlink %s", name)
		}
		if !mode.IsRegular() && mode.Type() != os.ModeDir {
			return false, invalidf("unsupported entry %s", name)
		}
		switch name {
		case manifestName, "config.yaml", databaseName:
			if mode.IsDir() || (name == manifestName && f.UncompressedSize64 > uint64(maxManifestBytes)) ||
				(name == "config.yaml" && f.UncompressedSize64 > uint64(maxConfigBytes)) {
				return false, invalidf("invalid metadata entry %s", name)
			}
		default:
			if _, err := archiveFilePath(name); err != nil {
				return false, err
			}
			extended = extended || strings.HasPrefix(name, encodedFilesPrefix)
		}
		if mode.IsDir() {
			continue
		}
		if f.UncompressedSize64 > uint64(maxExtendedBytes-total) {
			return false, invalidf("uncompressed backup is too large")
		}
		total += int64(f.UncompressedSize64)
		if excessiveRatio(f.UncompressedSize64, f.CompressedSize64) {
			return false, invalidf("compressed entry %s is not a backup", name)
		}
	}
	return extended || total > maxArchiveBytes, nil
}

type zipItem struct {
	name       string
	path       string
	body       []byte
	size       int64 // size estimate from the tree walk
	checkFirst bool
	dir        bool
}

// progressStride is how often a large file moves the archive bar. Small
// files still move it once, when that file has been copied.
const progressStride = 256 << 10

func writeArchive(ctx context.Context, dest string, items []zipItem, manifest Manifest, skipUnreadable bool) (Manifest, error) {
	if err := failNext(); err != nil {
		return Manifest{}, err
	}
	if len(items)+1 > maxExtendedEntries {
		return Manifest{}, invalidf("entry count")
	}
	total := archiveBytes(items)
	if total < 0 || total > maxExtendedBytes {
		return Manifest{}, invalidf("uncompressed backup is too large")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return Manifest{}, err
	}
	f, err := os.CreateTemp(filepath.Dir(dest), ".zwai-backup-*")
	if err != nil {
		return Manifest{}, err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	zw := zip.NewWriter(f)
	hashes := make(map[string]string, len(items))
	var done int64
	reportProgress(ctx, Progress{Phase: PhaseArchive, Total: total})
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			_ = f.Close()
			return Manifest{}, err
		}
		name, err := safeZipPath(item.name)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return Manifest{}, err
		}
		size := itemBytes(item)
		base := done
		sum, err := writeItem(zw, name, item, func(copied int64) {
			if copied < size {
				reportProgress(ctx, Progress{Phase: PhaseArchive, Done: base + copied, Total: total})
			}
		})
		if err != nil {
			rel, denied := unreadableWorkspacePath(item, err)
			if !denied || !skipUnreadable {
				_ = f.Close()
				return Manifest{}, err
			}
			// Older clients would replace data without showing the omission.
			manifest.Format = extendedFormat
			manifest.SkippedUnreadable = append(manifest.SkippedUnreadable, rel)
		} else if !item.dir {
			hashes[name] = sum
		}
		done = base + size
		reportProgress(ctx, Progress{Phase: PhaseArchive, Done: done, Total: total})
	}
	manifest.SHA256 = hashes
	if len(items)+1 > maxZipEntries || total > maxArchiveBytes {
		manifest.Format = extendedFormat
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		_ = f.Close()
		return Manifest{}, err
	}
	// The manifest itself consumes an entry and uncompressed bytes.
	if manifest.Format != extendedFormat && total+int64(len(raw)) > maxArchiveBytes {
		manifest.Format = extendedFormat
		raw, err = json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			_ = f.Close()
			return Manifest{}, err
		}
	}
	if _, err := writeItem(zw, manifestName, zipItem{name: manifestName, body: raw}, nil); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return Manifest{}, err
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		return Manifest{}, err
	}
	if err := f.Close(); err != nil {
		return Manifest{}, err
	}
	// Validate the final sizes and names before replacing a previous backup.
	if err := checkWrittenArchive(tmp, manifest.Format); err != nil {
		return Manifest{}, err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return Manifest{}, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return Manifest{}, err
	}
	ok = true
	return manifest, nil
}

// Only a permission refusal on opening a workspace input happens before
// the ZIP header. A partial read, failed output or missing file must abort.
func unreadableWorkspacePath(item zipItem, err error) (string, bool) {
	var e *os.PathError
	if !errors.As(err, &e) || e.Op != "open" || e.Path != item.path || !errors.Is(e, os.ErrPermission) {
		return "", false
	}
	local, err := archiveFilePath(item.name)
	if err != nil {
		return "", false
	}
	rel := filepath.ToSlash(local)
	parts := strings.SplitN(rel, "/", 4)
	return rel, len(parts) >= 3 && parts[0] == "workspaces" ||
		len(parts) == 4 && parts[0] == "projects" && parts[2] == "workspace"
}

func archiveBytes(items []zipItem) int64 {
	var total int64
	for _, item := range items {
		total += itemBytes(item)
	}
	return total
}

func itemBytes(item zipItem) int64 {
	if item.dir {
		return 0
	}
	if item.path == "" {
		return int64(len(item.body))
	}
	if item.name != databaseName {
		return item.size
	}
	info, err := os.Stat(item.path)
	if err != nil {
		return 0
	}
	return info.Size()
}

type copyCounter struct {
	w    io.Writer
	n    int64
	next int64
	on   func(int64)
}

func (c *copyCounter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if n > 0 {
		c.n += int64(n)
		if c.on != nil && c.n >= c.next {
			c.on(c.n)
			c.next = c.n + progressStride
		}
	}
	return n, err
}

func writeItem(zw *zip.Writer, name string, item zipItem, onCopy func(int64)) (string, error) {
	h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now().UTC()}
	if item.dir {
		if !strings.HasSuffix(h.Name, "/") {
			h.Name += "/"
		}
		h.Method = zip.Store
		h.SetMode(os.ModeDir | 0o700)
		_, err := zw.CreateHeader(h)
		return "", err
	}
	var source io.ReaderAt = bytes.NewReader(item.body)
	size := int64(len(item.body))
	if item.path != "" {
		in, err := os.OpenFile(item.path, os.O_RDONLY|archiveReadFlags, 0)
		if err != nil {
			return "", err
		}
		defer in.Close()
		info, err := in.Stat()
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", invalidf("file type changed: %s", item.path)
		}
		source, size = in, info.Size()
	}
	h.Method = archiveMethod(source, size)
	h.SetMode(0o600)
	w, err := zw.CreateHeader(h)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	var dst io.Writer = io.MultiWriter(w, hash)
	if onCopy != nil {
		dst = &copyCounter{w: dst, next: progressStride, on: onCopy}
	}
	if n, err := io.Copy(dst, io.NewSectionReader(source, 0, size)); err != nil {
		return "", err
	} else if n != size {
		return "", io.ErrUnexpectedEOF
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

type openedArchive struct {
	manifest Manifest
	root     string
	dbPath   string
	config   []byte
	filesDir string
}

func (a *openedArchive) close() {
	if a != nil && a.root != "" {
		_ = os.RemoveAll(a.root)
	}
}

func openArchive(path string) (*openedArchive, error) {
	return readArchive(path, false)
}

func readArchive(path string, preview bool) (*openedArchive, error) {
	if err := failNext(); err != nil {
		return nil, err
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, invalidf("open archive")
	}
	defer r.Close()
	extended, err := validateHeaders(r.File)
	if err != nil {
		return nil, err
	}
	var manifestFile *zip.File
	for _, f := range r.File {
		if f.Name == manifestName {
			manifestFile = f
			break
		}
	}
	if manifestFile == nil {
		return nil, invalidf("missing manifest")
	}
	raw, err := readZipFile(manifestFile)
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, invalidf("manifest")
	}
	if manifest.Format != extendedFormat && (extended || manifest.Format != FormatVersion) {
		return nil, invalidf("archive format or limits")
	}
	if manifest.Kind != KindFull && manifest.Kind != KindProject {
		return nil, invalidf("manifest")
	}
	if manifest.Kind == KindProject && !validID(manifest.ProjectID) {
		return nil, invalidf("project id")
	}
	root, err := os.MkdirTemp("", "zwai-backup-*")
	if err != nil {
		return nil, err
	}
	arc := &openedArchive{manifest: manifest, root: root, filesDir: filepath.Join(root, "files")}
	if err := os.MkdirAll(arc.filesDir, 0o700); err != nil {
		arc.close()
		return nil, err
	}
	verified := 0
	for _, f := range r.File {
		name, _ := safeZipPath(f.Name) // validateHeaders checked names and uniqueness.
		if name == manifestName {
			continue
		}
		if err := arc.extract(f, name, preview); err != nil {
			arc.close()
			return nil, err
		}
		if !f.FileInfo().IsDir() {
			verified++
		}
	}
	if verified != len(manifest.SHA256) {
		arc.close()
		return nil, invalidf("missing entry")
	}
	if arc.dbPath == "" {
		arc.close()
		return nil, invalidf("missing database")
	}
	if manifest.Kind == KindFull && arc.config == nil {
		arc.close()
		return nil, invalidf("missing config")
	}
	if manifest.Kind == KindProject && arc.config != nil {
		arc.close()
		return nil, invalidf("a project backup has no config")
	}
	return arc, nil
}

// Stream even the database. Preview verifies the same checksums without
// unpacking the workspace or a full backup's database onto the local disk.
func (a *openedArchive) extract(f *zip.File, name string, preview bool) error {
	var target string
	switch name {
	case databaseName:
		a.dbPath = filepath.Join(a.root, databaseName)
		if !preview || a.manifest.Kind == KindProject {
			target = a.dbPath
		}
	case "config.yaml":
	default:
		rel, err := archiveFilePath(name)
		if err != nil {
			return err
		}
		if !preview {
			target = filepath.Join(a.filesDir, rel)
		}
		if f.FileInfo().IsDir() {
			if preview {
				return nil
			}
			return os.MkdirAll(target, 0o700)
		}
	}
	r, err := f.Open()
	if err != nil {
		return invalidf("read %s", name)
	}
	defer r.Close()
	hash := sha256.New()
	reader := io.TeeReader(io.LimitReader(r, int64(f.UncompressedSize64)+1), hash)
	switch {
	case name == "config.yaml":
		a.config, err = io.ReadAll(reader)
	case target != "":
		err = extractFile(target, reader)
	default:
		_, err = io.Copy(io.Discard, reader)
	}
	if err != nil {
		return err
	}
	if a.manifest.SHA256[name] != hex.EncodeToString(hash.Sum(nil)) {
		return invalidf("checksum %s", name)
	}
	return nil
}

func readZipFile(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, invalidf("read %s", f.Name)
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
}

func extractFile(target string, body io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, body)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func inside(root, target string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}
