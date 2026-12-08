package remote

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
)

// FileChunkRaw leaves room for base64, response metadata and the pairlink seal.
const FileChunkRaw = 36 << 10

func handleFiles(eng *engine.Engine, req Request, path, sessionID string) Response {
	view, err := eng.FileWorkspace(req.ThreadID, req.FileScope, req.FileRoot)
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	query := strings.TrimSpace(req.Text)
	directory := req.Directory
	if query != "" {
		directory = ""
	}
	prefix := fileCursorPrefix(view.Root, directory, query)
	revision, start, err := parseFileCursor(req.Cursor, prefix)
	if err != nil {
		return fail(req.ID, path, sessionID, "bad_request", err.Error())
	}
	var entries []engine.FileEntry
	if query != "" {
		entries, err = eng.SearchWorkspace(context.Background(), view, query)
	} else {
		entries, err = eng.ListWorkspace(view, directory)
	}
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	// Continuations must see the same inventory as the preceding page.
	// Checking its contents also catches a deletion paired with an insertion.
	slices.SortFunc(entries, func(a, b engine.FileEntry) int { return strings.Compare(a.Path, b.Path) })
	current := fileListingRevision(entries)
	if revision != "" && revision != current {
		return fail(req.ID, path, sessionID, "file_listing_changed", "Workspace files changed while loading. Reload the list.")
	}
	if start > 0 && start >= len(entries) {
		return fail(req.ID, path, sessionID, "bad_request", "file cursor is not usable for this listing")
	}
	uploaded := map[string]bool{}
	if req.FileScope != engine.FileScopeProject {
		uploads, err := eng.Store().ListAttachments(req.ThreadID)
		if err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		for _, item := range uploads {
			uploaded[item.RelPath] = true
		}
	}
	resp := okBase(req.ID, path, sessionID)
	resp.FileView = &view
	fit := resp
	for i := start; i < len(entries); i++ {
		entry := entries[i]
		resp.Files = append(resp.Files, FileView{
			Path: entry.Path, Name: entry.Name, Size: entry.Size,
			Dir: entry.Dir, Modified: entry.Modified, Uploaded: uploaded[entry.Path],
		})
		resp.More = i+1 < len(entries)
		resp.Next = ""
		if resp.More {
			resp.Next = prefix + current + "." + strconv.Itoa(i+1)
		}
		// A long filename or its cursor must fit in the same sealed frame.
		if raw, err := json.Marshal(resp); err != nil || len(raw) > plaintextBudget() {
			if len(fit.Files) == 0 {
				return fail(req.ID, path, sessionID, "too_large", "file entry exceeds the phone frame limit")
			}
			return fit
		}
		fit = resp
	}
	return fit
}

func fileCursorPrefix(root, directory, query string) string {
	identity, _ := json.Marshal([]string{root, directory, query})
	digest := sha256.Sum256(identity)
	return hex.EncodeToString(digest[:]) + "."
}

func parseFileCursor(cursor, prefix string) (string, int, error) {
	if cursor == "" {
		return "", 0, nil
	}
	if suffix, ok := strings.CutPrefix(cursor, prefix); ok {
		revision, offset, _ := strings.Cut(suffix, ".")
		start, err := strconv.Atoi(offset)
		if _, hexErr := hex.DecodeString(revision); len(revision) == sha256.Size*2 && hexErr == nil && err == nil && start > 0 {
			return revision, start, nil
		}
	}
	return "", 0, errors.New("file cursor is not usable for this listing")
}

func fileListingRevision(entries []engine.FileEntry) string {
	digest := sha256.New()
	for _, entry := range entries {
		_, _ = digest.Write([]byte(entry.Path))
		// Filesystem paths cannot contain NUL. The separator and type keep
		// path boundaries and directory-to-file replacements unambiguous.
		if entry.Dir {
			_, _ = digest.Write([]byte{0, 1})
		} else {
			_, _ = digest.Write([]byte{0, 0})
		}
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func handleFileChunk(eng *engine.Engine, req Request, path, sessionID string) Response {
	view, err := eng.FileWorkspace(req.ThreadID, req.FileScope, req.FileRoot)
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	if req.Before < 0 {
		return fail(req.ID, path, sessionID, "bad_request", "file offset is negative")
	}
	if strings.HasPrefix(filepath.ToSlash(req.FilePath), "/") || filepath.VolumeName(req.FilePath) != "" {
		return fail(req.ID, path, sessionID, "bad_request", "file path must be relative to the selected directory")
	}
	f, err := view.OpenFile(req.FilePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fail(req.ID, path, sessionID, "not_found", "file is not in this conversation")
		}
		return fail(req.ID, path, sessionID, "bad_request", "file path cannot be opened inside this conversation")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	if !info.Mode().IsRegular() || req.Before > info.Size() {
		return fail(req.ID, path, sessionID, "bad_request", "file is not regular or offset is beyond its end")
	}
	data := make([]byte, FileChunkRaw)
	n, err := f.ReadAt(data, req.Before)
	if err != nil && !errors.Is(err, io.EOF) {
		return mapErr(req.ID, path, sessionID, err)
	}
	data = data[:n]
	name := filepath.Base(req.FilePath)
	contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if contentType == "" {
		prefix := make([]byte, 512)
		read, _ := f.ReadAt(prefix, 0)
		contentType = http.DetectContentType(prefix[:read])
	}
	if kind, _, err := mime.ParseMediaType(contentType); err == nil {
		contentType = kind
	}
	next := req.Before + int64(n)
	resp := okBase(req.ID, path, sessionID)
	resp.FileView = &view
	resp.FileChunk = &FileChunkView{
		Path: req.FilePath, Name: name, Size: info.Size(), MIME: contentType,
		Modified: strconv.FormatInt(info.ModTime().UnixNano(), 10),
		Offset:   req.Before, NextOffset: next, Data: base64.StdEncoding.EncodeToString(data),
		More: next < info.Size(),
	}
	return resp
}
