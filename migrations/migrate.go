// Package migrations applies the SQL files in lexical order.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed *.sql fixtures/*.sql
var files embed.FS

// Apply serializes migration runners and commits each batch with its ledger.
// baseline is the number of ordered scripts already applied manually.
func Apply(ctx context.Context, db *sql.DB, baseline int, seed bool) error {
	schema, err := fs.Glob(files, "*.sql")
	if err != nil {
		return err
	}
	if baseline < 0 || baseline > len(schema) {
		return fmt.Errorf("baseline must be between 0 and %d", len(schema))
	}
	batch := schema
	if seed {
		batch = append(batch, "fixtures/demo.sql", "fixtures/engagements.sql", "fixtures/profiles.sql", "fixtures/mvp.sql")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	const lockID int64 = 804843042
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", lockID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS skillswap_migrations (
		name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return err
	}
	if baseline > 0 {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM skillswap_migrations").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("baseline requires an empty migration ledger")
		}
	}

	for index, name := range batch {
		if err := applyFile(ctx, tx, name, index < baseline); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return tx.Commit()
}

func applyFile(ctx context.Context, tx *sql.Tx, name string, adopted bool) error {
	result, err := tx.ExecContext(ctx, "INSERT INTO skillswap_migrations (name) VALUES ($1) ON CONFLICT DO NOTHING", name)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil || inserted == 0 || adopted {
		return err
	}
	content, err := files.ReadFile(name)
	if err != nil {
		return err
	}
	// SQL files also support standalone psql usage. The runner owns the transaction.
	body, hasBegin := strings.CutPrefix(strings.TrimSpace(string(content)), "BEGIN;")
	body, hasCommit := strings.CutSuffix(body, "COMMIT;")
	if !hasBegin || !hasCommit {
		return fmt.Errorf("expected BEGIN and COMMIT around SQL")
	}
	_, err = tx.ExecContext(ctx, body)
	return err
}
