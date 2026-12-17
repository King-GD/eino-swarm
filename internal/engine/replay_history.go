package engine

import (
	"strconv"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// Bind replayed input to the stored occurrence. A string survives JSON
// checkpoint round trips without turning a large sequence into a float.
const replayPositionKey = "zwai_replay_position"

func replayedMessage(m *schema.Message, row store.Message) *schema.Message {
	if m.Extra == nil {
		m.Extra = make(map[string]any)
	}
	m.Extra[replayPositionKey] = row.ThreadID + "/" + strconv.FormatInt(row.Seq, 10)
	return m
}

func replayMessageSeq(threadID string, m *schema.Message) int64 {
	if m == nil {
		return 0
	}
	position, _ := m.Extra[replayPositionKey].(string)
	if seq, ok := strings.CutPrefix(position, threadID+"/"); ok {
		if n, err := strconv.ParseInt(seq, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func (e *Engine) replayHistorySkipping(threadID, skipTurnID string) ([]adk.Message, error) {
	th, err := e.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	through := int64(0)
	if strings.TrimSpace(th.CompactSummary) != "" {
		through = th.CompactThroughSeq
	}
	rows, err := e.store.ListReplayMessages(threadID, through, skipTurnID)
	if err != nil {
		return nil, err
	}
	rows, err = e.withoutRuntimeRows(rows)
	if err != nil {
		return nil, err
	}
	events, err := e.store.ListReplayEvents(threadID, through, skipTurnID)
	if err != nil {
		return nil, err
	}
	out := make([]adk.Message, 0, len(rows))
	seen := map[string]struct{}{}
	retracted := retractedSteerSeqs(events)
	captions := retractedSteerCaptionsFrom(events)
	for _, r := range rows {
		if skipRetractedSteer(r, retracted, captions) {
			continue
		}
		switch schema.RoleType(r.Role) {
		case schema.User:
			if strings.TrimSpace(r.Content) != "" || len(r.Images) > 0 {
				out = append(out, replayedMessage(e.schemaUser(r), r))
				if key := strings.TrimSpace(r.Content); key != "" {
					seen[key] = struct{}{}
				}
			}
		case schema.Assistant:
			if strings.TrimSpace(r.Content) != "" {
				out = append(out, replayedMessage(schema.AssistantMessage(r.Content, nil), r))
				seen[strings.TrimSpace(r.Content)] = struct{}{}
			}
		}
	}
	return e.appendMissingEventAnswers(threadID, events, seen, out)
}

// appendMissingEventAnswers consumes the same filtered event read as steering
// replay. The Store already checks live turn identity and all stored assistant
// text, including compacted rows, without reading tool bodies into the engine.
func (e *Engine) appendMissingEventAnswers(threadID string, events []store.Event, seen map[string]struct{}, out []adk.Message) ([]adk.Message, error) {
	for _, ev := range events {
		if ev.Kind != swarm.NotifyAgentMessage.String() {
			continue
		}
		text := strings.TrimSpace(ev.Text)
		if text == "" {
			continue
		}
		if _, ok := seen[text]; ok {
			continue
		}
		m := schema.AssistantMessage(ev.Text, nil)
		if seq := e.persistManagerAnswer(threadID, ev.TurnID, ev.Text); seq > 0 {
			replayedMessage(m, store.Message{ThreadID: threadID, Seq: seq})
		}
		out = append(out, m)
		seen[text] = struct{}{}
	}
	return out, nil
}
