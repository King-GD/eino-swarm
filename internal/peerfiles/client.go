package peerfiles

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
)

// Caller is the session portion shared by interactive and agent file transfers.
type Caller interface {
	Call(context.Context, string, any, any) error
}

// Fetch writes and verifies a fixed source version before the caller publishes it.
func Fetch(ctx context.Context, session Caller, ref Ref, dst io.Writer) (Transfer, error) {
	var file Transfer
	if err := session.Call(ctx, "file_open", ref, &file); err != nil {
		return file, err
	}
	if !isDigest(file.ID) || !isDigest(file.SHA256) || file.Size < 0 || file.Size > MaxBatchBytes ||
		!safeName(file.Name) || strings.Contains(file.Name, "/") {
		return Transfer{}, bad("The remote file manifest is invalid")
	}
	defer func() {
		if ctx.Err() == nil {
			_ = session.Call(ctx, "file_release", Chunk{ID: file.ID}, nil)
		}
	}()
	hash := sha256.New()
	writer := io.MultiWriter(dst, hash)
	for offset := int64(0); offset < file.Size; {
		chunks := make([]Chunk, partCount(file.Size-offset))
		calls := make([]desktoppair.Call, len(chunks))
		for i := range chunks {
			at := offset + int64(i)*ChunkBytes
			calls[i] = desktoppair.Call{Op: "file_chunk", Payload: Chunk{ID: file.ID, Offset: at}, Reply: &chunks[i]}
		}
		if err := batch(ctx, session, calls); err != nil {
			return Transfer{}, err
		}
		for _, received := range chunks {
			size := min(int64(ChunkBytes), file.Size-offset)
			if received.ID != file.ID || received.Offset != offset || int64(len(received.Data)) != size {
				return Transfer{}, bad("The remote file data did not match its manifest")
			}
			n, err := writer.Write(received.Data)
			if err != nil {
				return Transfer{}, err
			}
			offset += int64(n)
		}
	}
	if hex.EncodeToString(hash.Sum(nil)) != file.SHA256 {
		return Transfer{}, bad("The remote file checksum did not match")
	}
	return file, nil
}

// Push resumes the same name and byte version from the most recent receipt.
func Push(ctx context.Context, session Caller, ref Transfer, src io.ReaderAt) (Transfer, error) {
	if !safeName(ref.Name) || strings.Contains(ref.Name, "/") || len(ref.Name) > 150 {
		return Transfer{}, bad("Invalid file name")
	}
	ref.ID = TransferID(ref.Name, ref.SHA256, ref.Size)
	var receipt Transfer
	if err := session.Call(ctx, "file_offer", ref, &receipt); err != nil {
		return Transfer{}, err
	}
	for {
		if !validReceipt(ref, receipt) {
			return Transfer{}, bad("The remote file receipt did not match")
		}
		if receipt.Done {
			return receipt, nil
		}
		offset := receipt.Offset
		count := max(1, partCount(ref.Size-offset))
		replies := make([]Transfer, count)
		calls := make([]desktoppair.Call, count)
		for i := range replies {
			part := ref
			part.Offset = offset
			step := min(int64(ChunkBytes), ref.Size-offset)
			data := make([]byte, step)
			if step > 0 {
				if _, err := src.ReadAt(data, offset); err != nil {
					return Transfer{}, err
				}
			}
			calls[i] = desktoppair.Call{Op: "file_put", Payload: Put{Transfer: part, Data: data}, Reply: &replies[i]}
			offset += step
		}
		if err := batch(ctx, session, calls); err != nil {
			return Transfer{}, err
		}
		for _, reply := range replies {
			if !validReceipt(ref, reply) {
				return Transfer{}, bad("The remote file receipt did not match")
			}
		}
		last := replies[len(replies)-1]
		if last.Offset != offset || !last.Done && last.Offset <= receipt.Offset {
			return Transfer{}, bad("The remote desktop did not confirm file progress")
		}
		receipt = last
	}
}

func validReceipt(ref, receipt Transfer) bool {
	return receipt.ID == ref.ID && receipt.Name == ref.Name && receipt.SHA256 == ref.SHA256 &&
		receipt.Size == ref.Size && receipt.Offset >= 0 && receipt.Offset <= ref.Size &&
		(!receipt.Done || receipt.Offset == ref.Size)
}

func partCount(bytes int64) int {
	return int(min(12, (bytes+ChunkBytes-1)/ChunkBytes))
}

func batch(ctx context.Context, session Caller, calls []desktoppair.Call) error {
	if cached, ok := session.(interface {
		Batch(context.Context, []desktoppair.Call) error
	}); ok {
		return cached.Batch(ctx, calls)
	}
	for _, call := range calls {
		if err := session.Call(ctx, call.Op, call.Payload, call.Reply); err != nil {
			return err
		}
	}
	return nil
}
