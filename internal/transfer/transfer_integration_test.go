//go:build integration

package transfer

import (
	"context"
	"database/sql"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"testing"
	"time"
)

func TestTransferSharedSlot(t *testing.T) {
	db, dsn := completionDB(t)
	execSQL(t, db, `INSERT INTO slots VALUES ('slot-7','mentor'); INSERT INTO transfer_proposals(id,agreement_id,base_revision,initiator_slot_id,partner_slot_id,initiator_approved,partner_approved) VALUES ('proposal-2','agreement-2',1,'slot-3','slot-7',true,true)`)
	other, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	gate, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback()
	if _, err = gate.ExecContext(ctx, "SELECT id FROM slots WHERE id='slot-3' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	// A transfer must wait for the slot lock, even though no reservation exists.
	short, stop := context.WithTimeout(ctx, 250*time.Millisecond)
	_, err = NewService(NewPostgresRepository(other)).Transfer(short, Command{ActorID: "author", AgreementID: "agreement-1", CommandID: "c1", ProposalID: "proposal-1", ExpectedRevision: 1})
	stop()
	if !errors.Is(err, ErrRetryable) {
		t.Fatalf("slot lock must block transfer: %v", err)
	}
	if err = gate.Rollback(); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, c := range []Command{{ActorID: "author", AgreementID: "agreement-1", CommandID: "c1", ProposalID: "proposal-1", ExpectedRevision: 1}, {ActorID: "author", AgreementID: "agreement-2", CommandID: "c2", ProposalID: "proposal-2", ExpectedRevision: 1}} {
		pool := db
		if i == 1 {
			pool = other
		}
		go func() { <-start; _, e := NewService(NewPostgresRepository(pool)).Transfer(ctx, c); results <- e }()
	}
	close(start)
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, ErrSlotOccupied)) || (b == nil && errors.Is(a, ErrSlotOccupied))) {
		t.Fatalf("results: %v / %v", a, b)
	}
	for _, id := range []string{"agreement-1", "agreement-2"} {
		r, e := NewService(NewPostgresRepository(other)).GetAgreement(ctx, id, "author")
		if e != nil {
			t.Fatal(e)
		}
		if r.Revision == 1 {
			if id == "agreement-1" && (r.InitiatorSlotID != "slot-1" || r.PartnerSlotID != "slot-2") || id == "agreement-2" && (r.InitiatorSlotID != "slot-5" || r.PartnerSlotID != "slot-6") {
				t.Fatalf("loser lost reservations: %+v", r)
			}
		} else if r.Revision != 2 || r.InitiatorSlotID != "slot-3" {
			t.Fatalf("winner: %+v", r)
		}
	}
	var n int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM transfer_commands").Scan(&n); err != nil || n != 1 {
		t.Fatalf("commands=%d: %v", n, err)
	}
}

func TestTransferRollbackAfterDelete(t *testing.T) {
	db, dsn := completionDB(t)
	execSQL(t, db, `CREATE FUNCTION fail_transfer() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.slot_id='slot-3' AND NOT EXISTS(SELECT 1 FROM reservations WHERE agreement_id=NEW.agreement_id) THEN RAISE EXCEPTION 'injected transfer failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_transfer BEFORE INSERT ON reservations FOR EACH ROW EXECUTE FUNCTION fail_transfer()`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := Command{ActorID: "author", AgreementID: "agreement-1", CommandID: "c1", ProposalID: "proposal-1", ExpectedRevision: 1}
	_, err := NewService(NewPostgresRepository(db)).Transfer(ctx, c)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Message != "injected transfer failure" {
		t.Fatalf("expected injected failure: %v", err)
	}
	observer, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	r, err := NewService(NewPostgresRepository(observer)).GetAgreement(ctx, c.AgreementID, c.ActorID)
	if err != nil || r.Revision != 1 || r.InitiatorSlotID != "slot-1" || r.PartnerSlotID != "slot-2" {
		t.Fatalf("rollback: %+v %v", r, err)
	}
	var pending bool
	if err = observer.QueryRowContext(ctx, "SELECT status='pending' AND NOT EXISTS(SELECT 1 FROM transfer_commands) FROM transfer_proposals WHERE id='proposal-1'").Scan(&pending); err != nil || !pending {
		t.Fatalf("proposal/command: %v %v", pending, err)
	}
	execSQL(t, db, "DROP TRIGGER fail_transfer ON reservations")
	if _, err = NewService(NewPostgresRepository(db)).Transfer(ctx, c); err != nil {
		t.Fatal(err)
	}
}
