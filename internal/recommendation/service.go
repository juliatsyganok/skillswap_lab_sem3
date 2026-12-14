package recommendation

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"skillswap/domain"
	"skillswap/internal/discovery"
)

var (
	ErrInvalidQuery   = errors.New("invalid recommendation query")
	ErrInvalidRanking = errors.New("invalid ranking response")
)

type Service struct {
	source Source
	ranker Ranker
	cfg    Config
}

func NewService(
	source Source,
	ranker Ranker,
	cfg Config,
) (*Service, error) {
	if source == nil || ranker == nil {
		return nil, errors.New("missing recommendation dependency")
	}

	if cfg.Window <= 0 ||
		cfg.Workers <= 0 ||
		cfg.BatchSize <= 0 {
		return nil, errors.New("invalid recommendation config")
	}

	return &Service{
		source: source,
		ranker: ranker,
		cfg:    cfg,
	}, nil
}

func (s *Service) Search(
	ctx context.Context,
	query Query,
) (Result, error) {
	if query.ActorID == "" ||
		query.Limit <= 0 ||
		query.Offset < 0 {
		return Result{}, ErrInvalidQuery
	}

	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	user, err := s.source.GetUser(ctx, query.ActorID)

	if err != nil {
		return Result{}, fmt.Errorf("get user: %w", err)
	}

	offers, err := s.source.GetCandidates(
		ctx,
		user,
		query.Skill,
		s.cfg.Window,
	)

	if err != nil {
		return Result{}, fmt.Errorf("get candidates: %w", err)
	}

	offers = append([]domain.Offer(nil), offers...)

	sort.Slice(offers, func(i, j int) bool {
		return offers[i].ID < offers[j].ID
	})

	filtered := make([]domain.Offer, 0)
	seen := make(map[string]bool)

	for _, offer := range offers {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}

		if !discovery.IsRelevant(user, offer) {
			continue
		}

		if query.Skill != "" &&
			!strings.EqualFold(offer.Skill.Name, query.Skill) {
			continue
		}

		if offer.ID == "" || seen[offer.ID] {
			continue
		}

		seen[offer.ID] = true
		filtered = append(filtered, offer)

		if len(filtered) == s.cfg.Window {
			break
		}
	}

	profiles, reputations, partial, err := loadFeatures(
		ctx,
		s.source,
		filtered,
		s.cfg,
	)

	if err != nil {
		return Result{}, err
	}

	candidates := make([]Candidate, 0, len(filtered))
	byID := make(map[string]domain.Offer)

	for _, offer := range filtered {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}

		author, ok := profiles[offer.AuthorID]

		if !ok {
			partial = true
			continue
		}

		candidate := makeCandidate(
			user,
			offer,
			author,
			reputations,
		)

		candidates = append(candidates, candidate)
		byID[offer.ID] = offer
	}

	result := Result{
		Items:   make([]domain.Offer, 0),
		Partial: partial,
	}

	if len(candidates) == 0 {
		return result, ctx.Err()
	}

	ranked, err := s.ranker.Rank(ctx, candidates)

	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}

	if err != nil {
		return Result{}, fmt.Errorf("rank candidates: %w", err)
	}

	if err := validateRanking(candidates, ranked.IDs); err != nil {
		return Result{}, err
	}

	result.Fallback = ranked.Fallback

	if query.Offset >= len(ranked.IDs) {
		return result, nil
	}

	end := query.Offset + min(
		query.Limit,
		len(ranked.IDs)-query.Offset,
	)

	for _, id := range ranked.IDs[query.Offset:end] {
		result.Items = append(result.Items, byID[id])
	}

	return result, ctx.Err()
}

func validateRanking(
	candidates []Candidate,
	ids []string,
) error {
	if len(candidates) != len(ids) {
		return ErrInvalidRanking
	}

	expected := make(map[string]bool)

	for _, candidate := range candidates {
		expected[candidate.ID] = true
	}

	for _, id := range ids {
		if !expected[id] {
			return ErrInvalidRanking
		}

		delete(expected, id)
	}

	if len(expected) != 0 {
		return ErrInvalidRanking
	}

	return nil
}
