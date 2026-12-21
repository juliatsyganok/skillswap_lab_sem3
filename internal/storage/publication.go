package storage

import (
	"context"
	"database/sql"
	"errors"

	"skillswap/domain"
)

func (s *PostgresAgreementStore) Publish(ctx context.Context, o domain.Offer) (domain.Offer, bool, error) {
	row := s.db.QueryRowContext(ctx, `
 INSERT INTO offers (id,author_id,skill_name,skill_level,format)
 SELECT $1,id,$3,$4,$5 FROM profiles WHERE id=$2
 ON CONFLICT (id) DO NOTHING
 RETURNING version`, o.ID, o.AuthorID, o.Skill.Name, o.Skill.Level, o.Format)
	err := row.Scan(&o.Version)
	if err == nil {
		o.Status = domain.OfferActive
		return o, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.Offer{}, false, storageError(err)
	}
	current, err := s.GetOfferContext(ctx, o.ID)
	if err != nil {
		return domain.Offer{}, false, err
	}
	if current.AuthorID != o.AuthorID || current.Skill != o.Skill || current.Format != o.Format || len(current.WantsInReturn) > 0 {
		return domain.Offer{}, false, domain.ErrDuplicate
	}
	return current, false, nil
}

func (s *PostgresAgreementStore) Respond(ctx context.Context, c domain.ResponseCommand) (domain.Response, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Response{}, false, storageError(err)
	}
	defer tx.Rollback()

	// Serialize responses with edits and acceptance. A retry reads the original
	// response before checking slots, which may already be reserved by acceptance.
	var author string
	var status domain.OfferStatus
	var version int64
	err = tx.QueryRowContext(ctx, `SELECT author_id,status,version FROM offers WHERE id=$1 FOR UPDATE`, c.OfferID).Scan(&author, &status, &version)
	if err != nil {
		return domain.Response{}, false, storageError(err)
	}
	if author == c.UserID {
		return domain.Response{}, false, domain.ErrForbidden
	}

	resp := domain.Response{ID: c.ID, OfferID: c.OfferID, UserID: c.UserID}
	var same bool
	err = tx.QueryRowContext(ctx, `
 SELECT status, COALESCE(agreement_id, ''),
        id = $3 AND author_slot_id = $4 AND learner_slot_id = $5
        AND COALESCE(offer_version, 0) = $6
 FROM responses WHERE id=$3 AND offer_id=$1 AND user_id=$2`, c.OfferID, c.UserID, c.ID, c.AuthorSlot, c.LearnerSlot, c.OfferVersion).Scan(&resp.Status, &resp.AgreementID, &same)
	if err == nil {
		if !same {
			return domain.Response{}, false, domain.ErrDuplicate
		}
		return resp, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.Response{}, false, storageError(err)
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM responses WHERE offer_id=$1 AND user_id=$2 AND NOT agreement_canceled)`, c.OfferID, c.UserID).Scan(&exists); err != nil {
		return domain.Response{}, false, storageError(err)
	}
	if exists {
		return domain.Response{}, false, domain.ErrDuplicate
	}
	if status != domain.OfferActive || version != c.OfferVersion {
		return domain.Response{}, false, domain.ErrStaleOffer
	}
	if err = checkSlots(ctx, tx, author, c.UserID, c.AuthorSlot, c.LearnerSlot); err != nil {
		return domain.Response{}, false, err
	}
	err = tx.QueryRowContext(ctx, `
 INSERT INTO responses (id,offer_id,user_id,author_slot_id,learner_slot_id,offer_version)
 VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING RETURNING status`, c.ID, c.OfferID, c.UserID, c.AuthorSlot, c.LearnerSlot, c.OfferVersion).Scan(&resp.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Response{}, false, domain.ErrDuplicate
	}
	if err != nil {
		return domain.Response{}, false, storageError(err)
	}
	if err = tx.Commit(); err != nil {
		return domain.Response{}, false, storageError(err)
	}
	return resp, true, nil
}
