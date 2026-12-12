package storage

import (
	"context"
	"errors"
	"sort"
	"strings"

	"skillswap/domain"
	"skillswap/internal/recommendation"
)

type RecommendationProfiles interface {
	Get(string) (domain.User, error)
}

type RecommendationDiscovery interface {
	FindRelevant(domain.User) ([]domain.Offer, error)
}

type MemoryRecommendationSource struct {
	profiles  RecommendationProfiles
	discovery RecommendationDiscovery
}

func NewMemoryRecommendationSource(
	profiles RecommendationProfiles,
	discovery RecommendationDiscovery,
) *MemoryRecommendationSource {
	return &MemoryRecommendationSource{
		profiles:  profiles,
		discovery: discovery,
	}
}

var _ recommendation.Source = (*MemoryRecommendationSource)(nil)

func (s *MemoryRecommendationSource) GetUser(
	ctx context.Context,
	id string,
) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}

	user, err := s.profiles.Get(id)

	if err != nil {
		return domain.User{}, err
	}

	return user, ctx.Err()
}

func (s *MemoryRecommendationSource) GetCandidates(
	ctx context.Context,
	user domain.User,
	skill string,
	window int,
) ([]domain.Offer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	offers, err := s.discovery.FindRelevant(user)

	if err != nil {
		return nil, err
	}

	offers = append([]domain.Offer(nil), offers...)

	sort.Slice(offers, func(i, j int) bool {
		return offers[i].ID < offers[j].ID
	})

	result := make([]domain.Offer, 0)

	for _, offer := range offers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if skill != "" &&
			!strings.EqualFold(skill, offer.Skill.Name) {
			continue
		}

		result = append(result, offer)

		if len(result) == window {
			break
		}
	}

	return result, ctx.Err()
}

func (s *MemoryRecommendationSource) GetProfiles(
	ctx context.Context,
	ids []string,
) (map[string]domain.User, error) {
	result := make(map[string]domain.User)

	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		user, err := s.profiles.Get(id)

		if errors.Is(err, domain.ErrNotFound) {
			continue
		}

		if err != nil {
			return nil, err
		}

		result[id] = user
	}

	return result, ctx.Err()
}

func (s *MemoryRecommendationSource) GetReputations(
	ctx context.Context,
	ids []string,
) (map[string]int, error) {
	return make(map[string]int), ctx.Err()
}
