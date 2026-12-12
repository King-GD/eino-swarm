package peerfiles

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const maxDownloads = 16

type downloadSnapshot struct {
	info   fs.FileInfo
	expiry time.Time
	blocks [][sha256.Size]byte
}

func (s *Service) downloadRoot(create bool) (*os.Root, error) {
	return s.engine.OpenManagedDirectory(filepath.Join(s.base, "downloads"), create)
}

func (s *Service) openTransfer(ctx context.Context, source string, ref Ref) (_ Transfer, err error) {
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
	root, err := s.downloadRoot(true)
	if err != nil {
		return Transfer{}, err
	}
	defer root.Close()
	var nonce [sha256.Size]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Transfer{}, err
	}
	id := hex.EncodeToString(nonce[:])
	name := source + "-" + id
	file, err := s.createDownload(root, name)
	if err != nil {
		return Transfer{}, err
	}
	original, err := file.Stat()
	if err != nil {
		return Transfer{}, errors.Join(err, file.Close())
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, removeSnapshot(root, name, original))
		}
	}()
	count, digest, copyErr := Digest(ctx, file, input, MaxBatchBytes)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return Transfer{}, err
	}
	snapshot, err := verifyDownload(ctx, input, before, count, digest)
	if err != nil {
		return Transfer{}, err
	}
	info, err := root.Lstat(name)
	if err != nil || !os.SameFile(original, info) || info.Size() != count {
		return Transfer{}, notFound()
	}
	snapshot.info, snapshot.expiry = info, time.Now().Add(stageTTL)
	s.mu.Lock()
	s.downloads[name] = snapshot
	s.mu.Unlock()
	return Transfer{ID: id, Name: path.Base(ref.Path), Size: count, SHA256: digest}, nil
}

func verifyDownload(ctx context.Context, input *os.File, before fs.FileInfo, count int64, digest string) (*downloadSnapshot, error) {
	hash := sha256.New()
	snapshot := new(downloadSnapshot)
	buffer := make([]byte, ChunkBytes)
	for offset := int64(0); offset < count; offset += ChunkBytes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part := buffer[:min(count-offset, ChunkBytes)]
		if _, err := input.ReadAt(part, offset); err != nil {
			return nil, err
		}
		hash.Write(part)
		snapshot.blocks = append(snapshot.blocks, sha256.Sum256(part))
	}
	after, err := input.Stat()
	if err != nil {
		return nil, err
	}
	if count != before.Size() || count != after.Size() || !before.ModTime().Equal(after.ModTime()) ||
		hex.EncodeToString(hash.Sum(nil)) != digest {
		return nil, bad("The source file changed while preparing its snapshot")
	}
	return snapshot, ctx.Err()
}

func (s *Service) createDownload(root *os.Root, name string) (*os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	now := time.Now()
	for key, saved := range s.downloads {
		if info, err := root.Lstat(key); err != nil || !os.SameFile(info, saved.info) || !now.Before(saved.expiry) {
			delete(s.downloads, key)
		}
	}
	count := 0
	for _, entry := range entries {
		item := entry.Name()
		source, id, _ := strings.Cut(strings.TrimPrefix(item, "stage-"), "-")
		if !validDevice(source) || !isDigest(id) || !entry.Type().IsRegular() {
			continue
		}
		info, err := root.Lstat(item)
		if err != nil {
			return nil, err
		}
		if info.ModTime().Before(now.Add(-stageTTL)) {
			if err := removeSnapshot(root, item, info); err != nil {
				return nil, err
			}
			delete(s.downloads, item)
		} else {
			count++
		}
	}
	if count >= maxDownloads {
		return nil, bad("The desktop already has too many staged transfers")
	}
	return root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

func removeSnapshot(root *os.Root, name string, original fs.FileInfo) error {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(original, info) {
		return notFound()
	}
	return root.Remove(name)
}

func (s *Service) release(source, id string) error {
	if !validDevice(source) || !isDigest(id) {
		return bad("Invalid transfer identity")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	name := source + "-" + id
	snapshot := s.downloads[name]
	if snapshot == nil {
		return nil
	}
	delete(s.downloads, name)
	root, err := s.downloadRoot(false)
	if err != nil {
		return err
	}
	defer root.Close()
	return removeSnapshot(root, name, snapshot.info)
}

func (s *Service) readChunk(source string, req Chunk) (Chunk, error) {
	if !validDevice(source) || !isDigest(req.ID) || req.Offset < 0 || len(req.Data) != 0 {
		return Chunk{}, bad("Invalid download request")
	}
	name := source + "-" + req.ID
	s.mu.Lock()
	snapshot := s.downloads[name]
	s.mu.Unlock()
	if snapshot == nil || !time.Now().Before(snapshot.expiry) {
		return Chunk{}, notFound()
	}
	if req.Offset > snapshot.info.Size() {
		return Chunk{}, bad("Invalid download offset")
	}
	root, err := s.downloadRoot(false)
	if err != nil {
		return Chunk{}, notFound()
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil || !os.SameFile(snapshot.info, info) || info.ModTime().Before(time.Now().Add(-stageTTL)) {
		return Chunk{}, notFound()
	}
	file, err := root.Open(name)
	if err != nil {
		return Chunk{}, notFound()
	}
	defer file.Close()
	data, err := snapshot.read(file, req.Offset)
	if err != nil {
		return Chunk{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.downloads[name] != snapshot || !time.Now().Before(snapshot.expiry) {
		return Chunk{}, notFound()
	}
	return Chunk{ID: req.ID, Offset: req.Offset, Data: data}, nil
}

func (snapshot *downloadSnapshot) read(file *os.File, offset int64) ([]byte, error) {
	info, err := file.Stat()
	if err != nil || !os.SameFile(snapshot.info, info) || info.Size() != snapshot.info.Size() {
		return nil, notFound()
	}
	end := min(offset+ChunkBytes, info.Size())
	start := offset - offset%ChunkBytes
	through := min((end+ChunkBytes-1)/ChunkBytes*ChunkBytes, info.Size())
	data := make([]byte, through-start)
	if _, err := file.ReadAt(data, start); err != nil {
		return nil, err
	}
	for pos := start; pos < through; pos += ChunkBytes {
		if sha256.Sum256(data[pos-start:min(pos+ChunkBytes, through)-start]) != snapshot.blocks[pos/ChunkBytes] {
			return nil, notFound()
		}
	}
	return data[offset-start : end-start], nil
}
