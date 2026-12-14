// Package peerfiles transfers regular files between authenticated desktops.
package peerfiles

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const MaxBatchBytes int64 = 256 << 20
const MaxBatchFiles = 8
const ChunkBytes = 36 << 10
const stageTTL = 24 * time.Hour

type Service struct {
	engine    *engine.Engine
	base      string
	mu        sync.Mutex
	downloads map[string]*downloadSnapshot
}

func New(eng *engine.Engine) *Service {
	return &Service{engine: eng, base: filepath.Join(eng.Config().DataDir(), "peer-files"), downloads: make(map[string]*downloadSnapshot)}
}

type Ref struct {
	Scope     string `json:"scope"`
	ProjectID string `json:"project_id,omitempty"`
	ThreadID  string `json:"thread_id,omitempty"`
	Path      string `json:"path,omitempty"`
	Directory string `json:"directory,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
}

type Entry struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Directory bool      `json:"directory"`
	Size      int64     `json:"size"`
	Modified  time.Time `json:"modified"`
}

type Page struct {
	Files []Entry `json:"files"`
	Next  string  `json:"next_cursor,omitempty"`
}

type Transfer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Offset int64  `json:"offset"`
	Done   bool   `json:"done"`
}

type Chunk struct {
	ID     string `json:"id"`
	Offset int64  `json:"offset"`
	Data   []byte `json:"data,omitempty"`
}

func bad(message string) error {
	return &desktoppair.Error{Kind: "bad_request", Message: message}
}

func notFound() error {
	return &desktoppair.Error{Kind: "not_found", Message: "The file or directory is unavailable"}
}

func parse(raw json.RawMessage, out any) error {
	if json.Unmarshal(raw, out) != nil {
		return bad("Invalid file request")
	}
	return nil
}

// Handle returns handled=false when the dispatcher should try another service.
func (s *Service) Handle(ctx context.Context, source, op string, raw json.RawMessage) (data any, handled bool, err error) {
	switch op {
	case "files", "file_open":
		var ref Ref
		if err = parse(raw, &ref); err == nil {
			if op == "files" {
				data, err = s.List(ref)
			} else {
				data, err = s.openTransfer(ctx, source, ref)
			}
		}
	case "file_chunk", "file_release":
		var chunk Chunk
		if err = parse(raw, &chunk); err == nil {
			switch op {
			case "file_chunk":
				data, err = s.readChunk(source, chunk)
			case "file_release":
				data, err = true, s.release(source, chunk.ID)
			}
		}
	case "file_put":
		var put Put
		if err = parse(raw, &put); err == nil {
			data, err = s.put(ctx, source, put)
		}
	case "file_offer":
		var offer Transfer
		if err = parse(raw, &offer); err == nil {
			data, err = s.offer(ctx, source, offer)
		}
	default:
		return nil, false, nil
	}
	return data, true, err
}

func (s *Service) openRoot(ref Ref) (*os.Root, error) {
	var dir string
	switch ref.Scope {
	case "project":
		if ref.ProjectID == "" || ref.ThreadID != "" {
			return nil, bad("Select a project directory")
		}
		root, err := s.engine.OpenProjectFileRoot(ref.ProjectID)
		if err != nil {
			return nil, notFound()
		}
		return root, nil
	case "task":
		if ref.ThreadID == "" || ref.ProjectID != "" {
			return nil, bad("Select a task directory")
		}
		view, err := s.engine.FileWorkspace(ref.ThreadID, engine.FileScopeTask, "")
		if err != nil {
			return nil, notFound()
		}
		if view.HasProject && !view.Isolated {
			return nil, bad("This older task shares its project directory; open its project instead")
		}
		root, err := view.OpenRoot()
		if err != nil {
			return nil, notFound()
		}
		return root, nil
	case "inbox":
		if ref.ProjectID != "" || ref.ThreadID != "" {
			return nil, bad("Invalid inbox scope")
		}
		dir = filepath.Join(s.base, "inbox")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	default:
		return nil, bad("Unknown file scope")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, notFound()
	}
	return root, nil
}

func safeName(value string) bool {
	if !fs.ValidPath(value) || value == "." || len(value) > 1024 || strings.ContainsAny(value, "\\:\x00\r\n") {
		return false
	}
	for _, segment := range strings.Split(value, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

// List returns one page of user-visible files in an explicitly selected root.
func (s *Service) List(ref Ref) (Page, error) {
	page := Page{Files: []Entry{}}
	root, err := s.openRoot(ref)
	if err != nil {
		return page, err
	}
	defer root.Close()
	dir := ref.Directory
	if dir == "" {
		dir = "."
	} else if !safeName(dir) {
		return page, bad("Invalid relative directory")
	}
	var after string
	if ref.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(ref.Cursor)
		if err != nil || !safeName(string(raw)) || path.Dir(string(raw)) != dir {
			return page, bad("Invalid directory cursor")
		}
		after = path.Base(string(raw))
	}
	if dir != "." {
		if err := noSymlinks(root, dir); err != nil {
			return page, err
		}
	}
	items, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return page, notFound()
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name() < items[j].Name() })
	budget := 44 << 10
	for _, item := range items {
		name := item.Name()
		rel := path.Join(dir, name)
		if name <= after || !safeName(rel) || item.Type()&fs.ModeSymlink != 0 {
			continue
		}
		info, err := item.Info()
		if err != nil {
			return page, notFound()
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			continue
		}
		display := name
		if ref.Scope == "inbox" {
			display = InboxName(name)
		}
		item := Entry{Name: display, Path: rel, Directory: info.IsDir(), Size: info.Size(), Modified: info.ModTime()}
		encoded, err := json.Marshal(item)
		if err != nil {
			return page, err
		}
		if len(page.Files) == 80 || len(encoded) >= budget {
			page.Next = base64.RawURLEncoding.EncodeToString([]byte(page.Files[len(page.Files)-1].Path))
			break
		}
		page.Files = append(page.Files, item)
		budget -= len(encoded) + 1
	}
	return page, nil
}

// Open returns a regular file rooted at the selected project, task or inbox.
func (s *Service) Open(ref Ref) (*os.File, error) {
	if !safeName(ref.Path) {
		return nil, bad("Invalid relative file path")
	}
	root, err := s.openRoot(ref)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := noSymlinks(root, path.Dir(ref.Path)); err != nil {
		return nil, err
	}
	info, err := root.Lstat(filepath.FromSlash(ref.Path))
	if err != nil || !info.Mode().IsRegular() {
		return nil, notFound()
	}
	file, err := root.Open(filepath.FromSlash(ref.Path))
	if err != nil {
		return nil, notFound()
	}
	if actual, err := file.Stat(); err != nil || !actual.Mode().IsRegular() || !os.SameFile(actual, info) {
		file.Close()
		return nil, notFound()
	}
	return file, nil
}

func isDigest(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size && value == strings.ToLower(value)
}

func validDevice(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == 16 && value == strings.ToLower(value)
}

func Digest(ctx context.Context, dst io.Writer, src io.Reader, ceiling int64) (int64, string, error) {
	hash := sha256.New()
	reader := contextReader{ctx: ctx, src: src}
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(reader, ceiling+1))
	if n > ceiling {
		err = &desktoppair.Error{Kind: "too_large", Message: "The file exceeds the transfer budget"}
	}
	return n, hex.EncodeToString(hash.Sum(nil)), err
}

type contextReader struct {
	ctx context.Context
	src io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func removeExpired(dir string) error {
	items, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(-stageTTL)
	for _, item := range items {
		info, err := item.Info()
		if err == nil && info.ModTime().Before(deadline) {
			if err := os.RemoveAll(filepath.Join(dir, item.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func missing(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// InboxName extracts the original name from a managed inbox entry.
func InboxName(name string) string {
	if len(name) > 65 && name[64] == '-' && isDigest(name[:64]) {
		return name[65:]
	}
	return path.Base(name)
}

// OpenReceived binds a delegated attachment to the sending device and offer.
func (s *Service) OpenReceived(ctx context.Context, source string, ref store.PeerAttachment) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validDevice(source) || !safeName(ref.Name) || strings.Contains(ref.Name, "/") ||
		!isDigest(ref.SHA256) || ref.Size < 0 || ref.Size > MaxBatchBytes || ref.ID != TransferID(ref.Name, ref.SHA256, ref.Size) {
		return nil, bad("Invalid received attachment")
	}
	_, target := s.uploadPaths(source, Transfer{ID: ref.ID, Name: ref.Name})
	if filepath.Base(target) != ref.Path {
		return nil, notFound()
	}
	file, err := s.Open(Ref{Scope: "inbox", Path: ref.Path})
	if err != nil {
		return nil, err
	}
	if info, err := file.Stat(); err != nil || info.Size() != ref.Size {
		_ = file.Close()
		return nil, notFound()
	}
	return file, nil
}

func noSymlinks(root *os.Root, dir string) error {
	if dir == "." {
		return nil
	}
	entry := ""
	for _, segment := range strings.Split(dir, "/") {
		entry = path.Join(entry, segment)
		info, err := root.Lstat(filepath.FromSlash(entry))
		if err != nil || !info.IsDir() {
			return notFound()
		}
	}
	return nil
}
