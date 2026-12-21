package transfer

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type CompletionCommand struct {
	AgreementID string `json:"-"`
	ActorID     string `json:"-"`
	Summary     string `json:"summary"`
	Rating      int    `json:"rating"`
}

type Rating struct {
	RaterID string `json:"rater_id"`
	RatedID string `json:"rated_id"`
	Rating  int    `json:"rating"`
}

type Completion struct {
	Summary string   `json:"summary"`
	Rating  int      `json:"rating"` // The original completion result, not a reputation.
	Ratings []Rating `json:"ratings"`
}

type CompletionResult struct {
	Result
	Changed bool `json:"changed"`
}

// Used in both completion and agreement reads; keep the list deterministic.
const completionRatingsSQL = `(
	SELECT COALESCE(jsonb_agg(
		jsonb_build_object('rater_id', ar.rater_id, 'rated_id', ar.rated_id, 'rating', ar.rating)
		ORDER BY ar.rater_id
	), '[]'::jsonb)
	FROM agreement_ratings ar WHERE ar.agreement_id = a.id
)`

func (r *PostgresRepository) Complete(ctx context.Context, cmd CompletionCommand) (CompletionResult, error) {
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return CompletionResult{}, classify(err)
	}
	defer tx.Rollback()

	a, err := lockAgreement(ctx, tx, cmd.AgreementID, cmd.ActorID)
	if err != nil {
		return CompletionResult{}, err
	}
	if a.Status != "active" && a.Status != "completed" {
		return CompletionResult{}, ErrInvalidTransition
	}

	// Only the first completion changes the agreement and releases its slots.
	if a.Status == "active" {
		reservations, err := currentReservations(ctx, tx, a)
		if err != nil {
			return CompletionResult{}, err
		}
		if err := lockSlots(ctx, tx, reservations[a.InitiatorID], reservations[a.PartnerID]); err != nil {
			return CompletionResult{}, err
		}
		if err := releaseReservations(ctx, tx, a.ID); err != nil {
			return CompletionResult{}, err
		}

		err = tx.QueryRowContext(ctx, `
UPDATE agreements
SET status = 'completed', revision = revision + 1, result_summary = $2, result_rating = $3, updated_at = now()
WHERE id = $1 RETURNING revision`, a.ID, cmd.Summary, cmd.Rating).Scan(&a.Revision)
		if err != nil {
			return CompletionResult{}, classify(err)
		}
		a.Status = "completed"
	}

	// The recipient is always the other participant, not a client-supplied ID.
	ratedID := a.InitiatorID
	if cmd.ActorID == a.InitiatorID {
		ratedID = a.PartnerID
	}

	result, err := tx.ExecContext(ctx, `
INSERT INTO agreement_ratings (agreement_id, rater_id, rated_id, rating)
VALUES ($1, $2, $3, $4)
ON CONFLICT (agreement_id, rater_id) DO NOTHING`, a.ID, cmd.ActorID, ratedID, cmd.Rating)
	if err != nil {
		return CompletionResult{}, classify(err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return CompletionResult{}, classify(err)
	}
	if inserted == 0 {
		var savedRating int
		err := tx.QueryRowContext(ctx, `
SELECT rating FROM agreement_ratings
WHERE agreement_id = $1 AND rater_id = $2`, a.ID, cmd.ActorID).Scan(&savedRating)
		if err != nil {
			return CompletionResult{}, classify(err)
		}
		if savedRating != cmd.Rating {
			return CompletionResult{}, ErrRatingConflict
		}
	}

	var saved Completion
	var ratingsJSON []byte
	err = tx.QueryRowContext(ctx, `
SELECT a.result_summary, a.result_rating, `+completionRatingsSQL+`
FROM agreements a WHERE a.id = $1`, a.ID).Scan(&saved.Summary, &saved.Rating, &ratingsJSON)
	if err != nil {
		return CompletionResult{}, classify(err)
	}
	if err := json.Unmarshal(ratingsJSON, &saved.Ratings); err != nil {
		return CompletionResult{}, err
	}

	// The initial completion and its rating commit together. The second rating
	// uses the same agreement lock but does not touch reservations or revision.
	if err := tx.Commit(); err != nil {
		return CompletionResult{}, fmt.Errorf("%w: %w", ErrCommitUnconfirmed, err)
	}
	return CompletionResult{
		Result: Result{
			AgreementID: a.ID, Status: a.Status, Revision: a.Revision,
			Completion: &saved,
		},
		Changed: inserted == 1,
	}, nil
}
