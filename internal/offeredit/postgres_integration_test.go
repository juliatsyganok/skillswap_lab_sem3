//go:build integration

package offeredit_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"skillswap/domain"
	"skillswap/internal/agreement"
	"skillswap/internal/httpapi"
	"skillswap/internal/httpapp"
	"skillswap/internal/offeredit"
	"skillswap/internal/storage"
	"skillswap/internal/transfer"
)

func editDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dsn := os.Getenv("SKILLSWAP_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set SKILLSWAP_TEST_DATABASE_URL to a PostgreSQL test database")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var schema string
	if err := admin.QueryRowContext(ctx, "SELECT 'offeredit_' || replace(gen_random_uuid()::text,'-','')").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	dsn = u.String()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { db.Close() })
	for _, name := range []string{"001_agreements.sql", "002_completion.sql", "003_engagements.sql", "004_profiles.sql", "005_offer_version.sql", "006_response_version.sql", "007_agreement_ratings.sql", "008_response_reuse.sql", "fixtures/demo.sql", "fixtures/engagements.sql", "fixtures/profiles.sql"} {
		body, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	return db, dsn
}

func command(version int64, description string) offeredit.Command {
	return offeredit.Command{ID: "offer-1", ActorID: "author", ExpectedVersion: version, Description: &description}
}

func TestEditOfferPersistenceAndPermissions(t *testing.T) {
	db, dsn := editDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	svc := offeredit.NewService(&offeredit.PostgresRepository{DB: db})
	initial, err := svc.Get(ctx, "offer-1", "author")
	if err != nil || initial.Version != 1 || initial.Description != "" {
		t.Fatalf("initial: %+v %v", initial, err)
	}
	for _, tc := range []struct {
		id, actor string
		want      error
	}{{"missing", "author", offeredit.ErrNotFound}, {"offer-1", "learner", offeredit.ErrForbidden}} {
		if _, err := svc.Get(ctx, tc.id, tc.actor); !errors.Is(err, tc.want) {
			t.Fatalf("GET: %v, want %v", err, tc.want)
		}
		cmd := command(1, "forbidden")
		cmd.ID, cmd.ActorID = tc.id, tc.actor
		if _, err := svc.Update(ctx, cmd); !errors.Is(err, tc.want) {
			t.Fatalf("PUT: %v, want %v", err, tc.want)
		}
	}
	first, err := svc.Update(ctx, command(1, "Обучение Go по выходным"))
	if err != nil || first.Version != 2 || first.Description != "Обучение Go по выходным" {
		t.Fatalf("save: %+v %v", first, err)
	}
	if _, err := svc.Update(ctx, command(1, "stale")); !errors.Is(err, offeredit.ErrVersionConflict) {
		t.Fatalf("stale: %v", err)
	}
	// Permissions are checked before the stale version, including on retries.
	foreign := command(1, "stale foreign edit")
	foreign.ActorID = "learner"
	if _, err := svc.Update(ctx, foreign); !errors.Is(err, offeredit.ErrForbidden) {
		t.Fatalf("foreign stale: %v", err)
	}
	reopened, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	svc = offeredit.NewService(&offeredit.PostgresRepository{DB: reopened})
	got, err := svc.Get(ctx, "offer-1", "author")
	if err != nil || got != first {
		t.Fatalf("persisted: %+v %v", got, err)
	}
	// Empty text explicitly clears the description; a successful save advances version.
	cleared, err := svc.Update(ctx, command(2, ""))
	if err != nil || cleared.Version != 3 || cleared.Description != "" {
		t.Fatalf("clear: %+v %v", cleared, err)
	}
}

