package storage

import (
	"context"
	"database/sql"

	"skillswap/domain"
	"skillswap/internal/recommendation"
)

type PostgresRecommendationSource struct {
	db *sql.DB
}

func NewPostgresRecommendationSource(
	db *sql.DB,
) *PostgresRecommendationSource {
	return &PostgresRecommendationSource{db: db}
}

var _ recommendation.Source = (*PostgresRecommendationSource)(nil)

func (s *PostgresRecommendationSource) GetUser(
	ctx context.Context,
	id string,
) (domain.User, error) {
	return scanProfile(s.db.QueryRowContext(ctx, `
		SELECT id, offers, needs, format
		FROM profiles
		WHERE id = $1
	`, id))
}

func (s *PostgresRecommendationSource) GetCandidates(
	ctx context.Context,
	user domain.User,
	skill string,
	window int,
) ([]domain.Offer, error) {
	needs := make([]string, 0)
	offers := make([]string, 0)

	for _, item := range user.Needs {
		needs = append(needs, item.Name)
	}

	for _, item := range user.Offers {
		offers = append(offers, item.Name)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT o.id, o.author_id, o.skill_name,
		       o.skill_level, o.wants_in_return,
		       o.format, o.status, o.version
		FROM offers o
		WHERE o.status = 'active'
		  AND o.author_id <> $1
		  AND (
		      o.format = $2
		      OR o.format = 'any'
		      OR $2 = 'any'
		  )
		  AND o.skill_name = ANY($3::text[])
		  AND (
		      $4 = ''
		      OR lower(o.skill_name) = lower($4)
		  )
		  AND (
		      jsonb_array_length(o.wants_in_return) = 0
		      OR EXISTS (
		          SELECT 1
		          FROM jsonb_array_elements(o.wants_in_return) AS wanted
		          WHERE wanted->>'Name' = ANY($5::text[])
		      )
		  )
		  AND NOT EXISTS (
		      SELECT 1
		      FROM responses r
		      WHERE r.offer_id = o.id
		        AND r.user_id = $1
		        AND r.status = 'accepted' AND NOT r.agreement_canceled
		  )
		ORDER BY o.id
		LIMIT $6
	`, user.ID, user.Format, needs, skill, offers, window)

	if err != nil {
		return nil, storageError(err)
	}

	defer rows.Close()

	result := make([]domain.Offer, 0)

	for rows.Next() {
		offer, err := scanOffer(rows)

		if err != nil {
			return nil, err
		}

		result = append(result, offer)
	}

	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}

	return result, nil
}

func (s *PostgresRecommendationSource) GetProfiles(
	ctx context.Context,
	ids []string,
) (map[string]domain.User, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, offers, needs, format
		FROM profiles
		WHERE id = ANY($1::text[])
	`, ids)

	if err != nil {
		return nil, storageError(err)
	}

	defer rows.Close()

	result := make(map[string]domain.User)

	for rows.Next() {
		user, err := scanProfile(rows)

		if err != nil {
			return nil, err
		}

		result[user.ID] = user
	}

	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}

	return result, nil
}

func (s *PostgresRecommendationSource) GetReputations(
	ctx context.Context,
	ids []string,
) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ar.rated_id,
		       ROUND(AVG(ar.rating))::integer
		FROM agreement_ratings ar
		JOIN agreements a ON a.id = ar.agreement_id
		WHERE ar.rated_id = ANY($1::text[])
		  AND a.status = 'completed'
		  AND ((a.initiator_id = ar.rater_id AND a.partner_id = ar.rated_id)
		    OR (a.partner_id = ar.rater_id AND a.initiator_id = ar.rated_id))
		GROUP BY ar.rated_id
	`, ids)

	if err != nil {
		return nil, storageError(err)
	}

	defer rows.Close()

	result := make(map[string]int)

	for rows.Next() {
		var id string
		var rating int

		if err := rows.Scan(&id, &rating); err != nil {
			return nil, storageError(err)
		}

		result[id] = rating
	}

	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}

	return result, nil
}
