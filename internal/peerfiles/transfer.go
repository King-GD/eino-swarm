package peerfiles

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func (s *Service) openTransfer(ctx context.Context, source string, ref Ref) (Transfer, error) {
	if !validDevice(source) {
		return Transfer{}, bad("Invalid source device")
	}
	input, err := s.Open(ref)
	if err != nil {
		return Transfer{}, err
	}
	defer input.Close()
	before, err := input.Stat()
	if err != nil {
		return Transfer{}, err
	}
	dir := filepath.Join(s.base, "downloads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Transfer{}, err
	}
	var secret [sha256.Size]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Transfer{}, err
	}
	id := hex.EncodeToString(secret[:])
	stage := filepath.Join(dir, "stage-"+source+"-"+id)
	s.mu.Lock()
	err = cappedStage(dir, 16)
	if err == nil {
		var tmp *os.File
		tmp, err = os.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			err = tmp.Close()
		}
	}
	s.mu.Unlock()
	if err != nil {
		return Transfer{}, err
	}
	buffer, err := os.OpenFile(stage, os.O_WRONLY, 0o600)
	if err != nil {
		_ = os.Remove(stage)
		return Transfer{}, err
	}
	count, digest, copyErr := Digest(ctx, buffer, input, MaxBatchBytes)
	closeErr := buffer.Close()
	after, statErr := input.Stat()
	if copyErr == nil && statErr == nil {
		_, seekErr := input.Seek(0, io.SeekStart)
		if seekErr != nil {
			statErr = seekErr
		} else {
			verified, sourceDigest, verifyErr := Digest(ctx, io.Discard, input, MaxBatchBytes)
			if verifyErr != nil {
				statErr = verifyErr
			} else if verified != count || sourceDigest != digest {
				statErr = bad("The source file changed while preparing its snapshot")
			}
		}
	}
	target := filepath.Join(dir, source+"-"+id)
	switch {
	case copyErr != nil || closeErr != nil || statErr != nil:
		err = errors.Join(copyErr, closeErr, statErr)
	case count != before.Size() || count != after.Size() || !before.ModTime().Equal(after.ModTime()):
		err = bad("The source file changed while preparing its snapshot")
	default:
		err = os.Rename(stage, target)
	}
	if err != nil {
		_ = os.Remove(stage)
		return Transfer{}, err
	}
	return Transfer{ID: id, Name: path.Base(ref.Path), Size: count, SHA256: digest}, nil
}

