package graph

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ErrInvalid wraps a refusal the model can repair by changing its request.
var ErrInvalid = errors.New("graph: invalid request")

// ErrConflict means a version no longer matches, or a replayed tool call
// carries a different body. The model must re-read before it retries.
var ErrConflict = errors.New("graph: version conflict")

// AmbiguousError reports a write that matched several existing subjects. The
// host does not merge subjects on its own; the model decides.
type AmbiguousError struct{ IDs []string }

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("graph: this write matches %d existing subjects (%s); write to one of them by id", len(e.IDs), strings.Join(e.IDs, ", "))
}

// Is lets errors.Is(err, ErrInvalid) classify it as a repairable request.
func (e *AmbiguousError) Is(target error) bool { return target == ErrInvalid }

// Subject statuses.
const (
	StatusLead      = "lead"
	StatusConfirmed = "confirmed"
	StatusRetracted = "retracted"
)

// To-do statuses.
const (
	TodoOpen       = "open"
	TodoDoing      = "doing"
	TodoDone       = "done"
	TodoFailed     = "failed"
	TodoSuperseded = "superseded"
)

const (
	LinkCurrent    = "current"
	LinkSuperseded = "superseded"
)

// Limits that keep one row and one batch bounded. The batch size itself is
// bounded by the tool argument budget, not here.
const (
	MaxTitle         = 300
	MaxResult        = 4000
	MaxRel           = 64
	MaxLinkAttrs     = 16
	MaxLinkAttrSize  = 2048
	MaxEvidence      = 32
	MaxOwnToolCalls  = 16
	MaxEvidenceURL   = 2048
	MaxEvidenceNote  = 200
	MaxCitationQuote = 2048
)

// Citation selects one exact passage from a source offered to the writer.
// The passage itself is never copied into the graph or replay receipt.
type Citation struct {
	SourceRef int64  `json:"source_ref"`
	Quote     string `json:"quote"`
	// Passage selects an offered window. An ordinary tool selector can carry its source ref.
	Passage string `json:"passage,omitempty"`
}

// ToolPassageReference decodes the source portion of an ordinary passage. The
// returned legacy ID still needs independent validation against the receipt.
func ToolPassageReference(passage string) (int64, string, error) {
	prefix, id, embedded := strings.Cut(passage, ":")
	if !embedded {
		return 0, passage, nil
	}
	ref, err := strconv.ParseInt(prefix, 10, 64)
	if err != nil || ref <= 0 || strconv.FormatInt(ref, 10) != prefix || !strings.HasPrefix(id, "p_") {
		return 0, "", invalid("invalid graph passage selector")
	}
	return ref, id, nil
}

// EvidenceSpan locates verified UTF-8 bytes in the original event. Both
// digests are hex SHA-256. The event digest detects replacement on replay.
type EvidenceSpan struct {
	Start       int    `json:"start"`
	End         int    `json:"end"`
	SHA256      string `json:"sha256"`
	EventSHA256 string `json:"event_sha256"`
}

// Evidence points at something that can be checked: an event of this scope,
// or an external address. The host validates identity, never meaning.
type Evidence struct {
	ThreadID string        `json:"thread_id,omitempty"`
	TurnID   string        `json:"turn_id,omitempty"`
	Seq      int64         `json:"seq,omitempty"`
	URL      string        `json:"url,omitempty"`
	Label    string        `json:"label,omitempty"`
	Span     *EvidenceSpan `json:"span,omitempty"`
	// Unavailable is set on read when the event no longer exists.
	Unavailable bool `json:"unavailable,omitempty"`
}

// Key is the identity of an evidence entry for deduplication.
func (e Evidence) Key() string {
	if e.URL != "" {
		return "u:" + e.URL
	}
	if e.Span != nil {
		return fmt.Sprintf("e:%s:%d:%d:%d:%s", e.ThreadID, e.Seq, e.Span.Start, e.Span.End, e.Span.EventSHA256)
	}
	return fmt.Sprintf("e:%s:%d", e.ThreadID, e.Seq)
}

