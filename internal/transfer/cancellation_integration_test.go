//go:build integration

package transfer

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestCancelAgreement(t *testing.T) {
	for _, actor := range []string{"author", "learner"} {
		t.Run(actor, func(t *testing.T) {
			db, dsn := completionDB(t)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			service := NewService(NewPostgresRepository(db))
			for _, tc := range []struct {
				cmd CancellationCommand
				err error
			}{
				{CancellationCommand{"agreement-1", "outsider"}, ErrForbidden},
				{CancellationCommand{"missing", actor}, ErrNotFound},
			} {
				if _, err := service.Cancel(ctx, tc.cmd); !errors.Is(err, tc.err) {
					t.Fatalf("cancel %+v: %v, want %v", tc.cmd, err, tc.err)
				}
				assertReservations(t, db, 2)
			}
			cmd := CancellationCommand{"agreement-1", actor}
			first, err := service.Cancel(ctx, cmd)
			if err != nil || !first.Changed || first.Status != "canceled" || first.Revision != 2 ||
				first.InitiatorSlotID != "" || first.PartnerSlotID != "" || first.Completion != nil {
				t.Fatalf("cancel = %+v, %v", first, err)
			}
			assertReservations(t, db, 0)
			assertOtherAgreement(t, db)
			// A new pool represents a restarted application; there is no memory copy.
			reopened, err := sql.Open("pgx", dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			service = NewService(NewPostgresRepository(reopened))
			got, err := service.GetAgreement(ctx, "agreement-1", "learner")
			if err != nil || got != first.Result {
				t.Fatalf("persisted result = %+v, %v", got, err)
			}
			again, err := service.Cancel(ctx, CancellationCommand{"agreement-1", "learner"})
			if err != nil || again.Changed || again.Result != first.Result {
				t.Fatalf("repeat = %+v, %v", again, err)
			}
			if _, err := service.Cancel(ctx, CancellationCommand{"agreement-1", "outsider"}); !errors.Is(err, ErrForbidden) {
				t.Fatalf("forbidden repeat = %v", err)
			}
			// Freed slots can be used by a different agreement, including after a retry.
			execSQL(t, db, `
INSERT INTO agreements(id,initiator_id,partner_id) VALUES('agreement-3','author','learner');
INSERT INTO reservations VALUES('slot-1','agreement-3','author'),('slot-2','agreement-3','learner');`)
			if _, err := service.Cancel(ctx, cmd); err != nil {
				t.Fatal(err)
			}
			other, err := service.GetAgreement(ctx, "agreement-3", "author")
			if err != nil || other.InitiatorSlotID != "slot-1" || other.PartnerSlotID != "slot-2" {
				t.Fatalf("reused slots after repeat = %+v, %v", other, err)
			}
		})
	}
}

func TestCancellationRollback(t *testing.T) {
	db, dsn := completionDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	// This error is raised only after DELETE has actually removed both reserves.
	execSQL(t, db, `
CREATE FUNCTION fail_cancellation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM reservations WHERE agreement_id=NEW.id) THEN
        RAISE EXCEPTION 'injected cancellation failure after deletes';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER fail_cancellation BEFORE UPDATE ON agreements
FOR EACH ROW WHEN (NEW.status='canceled') EXECUTE FUNCTION fail_cancellation();`)
	service := NewService(NewPostgresRepository(db))
	_, err := service.Cancel(ctx, CancellationCommand{"agreement-1", "author"})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "P0001" || pg.Message != "injected cancellation failure after deletes" {
		t.Fatalf("expected injected failure after DELETE, got %v", err)
	}
	observer, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	got, err := NewService(NewPostgresRepository(observer)).GetAgreement(ctx, "agreement-1", "author")
	if err != nil || got.Status != "active" || got.Revision != 1 || got.InitiatorSlotID != "slot-1" || got.PartnerSlotID != "slot-2" {
		t.Fatalf("rollback state = %+v, %v", got, err)
	}
	assertOtherAgreement(t, observer)
	execSQL(t, db, "DROP TRIGGER fail_cancellation ON agreements")
	if _, err := service.Cancel(ctx, CancellationCommand{"agreement-1", "author"}); err != nil {
		t.Fatal(err)
	}
}

func TestCancellationLockTimeout(t *testing.T) {
	db, _ := completionDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	gate, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback()
	if _, err := gate.ExecContext(ctx, "SELECT id FROM agreements WHERE id='agreement-1' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	service := NewService(NewPostgresRepository(db))
	short, stop := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stop()
	if _, err := service.Cancel(short, CancellationCommand{"agreement-1", "author"}); !errors.Is(err, ErrRetryable) {
		t.Fatalf("lock timeout = %v", err)
	}
	assertReservations(t, db, 2)
	if err := gate.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Cancel(ctx, CancellationCommand{"agreement-1", "author"}); err != nil {
		t.Fatalf("cancel after lock release = %v", err)
	}
}
