package remote

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
)

func TestReliableLANFrameCarriesTheExactPairlinkPayload(t *testing.T) {
	for _, n := range []int{1, sealedPlaintextLimit} {
		data := bytes.Repeat([]byte{42}, n)
		var framed bytes.Buffer
		for i := 0; i < 2; i++ {
			if err := writeLANFrame(&framed, data); err != nil {
				t.Fatal(err)
			}
		}
		for i := 0; i < 2; i++ {
			decoded, err := readLANFrame(&framed)
			if err != nil || !bytes.Equal(decoded, data) {
				t.Fatalf("frame changed bytes: input=%d output=%d err=%v", n, len(decoded), err)
			}
		}
		if _, err := readLANFrame(&framed); !errors.Is(err, io.EOF) {
			t.Fatalf("missing frame EOF: %v", err)
		}
	}
}

type lanShortWriter struct{}

func (lanShortWriter) Write(raw []byte) (int, error) { return len(raw) - 1, nil }

func TestReliableLANFrameRefusesOversizedAndTruncatedRecords(t *testing.T) {
	for _, n := range []uint32{0, lanMaxControlBytes + 1, sealedPlaintextLimit + 1} {
		var header [4]byte
		binary.BigEndian.PutUint32(header[:], n)
		if _, err := readBoundedLANFrame(bytes.NewReader(header[:]), lanMaxControlBytes); err == nil {
			t.Fatalf("unsafe attach length %d was accepted", n)
		}
	}
	if _, err := readLANFrame(bytes.NewReader([]byte{0, 0, 0, 2, 1})); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated payload did not fail precisely: %v", err)
	}
	for _, n := range []int{0, sealedPlaintextLimit + 1} {
		if err := writeLANFrame(io.Discard, make([]byte, n)); err == nil {
			t.Fatalf("unsafe data length %d was written", n)
		}
	}
	if err := writeLANFrame(lanShortWriter{}, []byte{1}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("partial write reported as %v", err)
	}
}

func TestLANSaturatedRequestQueueFencesTheAffectedPath(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	route := newHostLAN(ctx, cancel, nil)
	defer route.close()
	for range cap(route.requests) {
		if !route.enqueue(lanRequest{phase: lanDirect}) {
			t.Fatal("queue refused work before its configured bound")
		}
	}
	if route.enqueue(lanRequest{phase: lanDirect}) || ctx.Err() != nil {
		t.Fatal("direct overflow must surface to its socket owner while relay remains available")
	}
	if route.enqueue(lanRequest{phase: lanRelay}) || ctx.Err() == nil {
		t.Fatal("relay overflow must retire the full owned link")
	}
}

func TestLANReceiptCachePreservesTheFirstResultAndEvictsOldWrites(t *testing.T) {
	var receipts lanReceipts
	for n := range lanReceiptLimit + 1 {
		receipts.expect("id-" + strconv.Itoa(n))
	}
	receipts.expect(strings.Repeat("x", 129))
	if receipts.has("id-0") || receipts.has(strings.Repeat("x", 129)) || len(receipts.order) != lanReceiptLimit {
		t.Fatal("receipt cache exceeded its bounded request identities")
	}
	first := []byte(`{"id":"id-1","ok":true}`)
	receipts.record(first)
	receipts.record([]byte(`{"id":"id-1","ok":false}`))
	if !bytes.Equal(receipts.find("id-1"), first) {
		t.Fatal("a later response replaced the original mutation outcome")
	}
}
