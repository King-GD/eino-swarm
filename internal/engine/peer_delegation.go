package engine

import (
	"context"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// StartPeerDelegation creates a linked local conversation and admits the peer's
// confirmed task once. Authorization of the sending device belongs to the
// authenticated desktop peer transport before it calls this entry point.
func (e *Engine) StartPeerDelegation(ctx context.Context, source, id string, open PeerAttachmentOpener) (*store.Turn, error) {
	e.peerStartMu.Lock()
	defer e.peerStartMu.Unlock()

	rec, err := e.store.GetPeerRecord(ctx, source, id)
	if err != nil {
		return nil, err
	}
	if rec.Op != store.PeerDelegation {
		return nil, store.ErrPeerConflict
	}
	if rec.TurnID != "" {
		return e.store.GetTurn(rec.TurnID)
	}
	done, err := e.beginAdmission()
	if err != nil {
		return nil, err
	}
	defer done()

	var files []store.Attachment
	if rec.ThreadID == "" {
		th, err := e.createThread(rec.Title, "", rec.ProjectID, func(th *store.Thread) error {
			staged, err := e.importPeerAttachmentsLocked(ctx, th, rec, open)
			if err != nil {
				return err
			}
			files = staged
			return e.store.CreatePeerThread(ctx, rec, th)
		})
		if err != nil {
			return nil, err
		}
		rec.ThreadID = th.ID
	} else if len(rec.Attachments) != 0 {
		files, err = e.reopenPeerAttachments(ctx, rec, open)
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return e.startTurnInput(rec.ThreadID, UserInput{
		Text:            rec.Text,
		peerDelegation:  &rec,
		peerAttachments: files,
	})
}

// Re-open a committed thread if the engine stopped before its first turn.
func (e *Engine) reopenPeerAttachments(ctx context.Context, rec store.PeerRecord, open PeerAttachmentOpener) ([]store.Attachment, error) {
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	th, err := e.store.GetThreadContext(ctx, rec.ThreadID)
	if err != nil {
		return nil, err
	}
	return e.importPeerAttachmentsLocked(ctx, th, rec, open)
}
