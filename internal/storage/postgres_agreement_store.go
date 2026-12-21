package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"skillswap/domain"
)

type PostgresAgreementStore struct {
	db *sql.DB
}

func NewPostgresAgreementStore(db *sql.DB) *PostgresAgreementStore {
	return &PostgresAgreementStore{db: db}
}

type scanner interface {
	Scan(dest ...any) error
}

func storageError(err error) error {
	if errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return fmt.Errorf("%w: %w", domain.ErrStorageUnavailable, err)
}

func scanOffer(row scanner) (domain.Offer, error) {
	var offer domain.Offer
	var wants []byte

	err := row.Scan(
		&offer.ID,
		&offer.AuthorID,
		&offer.Skill.Name,
		&offer.Skill.Level,
		&wants,
		&offer.Format,
		&offer.Status,
		&offer.Version,
	)

	if err != nil {
		return domain.Offer{}, storageError(err)
	}

	if err := json.Unmarshal(wants, &offer.WantsInReturn); err != nil {
		return domain.Offer{}, storageError(err)
	}

	return offer, nil
}

func scanResponse(row scanner) (domain.Response, error) {
	var resp domain.Response

	err := row.Scan(
		&resp.ID,
		&resp.OfferID,
		&resp.UserID,
		&resp.Status,
		&resp.AgreementID,
	)

	if err != nil {
		return domain.Response{}, storageError(err)
	}

	return resp, nil
}

func (s *PostgresAgreementStore) GetOffer(id string) (domain.Offer, error) {
	return s.GetOfferContext(context.Background(), id)
}

func (s *PostgresAgreementStore) GetOfferContext(ctx context.Context, id string) (domain.Offer, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, author_id, skill_name, skill_level,
		       wants_in_return, format, status, version
		FROM offers
		WHERE id = $1
	`, id)

	return scanOffer(row)
}

func (s *PostgresAgreementStore) GetResponse(id string) (domain.Response, error) {
	return s.GetResponseContext(context.Background(), id)
}

func (s *PostgresAgreementStore) GetResponseContext(ctx context.Context, id string) (domain.Response, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, offer_id, user_id, status, COALESCE(agreement_id,'')
		FROM responses
		WHERE id = $1
	`, id)

	return scanResponse(row)
}

func (s *PostgresAgreementStore) GetOffers() ([]domain.Offer, error) {
	return s.GetOffersContext(context.Background())
}

