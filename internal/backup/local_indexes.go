package backup

import (
	"context"
	"fmt"
)

// Local repair state is rebuilt from the portable source rows. A full
// snapshot includes the live queue. A project export builds an empty DB
// whose insert triggers create a new queue, so consult the original there.
func stripLocalIndexes(ctx context.Context, q queryer, schema string) error {
	if schema != "snap" && schema != "dst" {
		return invalidf("schema")
	}
	pending := schema
	if schema == "dst" {
		pending = "main"
	}
	if exists, err := tableExists(ctx, q, pending, "search_pending"); err != nil {
		return err
	} else if exists {
		scope := schema + ".search_docs WHERE thread_id IN (SELECT thread_id FROM " + pending + ".search_pending)"
		if _, err := q.ExecContext(ctx, "DELETE FROM "+scope); err != nil {
			return fmt.Errorf("backup: remove outdated keyword results: %w", err)
		}
		var remaining int
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM "+scope).Scan(&remaining); err != nil {
			return err
		}
		if remaining != 0 {
			return invalidf("snapshot retained pending keyword documents")
		}
	}
	var triggers []string
	if err := readStrings(ctx, q, `SELECT name FROM `+schema+`.sqlite_master
		WHERE type='trigger' AND (name GLOB 'startup_recovery_*' OR name GLOB 'search_pending_*')`, nil, 1, func(v []string) error {
		triggers = append(triggers, v[0])
		return nil
	}); err != nil {
		return err
	}
	for _, name := range triggers {
		quoted, err := quoteIdent(name)
		if err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `DROP TRIGGER `+schema+`.`+quoted); err != nil {
			return fmt.Errorf("backup: remove derived index trigger: %w", err)
		}
	}
	for _, statement := range []string{
		`DROP TABLE IF EXISTS ` + schema + `.search_pending`,
		`DROP TABLE IF EXISTS ` + schema + `.startup_recovery_generations`,
		`DROP TABLE IF EXISTS ` + schema + `.startup_recovery_threads`,
		`DROP INDEX IF EXISTS ` + schema + `.idx_startup_running_turn`,
	} {
		if _, err := q.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("backup: remove derived index: %w", err)
		}
	}
	return nil
}
