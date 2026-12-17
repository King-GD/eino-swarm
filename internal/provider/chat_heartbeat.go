package provider

import (
	"bufio"
	"bytes"
	"io"
)

type chatStreamKey struct{}

// chatHeartbeatBody keeps SSE no-ops away from the Chat SDK's line decoder.
// It reads through the traced, idle-limited body so those bytes still count as
// transport activity. Real data, frame separators, diagnostic lines and read
// errors pass through.
type chatHeartbeatBody struct {
	io.ReadCloser
	reader      *bufio.Reader
	pending     []byte
	pendingErr  error
	continued   bool
	comment     bool
	boundary    bool
	observation chatObservation
}

func (b *chatHeartbeatBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(b.pending) == 0 {
		line, err := b.reader.ReadSlice('\n')
		more := err == bufio.ErrBufferFull
		if !b.continued {
			frame := bytes.TrimSpace(line)
			b.comment = len(frame) != 0 && frame[0] == ':'
			if !b.comment {
				switch {
				case err == nil && bytes.Equal(frame, []byte("data:")):
					continue
				case err == nil && len(frame) == 0:
					// The SDK reads past an error data line before returning
					// it. Let a real frame's delimiter unblock that read.
					if !b.boundary {
						continue
					}
					b.boundary = false
				default:
					b.boundary = true
				}
			}
		}
		b.continued = more
		if b.comment && (err == nil || more) {
			continue
		}
		if b.comment || len(line) == 0 {
			return 0, err
		}
		b.observation.feed(line, more, true)
		b.pending = line
		if !more {
			b.pendingErr = err
		}
	}
	n := copy(p, b.pending)
	b.pending = b.pending[n:]
	if len(b.pending) != 0 {
		return n, nil
	}
	err := b.pendingErr
	b.pendingErr = nil
	return n, err
}
