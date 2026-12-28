package remote

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	swarm "github.com/LubyRuffy/eino-swarm"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func eventChars(cfg config.RemoteConfig) int {
	if cfg.EventChars <= 0 {
		return config.DefaultRemoteEventChars
	}
	return cfg.EventChars
}

func summaryChars(cfg config.RemoteConfig) int {
	if cfg.SummaryChars <= 0 {
		return config.DefaultRemoteSummaryChars
	}
	return cfg.SummaryChars
}

func watchEvents(cfg config.RemoteConfig) int {
	if cfg.WatchEvents <= 0 {
		return config.DefaultRemoteWatchEvents
	}
	return cfg.WatchEvents
}

// First watch is a tail page, not the whole last turn. 80 rows of a
// pursuing turn is a multi-second pairlink frame; pull-up still uses
// watch_events.
func watchOpenEvents(cfg config.RemoteConfig) int {
	n := watchEvents(cfg)
	if n > config.DefaultRemoteWatchOpen {
		return config.DefaultRemoteWatchOpen
	}
	return n
}

func eventView(ev store.Event, cfg config.RemoteConfig) EventView {
	if ev.WorkRecordPayload {
		ev.Text = ev.DiagnosticText()
	}
	text := ev.Text
	switch ev.Kind {
	case engine.KindRewound:
		// The numeric cut is a control cursor and must survive text clipping.
	case "spawned", engine.KindRestartCheckpoint:
		// Worker instructions are project/task material. The phone gets
		// the spawn notice, not the prompt body.
		text = ""
	case "generation_interrupted", "generation_recovered":
		text = clipGenerationCause(ev.Text, eventChars(cfg))
	case engine.KindGoalProgress:
		text = clipGoalProgress(ev, min(eventChars(cfg), config.DefaultRemoteEventChars))
	case engine.KindGoalComplete:
		text = clipGoalCompletion(ev, min(eventChars(cfg), config.DefaultRemoteEventChars))
	case engine.KindComposerPrediction:
		text = clipComposerPrediction(ev.Text, eventChars(cfg))
	case "tool_delta":
		text = truncate(oneLine(ev.Text), summaryChars(cfg))
	case "usage", "session_memory":
		text = truncate(oneLine(ev.Text), eventChars(cfg))
	default:
		// The Gateway already bounded these envelopes. Cutting inside the
		// JSON would discard their text and sometimes the owning call ID.
		if !engine.IsGatewayDelegationReceipt(ev) {
			text = truncate(ev.Text, eventChars(cfg))
		}
	}
	var image *store.ImageRef
	var imageIDs []string
	if ev.Kind == "image_generation" && len(ev.Images) == 1 {
		image = &ev.Images[0]
	}
	if ev.Kind == engine.KindUser || ev.Kind == engine.KindSteer {
		for _, ref := range ev.Images {
			imageIDs = append(imageIDs, ref.ID)
		}
	}
	return EventView{
		OCRClipped:           ev.Kind == engine.KindOCRPage && text != ev.Text,
		SourceThreadID:       ev.SourceThreadID,
		SourceTurnID:         ev.SourceTurnID,
		ThreadID:             ev.ThreadID,
		TurnID:               ev.TurnID,
		Seq:                  ev.Seq,
		Kind:                 ev.Kind,
		AgentID:              ev.AgentID,
		Role:                 ev.Role,
		Text:                 text,
		ToolCallID:           ev.ToolCallID,
		MessageID:            ev.MessageID,
		ReasoningSegment:     ev.ReasoningSegment,
		Err:                  ev.Err,
		HasImages:            len(ev.Images) > 0,
		ImageIDs:             imageIDs,
		GeneratedImage:       image,
		GraphSource:          exactPhoneCorrectionSource(ev, text),
		ScheduleQuiet:        ev.ScheduleQuiet,
		RewindTurns:          ev.RewindTurns,
		RewindFromTurn:       ev.RewindFromTurn,
		RewindFromTurnSeq:    ev.RewindFromTurnSeq,
		RewindThroughTurnSeq: ev.RewindThroughTurnSeq,
		CreatedAt:            ev.CreatedAt,
	}
}

func encodeEventPush(path, sessionID, threadID string, ev store.Event, cfg config.RemoteConfig) ([]byte, bool) {
	return encodeEventPushStatus(path, sessionID, threadID, ev, cfg, nil)
}

