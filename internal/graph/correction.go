package graph

import (
	"strings"
	"unicode/utf8"
)

const (
	CorrectionAdd      = "add"
	CorrectionEdit     = "edit"
	CorrectionReplace  = "replace"
	CorrectionWithdraw = "withdraw"
	CorrectionUndo     = "undo"
)

// Correction is an explicit human edit to one task graph. Source identifies
// optional supporting chat text. The server supplies the task and the author.
type Correction struct {
	RequestID    string              `json:"request_id"`
	Action       string              `json:"action"`
	LinkID       string              `json:"link_id,omitempty"`
	LinkVersion  int64               `json:"link_version,omitempty"`
	From         *CorrectionEndpoint `json:"from,omitempty"`
	To           *CorrectionEndpoint `json:"to,omitempty"`
	Rel          string              `json:"rel,omitempty"`
	Detail       string              `json:"detail,omitempty"`
	Source       *CorrectionSource   `json:"source,omitempty"`
	Reason       string              `json:"reason,omitempty"`
	UndoRevision int64               `json:"undo_revision,omitempty"`
}

type CorrectionEndpoint struct {
	ID    string         `json:"id,omitempty"`
	Kind  string         `json:"kind,omitempty"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

// CorrectionSource selects original UTF-8 text. Both byte offsets are needed
// to disambiguate a quote that occurs more than once in the event.
type CorrectionSource struct {
	TurnID      string `json:"turn_id"`
	Seq         int64  `json:"seq"`
	Quote       string `json:"quote"`
	StartByte   *int   `json:"start_byte,omitempty"`
	EndByte     *int   `json:"end_byte,omitempty"`
	EventSHA256 string `json:"event_sha256,omitempty"`
}

type CorrectionResult struct {
	Revision    int64  `json:"revision"`
	LinkID      string `json:"link_id"`
	LinkVersion int64  `json:"link_version"`
	Replayed    bool   `json:"replayed,omitempty"`
}

func (c Correction) Valid() error {
	if c.RequestID == "" || len(c.RequestID) > 128 || c.RequestID != strings.TrimSpace(c.RequestID) || !utf8.ValidString(c.RequestID) {
		return invalid("a correction needs a request_id of 1 to 128 bytes")
	}
	switch c.Action {
	case CorrectionEdit, CorrectionReplace, CorrectionWithdraw:
		if c.LinkID == "" || c.LinkVersion <= 0 {
			return invalid("choose a stored link and its current version")
		}
	case CorrectionAdd, CorrectionUndo:
		if c.LinkID != "" || c.LinkVersion != 0 {
			return invalid("this correction does not take a link target")
		}
	default:
		return invalid("unknown correction action")
	}
	switch c.Action {
	case CorrectionAdd, CorrectionReplace:
		if !validCorrectionEndpoint(c.From) || !validCorrectionEndpoint(c.To) || strings.TrimSpace(c.Rel) == "" {
			return invalid("supply a relationship and two endpoints, each by id or kind and attributes")
		}
	default:
		if c.From != nil || c.To != nil || c.Rel != "" {
			return invalid("only add and replace take relationship endpoints")
		}
	}
	if c.Action == CorrectionUndo {
		if c.UndoRevision <= 0 || c.Source != nil || c.Detail != "" {
			return invalid("undo needs a correction revision from this task")
		}
	} else if c.UndoRevision != 0 {
		return invalid("undo_revision is only for undo")
	}
	if c.Action == CorrectionWithdraw && strings.TrimSpace(c.Reason) == "" {
		return invalid("a withdrawal needs a reason")
	}
	if len(c.Reason) > MaxLinkAttrSize || len(c.Detail) > MaxLinkAttrSize || !utf8.ValidString(c.Reason) || !utf8.ValidString(c.Detail) {
		return invalid("correction detail and reason must be valid UTF-8 and at most %d bytes each", MaxLinkAttrSize)
	}
	if s := c.Source; s != nil {
		if s.TurnID == "" || s.Seq <= 0 || strings.TrimSpace(s.Quote) == "" || len(s.Quote) > MaxCitationQuote || !utf8.ValidString(s.Quote) {
			return invalid("select an original chat event and a nonempty quote of at most %d bytes", MaxCitationQuote)
		}
		if (s.StartByte == nil) != (s.EndByte == nil) || (s.StartByte != nil && (*s.StartByte < 0 || *s.EndByte <= *s.StartByte)) {
			return invalid("supply both valid byte offsets or neither")
		}
	}
	return nil
}

func validCorrectionEndpoint(e *CorrectionEndpoint) bool {
	if e == nil {
		return false
	}
	if e.ID != "" {
		return e.Kind == "" && len(e.Attrs) == 0
	}
	return e.Kind != "" && len(e.Attrs) != 0
}
