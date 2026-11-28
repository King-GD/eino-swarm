package peerresource

import (
	"context"
	"errors"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const (
	maxMessageBytes    = 16 << 10
	maxDelegationBytes = 32 << 10
)

type messageRequest struct {
	ID             string `json:"id"`
	ThreadID       string `json:"thread_id"`
	SourceThreadID string `json:"source_thread_id"`
	Text           string `json:"text"`
}

type messageReceipt struct {
	ID       string `json:"id"`
	ThreadID string `json:"thread_id,omitempty"`
	Status   string `json:"status"`
}

func (s *Service) message(ctx context.Context, source string, req messageRequest) (messageReceipt, error) {
	if !validID(req.ID, 128) || !optionalID(req.ThreadID, 64) || !optionalID(req.SourceThreadID, 64) ||
		strings.TrimSpace(req.Text) == "" || len(req.Text) > maxMessageBytes {
		return messageReceipt{}, badRequest("invalid message")
	}
	saved, err := s.store.SavePeerRecord(ctx, store.PeerRecord{
		SourceDevice: source, ID: req.ID, Op: store.PeerMessage, TargetThreadID: req.ThreadID, SourceThreadID: req.SourceThreadID, Text: req.Text,
	})
	if err != nil {
		return messageReceipt{}, err
	}
	return messageReceipt{ID: saved.ID, ThreadID: saved.TargetThreadID, Status: "stored"}, nil
}

type delegateRequest struct {
	ID             string                 `json:"id"`
	Title          string                 `json:"title"`
	Text           string                 `json:"text"`
	ProjectID      string                 `json:"project_id"`
	SourceThreadID string                 `json:"source_thread_id"`
	Attachments    []store.PeerAttachment `json:"attachments"`
}

type delegationView struct {
	ID              string `json:"id"`
	Status          string `json:"status"`
	ThreadID        string `json:"thread_id,omitempty"`
	TurnID          string `json:"turn_id,omitempty"`
	Result          string `json:"result,omitempty"`
	ResultTruncated bool   `json:"result_truncated,omitempty"`
	Error           string `json:"error,omitempty"`
}

func (s *Service) delegate(ctx context.Context, source string, req delegateRequest) (delegationView, error) {
	if !validID(req.ID, 128) || !optionalID(req.ProjectID, 64) || !optionalID(req.SourceThreadID, 64) ||
		strings.TrimSpace(req.Title) == "" || len(req.Title) > 400 ||
		strings.TrimSpace(req.Text) == "" || len(req.Text) > maxDelegationBytes {
		return delegationView{}, badRequest("invalid delegated task")
	}
	if err := validateAttachments(req.Attachments); err != nil {
		return delegationView{}, err
	}
	saved, err := s.store.SavePeerRecord(ctx, store.PeerRecord{
		SourceDevice: source, ID: req.ID, Op: store.PeerDelegation, ProjectID: req.ProjectID,
		SourceThreadID: req.SourceThreadID, Title: req.Title, Text: req.Text, Attachments: req.Attachments,
	})
	if err != nil {
		return delegationView{}, err
	}
	if saved.TurnID == "" {
		if _, err := s.engine.StartPeerDelegation(ctx, source, saved.ID, s.openAttachment); err != nil {
			return delegationView{}, err
		}
	}
	return s.delegation(ctx, source, saved.ID)
}

func validateAttachments(refs []store.PeerAttachment) error {
	if len(refs) > 8 {
		return badRequest("too many delegated attachments")
	}
	var bytes int64
	seen := make(map[string]bool, len(refs))
	for i := range refs {
		ref := &refs[i]
		if !ref.Valid() || seen[ref.ID] {
			return badRequest("invalid or duplicate delegated attachment")
		}
		seen[ref.ID] = true
		bytes += ref.Size
		ref.Offset, ref.Done = 0, false
	}
	if bytes > 256<<20 {
		return badRequest("delegated attachments exceed the byte limit")
	}
	return nil
}

func (s *Service) delegation(ctx context.Context, source, id string) (delegationView, error) {
	rec, err := s.store.GetPeerRecord(ctx, source, id)
	if err != nil {
		return delegationView{}, err
	}
	if rec.Op != store.PeerDelegation {
		return delegationView{}, store.ErrNotFound
	}
	view := delegationView{ID: id, Status: "accepted", ThreadID: rec.ThreadID, TurnID: rec.TurnID}
	if rec.ThreadID == "" {
		view.Status = "pending"
	}
	if rec.TurnID == "" {
		return view, nil
	}
	turn, err := s.store.GetTurn(rec.TurnID)
	if errors.Is(err, store.ErrNotFound) {
		view.Status, view.Error = "unavailable", "The original task is unavailable."
		return view, nil
	}
	if err != nil {
		return delegationView{}, err
	}
	switch turn.Status {
	case store.TurnRunning:
		view.Status = "running"
	case store.TurnDone:
		view.Status = "completed"
		result := historyPart(historyRow{Text: turn.Final, ContentBytes: len(turn.Final)}, 0, historyChunk)
		view.Result = result.Text
		view.ResultTruncated = result.NextOffset != 0
	case store.TurnError:
		view.Status, view.Error = "failed", "The task failed on the receiving desktop."
	case store.TurnCancelled:
		view.Status = "cancelled"
	}
	return view, nil
}