func cappedStage(dir string, limit int) error {
	if err := removeExpired(dir); err != nil {
		return err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(files) >= limit {
		return bad("The desktop already has too many staged transfers")
	}
	return nil
}

func (s *Service) downloadPath(source, id string) (string, error) {
	if !validDevice(source) || !isDigest(id) {
		return "", bad("Invalid transfer identity")
	}
	return filepath.Join(s.base, "downloads", source+"-"+id), nil
}

func (s *Service) release(source, id string) error {
	target, err := s.downloadPath(source, id)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !missing(err) {
		return err
	}
	return nil
}

func (s *Service) readChunk(source string, req Chunk) (Chunk, error) {
	if req.Offset < 0 || len(req.Data) != 0 {
		return Chunk{}, bad("Invalid download offset")
	}
	target, err := s.downloadPath(source, req.ID)
	if err != nil {
		return Chunk{}, err
	}
	file, err := os.Open(target)
	if err != nil {
		return Chunk{}, notFound()
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || req.Offset > info.Size() {
		return Chunk{}, bad("Invalid download offset")
	}
	buffer := make([]byte, ChunkBytes)
	n, err := file.ReadAt(buffer, req.Offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return Chunk{}, err
	}
	return Chunk{ID: req.ID, Offset: req.Offset, Data: buffer[:n]}, nil
}

func sha(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// TransferID binds a retry to the exact name and bytes from its first offer.
func TransferID(name, digest string, size int64) string {
	return sha(fmt.Sprintf("%s\x00%s\x00%d", name, digest, size))
}

func (s *Service) uploadPaths(source string, t Transfer) (string, string) {
	stem := sha(source + "\x00" + t.ID)
	return filepath.Join(s.base, "uploads", source+"-"+t.ID),
		filepath.Join(s.base, "inbox", stem+"-"+t.Name)
}

func (s *Service) offer(ctx context.Context, source string, t Transfer) (Transfer, error) {
	if !validDevice(source) || !safeName(t.Name) || strings.Contains(t.Name, "/") || len(t.Name) > 150 ||
		!isDigest(t.SHA256) || t.ID != TransferID(t.Name, t.SHA256, t.Size) || t.Size < 0 || t.Size > MaxBatchBytes {
		return Transfer{}, bad("Invalid incoming file offer")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureOffer(ctx, source, t)
}

func (s *Service) ensureOffer(ctx context.Context, source string, t Transfer) (Transfer, error) {
	stage, final := s.uploadPaths(source, t)
	t.Path = filepath.Base(final)
	for _, dir := range []string{filepath.Dir(stage), filepath.Dir(final)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Transfer{}, err
		}
	}
	if info, err := os.Lstat(final); err == nil {
		if !info.Mode().IsRegular() || info.Size() != t.Size {
			return Transfer{}, bad("The received file changed after delivery")
		}
		file, err := s.Open(Ref{Scope: "inbox", Path: t.Path})
		if err != nil {
			return Transfer{}, err
		}
		_, digest, readErr := Digest(ctx, io.Discard, file, t.Size)
		if err := errors.Join(readErr, file.Close()); err != nil {
			return Transfer{}, err
		}
		if digest != t.SHA256 {
			return Transfer{}, bad("The received file changed after delivery")
		}
		t.Offset, t.Done = t.Size, true
		return t, nil
	} else if !missing(err) {
		return Transfer{}, err
	}
	t.Offset, t.Done = 0, false
	info, statErr := os.Stat(stage)
	switch {
	case missing(statErr):
		if err := cappedStage(filepath.Dir(stage), 16); err != nil {
			return Transfer{}, err
		}
		f, err := os.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return Transfer{}, err
		}
		if err := f.Close(); err != nil {
			return Transfer{}, err
		}
	case statErr != nil:
		return Transfer{}, statErr
	case !info.Mode().IsRegular() || info.Size() > t.Size:
		return Transfer{}, bad("The pending file is inconsistent")
	default:
		t.Offset = info.Size()
	}
	return t, nil
}

type Put struct {
	Transfer
	Data []byte `json:"data,omitempty"`
}

// put writes an exact offset then checks the full hash before publishing.
func (s *Service) put(ctx context.Context, source string, req Put) (Transfer, error) {
	t := req.Transfer
	if !validDevice(source) || !safeName(t.Name) || strings.Contains(t.Name, "/") || len(t.Name) > 150 ||
		!isDigest(t.SHA256) || t.ID != TransferID(t.Name, t.SHA256, t.Size) || t.Size < 0 || t.Size > MaxBatchBytes ||
		t.Offset < 0 || len(req.Data) > ChunkBytes || t.Offset > t.Size-int64(len(req.Data)) {
		return Transfer{}, bad("Invalid incoming file chunk")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.ensureOffer(ctx, source, t)
	if err != nil || current.Done {
		return current, err
	}
	if t.Offset != current.Offset {
		return current, nil
	}
	stage, final := s.uploadPaths(source, t)
	if len(req.Data) != 0 {
		file, err := os.OpenFile(stage, os.O_WRONLY, 0o600)
		if err != nil {
			return Transfer{}, err
		}
		_, writeErr := file.WriteAt(req.Data, t.Offset)
		persistErr := errors.Join(writeErr, file.Sync())
		if persistErr != nil {
			persistErr = errors.Join(persistErr, file.Truncate(t.Offset), file.Sync())
		}
		if err := errors.Join(persistErr, file.Close()); err != nil {
			return Transfer{}, err
		}
		current.Offset += int64(len(req.Data))
	}
	if current.Offset < current.Size {
		return current, nil
	}
	file, err := os.Open(stage)
	if err != nil {
		return Transfer{}, err
	}
	_, digest, readErr := Digest(ctx, io.Discard, file, current.Size)
	if err := errors.Join(readErr, file.Close()); err != nil {
		return Transfer{}, err
	}
	if digest != current.SHA256 {
		_ = os.Remove(stage)
		return Transfer{}, bad("The received bytes did not match their checksum")
	}
	if err := os.Rename(stage, final); err != nil {
		return Transfer{}, err
	}
	current.Done = true
	return current, nil
}
