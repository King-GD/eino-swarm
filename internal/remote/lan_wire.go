package remote

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

const (
	lanControlOp       = "lan_control"
	lanAuthorization   = 6 * time.Second
	lanCandidateWindow = 1200 * time.Millisecond
	lanWriteTimeout    = 1300 * time.Millisecond
	lanMaxEndpoints    = 8
	lanMaxControlBytes = 2048
)

type lanEndpoint struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type lanControl struct {
	Type      string          `json:"type"`
	Nonce     string          `json:"nonce,omitempty"`
	Endpoints []lanEndpoint   `json:"endpoints,omitempty"`
	Pin       string          `json:"pin,omitempty"`
	Token     string          `json:"token,omitempty"`
	Receipt   json.RawMessage `json:"receipt,omitempty"`
}

type lanEnvelope struct {
	Version int        `json:"v"`
	Op      string     `json:"op"`
	ID      string     `json:"id"`
	LAN     lanControl `json:"lan"`
}

func encodeLANControl(id string, control lanControl) []byte {
	raw, _ := json.Marshal(lanEnvelope{Version: ProtocolV, Op: lanControlOp, ID: id, LAN: control})
	return raw
}

func (e lanEnvelope) validRequest() bool {
	return e.Version == ProtocolV && e.Op == lanControlOp &&
		strings.HasPrefix(e.ID, "lan-") && len(e.ID) <= 128
}

func readLANFrame(r io.Reader) ([]byte, error) {
	return readBoundedLANFrame(r, sealedPlaintextLimit)
}

func readBoundedLANFrame(r io.Reader, max uint32) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(header[:])
	if n == 0 || n > max {
		return nil, errors.New("invalid LAN frame length")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	return data, nil
}

func writeLANFrame(w io.Writer, data []byte) error {
	if len(data) == 0 || len(data) > sealedPlaintextLimit {
		return errors.New("invalid LAN frame length")
	}
	frame := make([]byte, 4+len(data))
	binary.BigEndian.PutUint32(frame, uint32(len(data)))
	copy(frame[4:], data)
	n, err := w.Write(frame)
	if err == nil && n != len(frame) {
		return io.ErrShortWrite
	}
	return err
}
