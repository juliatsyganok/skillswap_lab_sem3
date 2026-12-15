package recommendation

import (
	"context"
	"sort"
)

type LocalRanker struct{}

func (LocalRanker) Rank(
	ctx context.Context,
	candidates []Candidate,
) (RankResult, error) {
	if err := ctx.Err(); err != nil {
		return RankResult{}, err
	}

	items := append([]Candidate(nil), candidates...)

	sort.Slice(items, func(i, j int) bool {
		first := candidateScore(items[i])
		second := candidateScore(items[j])

		if first == second {
			return items[i].ID < items[j].ID
		}

		return first > second
	})

	ids := make([]string, 0, len(items))

	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return RankResult{}, err
		}

		ids = append(ids, item.ID)
	}

	return RankResult{
		IDs:      ids,
		Fallback: true,
	}, nil
}

func candidateScore(candidate Candidate) int {
	score := candidate.SkillLevel*10 +
		candidate.MutualSkills*5

	if candidate.ExactFormat {
		score += 3
	}

	if candidate.Reputation != nil {
		score += *candidate.Reputation
	}

	return score
}