func TestTwoEditsFromSameVersion(t *testing.T) {
	db, dsn := editDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	other, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	sqlExec(t, db, `CREATE FUNCTION block_offer_edit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN PERFORM pg_advisory_xact_lock(405005); RETURN NEW; END $$;
CREATE TRIGGER block_offer_edit BEFORE UPDATE ON offers FOR EACH ROW EXECUTE FUNCTION block_offer_edit();`)
	gate, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback()
	var gatePID int
	if err := gate.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&gatePID); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.ExecContext(ctx, "SELECT pg_advisory_xact_lock(405005)"); err != nil {
		t.Fatal(err)
	}
	type result struct {
		offer offeredit.Offer
		err   error
	}
	run := func(pool *sql.DB, text string) <-chan result {
		done := make(chan result, 1)
		go func() {
			defer close(done)
			o, err := offeredit.NewService(&offeredit.PostgresRepository{DB: pool}).Update(ctx, command(1, text))
			done <- result{o, err}
		}()
		t.Cleanup(func() { cancel(); <-done })
		return done
	}
	first := run(db, "first saved text")
	firstPID := waitBlocked(t, ctx, db, gatePID)
	second := run(other, "stale overwrite")
	waitBlocked(t, ctx, db, firstPID)
	if err := gate.Commit(); err != nil {
		t.Fatal(err)
	}
	winner, loser := <-first, <-second
	if winner.err != nil || winner.offer.Version != 2 || !errors.Is(loser.err, offeredit.ErrVersionConflict) {
		t.Fatalf("first=%+v second=%+v", winner, loser)
	}
	got, err := offeredit.NewService(&offeredit.PostgresRepository{DB: other}).Get(ctx, "offer-1", "author")
	if err != nil || got != winner.offer {
		t.Fatalf("first edit lost: %+v %v", got, err)
	}
}

func TestEditOfferRollbackAndTimeout(t *testing.T) {
	db, dsn := editDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	svc := offeredit.NewService(&offeredit.PostgresRepository{DB: db})
	sqlExec(t, db, `CREATE FUNCTION fail_offer_edit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN IF NEW.description='fail' AND NEW.version=OLD.version+1 THEN RAISE EXCEPTION 'injected offer save failure'; END IF; RETURN NEW; END $$;
CREATE TRIGGER fail_offer_edit AFTER UPDATE ON offers FOR EACH ROW EXECUTE FUNCTION fail_offer_edit();`)
	_, err := svc.Update(ctx, command(1, "fail"))
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "P0001" {
		t.Fatalf("injected failure: %v", err)
	}
	observer, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	got, err := offeredit.NewService(&offeredit.PostgresRepository{DB: observer}).Get(ctx, "offer-1", "author")
	if err != nil || got.Version != 1 || got.Description != "" {
		t.Fatalf("rollback: %+v %v", got, err)
	}
	gate, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback()
	if _, err := gate.ExecContext(ctx, "SELECT id FROM offers WHERE id='offer-1' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	short, stop := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stop()
	if _, err := svc.Update(short, command(1, "timed out")); !errors.Is(err, offeredit.ErrRetryable) {
		t.Fatalf("timeout: %v", err)
	}
	if err := gate.Rollback(); err != nil {
		t.Fatal(err)
	}
	updated, err := svc.Update(ctx, command(1, "after release"))
	if err != nil || updated.Version != 2 {
		t.Fatalf("retry after unlock: %+v %v", updated, err)
	}
}

func TestOfferEditSharesLegacyWriterProtocol(t *testing.T) {
	db, _ := editDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	store := storage.NewPostgresAgreementStore(db)
	legacy := agreement.NewService(store)
	if _, changed, err := legacy.AcceptContext(ctx, "author", "response-1"); err != nil || !changed {
		t.Fatalf("accept: %v %v", changed, err)
	}
	agreements := transfer.NewService(transfer.NewPostgresRepository(db))
	before, err := agreements.GetAgreement(ctx, "agreement-response-1", "author")
	if err != nil {
		t.Fatal(err)
	}
	svc := offeredit.NewService(&offeredit.PostgresRepository{DB: db})
	if _, err := svc.Update(ctx, command(1, "new description for future readers")); err != nil {
		t.Fatal(err)
	}
	after, err := agreements.GetAgreement(ctx, "agreement-response-1", "author")
	if err != nil || after != before {
		t.Fatalf("agreement changed: before=%+v after=%+v err=%v", before, after, err)
	}
	if _, err := legacy.SetOfferStatus("author", "offer-1", domain.OfferPaused); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, command(2, "outdated after status change")); !errors.Is(err, offeredit.ErrVersionConflict) {
		t.Fatalf("legacy writer bypassed version: %v", err)
	}
	got, err := svc.Get(ctx, "offer-1", "author")
	if err != nil || got.Version != 3 || got.Status != "paused" {
		t.Fatalf("legacy status: %+v %v", got, err)
	}
}

