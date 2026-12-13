package engine

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// FileEntry describes one file in a conversation's workspace.
type FileEntry struct {
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Dir      bool      `json:"dir"`
	Modified time.Time `json:"modified"`
}

// ResolveWorkspacePath turns a client-supplied relative path into an absolute
// one inside the conversation's workspace, rejecting anything that escapes.
//
// The agents run with full access on purpose, but the HTTP surface must not:
// an unauthenticated download endpoint that accepts `../../../etc/passwd`
// turns a local app into a file server for the whole machine.
//
// A symlink inside the workspace may point anywhere (agents made it), so a
// directory link is never walked through: the path's parent components must
// resolve inside the workspace. The last component is returned as named; the
// callers that read or delete it go through os.Root as well.
func (e *Engine) ResolveWorkspacePath(threadID, rel string) (string, error) {
	view, err := e.FileWorkspace(threadID, "", "")
	if err != nil {
		return "", err
	}
	return view.ResolvePath(rel)
}

func (view WorkspaceView) ResolvePath(rel string) (string, error) {
	name, err := workspaceRelName(rel)
	if err != nil {
		return "", err
	}
	rootAbs, err := filepath.Abs(view.Path)
	if err != nil {
		return "", fmt.Errorf("engine: workspace: %w", err)
	}
	abs := filepath.Join(rootAbs, name)
	if !strings.HasPrefix(abs, rootAbs+string(os.PathSeparator)) {
		return "", fmt.Errorf("engine: %q is outside the conversation workspace", rel)
	}
	root, err := view.OpenRoot()
	if errors.Is(err, fs.ErrNotExist) {
		return abs, nil
	}
	if err != nil {
		return "", fmt.Errorf("engine: workspace: %w", err)
	}
	defer root.Close()
	if _, err := root.Lstat(name); err != nil && !missingPath(err) {
		return "", fmt.Errorf("engine: %q cannot be resolved inside the conversation workspace: %w", rel, err)
	}
	return abs, nil
}

func (view WorkspaceView) RevealPath(rel string) (string, error) {
	name, err := workspaceRelName(rel)
	if err != nil {
		return "", err
	}
	root, err := view.OpenRoot()
	if err != nil {
		return "", err
	}
	defer root.Close()
	if _, err := root.Stat(name); err != nil {
		return "", err
	}
	return filepath.Join(view.Path, name), nil
}

// workspaceRelName validates a client-supplied workspace path and returns it
// relative to the workspace. Traversal is rejected instead of normalized away:
// cleaning "../../x" to "x" would silently serve a different file than the
// client asked for. Surrounding whitespace is part of a file name, so it is
// kept: "notes.md " and "notes.md" are different files.
func workspaceRelName(rel string) (string, error) {
	if strings.TrimSpace(rel) == "" {
		return "", fmt.Errorf("engine: no path given")
	}
	slashed := filepath.ToSlash(rel)
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("engine: %q may not walk out of the conversation workspace", rel)
		}
	}
	clean := strings.TrimPrefix(path.Clean("/"+slashed), "/")
	if clean == "" {
		return "", fmt.Errorf("engine: no path given")
	}
	return filepath.FromSlash(clean), nil
}

