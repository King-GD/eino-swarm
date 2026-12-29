package store

import (
	"regexp"
	"strings"
)

// UploadNotice is only built from ordered, server-owned paths.
func UploadNotice(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return "Attached files:\n- " + strings.Join(paths, "\n- ")
}

// Legacy clients send only newly picked files, so expose the linked
// uploads in their editable body without disturbing their quote cards.
func (d ComposerDraft) LegacyView() ComposerDraft {
	if len(d.Uploads) == 0 {
		return d
	}
	body := d.Text
	at := len(body)
	if d.NoticeOffset != nil && *d.NoticeOffset >= 0 && *d.NoticeOffset <= len(body) {
		at = *d.NoticeOffset
	}
	d.Text = body[:at] + legacyNotice(d.Uploads) + body[at:]
	d.Uploads = nil
	d.WireBody = false
	return d
}

func legacyNotice(paths []string) string {
	return "\n\n" + UploadNotice(paths)
}

// Only invert the notice projected for this CAS revision. A verbatim
// round-trip must preserve even whitespace and quote IDs lost on the wire.
func (d *ComposerDraft) acceptLegacy(old ComposerDraft) error {
	view := old.LegacyView()
	if d.Text == old.Text {
		return ErrDraftConflict
	}
	// Typing after the projected list does not move its start. Typing
	// before it keeps its distance to the end. Only check those two places.
	body := old.Text
	at := len(body)
	if old.NoticeOffset != nil {
		at = *old.NoticeOffset
	}
	for _, i := range []int{at, at + len(d.Text) - len(view.Text)} {
		if i < 0 || i > len(d.Text) {
			continue
		}
		tail, ok := strings.CutPrefix(d.Text[i:], legacyNotice(old.Uploads))
		if !ok {
			continue
		}
		d.Text = d.Text[:i] + tail
		d.NoticeOffset = &i
		d.WireBody = old.WireBody && len(d.Quotes) == 0
		return nil
	}
	return ErrDraftConflict
}

// The old browser does not send files for a restored steer. Only translate
// its exact presentation for the sending revision acknowledged to it.
func (d ComposerDraft) LegacyDelivery(revision int64, text string) (string, []string, bool) {
	if d.State != "sending" || revision != d.Revision || len(d.Uploads) == 0 || text != d.LegacyView().wireText() {
		return "", nil, false
	}
	return d.wireText(), d.Uploads, true
}

// Mirror the old client's quote-wire encoder only for the flat compatibility view.
var reservedDraftTag = regexp.MustCompile(`<(/?)( *)(selected_text_note|selected_text|user_request)>`)

func (d ComposerDraft) wireText() string {
	var blocks []string
	wrap := func(tag, value string) string {
		return "<" + tag + ">\n" + reservedDraftTag.ReplaceAllString(value, "<$1 $2$3>") + "\n</" + tag + ">"
	}
	normalize := func(v string) string {
		return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\r", "\n"))
	}
	for _, q := range d.Quotes {
		text := normalize(strings.ReplaceAll(q.Text, "\u00a0", " "))
		if text == "" {
			continue
		}
		block := wrap("selected_text", text)
		if note := normalize(q.Note); note != "" {
			block += "\n" + wrap("selected_text_note", note)
		}
		blocks = append(blocks, block)
	}
	body := strings.TrimSpace(d.Text)
	if len(blocks) == 0 {
		return body
	}
	if body != "" {
		blocks = append(blocks, wrap("user_request", body))
	}
	return strings.Join(blocks, "\n\n")
}
