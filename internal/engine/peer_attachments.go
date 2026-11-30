package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// PeerAttachmentOpener resolves a received file for its authenticated source.
type PeerAttachmentOpener func(context.Context, string, store.PeerAttachment) (io.ReadCloser, error)

// ErrPeerAttachment means a delegated input is missing its verified bytes.
var ErrPeerAttachment = errors.New("engine: invalid peer attachment")

// importPeerAttachmentsLocked writes deterministic copies into the new task
// root under workspaceMu. A retry reuses identical files after interruption.
func (e *Engine) importPeerAttachmentsLocked(ctx context.Context, th *store.Thread, rec store.PeerRecord, open PeerAttachmentOpener) ([]store.Attachment, error) {
	if len(rec.Attachments) == 0 {
		return nil, nil
	}
	if open == nil {
		return nil, ErrPeerAttachment
	}

	if th.TaskWorkspace == "" {
		return nil, ErrPeerAttachment
	}
	dir, err := e.validatedTaskWorkspace(th)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := requireDirectory(root, uploadsDir); err != nil {
		return nil, err
	}
	rows := make([]store.Attachment, 0, len(rec.Attachments))
	for _, ref := range rec.Attachments {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !ref.Valid() {
			return nil, ErrPeerAttachment
		}
		rel := filepath.Join(uploadsDir, ref.ID+"-"+ref.Name)
		if err := materializePeerAttachment(ctx, root, rel, ref, func() (io.ReadCloser, error) {
			return open(ctx, rec.SourceDevice, ref)
		}); err != nil {
			return nil, err
		}
		rows = append(rows, store.Attachment{ThreadID: th.ID, Name: ref.Name, RelPath: filepath.ToSlash(rel), Size: ref.Size})
	}
	e.invalidateFileScan(dir)
	return rows, nil
}

func materializePeerAttachment(ctx context.Context, root *os.Root, rel string, ref store.PeerAttachment, open func() (io.ReadCloser, error)) error {
	info, err := root.Lstat(rel)
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() != ref.Size {
			return ErrPeerAttachment
		}
		file, err := root.Open(rel)
		if err != nil {
			return err
		}
		actual, statErr := file.Stat()
		if statErr != nil || !os.SameFile(info, actual) {
			return errors.Join(ErrPeerAttachment, statErr, file.Close())
		}
		return errors.Join(copyVerifiedPeerBytes(ctx, io.Discard, file, ref), file.Close())
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	src, err := open()
	if err != nil {
		return fmt.Errorf("engine: opening peer attachment: %w", err)
	}
	defer src.Close()
	stage := filepath.Join(uploadsDir, store.NewID(".peer-"))
	file, err := root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(stage) }()
	if err := copyVerifiedPeerBytes(ctx, file, src, ref); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	if _, err := root.Lstat(rel); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(ErrPeerAttachment, err)
	}
	return root.Rename(stage, rel)
}

func copyVerifiedPeerBytes(ctx context.Context, dst io.Writer, src io.Reader, ref store.PeerAttachment) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(peerAttachmentReader{ctx: ctx, src: src}, ref.Size+1))
	if err != nil {
		return err
	}
	if n != ref.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), ref.SHA256) {
		return ErrPeerAttachment
	}
	return ctx.Err()
}

type peerAttachmentReader struct {
	ctx context.Context
	src io.Reader
}

func (r peerAttachmentReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}
