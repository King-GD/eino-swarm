package memory

import (
	"slices"
	"strings"
	"time"
)

// NoteSource identifies an original event, never the short-lived review
// sequence. Do not store source bodies or duplicate deleted transcripts.
type NoteSource struct {
	ThreadID string    `json:"thread_id"`
	TurnID   string    `json:"turn_id"`
	Seq      int64     `json:"seq"`
	RowID    uint      `json:"row_id"`
	Kind     string    `json:"kind"`
	At       time.Time `json:"at"`
}

const (
	noteVersionLimit = 8
	noteSourceLimit  = 8
)

// NoteVersion records the evidence cited for an edit. Earlier citations are
// historical context, not additional proofs of the current claim.
type NoteVersion struct {
	Action    string       `json:"action,omitempty"`
	Digest    string       `json:"digest"`
	Sources   []NoteSource `json:"sources,omitempty"`
	Truncated bool         `json:"truncated,omitempty"`
}

type noteHistory struct {
	Versions []NoteVersion `json:"versions"`
}

// Versions is newest first. Keep the private ledger out of ordinary JSON
// snapshots and expose no mutable slices shared with an open draft.
func (n NoteRecord) Versions() []NoteVersion {
	if n.history == nil {
		return nil
	}
	versions := slices.Clone(n.history.Versions)
	for i := range versions {
		versions[i].Sources = slices.Clone(versions[i].Sources)
	}
	return versions
}

func (h *noteHistory) valid(digest string) bool {
	if h == nil {
		return true
	}
	if len(h.Versions) == 0 || len(h.Versions) > noteVersionLimit || h.Versions[0].Digest != digest {
		return false
	}
	for _, v := range h.Versions {
		switch v.Action {
		case "", "replace", "add", "supplement", "exception":
		default:
			return false
		}
		if !validNoteFingerprint(v.Digest) || len(v.Sources) > noteSourceLimit {
			return false
		}
		for i, ref := range v.Sources {
			if !ref.valid() || slices.Contains(v.Sources[:i], ref) {
				return false
			}
		}
	}
	return true
}

func (ref NoteSource) valid() bool {
	return ref.RowID != 0 && ref.ThreadID != "" && ref.TurnID != "" && ref.Seq > 0 && !ref.At.IsZero() && ref.Kind != ""
}

// BindReview attaches the sources of just one successful draft operation.
// Review order can differ from final note order. An intermediate replacement
// is never published as a separate committed version.
func (d *NotesDraft) BindReview(before Snapshot, sources []NoteSource, action string) {
	d.Store.mu.Lock()
	defer d.Store.mu.Unlock()
	state := d.Store.draft
	for i := range state.records {
		n := &state.records[i]
		if i < len(before.Records) && n.Text == before.Records[i].Text {
			continue
		}
		v := NoteVersion{Digest: noteFingerprint(n.Text), Action: action}
		if n.pending != nil && (action == "supplement" || action == "exception") {
			v.Sources = slices.Clone(n.pending.Sources)
			v.Truncated = n.pending.Truncated
		}
		for _, ref := range sources {
			if !ref.valid() || slices.Contains(v.Sources, ref) {
				continue
			}
			v.Sources = append(v.Sources, ref)
		}
		if len(v.Sources) > noteSourceLimit {
			slices.SortStableFunc(v.Sources, func(a, b NoteSource) int { return b.At.Compare(a.At) })
			v.Sources = slices.Clip(v.Sources[:noteSourceLimit])
			v.Truncated = true
		}
		if len(v.Sources) > 0 {
			n.pending = &v
		}
		return
	}
}

// Manual and direct agent edits retire the old citations without claiming
// that the author cited a source. No source is inferred from similar text.
func publishedHistory(previous, proposed NoteRecord) *noteHistory {
	if proposed.pending == nil && previous.history == nil {
		return nil
	}
	current := NoteVersion{Digest: noteFingerprint(proposed.Text)}
	if proposed.pending != nil && proposed.pending.Digest == current.Digest {
		current = *proposed.pending
	}
	versions := []NoteVersion{current}
	if previous.history != nil {
		versions = append(versions, previous.history.Versions...)
	} else if previous.Text != "" {
		versions = append(versions, NoteVersion{Digest: noteFingerprint(previous.Text)})
	}
	return &noteHistory{Versions: versions[:min(len(versions), noteVersionLimit)]}
}

// Supersedes reports a strict reversal of the original evidence clock.
// Review completion times can be inverted by other work in the queue.
func (n NoteRecord) Supersedes(refs []NoteSource) bool {
	var newest time.Time
	for _, ref := range refs {
		if !ref.valid() {
			return false
		}
		newest = latestNoteTime(newest, ref.At)
	}
	if newest.IsZero() {
		return false
	}
	for _, v := range []*NoteVersion{n.pending, n.currentVersion()} {
		if v != nil {
			for _, ref := range v.Sources {
				if ref.At.After(newest) {
					return true
				}
			}
		}
	}
	return false
}

func (n NoteRecord) currentVersion() *NoteVersion {
	if n.history == nil {
		return nil
	}
	return &n.history.Versions[0]
}

// WithAddition keeps the existing note intact. Treat identical complete lines
// as retries, never discard a qualification based on substring overlap.
func (n NoteRecord) WithAddition(delta string) (string, error) {
	delta = normalizeEntry(delta)
	if !hasNoteContent(delta) {
		return "", ErrNoteContent
	}
	if strings.Contains("\n"+n.Text+"\n", "\n"+delta+"\n") {
		return n.Text, nil
	}
	return n.Text + "\n" + delta, nil
}
