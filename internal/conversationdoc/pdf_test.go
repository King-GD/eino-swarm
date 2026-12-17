package conversationdoc

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf16"
)

// Inspect only page drawing instructions. A glyph in the embedded font alone
// cannot establish that a message survived selection, wrapping or pagination.
func pageDrawingCommands(t *testing.T, pdf []byte) []byte {
	t.Helper()
	var out []byte
	for _, stream := range bytes.Split(pdf, []byte("stream\n")) {
		r, err := zlib.NewReader(bytes.NewReader(stream))
		if err != nil {
			continue
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(") Tj ET")) {
			out = append(out, data...)
		}
	}
	return out
}

func encodedPDFText(s string) []byte {
	var data []byte
	for _, r := range utf16.Encode([]rune(s)) {
		data = binary.BigEndian.AppendUint16(data, r)
	}
	return data
}

func TestPDFKeepsChineseWrapsAndCodeAndOmitsUncheckedContent(t *testing.T) {
	const repeat = 7000
	d := Document{Title: "Hidden", Messages: []Message{
		{"user", "private input"},
		{"assistant", "```inline code```\n# Visible\n" + strings.Repeat("中", repeat) + "\n~~~go\r\n\t内容\n\n~~~\n🙂\x01"},
	}}
	selected, err := d.Select("id", Selection{Revision: d.Revision("id"), Indices: []int{1}, HideTitle: true})
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := selected.PDF(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	commands := pageDrawingCommands(t, pdf)
	if n := bytes.Count(commands, encodedPDFText("中")); n != repeat {
		t.Errorf("got %d of %d repeated glyphs", n, repeat)
	}
	for _, s := range []string{"Untitled conversation", "inline code", "Visible", "    内容", "[U+1F642]", "[U+0001]", "Assistant"} {
		if !bytes.Contains(commands, encodedPDFText(s)) {
			t.Errorf("missing %q in PDF", s)
		}
	}
	for _, s := range []string{"Hidden", "private input"} {
		if bytes.Contains(commands, encodedPDFText(s)) {
			t.Errorf("unchecked content in PDF")
		}
	}
}

func TestPDFNeverReturnsAnIncompleteFileAtPageLimit(t *testing.T) {
	d := Document{Messages: []Message{{"assistant", strings.Repeat("line\n", 42000)}}}
	pdf, err := d.PDF(t.Context(), false)
	if !errors.Is(err, ErrPDFTooLong) || pdf != nil {
		t.Fatalf("did not refuse long PDF (%d bytes, error %v)", len(pdf), err)
	}
}

// Font availability and cancellation are checked before a partial byte
// stream can be mistaken for a complete local download.
func TestPDFStopsOnAnUnavailableFontAndOnCancellation(t *testing.T) {
	original := loadFont
	t.Cleanup(func() { loadFont = original })
	doc := Document{Title: "Title", Messages: []Message{{"user", "body"}}}
	unavailable := errors.New("font unavailable")
	loadFont = func() ([]byte, error) { return nil, unavailable }
	if pdf, err := doc.PDF(t.Context(), false); pdf != nil || !errors.Is(err, unavailable) {
		t.Fatal("missing font", err)
	}
	loadFont = func() ([]byte, error) { return []byte("damaged"), nil }
	if pdf, err := doc.PDF(t.Context(), false); pdf != nil || err == nil {
		t.Fatal("corrupt font")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	loadFont = func() ([]byte, error) { cancel(); return original() }
	if pdf, err := doc.PDF(ctx, true); pdf != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation during preparation", err)
	}
}

func TestPDFStartsMessagesOnFreshPagesAndWrapsWords(t *testing.T) {
	doc := Document{Title: "Summary"}
	for range 30 {
		doc.Messages = append(doc.Messages, Message{"user", strings.Repeat("several short words ", 9)})
	}
	pdf, err := doc.PDF(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	commands := pageDrawingCommands(t, pdf)
	if n := bytes.Count(commands, encodedPDFText("User")); n != len(doc.Messages) {
		t.Fatalf("%d message labels", n)
	}
	if n := bytes.Count(commands, encodedPDFText("several")); n != 9*len(doc.Messages) {
		t.Fatalf("%d words", n)
	}
}

// Advance cancellation deterministically, without depending on the speed of
// font loading. A caller that hangs up between a title and its first message
// must not receive a header-only file, even if that body fits on one page.
type cancelPDFContext struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (c *cancelPDFContext) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestPDFAbandonsWorkBetweenLinesAndDuringWordWrapping(t *testing.T) {
	doc := Document{Title: "Title", Messages: []Message{{"user", strings.Repeat("多行", 512)}}}
	for _, checks := range []int{3, 4, 6} {
		ctx, cancel := context.WithCancel(t.Context())
		counter := &cancelPDFContext{Context: ctx, cancel: cancel, remaining: checks}
		pdf, err := doc.PDF(counter, false)
		cancel()
		if pdf != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation check %d returned %d bytes: %v", checks, len(pdf), err)
		}
	}
}