// missingPath reports a lookup that failed only because the path does not
// exist, including a regular file used as a directory component.
func missingPath(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// OpenWorkspaceFile opens a client-named file for reading. A symlink is
// followed only while its target stays inside the workspace.
func (e *Engine) OpenWorkspaceFile(threadID, rel string) (*os.File, error) {
	view, err := e.FileWorkspace(threadID, "", "")
	if err != nil {
		return nil, err
	}
	return view.OpenFile(rel)
}

func (view WorkspaceView) OpenFile(rel string) (*os.File, error) {
	name, err := workspaceRelName(rel)
	if err != nil {
		return nil, err
	}
	root, err := view.OpenRoot()
	if err != nil {
		return nil, fmt.Errorf("engine: workspace: %w", err)
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil && !missingPath(err) {
		return nil, fmt.Errorf("engine: %q cannot be opened inside the conversation workspace: %w", rel, err)
	}
	return f, err
}

// SaveUpload writes an uploaded file into the conversation's workspace and
// records it, returning the workspace-relative path the agents will see.
func (e *Engine) SaveUpload(threadID, name string, write func(io.Writer) error) (_ *store.Attachment, err error) {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	view, err := e.FileWorkspace(threadID, "", "")
	if err != nil {
		return nil, err
	}
	base := filepath.Base(filepath.FromSlash(name))
	if base == "." || base == ".." || base == string(os.PathSeparator) || strings.TrimSpace(base) == "" {
		return nil, fmt.Errorf("engine: upload has no usable file name")
	}
	root, err := view.OpenRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.Mkdir(uploadsDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("engine: create uploads dir: %w", err)
	}
	parent, err := root.Lstat(uploadsDir)
	if err != nil || !parent.IsDir() {
		return nil, ErrFileRoot
	}
	uploads, err := root.OpenRoot(uploadsDir)
	if err != nil {
		return nil, err
	}
	defer uploads.Close()
	if pinned, err := uploads.Stat("."); err != nil || !os.SameFile(parent, pinned) {
		return nil, ErrFileRoot
	}
	file, saved, err := createUpload(uploads, base, 9999)
	if err != nil {
		return nil, err
	}
	original, err := file.Stat()
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	registered := false
	defer func() {
		if !registered {
			err = errors.Join(err, discardUpload(uploads, saved, original))
		}
		e.invalidateFileScan(view.Path)
	}()
	if err := writeUploadFile(file, write); err != nil {
		return nil, err
	}
	if current, err := os.Stat(view.Path); err != nil || !os.SameFile(view.info, current) {
		return nil, ErrFileRoot
	}
	if current, err := root.Lstat(uploadsDir); err != nil || !os.SameFile(parent, current) {
		return nil, ErrFileRoot
	}
	info, err := uploads.Lstat(saved)
	if err != nil || !os.SameFile(original, info) {
		return nil, ErrFileRoot
	}
	att := &store.Attachment{
		ThreadID: threadID,
		Name:     saved,
		RelPath:  path.Join(uploadsDir, saved),
		Size:     info.Size(),
	}
	if err := e.store.AddAttachment(att); err != nil {
		return nil, err
	}
	registered = true
	_ = e.store.TouchThread(threadID)
	return att, nil
}

// uploadsDir keeps user uploads together so the system prompt can point the
// agents at one place and the Files panel can show provenance.
const uploadsDir = config.TaskUploads

// DeleteFile removes one file from a conversation's workspace. Deleting a
// symlink removes the link, never what it points at.
func (e *Engine) DeleteFile(threadID, rel string) error {
	return e.DeleteFileAtRoot(threadID, rel, "")
}

func (e *Engine) DeleteFileAtRoot(threadID, rel, expected string) error {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	view, err := e.FileWorkspace(threadID, "", expected)
	if err != nil {
		return err
	}
	name, err := workspaceRelName(rel)
	if err != nil {
		return err
	}
	if name == config.TaskDirectory || strings.HasPrefix(name, config.TaskDirectory+string(filepath.Separator)) {
		return ErrFileScope
	}
	if view.Isolated && (name == config.TaskWork || name == config.TaskResults || name == config.TaskUploads) {
		return ErrFileScope
	}
	root, err := view.OpenRoot()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("engine: workspace: %w", err)
	}
	if root != nil {
		defer root.Close()
		if err := root.RemoveAll(name); err != nil && !missingPath(err) {
			return fmt.Errorf("engine: delete %s: %w", rel, err)
		}
	}
	if err := e.store.DeleteAttachmentByPath(threadID, filepath.ToSlash(name)); err != nil {
		return err
	}
	e.invalidateFileScan(view.Path)
	return nil
}

func createUpload(dir *os.Root, base string, limit int) (*os.File, string, error) {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	candidate := base
	for index := 1; index <= limit; index++ {
		if index > 1 {
			candidate = fmt.Sprintf("%s-%d%s", stem, index, ext)
		}
		file, err := dir.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if !errors.Is(err, fs.ErrExist) {
			return file, candidate, err
		}
	}
	candidate = fmt.Sprintf("%s-%d%s", stem, time.Now().UnixNano(), ext)
	file, err := dir.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	return file, candidate, err
}

func writeUploadFile(file *os.File, write func(io.Writer) error) (err error) {
	defer func() { err = errors.Join(err, file.Close()) }()
	return write(file)
}

func discardUpload(dir *os.Root, name string, original fs.FileInfo) error {
	current, err := dir.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return ErrFileRoot
	}
	return dir.Remove(name)
}
