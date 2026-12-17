package engine

import (
	"context"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/conversationdoc"
)

// ConversationExport projects the saved chat, independently of the UI's
// current page and of the compacted history supplied to a model.
func (e *Engine) ConversationExport(ctx context.Context, threadID string) (conversationdoc.Document, error) {
	title, rows, err := e.store.ReadConversationExport(ctx, threadID)
	if err != nil {
		return conversationdoc.Document{}, err
	}
	doc := conversationdoc.Document{Title: title, Messages: []conversationdoc.Message{}}
	retracted, revised := retractedSteerSeqs(rows), revisedSteerText(rows)
	quiet := map[string]bool{}
	answered := map[string]bool{}
	for _, row := range rows {
		if row.ScheduleQuiet != nil && *row.ScheduleQuiet {
			quiet[row.TurnID] = true
		}
		if row.Kind == swarm.NotifyAgentMessage.String() && strings.TrimSpace(row.Text) != "" {
			answered[row.TurnID] = true
		}
	}
	type output struct{ turn, id string }
	positions := map[output]int{}
	for _, row := range rows {
		if quiet[row.TurnID] {
			continue
		}
		m := conversationdoc.Message{Text: row.Text}
		switch row.Kind {
		case KindUser:
			m.Role = "user"
		case KindSteer:
			if _, removed := retracted[row.Seq]; removed || isGoalSessionWrapSteer(row.Text) {
				continue
			}
			if current, ok := revised[row.Seq]; ok {
				m.Text = current
			}
			m.Role = "user"
		case swarm.NotifyAgentMessage.String():
			m.Role = "assistant"
		case swarm.NotifyDone.String():
			// Some old turns have only the terminal answer. The normal
			// manager finish repeats its last paragraph.
			if answered[row.TurnID] {
				continue
			}
			m.Role = "assistant"
		default:
			continue
		}
		if strings.TrimSpace(m.Text) == "" {
			continue
		}
		if m.Role == "assistant" && row.MessageID != "" {
			key := output{row.TurnID, row.MessageID}
			if i, ok := positions[key]; ok {
				doc.Messages[i] = m
				continue
			}
			positions[key] = len(doc.Messages)
		}
		doc.Messages = append(doc.Messages, m)
	}
	return doc, nil
}
