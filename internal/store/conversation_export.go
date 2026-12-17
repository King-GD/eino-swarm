package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// ErrExportTooLarge rejects a partial history before loading message bodies.
var ErrExportTooLarge = errors.New("conversation is too large to export")

const maxExportSourceBytes = 32 << 20
const maxExportEvents = 50000

// ReadConversationExport pins the title, edits and complete saved prose to
// one SQLite snapshot. Never materialize tool, attachment, peer or recovery
// payloads in the document path, even for an old, compacted conversation.
func (s *Store) ReadConversationExport(ctx context.Context, threadID string) (string, []Event, error) {
	var title string
	var rows []Event
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		th, err := getThread(tx.Select("title"), threadID)
		if err != nil {
			return err
		}
		title = th.Title
		query := tx.Table("events AS e").
			Joins("JOIN turns AS t ON t.id=e.turn_id AND t.thread_id=e.thread_id").
			Where("e.thread_id=? AND e.seq>0 AND NOT COALESCE(t.quiet,false)", threadID).
			Where("COALESCE(e.agent_id,'') IN ('','manager') AND COALESCE(e.source_thread_id,'') IN ('',e.thread_id)").
			Where("NOT e.work_record_payload AND COALESCE(e.tool_call_id,'')='' AND COALESCE(e.err,'')=''").
			Where(`((e.kind IN ('user_message','steer','steer_retracted','steer_revised') AND COALESCE(e.role,'') IN ('','human','user','manager'))
                OR (e.kind IN ('agent_message','done') AND COALESCE(e.role,'') IN ('','manager','assistant')))`).
			Session(&gorm.Session{})
		var totals struct{ Records, Size int64 }
		if err := query.Select("COUNT(*) AS records, COALESCE(SUM(length(CAST(e.text AS BLOB))),0) AS size").Scan(&totals).Error; err != nil {
			return err
		}
		if totals.Records > maxExportEvents || totals.Size > maxExportSourceBytes {
			return ErrExportTooLarge
		}
		return query.Select("e.seq, e.turn_id, e.kind, e.text, e.message_id, e.schedule_quiet").Order("e.seq ASC").Scan(&rows).Error
	}, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", nil, fmt.Errorf("store: read conversation for export: %w", err)
	}
	return title, rows, nil
}