func encodeEventPushStatus(path, sessionID, threadID string, ev store.Event, cfg config.RemoteConfig, st *WatchStatus) ([]byte, bool) {
	view := eventView(ev, cfg)
	for {
		raw, err := json.Marshal(Response{
			V:         ProtocolV,
			OK:        true,
			Op:        OpEvent,
			Path:      path,
			SessionID: sessionID,
			ThreadID:  threadID,
			Seq:       view.Seq,
			Event:     &view,
			Status:    st,
		})
		if err != nil {
			return nil, false
		}
		if len(raw) <= plaintextBudget() {
			return raw, true
		}
		view.GraphSource = false
		if view.Text == "" || view.Text == "…" {
			if st != nil && st.Followups != nil {
				// The queue has its own sync path. Keep the stored event and
				// other watch state when the combined queue exceeds one frame.
				withoutFollowups := *st
				withoutFollowups.Followups = nil
				withoutFollowups.FollowupSnapshot = nil
				st = &withoutFollowups
				view = eventView(ev, cfg)
				continue
			}
			if len(view.ImageIDs) != 0 {
				view.ImageIDs = nil
				continue
			}
			if view.Seq == 0 {
				return nil, false
			}
			view.HasImages = false
			if view.Text == "…" {
				view.Text = ""
				continue
			}
			return nil, false
		}
		n := utf8.RuneCountInString(view.Text)
		if n <= 2 {
			// One rune plus the clipping marker is still two runes.
			view.Text = ""
			continue
		}
		view.Text = truncate(view.Text, n/2)
	}
}

// The reason and recovery fields are protocol data. Clip only the bounded
// explanation; truncating their raw JSON makes a phone lose the entire cause.
func clipGenerationCause(text string, limit int) string {
	var body swarm.GenerationInterruption
	if json.Unmarshal([]byte(text), &body) != nil {
		return text
	}
	limit = min(512, max(1, limit))
	if chars := []rune(body.Detail); len(chars) > limit {
		body.Detail = string(chars[:limit-1]) + "…"
	}
	clipped, _ := json.Marshal(body)
	return string(clipped)
}

// Keep a small structured summary when the full checklist would be clipped.
// As with verification IDs, the counts are control data even at tiny limits.
func clipGoalProgress(ev store.Event, limit int) string {
	var checklist store.GoalChecklist
	if ev.AgentID != swarm.DefaultManagerID || ev.TurnID == "" || json.Unmarshal([]byte(ev.Text), &checklist) != nil || len(checklist.Items) == 0 {
		return ""
	}
	if utf8.RuneCountInString(ev.Text) <= limit {
		return ev.Text
	}
	var passed int
	for _, item := range checklist.Items {
		if item.Done {
			passed++
		}
	}
	summary := map[string]any{"clipped": true, "passed": passed, "total": len(checklist.Items), "next_step": checklist.NextStep}
	body, _ := json.Marshal(summary)
	if utf8.RuneCount(body) > limit {
		delete(summary, "next_step")
		body, _ = json.Marshal(summary)
	}
	return string(body)
}

func clipGoalCompletion(ev store.Event, limit int) string {
	clipped := truncate(ev.Text, limit)
	if clipped == ev.Text || ev.AgentID != swarm.DefaultManagerID || ev.TurnID == "" {
		return clipped
	}
	// The optional prose must not truncate the committed result reference.
	var proof struct {
		CallID      string `json:"verification_call_id,omitempty"`
		Seq         int64  `json:"verification_seq,omitempty"`
		ProgressSeq int64  `json:"progress_seq,omitempty"`
	}
	if json.Unmarshal([]byte(ev.Text), &proof) != nil {
		return clipped
	}
	if proof.ProgressSeq != 0 {
		if proof.ProgressSeq < 0 || proof.ProgressSeq >= ev.Seq || proof.CallID != "" || proof.Seq != 0 {
			return clipped
		}
	} else if strings.TrimSpace(proof.CallID) == "" || len(proof.CallID) > config.DefaultRemoteSummaryChars || proof.Seq <= 0 || proof.Seq >= ev.Seq {
		return clipped
	}
	encoded, _ := json.Marshal(proof)
	return string(encoded)
}

// Pairlink projects a composer_prediction event to its first suggestion as
// plain text before applying remote.event_chars clipping. That keeps older
// paired phones from receiving JSON array syntax and prevents text clipping
// from truncating a multi-suggestion JSON payload into invalid JSON.
func clipComposerPrediction(text string, limit int) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "[") {
		var items []string
		if json.Unmarshal([]byte(trimmed), &items) == nil {
			for _, item := range items {
				if first := strings.TrimSpace(item); first != "" {
					return truncate(first, limit)
				}
			}
			return ""
		}
	}
	return truncate(trimmed, limit)
}
