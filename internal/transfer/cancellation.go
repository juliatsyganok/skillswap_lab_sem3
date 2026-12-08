package transfer

import (
	"context"
	"database/sql"
	"fmt"
)

type CancellationCommand struct {
	AgreementID string
	ActorID     string
}

type CancellationResult struct {
	Result
	Changed bool `json:"changed"`
}

// Cancel shares the writer protocol with Transfer and Complete: agreement,
// then current slots in ID order. Reservations are read after acquiring the
// agreement lock, so cancellation also releases slots from a preceding transfer.
func (r *PostgresRepository) Cancel(ctx context.Context, cmd CancellationCommand) (CancellationResult, error) {
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return CancellationResult{}, classify(err)
	}
	defer tx.Rollback()

	a, err := lockAgreement(ctx, tx, cmd.AgreementID, cmd.ActorID)
	if err != nil {
		return CancellationResult{}, err
	}
	if a.Status == "canceled" {
		return CancellationResult{Result: Result{
			AgreementID: a.ID, Status: a.Status, Revision: a.Revision,
		}}, nil
	}
	if a.Status != "active" {
		return CancellationResult{}, ErrInvalidTransition
	}

	slots, err := currentReservations(ctx, tx, a)
	if err != nil {
		return CancellationResult{}, err
	}
	if err := lockSlots(ctx, tx, slots[a.InitiatorID], slots[a.PartnerID]); err != nil {
		return CancellationResult{}, err
	}
	if err := releaseReservations(ctx, tx, a.ID); err != nil {
		return CancellationResult{}, err
	}
	var revision int64
	err = tx.QueryRowContext(ctx, `
UPDATE agreements SET status='canceled', revision=revision+1, updated_at=now()
WHERE id=$1 RETURNING revision`, a.ID).Scan(&revision)
	if err != nil {
		return CancellationResult{}, classify(err)
	}
	if err := tx.Commit(); err != nil {
		return CancellationResult{}, fmt.Errorf("%w: %w", ErrCommitUnconfirmed, err)
	}
	return CancellationResult{
		Result:  Result{AgreementID: a.ID, Status: "canceled", Revision: revision},
		Changed: true,
	}, nil
}
