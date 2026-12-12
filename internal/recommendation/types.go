package recommendation

import (
	"context"

	"skillswap/domain"
)

type Candidate struct {
	ID           string `json:"id"`
	SkillLevel   int    `json:"skill_level"`
	MutualSkills int    `json:"mutual_skills"`
	ExactFormat  bool   `json:"exact_format"`
	Reputation   *int   `json:"reputation"`
}

type RankResult struct {
	IDs      []string
	Fallback bool
}

type Ranker interface {
	Rank(ctx context.Context, candidates []Candidate) (RankResult, error)
}

type Source interface {
	GetUser(ctx context.Context, id string) (domain.User, error)

	GetCandidates(
		ctx context.Context,
		user domain.User,
		skill string,
		window int,
	) ([]domain.Offer, error)

	GetProfiles(
		ctx context.Context,
		ids []string,
	) (map[string]domain.User, error)

	GetReputations(
		ctx context.Context,
		ids []string,
	) (map[string]int, error)
}

type Query struct {
	ActorID string
	Skill   string
	Limit   int
	Offset  int
}

type Result struct {
	Items    []domain.Offer
	Partial  bool
	Fallback bool
}

type Config struct {
	Window    int
	Workers   int
	BatchSize int
}
