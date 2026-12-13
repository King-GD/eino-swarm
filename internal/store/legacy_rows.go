package store

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// Work records written before the graph live in tables the application no
// longer creates, reads or shows. Existing databases keep them on disk, but
// deleting a conversation or project must still remove what it owns, so these
// helpers address the old tables by name and tolerate their absence.
type deletionCheck struct {
	table, predicate string
	args             []any
}

func deleteLegacyRows(tx *gorm.DB, projectID string, threadIDs []string) ([]deletionCheck, error) {
	tables := []string{"nuwa_revisions", "nuwa_nodes", "nuwa_verify_slots"}
	if projectID != "" {
		tables = append(tables, "project_wiki_builds", "wiki_source_scans")
	}
	var present []string
	if err := tx.Raw(`SELECT lower(name) FROM main.sqlite_master WHERE type = 'table' AND lower(name) IN ?`, tables).Scan(&present).Error; err != nil {
		return nil, fmt.Errorf("inspect legacy tables: %w", err)
	}
	var checks []deletionCheck
	for _, table := range present {
		var predicates []string
		var args []any
		if len(threadIDs) > 0 && strings.HasPrefix(table, "nuwa_") {
			predicates = append(predicates, "thread_id IN ?")
			args = append(args, threadIDs)
		}
		if projectID != "" {
			predicates = append(predicates, "project_id = ?")
			args = append(args, projectID)
		}
		predicate := strings.Join(predicates, " OR ")
		if err := tx.Exec("DELETE FROM main."+table+" WHERE "+predicate, args...).Error; err != nil {
			return nil, fmt.Errorf("delete legacy rows from %s: %w", table, err)
		}
		checks = append(checks, deletionCheck{table, predicate, args})
	}
	return checks, nil
}

// The wiki scan acknowledgement table is no longer written. Its triggers on
// events would keep paying for every event edit, so existing databases drop them.
func dropWikiSourceScanTriggers(db *gorm.DB) error {
	for _, name := range []string{"wiki_source_scan_deleted", "wiki_source_scan_changed"} {
		if err := db.Exec("DROP TRIGGER IF EXISTS " + name).Error; err != nil {
			return err
		}
	}
	return nil
}

func verifyDeletion(tx *gorm.DB, checks []deletionCheck) error {
	for _, check := range checks {
		var retained bool
		query := "SELECT EXISTS(SELECT 1 FROM main." + check.table + " WHERE " + check.predicate + ")"
		if err := tx.Raw(query, check.args...).Row().Scan(&retained); err != nil {
			return fmt.Errorf("verify deletion from %s: %w", check.table, err)
		}
		if retained {
			return fmt.Errorf("records remain in %s", check.table)
		}
	}
	return nil
}
