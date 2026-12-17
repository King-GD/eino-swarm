package conversationdoc

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/sfnt"
)

//go:embed fonts/ExportSans.ttf.gz
var compressedFont []byte

// ErrPDFTooLong refuses an excessively large file instead of silently cutting it.
var ErrPDFTooLong = errors.New("the PDF exceeds 1000 pages, select fewer messages or use Markdown")

// Each Fpdf instance builds its own subset of the immutable local typeface.
var loadFont = sync.OnceValues(func() ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(compressedFont))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
})

type layout struct {
	pdf              *fpdf.Fpdf
	font             *sfnt.Font
	glyphs           sfnt.Buffer
	zh               bool
	width, bottom, y float64
}

const (
	maxPDFPages = 1000
	margin      = 54
	bodySize    = 11
	lineHeight  = 18
)

// PDF writes searchable, paginated text without running a browser, navigating
// Markdown links or requesting fonts, images or other external resources.
func (d Document) PDF(ctx context.Context, zh bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := loadFont()
	if err != nil {
		return nil, err
	}
	font, err := sfnt.Parse(data)
	if err != nil {
		return nil, err
	}
	p := fpdf.New("P", "pt", "A4", "")
	p.SetAutoPageBreak(false, 0)
	p.AddUTF8FontFromBytes("ExportSans", "", data)
	p.SetFont("ExportSans", "", bodySize)
	if err := p.Error(); err != nil {
		return nil, err
	}
	width, height := p.GetPageSize()
	l := layout{pdf: p, font: font, zh: zh, width: width - 2*margin, bottom: height - 64}
	l.page()
	if err := l.line(ctx, d.title(zh), 21, 32, false); err != nil {
		return nil, err
	}
	for i, m := range d.Messages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := l.message(ctx, i+1, m); err != nil {
			return nil, err
		}
	}
	var out bytes.Buffer
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), ctx.Err()
}

func (l *layout) page() {
	p := l.pdf
	p.AddPage()
	p.SetFontSize(9)
	p.SetTextColor(81, 99, 115)
	p.SetDrawColor(214, 223, 229)
	label := "CONVERSATION"
	if l.zh {
		label = "对话记录"
	}
	p.Text(margin, 38, "zwai    /    "+label)
	p.Line(margin, l.bottom+18, margin+l.width, l.bottom+18)
	page := fmt.Sprintf("%02d", p.PageNo())
	p.Text(margin+l.width-p.GetStringWidth(page), l.bottom+35, page)
	l.y = 58
}

func (l *layout) message(ctx context.Context, n int, m Message) error {
	if l.y+75 > l.bottom {
		if l.pdf.PageNo() >= maxPDFPages {
			return ErrPDFTooLong
		}
		l.page()
	}
	p := l.pdf
	l.y += 12
	p.Line(margin, l.y, margin+l.width, l.y)
	p.SetFontSize(10)
	p.SetTextColor(23, 105, 96)
	if m.Role == "user" {
		p.SetTextColor(58, 83, 135)
	}
	p.Text(margin, l.y+21, fmt.Sprintf("%02d   %s", n, m.label(l.zh)))
	l.y += 29
	fence := ""
	text := strings.ReplaceAll(strings.ReplaceAll(m.Text, "\r\n", "\n"), "\r", "\n")
	for raw := range strings.SplitSeq(text, "\n") {
		stripped := strings.TrimSpace(raw)
		if err := ctx.Err(); err != nil {
			return err
		}
		// Inline code can begin and end on the same line. Do not treat it
		// or a literal sentence following a fence as a language tag.
		if fence == "" {
			if marker := openingFence(stripped); marker != "" {
				fence = marker
				l.y += 4
				continue
			}
		} else if strings.HasPrefix(stripped, fence) && strings.Trim(stripped, fence[:1]) == "" {
			fence = ""
			l.y += 4
			continue
		}
		size, step := float64(bodySize), float64(lineHeight)
		if fence != "" {
			size, step = 10, 16
		} else if stripped == "" {
			l.y += 8
			continue
		} else if s := strings.TrimLeft(raw, "#"); s != raw && len(raw)-len(s) <= 6 && strings.HasPrefix(s, " ") {
			raw = strings.TrimSpace(s)
			size, step = 14, 24
		}
		if err := l.line(ctx, raw, size, step, fence != ""); err != nil {
			return err
		}
	}
	return nil
}

func openingFence(s string) string {
	if len(s) < 3 || s[0] != '~' && s[0] != '`' {
		return ""
	}
	tail := strings.TrimLeft(s, s[:1])
	n := len(s) - len(tail)
	tag := strings.TrimSpace(tail)
	if n < 3 || strings.Contains(tag, s[:1]) || strings.IndexFunc(tag, unicode.IsSpace) >= 0 {
		return ""
	}
	return s[:n]
}

// The PDF subset uses two-byte character IDs. Spell out missing characters
// instead of losing them, indexing past the font, or painting an unrelated glyph.
func (l *layout) printable(r rune) string {
	if r == '\t' {
		return "    "
	}
	glyph, err := l.font.GlyphIndex(&l.glyphs, r)
	if err != nil || glyph == 0 || r > 0xffff || unicode.IsControl(r) {
		return fmt.Sprintf("[U+%04X]", r)
	}
	return string(r)
}

// Measure one glyph at a time. Keep at most one visual line and move any
// unbroken word to the next line. In particular, a CJK break consumes no
// extra character. Stop early even when a huge message contains no newline.
func (l *layout) line(ctx context.Context, raw string, size, step float64, code bool) error {
	p := l.pdf
	inset := 0.
	if code {
		inset = 8
	}
	draw := func(text string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if l.y+step > l.bottom {
			if p.PageNo() >= maxPDFPages {
				return ErrPDFTooLong
			}
			l.page()
			p.SetFontSize(size)
		}
		p.SetTextColor(28, 42, 56)
		if code {
			p.SetFillColor(241, 245, 247)
			p.Rect(margin, l.y, l.width, step, "F")
		}
		p.Text(margin+inset, l.y+size+2, text)
		l.y += step
		return nil
	}
	p.SetFontSize(size)
	var line strings.Builder
	used, space := 0., 0
	for _, r := range raw {
		glyph := l.printable(r)
		advance := p.GetStringWidth(glyph)
		if line.Len() > 0 && (used+advance > l.width-2*inset || line.Len() >= 4096) {
			cut := line.Len()
			if !code && space > cut/2 {
				cut = space
			}
			text := line.String()
			if err := draw(text[:cut]); err != nil {
				return err
			}
			line.Reset()
			space = 0
			line.WriteString(text[cut:])
			used = p.GetStringWidth(text[cut:])
		}
		line.WriteString(glyph)
		used += advance
		if r == ' ' || r == '\t' {
			space = line.Len()
		}
	}
	return draw(line.String())
}
