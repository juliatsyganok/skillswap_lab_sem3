//go:build integration

package migrations

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func testDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("SKILLSWAP_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set SKILLSWAP_TEST_DATABASE_URL")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { admin.Close() })
	var name string
	if err := admin.QueryRowContext(t.Context(), "SELECT 'migration_' || replace(gen_random_uuid()::text, '-', '')").Scan(&name); err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{name}.Sanitize()
	if _, err := admin.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg.RuntimeParams["search_path"] = schema
	cfg.RuntimeParams["application_name"] = name
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { db.Close() })
	return db
}

func execSQL(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}

func requireSQL(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	var ok bool
	if err := db.QueryRowContext(t.Context(), query).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatalf("assertion failed: %s", query)
	}
}

func TestApplyRepeatAndSeedPreserveData(t *testing.T) {
	db := testDatabase(t)
	if err := Apply(t.Context(), db, 0, false); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, db, `SELECT NOT EXISTS (SELECT 1 FROM profiles)
		AND NOT EXISTS (SELECT 1 FROM skillswap_migrations WHERE name LIKE 'fixtures/%')`)

	if err := Apply(t.Context(), db, 0, true); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "UPDATE offers SET description = 'user edit' WHERE id = 'offer-1'")
	if err := Apply(t.Context(), db, 0, true); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, db, `SELECT (SELECT count(*) FROM skillswap_migrations WHERE name LIKE 'fixtures/%') = 4
		AND (SELECT count(*) FROM profiles) = 3
		AND (SELECT description FROM offers WHERE id = 'offer-1') = 'user edit'`)
}

func TestApplyRollsBackSchemaAndLedgerOnFailure(t *testing.T) {
	db := testDatabase(t)
	execSQL(t, db, "CREATE TABLE offers (id text)")
	err := Apply(t.Context(), db, 0, true)
	if err == nil || !strings.Contains(err.Error(), "003_engagements.sql") {
		t.Fatalf("expected migration 003 to fail, got %v", err)
	}
	requireSQL(t, db, `SELECT to_regclass('agreements') IS NULL
		AND to_regclass('skillswap_migrations') IS NULL AND to_regclass('offers') IS NOT NULL`)

	execSQL(t, db, "DROP TABLE offers")
	if err := Apply(t.Context(), db, 0, true); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, db, "SELECT EXISTS (SELECT 1 FROM responses WHERE id = 'response-1')")
}

func TestApplyRollsBackFixtureBatchOnFailure(t *testing.T) {
	db := testDatabase(t)
	if err := Apply(t.Context(), db, 0, false); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "INSERT INTO slots (id, owner_id) VALUES ('mvp-author', 'author')")
	err := Apply(t.Context(), db, 0, true)
	if err == nil || !strings.Contains(err.Error(), "fixtures/mvp.sql") {
		t.Fatalf("expected the last fixture to fail, got %v", err)
	}
	requireSQL(t, db, `SELECT NOT EXISTS (SELECT 1 FROM profiles)
		AND NOT EXISTS (SELECT 1 FROM skillswap_migrations WHERE name LIKE 'fixtures/%')
		AND EXISTS (SELECT 1 FROM slots WHERE id = 'mvp-author')`)

	execSQL(t, db, "DELETE FROM slots WHERE id = 'mvp-author'")
	if err := Apply(t.Context(), db, 0, true); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, db, "SELECT EXISTS (SELECT 1 FROM profiles WHERE id = 'author')")
}

func TestApplyBaselineAdoptsLegacySchema(t *testing.T) {
	db := testDatabase(t)
	for _, invalid := range []int{-1, 1000} {
		if err := Apply(t.Context(), db, invalid, false); err == nil || !strings.Contains(err.Error(), "baseline must be") {
			t.Fatalf("baseline %d should be rejected, got %v", invalid, err)
		}
	}
	if err := Apply(t.Context(), db, 5, false); err == nil {
		t.Fatal("expected baseline on an empty schema to fail")
	}
	requireSQL(t, db, "SELECT to_regclass('skillswap_migrations') IS NULL")
	for _, file := range []string{
		"001_agreements.sql", "002_completion.sql", "003_engagements.sql",
		"004_profiles.sql", "005_offer_version.sql", "fixtures/demo.sql",
	} {
		body, err := files.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		execSQL(t, db, string(body))
	}
	if err := Apply(t.Context(), db, 5, false); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, db, `SELECT EXISTS (SELECT 1 FROM agreements WHERE id = 'agreement-1')
		AND EXISTS (SELECT 1 FROM skillswap_migrations WHERE name = '006_response_version.sql')
		AND to_regclass('responses_offer_user_key') IS NOT NULL`)
	if err := Apply(t.Context(), db, 5, false); err == nil {
		t.Fatal("expected repeated baseline to fail")
	}
}

func TestApplyRatingsToLegacyCompletion(t *testing.T) {
	db := testDatabase(t)
	for _, name := range []string{
		"001_agreements.sql", "002_completion.sql", "003_engagements.sql",
		"004_profiles.sql", "005_offer_version.sql", "006_response_version.sql",
		"fixtures/demo.sql",
	} {
		body, err := files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		execSQL(t, db, string(body))
	}
	execSQL(t, db, `DELETE FROM reservations WHERE agreement_id = 'agreement-1';
		UPDATE agreements SET status = 'completed', revision = 2,
		result_summary = 'Legacy completion', result_rating = 5 WHERE id = 'agreement-1'`)

	if err := Apply(t.Context(), db, 6, false); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, db, `SELECT EXISTS (SELECT 1 FROM agreements WHERE id = 'agreement-1'
		AND status = 'completed' AND revision = 2 AND result_summary = 'Legacy completion' AND result_rating = 5)
		AND NOT EXISTS (SELECT 1 FROM agreement_ratings)
		AND EXISTS (SELECT 1 FROM skillswap_migrations WHERE name = '007_agreement_ratings.sql')`)
	execSQL(t, db, "INSERT INTO agreement_ratings VALUES ('agreement-1','learner','author',1)")
	if err := Apply(t.Context(), db, 0, false); err != nil {
		t.Fatal(err)
	}
	requireSQL(t, db, "SELECT count(*) = 1 FROM agreement_ratings WHERE rated_id = 'author' AND rating = 1")
}

func TestApplySerializesConcurrentRunners(t *testing.T) {
	db := testDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	lock, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLockID); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for range cap(results) {
		go func() { results <- Apply(ctx, db, 0, true) }()
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting int
		err := db.QueryRowContext(ctx, `
			SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a USING (pid)
			WHERE l.locktype = 'advisory' AND l.classid = 0 AND l.objid = $1 AND NOT l.granted
			  AND a.application_name = current_setting('application_name')
		`, migrationLockID).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting == cap(results) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("both migration runners did not wait for the advisory lock")
		case err := <-results:
			t.Fatalf("runner returned while the advisory lock was held: %v", err)
		case <-ticker.C:
		}
	}
	if err := lock.Commit(); err != nil {
		t.Fatal(err)
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	requireSQL(t, db, `SELECT (SELECT count(*) FROM skillswap_migrations WHERE name LIKE 'fixtures/%') = 4
		AND (SELECT count(*) FROM profiles) = 3`)
}