// ValidateShape checks the parts that need no storage.
func (e *Evidence) ValidateShape() error {
	e.Label = strings.TrimSpace(e.Label)
	if len([]rune(e.Label)) > MaxEvidenceNote {
		return invalid("evidence label is longer than %d characters", MaxEvidenceNote)
	}
	if e.URL != "" {
		if e.ThreadID != "" || e.Seq != 0 {
			return invalid("evidence is either an event or an address, not both")
		}
		u, err := url.Parse(strings.TrimSpace(e.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || len(e.URL) > MaxEvidenceURL {
			return invalid("evidence address must be an http or https URL")
		}
		e.URL = u.String()
		return nil
	}
	if e.ThreadID == "" || e.Seq <= 0 {
		return invalid("evidence requires thread_id and a positive event seq, or a url")
	}
	return nil
}

// SubjectInput is one subject the model reports. Ref names it inside the
// batch so links and to-dos can point at a subject that has no id yet.
type SubjectInput struct {
	Ref       string         `json:"ref,omitempty"`
	ID        string         `json:"id,omitempty"`
	Version   int64          `json:"version,omitempty"`
	Kind      string         `json:"kind,omitempty"`
	Attrs     map[string]any `json:"attrs,omitempty"`
	Status    string         `json:"status,omitempty"`
	Citations []Citation     `json:"citations,omitempty"`
	// HostRetract marks a lead the engine is storing retracted because this
	// call links it to a confirmed subject of the same kind. The model cannot
	// set it. It is not a versioned attribute overwrite.
	HostRetract bool `json:"-"`
}

// TodoInput is one piece of work. About is a subject id or a ref of this
// batch; Before is a to-do id or ref the item should be placed in front of.
type TodoInput struct {
	Ref       string     `json:"ref,omitempty"`
	ID        string     `json:"id,omitempty"`
	Version   int64      `json:"version,omitempty"`
	Title     string     `json:"title,omitempty"`
	About     string     `json:"about,omitempty"`
	Status    string     `json:"status,omitempty"`
	Result    string     `json:"result,omitempty"`
	Before    string     `json:"before,omitempty"`
	Citations []Citation `json:"citations,omitempty"`
}

// LinkInput records how one subject led to another.
type LinkInput struct {
	From      string         `json:"from"`
	To        string         `json:"to"`
	Rel       string         `json:"rel"`
	Attrs     map[string]any `json:"attrs,omitempty"`
	ID        string         `json:"id,omitempty"`
	Version   int64          `json:"version,omitempty"`
	Status    string         `json:"status,omitempty"`
	Citations []Citation     `json:"citations,omitempty"`
}

// LinkEditInput changes a recorded relationship while preserving its endpoints.
type LinkEditInput struct {
	ID        string         `json:"id"`
	Version   int64          `json:"version"`
	Status    string         `json:"status,omitempty"`
	Attrs     map[string]any `json:"attrs,omitempty"`
	Citations []Citation     `json:"citations"`
}

// Batch is everything one update_graph call carries.
type Batch struct {
	Todos     []TodoInput     `json:"todos,omitempty"`
	Subjects  []SubjectInput  `json:"subjects,omitempty"`
	Links     []LinkInput     `json:"links,omitempty"`
	LinkEdits []LinkEditInput `json:"link_edits,omitempty"`
	Evidence  []Evidence      `json:"evidence,omitempty"`
	// OwnToolCallIDs cites this agent's own completed tool calls. nil keeps the
	// literal Evidence; an empty list clears it.
	OwnToolCallIDs []string `json:"own_tool_call_ids,omitempty"`
	// SourceRefs selects completed tool results from read_graph's source list.
	SourceRefs []int64 `json:"source_refs,omitempty"`
	// StrictEvidence requires a separate passage for each written item.
	StrictEvidence bool `json:"strict_evidence,omitempty"`
	// CiteOwnResults asks the host to cite this caller's own completed tool
	// results. The model cannot set it.
	CiteOwnResults bool `json:"-"`
}

// Empty reports whether the batch writes nothing.
func (b Batch) Empty() bool { return len(b.Todos)+len(b.Subjects)+len(b.Links)+len(b.LinkEdits) == 0 }

// Valid checks the parts of a batch that need no storage.
func (b Batch) Valid() error {
	if b.Empty() {
		return invalid("provide at least one to-do, subject or link")
	}
	if len(b.Evidence) > MaxEvidence {
		return invalid("evidence lists at most %d entries", MaxEvidence)
	}
	for i := range b.Evidence {
		if b.Evidence[i].Span != nil {
			return invalid("evidence spans are recorded by the host from item citations")
		}
		if err := b.Evidence[i].ValidateShape(); err != nil {
			return err
		}
	}
	if len(b.Evidence) > 0 && b.OwnToolCallIDs != nil {
		return invalid("use evidence or own_tool_call_ids, not both")
	}
	if len(b.OwnToolCallIDs) > MaxOwnToolCalls {
		return invalid("own_tool_call_ids lists at most %d calls", MaxOwnToolCalls)
	}
	if len(b.SourceRefs) > 0 && (len(b.Evidence) > 0 || b.OwnToolCallIDs != nil) {
		return invalid("use source_refs alone for evidence")
	}
	if len(b.SourceRefs) > MaxOwnToolCalls {
		return invalid("source_refs lists at most %d results", MaxOwnToolCalls)
	}
	if b.UsesCitations() && (len(b.SourceRefs) > 0 || len(b.Evidence) > 0 || b.OwnToolCallIDs != nil) {
		return invalid("use item citations without batch-level evidence")
	}
	return nil
}

// UsesCitations also recognizes explicit item citations without the strict
// flag. Mixed legacy and item evidence never inherits a shared source list.
func (b Batch) UsesCitations() bool {
	if b.StrictEvidence || len(b.LinkEdits) != 0 {
		return true
	}
	for _, item := range b.Subjects {
		if len(item.Citations) != 0 {
			return true
		}
	}
	for _, item := range b.Links {
		if len(item.Citations) != 0 || item.ID != "" || item.Version != 0 || item.Status != "" {
			return true
		}
	}
	for _, item := range b.Todos {
		if len(item.Citations) != 0 || item.Status == TodoSuperseded {
			return true
		}
	}
	return false
}

// Result is the committed outcome of one batch. It is stored with the
// revision so a replayed tool call returns the same answer.
type Result struct {
	Revision int64           `json:"revision"`
	Subjects []SubjectResult `json:"subjects,omitempty"`
	Todos    []TodoResult    `json:"todos,omitempty"`
	Links    []LinkResult    `json:"links,omitempty"`
}

// SubjectResult tells the model the id and version to use next time.
type SubjectResult struct {
	Ref     string `json:"ref,omitempty"`
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Version int64  `json:"version"`
	Created bool   `json:"created,omitempty"`
	// Ignored lists attributes or a status that were not applied because they
	// would overwrite existing values without the current version.
	Ignored []string `json:"ignored,omitempty"`
}

// TodoResult carries a to-do's id, version and place.
type TodoResult struct {
	Ref      string `json:"ref,omitempty"`
	ID       string `json:"id"`
	Version  int64  `json:"version"`
	Status   string `json:"status"`
	Position int    `json:"position"`
	Created  bool   `json:"created,omitempty"`
}

// LinkResult identifies a stored link.
type LinkResult struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	To      string `json:"to"`
	Rel     string `json:"rel"`
	Created bool   `json:"created,omitempty"`
	Version int64  `json:"version,omitempty"`
	Status  string `json:"status,omitempty"`
}
