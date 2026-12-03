package graph

import (
	"errors"
	"strings"
	"testing"
)

func TestWorkRecordDraftRejectsInconsistentEdits(t *testing.T) {
	start, end, invalid := 0, len("选中这段"), -1
	source := CorrectionSource{TurnID: "turn", Seq: 7, Quote: "选中这段", StartByte: &start, EndByte: &end}
	tests := []struct {
		name   string
		change func(*Correction)
	}{
		{"request key has surrounding whitespace", func(in *Correction) { in.RequestID = " retry " }},
		{"action is unknown", func(in *Correction) { in.Action = "publish" }},
		{"edit omits current version", func(in *Correction) { in.Action = CorrectionEdit; in.LinkID = "link" }},
		{"new link supplies an old target", func(in *Correction) { in.LinkID = "link" }},
		{"new link has no endpoint", func(in *Correction) { in.From = nil }},
		{"one endpoint supplies two identities", func(in *Correction) { in.From.Kind = "file" }},
		{"one endpoint has a kind with no identity", func(in *Correction) { in.To.Attrs = nil }},
		{"relation is empty", func(in *Correction) { in.Rel = " " }},
		{"edit attempts to move an endpoint", func(in *Correction) { in.Action = CorrectionEdit; in.LinkID = "link"; in.LinkVersion = 1 }},
		{"undo omits the correction", func(in *Correction) { *in = Correction{RequestID: "undo", Action: CorrectionUndo} }},
		{"undo supplies new prose", func(in *Correction) {
			*in = Correction{RequestID: "undo", Action: CorrectionUndo, UndoRevision: 2, Detail: "new detail"}
		}},
		{"add also requests undo", func(in *Correction) { in.UndoRevision = 2 }},
		{"withdrawal omits a reason", func(in *Correction) {
			*in = Correction{RequestID: "withdraw", Action: CorrectionWithdraw, LinkID: "link", LinkVersion: 1}
		}},
		{"detail exceeds the byte limit", func(in *Correction) { in.Detail = strings.Repeat("文", MaxLinkAttrSize) }},
		{"source has no durable sequence", func(in *Correction) { in.Source.Seq = 0 }},
		{"selection is blank", func(in *Correction) { in.Source.Quote = " " }},
		{"only one offset is supplied", func(in *Correction) { in.Source.StartByte = nil }},
		{"offset precedes source", func(in *Correction) { in.Source.StartByte = &invalid }},
		{"selection has no length", func(in *Correction) { in.Source.EndByte = &start }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			selection := source
			in := Correction{RequestID: "add", Action: CorrectionAdd, Rel: "references", Source: &selection,
				From: &CorrectionEndpoint{ID: "known"},
				To:   &CorrectionEndpoint{Kind: "file", Attrs: map[string]any{"path": "/work/notes.md"}},
			}
			if err := in.Valid(); err != nil {
				t.Fatalf("valid draft: %v", err)
			}
			test.change(&in)
			if err := in.Valid(); !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid draft returned %v", err)
			}
		})
	}
}