func TestOfferVersionConstraints(t *testing.T) {
	db, _ := editDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, tc := range []struct{ query, constraint string }{
		{`INSERT INTO offers(id,author_id,skill_name,format,version) VALUES('invalid','author','go','online',0)`, "offer_version_positive"},
		{`UPDATE offers SET description=repeat('x',2001) WHERE id='offer-1'`, "offer_description_length"},
	} {
		_, err := db.ExecContext(ctx, tc.query)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" || pg.ConstraintName != tc.constraint {
			t.Fatalf("constraint %s: %v", tc.constraint, err)
		}
	}
}

func TestOfferEditHTTPPostgres(t *testing.T) {
	db, _ := editDB(t)
	cfg, err := httpapp.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	server, err := httpapp.NewServer(cfg, logger, func(mux *http.ServeMux, _ httpapp.Dependencies) {
		(&httpapi.OfferEditHandler{
			Service: offeredit.NewService(&offeredit.PostgresRepository{DB: db}),
			Actor:   func(ctx context.Context) (string, bool) { id := httpapp.ActorID(ctx); return id, id != "" },
		}).Register(mux)
	}, httpapp.Stores{Agreements: storage.NewPostgresAgreementStore(db), Profiles: storage.NewPostgresProfileStore(db)})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, actor, id, body string
		status                  int
		code                    string
		version                 int64
	}{
		{"GET", "author", "offer-1", "", 200, "", 1},
		{"PUT", "", "offer-1", `{"expected_version":1,"description":"first"}`, 400, "invalid_demo_user", 0},
		{"PUT", "learner", "offer-1", `{"expected_version":1,"description":"first"}`, 403, "forbidden", 0},
		{"PUT", "author", "missing", `{"expected_version":1,"description":"first"}`, 404, "not_found", 0},
		{"PUT", "author", "offer-1", `{"expected_version":1,"description":"first"}`, 200, "", 2},
		{"PUT", "author", "offer-1", `{"expected_version":1,"description":"second"}`, 409, "version_conflict", 0},
		{"GET", "author", "offer-1", "", 200, "", 2},
	} {
		req := httptest.NewRequest(tc.method, "/v1/offers/"+tc.id, strings.NewReader(tc.body))
		req.Header.Set("X-Demo-User", tc.actor)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.Handler.ServeHTTP(rec, req)
		if rec.Code != tc.status || rec.Header().Get("X-Request-ID") == "" {
			t.Fatalf("HTTP %s: %d %s", tc.method, rec.Code, rec.Body)
		}
		if tc.code != "" {
			var body struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Code != tc.code {
				t.Fatalf("error %s, %v", rec.Body, err)
			}
		} else {
			var body offeredit.Offer
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Version != tc.version || (body.Version == 2 && body.Description != "first") {
				t.Fatalf("offer %s, %v", rec.Body, err)
			}
		}
	}
}

func sqlExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, query); err != nil {
		t.Fatal(err)
	}
}

func waitBlocked(t *testing.T, ctx context.Context, db *sql.DB, blocker int) int {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		var pid int
		err := db.QueryRowContext(ctx, `SELECT pid FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)) LIMIT 1`, blocker).Scan(&pid)
		if err == nil {
			return pid
		}
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal(fmt.Errorf("no blocked backend: %w", ctx.Err()))
		case <-tick.C:
		}
	}
}
