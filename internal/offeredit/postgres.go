package offeredit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

type PostgresRepository struct{ DB *sql.DB }

const offerColumns = `id,author_id,skill_name,skill_level,format,status,description,version`

func scanOffer(row *sql.Row) (Offer, error) {
	var o Offer
	err := row.Scan(&o.ID, &o.AuthorID, &o.SkillName, &o.SkillLevel, &o.Format, &o.Status, &o.Description, &o.Version)
	return o, classify(err)
}

func classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %w", ErrRetryable, err)
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "40001", "40P01", "55P03", "57014":
			return fmt.Errorf("%w: %w", ErrRetryable, err)
		case "23514":
			if pg.ConstraintName == "offer_description_length" {
				return fmt.Errorf("%w: %w", ErrInvalidRequest, err)
			}
		}
	}
	return err
}

func (r *PostgresRepository) Get(ctx context.Context, id, actor string) (Offer, error) {
	o, err := scanOffer(r.DB.QueryRowContext(ctx, "SELECT "+offerColumns+" FROM offers WHERE id=$1", id))
	if err != nil {
		return Offer{}, err
	}
	if o.AuthorID != actor {
		return Offer{}, ErrForbidden
	}
	return o, nil
}

func (r *PostgresRepository) Update(ctx context.Context, cmd Command) (Offer, error) {
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Offer{}, classify(err)
	}
	defer tx.Rollback()
	// This is the same offer-row lock used by acceptance and status changes.
	current, err := scanOffer(tx.QueryRowContext(ctx, "SELECT "+offerColumns+" FROM offers WHERE id=$1 FOR UPDATE", cmd.ID))
	if err != nil {
		return Offer{}, err
	}
	if current.AuthorID != cmd.ActorID {
		return Offer{}, ErrForbidden
	}
	if current.Version != cmd.ExpectedVersion {
		return Offer{}, ErrVersionConflict
	}
	// The schema trigger advances version for every writer of this row.
	updated, err := scanOffer(tx.QueryRowContext(ctx, `UPDATE offers SET description=$1
WHERE id=$2 AND version=$3 RETURNING `+offerColumns, *cmd.Description, cmd.ID, cmd.ExpectedVersion))
	if errors.Is(err, ErrNotFound) {
		return Offer{}, ErrVersionConflict
	}
	if err != nil {
		return Offer{}, err
	}
	if err := tx.Commit(); err != nil {
		return Offer{}, fmt.Errorf("%w: %w", ErrCommitUnconfirmed, err)
	}
	return updated, nil
}
