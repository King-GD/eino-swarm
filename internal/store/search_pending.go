package store

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// A source write can commit before the derived keyword index is available.
// Record affected IDs in the source transaction, including writes outside
// Store.AppendMessages. An absent document is also discoverable on open.
func installKeywordQueue(tx *gorm.DB) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS search_pending (thread_id TEXT PRIMARY KEY NOT NULL)`,
		`CREATE TRIGGER IF NOT EXISTS search_pending_insert AFTER INSERT ON messages BEGIN
			INSERT INTO search_pending VALUES(NEW.thread_id) ON CONFLICT DO NOTHING;
		END`,
		`CREATE TRIGGER IF NOT EXISTS search_pending_delete AFTER DELETE ON messages BEGIN
			INSERT INTO search_pending VALUES(OLD.thread_id) ON CONFLICT DO NOTHING;
		END`,
		`CREATE TRIGGER IF NOT EXISTS search_pending_update AFTER UPDATE OF content,role,thread_id ON messages BEGIN
			INSERT INTO search_pending VALUES(OLD.thread_id),(NEW.thread_id) ON CONFLICT DO NOTHING;
		END`,
		`CREATE TRIGGER IF NOT EXISTS search_pending_title AFTER UPDATE OF title,goal ON threads
		WHEN OLD.title IS NOT NEW.title OR OLD.goal IS NOT NEW.goal BEGIN
			INSERT INTO search_pending VALUES(NEW.id) ON CONFLICT DO NOTHING;
		END`,
		`CREATE TRIGGER IF NOT EXISTS search_pending_remove AFTER DELETE ON threads BEGIN
			DELETE FROM search_pending WHERE thread_id=OLD.id;
		END`,
		`DELETE FROM search_pending WHERE NOT EXISTS (SELECT 1 FROM threads WHERE id=search_pending.thread_id)`,
	} {
		if err := tx.Exec(stmt).Error; err != nil {
			return fmt.Errorf("store: install keyword repair queue: %w", err)
		}
	}
	return nil
}

func confirmKeywordDocument(tx *gorm.DB, doc searchDoc, rows int64) error {
	if rows != 1 {
		return fmt.Errorf("store: expected one keyword document, wrote %d", rows)
	}
	if err := tx.Exec("DELETE FROM search_pending WHERE thread_id = ?", doc.ThreadID).Error; err != nil {
		return fmt.Errorf("store: remove pending keyword repair: %w", err)
	}
	// Compare the entire projection in SQLite so a large body does not
	// have to make a second trip to Go. An ignored queue deletion rolls back.
	var confirmed bool
	if err := tx.Raw(`SELECT EXISTS (
		SELECT 1 FROM search_docs d WHERE thread_id=? AND title=? AND body=? AND body_complete
		AND NOT EXISTS (SELECT 1 FROM search_pending p WHERE p.thread_id=d.thread_id)
	)`, doc.ThreadID, doc.Title, doc.Body).Scan(&confirmed).Error; err != nil {
		return fmt.Errorf("store: verify keyword document: %w", err)
	}
	if !confirmed {
		return errors.New("store: could not confirm keyword document")
	}
	return nil
}
