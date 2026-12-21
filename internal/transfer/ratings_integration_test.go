//go:build integration

package transfer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestRatingSchema(t *testing.T) {
	db, _ := completionDB(t)
	ctx := t.Context()
	reject := func(query, code string) {
		t.Helper()
		_, err := db.ExecContext(ctx, query)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != code {
			t.Fatalf("%s: got %v, want %s", query, err, code)
		}
	}
	reject("INSERT INTO agreement_ratings VALUES ('agreement-1','author','learner',5)", "23514")
	service := NewService(NewPostgresRepository(db))
	if _, err := service.Complete(ctx, demoCompletion()); err != nil {
		t.Fatal(err)
	}
	reject("INSERT INTO agreement_ratings VALUES ('agreement-1','learner','learner',5)", "23514")
	reject("INSERT INTO agreement_ratings VALUES ('agreement-1','learner','mentor',5)", "23514")
	reject("INSERT INTO agreement_ratings VALUES ('agreement-1','learner','author',6)", "23514")
	reject("INSERT INTO agreement_ratings VALUES ('agreement-1','author','learner',5)", "23505")
}

func TestCompletionRatingRollback(t *testing.T) {
	db, _ := completionDB(t)
	ctx := t.Context()
	// The rating insert fails after status update and reservation deletion.
	execSQL(t, db, `ALTER TABLE agreement_ratings ADD CONSTRAINT test_rating_failure CHECK (rating <> 5)`)
	service := NewService(NewPostgresRepository(db))
	if _, err := service.Complete(ctx, demoCompletion()); err == nil {
		t.Fatal("expected rating insert to fail")
	}
	state, err := service.GetAgreement(ctx, "agreement-1", "author")
	if err != nil || state.Status != "active" || state.Revision != 1 || state.Completion != nil {
		t.Fatalf("state after rollback = %+v, %v", state, err)
	}
	assertReservations(t, db, 2)
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM agreement_ratings").Scan(&count); err != nil || count != 0 {
		t.Fatalf("ratings after rollback = %d, %v", count, err)
	}
	execSQL(t, db, "ALTER TABLE agreement_ratings DROP CONSTRAINT test_rating_failure")
	if _, err := service.Complete(ctx, demoCompletion()); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentCompletionRatings(t *testing.T) {
	db, _ := completionDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	service := NewService(NewPostgresRepository(db))
	author := demoCompletion()
	learner := author
	learner.ActorID, learner.Rating = "learner", 1

	type outcome struct {
		changed bool
		err     error
	}
	start := make(chan struct{})
	done := make(chan outcome, 3)
	for _, cmd := range []CompletionCommand{author, author, learner} {
		go func(command CompletionCommand) {
			<-start
			result, err := service.Complete(ctx, command)
			done <- outcome{result.Changed, err}
		}(cmd)
	}
	close(start)
	changed := 0
	for range 3 {
		result := <-done
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.changed {
			changed++
		}
	}
	state, err := service.GetAgreement(ctx, "agreement-1", "author")
	if err != nil || changed != 2 || state.Status != "completed" || state.Revision != 2 ||
		state.Completion == nil || len(state.Completion.Ratings) != 2 {
		t.Fatalf("state = %+v, changed=%d, error=%v", state, changed, err)
	}
	for i, want := range []Rating{
		{RaterID: "author", RatedID: "learner", Rating: 5},
		{RaterID: "learner", RatedID: "author", Rating: 1},
	} {
		if state.Completion.Ratings[i] != want {
			t.Fatalf("ratings = %v", state.Completion.Ratings)
		}
	}
	assertReservations(t, db, 0)
}