func (s *PostgresAgreementStore) GetOffersContext(ctx context.Context) ([]domain.Offer, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, author_id, skill_name, skill_level,
		       wants_in_return, format, status, version
		FROM offers
		ORDER BY id
	`)

	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()

	offers := make([]domain.Offer, 0)

	for rows.Next() {
		offer, err := scanOffer(rows)
		if err != nil {
			return nil, err
		}
		offers = append(offers, offer)
	}

	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}

	return offers, nil
}

func (s *PostgresAgreementStore) ListResponses() ([]domain.Response, error) {
	return s.ListResponsesContext(context.Background())
}

func (s *PostgresAgreementStore) ListResponsesContext(ctx context.Context) ([]domain.Response, error) {
	return s.readResponses(ctx, `
		SELECT id, offer_id, user_id, status, COALESCE(agreement_id,'')
		FROM responses
 WHERE NOT agreement_canceled
		ORDER BY id
	`)
}

func (s *PostgresAgreementStore) GetResponsesByUser(userID string) ([]domain.Response, error) {
	return s.GetResponsesByUserContext(context.Background(), userID)
}

func (s *PostgresAgreementStore) GetResponsesByUserContext(ctx context.Context, userID string) ([]domain.Response, error) {
	return s.readResponses(ctx, `
		SELECT id, offer_id, user_id, status, COALESCE(agreement_id,'')
		FROM responses
		WHERE user_id = $1 AND NOT agreement_canceled
		ORDER BY id
	`, userID)
}

func (s *PostgresAgreementStore) readResponses(
	ctx context.Context,
	query string,
	args ...any,
) ([]domain.Response, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)

	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()

	responses := make([]domain.Response, 0)

	for rows.Next() {
		resp, err := scanResponse(rows)
		if err != nil {
			return nil, err
		}
		responses = append(responses, resp)
	}

	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}

	return responses, nil
}

func (s *PostgresAgreementStore) UpdateResponse(
	ctx context.Context,
	id string,
	decide func(domain.Offer, domain.Response) (domain.ResponseStatus, error),
) (domain.Response, bool, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelReadCommitted,
	})

	if err != nil {
		return domain.Response{}, false, storageError(err)
	}
	defer tx.Rollback()

	var resp domain.Response
	var authorSlot, learnerSlot string
	var version sql.NullInt64

	err = tx.QueryRowContext(ctx, `
		SELECT id, offer_id, user_id, status, COALESCE(agreement_id,''),
		       author_slot_id, learner_slot_id, offer_version
		FROM responses
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(
		&resp.ID,
		&resp.OfferID,
		&resp.UserID,
		&resp.Status,
		&resp.AgreementID,
		&authorSlot,
		&learnerSlot,
		&version,
	)

	if err != nil {
		return domain.Response{}, false, storageError(err)
	}

	offer, err := scanOffer(tx.QueryRowContext(ctx, `
		SELECT id, author_id, skill_name, skill_level,
		       wants_in_return, format, status, version
		FROM offers
		WHERE id = $1
		FOR UPDATE
	`, resp.OfferID))

	if err != nil {
		return domain.Response{}, false, err
	}

	next, err := decide(offer, resp)

	if err != nil {
		return domain.Response{}, false, err
	}

	if err := ctx.Err(); err != nil {
		return domain.Response{}, false, err
	}

	if next == resp.Status {
		return resp, false, nil
	}

	if resp.Status == domain.ResponseAccepted {
		return domain.Response{}, false, domain.ErrInvalidTransition
	}

	if next == domain.ResponseAccepted {
		if version.Valid && version.Int64 != offer.Version {
			return domain.Response{}, false, domain.ErrInvalidTransition
		}
		resp.AgreementID = "agreement-" + resp.ID
		err = createAgreement(
			ctx,
			tx,
			offer,
			resp,
			authorSlot,
			learnerSlot,
		)
		if err != nil {
			return domain.Response{}, false, err
		}
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE responses
			SET status = $1
			WHERE id = $2
		`, next, resp.ID)

		if err != nil {
			return domain.Response{}, false, storageError(err)
		}
	}

	if err := ctx.Err(); err != nil {
		return domain.Response{}, false, err
	}

	if err := tx.Commit(); err != nil {
		return domain.Response{}, false, storageError(err)
	}

	resp.Status = next

	return resp, true, nil
}

func createAgreement(
	ctx context.Context,
	tx *sql.Tx,
	offer domain.Offer,
	resp domain.Response,
	authorSlot string,
	learnerSlot string,
) error {
	if offer.AuthorID == resp.UserID || authorSlot == learnerSlot {
		return domain.ErrInvalidTransition
	}

	if err := checkSlots(ctx, tx, offer.AuthorID, resp.UserID, authorSlot, learnerSlot); err != nil {
		return err
	}
	agreementID := resp.AgreementID
	err := tx.QueryRowContext(ctx, `
        INSERT INTO agreements
            (id, initiator_id, partner_id, status, revision)
        VALUES ($1, $2, $3, 'active', 1)
         ON CONFLICT (id) DO NOTHING
        RETURNING id
    `, agreementID, offer.AuthorID, resp.UserID).Scan(&agreementID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrInvalidTransition
	}

	if err != nil {
		return storageError(err)
	}
	_, err = tx.ExecContext(ctx, `
        INSERT INTO reservations (slot_id, agreement_id, participant_id)
        VALUES ($1, $3, $4), ($2, $3, $5)
    `, authorSlot, learnerSlot, agreementID, offer.AuthorID, resp.UserID)
	if err != nil {
		return storageError(err)
	}
	_, err = tx.ExecContext(ctx, `
        UPDATE responses SET status = 'accepted', agreement_id = $1 WHERE id = $2
    `, agreementID, resp.ID)
	if err != nil {
		return storageError(err)
	}
	return nil
}

func checkSlots(ctx context.Context, tx *sql.Tx, author, learner, authorSlot, learnerSlot string) error {
	first, second := authorSlot, learnerSlot

	if first > second {
		first, second = second, first
	}

	owners := make(map[string]string)

	for _, slot := range []string{first, second} {
		var owner string

		err := tx.QueryRowContext(ctx, `
			SELECT owner_id
			FROM slots
			WHERE id = $1
			FOR UPDATE
		`, slot).Scan(&owner)

		if err != nil {
			return storageError(err)
		}

		owners[slot] = owner
	}

	if owners[authorSlot] != author ||
		owners[learnerSlot] != learner {
		return domain.ErrInvalidTransition
	}

	var occupied bool

	err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM reservations
			WHERE slot_id IN ($1, $2)
		)
	`, authorSlot, learnerSlot).Scan(&occupied)

	if err != nil {
		return storageError(err)
	}

	if occupied {
		return domain.ErrInvalidTransition
	}

	return nil
}

func (s *PostgresAgreementStore) UpdateOffer(
	id string,
	decide func(domain.Offer) (domain.OfferStatus, error),
) (domain.Offer, error) {
	ctx := context.Background()

	tx, err := s.db.BeginTx(ctx, nil)

	if err != nil {
		return domain.Offer{}, storageError(err)
	}
	defer tx.Rollback()

	offer, err := scanOffer(tx.QueryRowContext(ctx, `
		SELECT id, author_id, skill_name, skill_level,
		       wants_in_return, format, status, version
		FROM offers
		WHERE id = $1
		FOR UPDATE
	`, id))

	if err != nil {
		return domain.Offer{}, err
	}

	next, err := decide(offer)

	if err != nil {
		return domain.Offer{}, err
	}

	if next == offer.Status {
		return offer, nil
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE offers
		SET status = $1
		WHERE id = $2
	`, next, id)

	if err != nil {
		return domain.Offer{}, storageError(err)
	}

	if err := tx.Commit(); err != nil {
		return domain.Offer{}, storageError(err)
	}

	offer.Version++
	offer.Status = next

	return offer, nil
}
