package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func peerDraftHandler(eng *engine.Engine, peers *desktoppair.Service) remote.PeerDraftHandler {
	return func(ctx context.Context, req remote.Request) (remote.PeerDraftPage, error) {
		switch req.Op {
		case remote.OpPeerDrafts:
			drafts, err := eng.Store().ListPeerDrafts(ctx, req.ThreadID)
			if err != nil {
				return remote.PeerDraftPage{}, server.PublicPeerResourceError(err)
			}
			return pagePeerDrafts(drafts, req.PeerDraftsAfter)
		case remote.OpPeerApprove:
			return approvePeerDraft(ctx, eng, peers, req)
		default:
			return remote.PeerDraftPage{}, &desktoppair.Error{Kind: "bad_request", Message: "Unknown desktop draft operation"}
		}
	}
}

func pagePeerDrafts(drafts []store.PeerDraft, after string) (remote.PeerDraftPage, error) {
	if after != "" {
		index := slices.IndexFunc(drafts, func(d store.PeerDraft) bool { return d.ID == after })
		if index < 0 {
			return remote.PeerDraftPage{}, &desktoppair.Error{Kind: "bad_request", Message: "The proposal list changed; reopen the list"}
		}
		drafts = drafts[index+1:]
	}
	size := 0
	for i, draft := range drafts {
		wire, err := json.Marshal(draft)
		if err != nil {
			return remote.PeerDraftPage{}, err
		}
		size += len(wire) + 1
		if size >= 50<<10 {
			if i == 0 {
				return remote.PeerDraftPage{}, &desktoppair.Error{Kind: "too_large", Message: "The proposal is too large to review"}
			}
			return remote.PeerDraftPage{Drafts: drafts[:i], Next: drafts[i-1].ID}, nil
		}
	}
	return remote.PeerDraftPage{Drafts: drafts}, nil
}

func approvePeerDraft(ctx context.Context, eng *engine.Engine, peers *desktoppair.Service, req remote.Request) (remote.PeerDraftPage, error) {
	if !req.PeerConfirmed {
		return remote.PeerDraftPage{}, &desktoppair.Error{Kind: "confirmation_required", Message: "Confirm the desktop task before sending"}
	}
	draft, err := eng.Store().GetPeerDraft(ctx, req.ThreadID, req.PeerDraftID)
	if err != nil {
		return remote.PeerDraftPage{}, server.PublicPeerResourceError(err)
	}
	session, err := peers.Open(ctx, draft.DeviceID)
	if err != nil {
		return remote.PeerDraftPage{}, err
	}
	defer session.Close()
	// An approval waiting on a link cannot send after its draft was removed.
	if _, err := eng.Store().GetPeerDraft(ctx, draft.ThreadID, draft.ID); err != nil {
		return remote.PeerDraftPage{}, server.PublicPeerResourceError(err)
	}
	payload := map[string]string{
		"id": draft.ID, "title": draft.Title, "text": draft.Text,
		"project_id": draft.ProjectID, "source_thread_id": draft.ThreadID,
	}
	var receipt json.RawMessage
	if err := session.Call(ctx, "delegate", payload, &receipt); err != nil {
		return remote.PeerDraftPage{}, err
	}
	var admitted struct {
		ID       string `json:"id"`
		ThreadID string `json:"thread_id"`
		TurnID   string `json:"turn_id"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(receipt, &admitted); err != nil || admitted.ID != draft.ID || admitted.ThreadID == "" || admitted.TurnID == "" || admitted.Status == "" {
		return remote.PeerDraftPage{}, &desktoppair.Error{Kind: "unavailable", Message: "The receiving desktop did not confirm this task"}
	}
	if err := eng.Store().MarkPeerDraftSent(ctx, draft.ThreadID, draft.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return remote.PeerDraftPage{}, err
	}
	return remote.PeerDraftPage{Receipt: receipt}, nil
}

func (t *desktopPeerTool) draft(ctx context.Context, target string, input map[string]any) (any, error) {
	title, _ := input["title"].(string)
	details, _ := input["text"].(string)
	projectID, _ := input["project_id"].(string)
	title, details = strings.TrimSpace(title), strings.TrimSpace(details)
	if len(title) == 0 || len(title) > 400 || len(details) == 0 || len(details) > 16<<10 || len(projectID) > 64 {
		return nil, &desktoppair.Error{Kind: "bad_request", Message: "A title and complete task text are required"}
	}
	status, err := t.peers.Status(ctx)
	if err != nil {
		return nil, err
	}
	for _, device := range status.Devices {
		if device.ID == target && device.Online {
			proposal := store.PeerDraft{ThreadID: t.threadID, DeviceID: device.ID, DeviceName: device.Name, Title: title,
				Text: details, ProjectID: projectID}
			wire, err := json.Marshal(proposal)
			if err != nil || len(wire) >= 40<<10 {
				return nil, &desktoppair.Error{Kind: "too_large", Message: "The proposal is too large to review"}
			}
			proposal, err = t.engine.Store().PutPeerDraft(ctx, proposal)
			if err != nil {
				return nil, err
			}
			return map[string]any{"draft": proposal, "status": "confirmation_required"}, nil
		}
	}
	return nil, &desktoppair.Error{Kind: "offline", Message: "Choose an online desktop from devices"}
}
