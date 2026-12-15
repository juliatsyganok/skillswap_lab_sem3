package recommendation

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"

	"skillswap/domain"
)

type batchResult struct {
	profiles      map[string]domain.User
	reputations   map[string]int
	profileErr    error
	reputationErr error
}

func loadFeatures(
	ctx context.Context,
	source Source,
	offers []domain.Offer,
	cfg Config,
) (map[string]domain.User, map[string]int, bool, error) {
	unique := make(map[string]bool)
	ids := make([]string, 0)

	for _, offer := range offers {
		if !unique[offer.AuthorID] {
			unique[offer.AuthorID] = true
			ids = append(ids, offer.AuthorID)
		}
	}

	sort.Strings(ids)

	batches := make([][]string, 0)

	for i := 0; i < len(ids); i += cfg.BatchSize {
		end := min(i+cfg.BatchSize, len(ids))
		batches = append(batches, ids[i:end])
	}

	results := make([]batchResult, len(batches))

	if cfg.Workers == 1 {
		for i, batch := range batches {
			if err := ctx.Err(); err != nil {
				return nil, nil, false, err
			}

			results[i] = readBatch(ctx, source, batch)
		}
	} else {
		jobs := make(chan int)
		var wg sync.WaitGroup

		workers := min(cfg.Workers, len(batches))

		for i := 0; i < workers; i++ {
			wg.Add(1)

			go func() {
				defer wg.Done()

				for index := range jobs {
					if ctx.Err() != nil {
						return
					}

					results[index] = readBatch(
						ctx,
						source,
						batches[index],
					)
				}
			}()
		}

		func() {
			defer close(jobs)

			for i := range batches {
				select {
				case jobs <- i:
				case <-ctx.Done():
					return
				}
			}
		}()

		wg.Wait()
	}

	if err := ctx.Err(); err != nil {
		return nil, nil, false, err
	}

	profiles := make(map[string]domain.User)
	reputations := make(map[string]int)
	partial := false

	for i, result := range results {
		if result.profileErr != nil {
			return nil, nil, false, fmt.Errorf(
				"profile batch %d: %w",
				i,
				result.profileErr,
			)
		}

		if result.reputationErr != nil {
			partial = true

			slog.WarnContext(
				ctx,
				"reputation batch failed",
				"batch", i,
				"error", result.reputationErr,
			)
		}

		for _, id := range batches[i] {
			profile, ok := result.profiles[id]

			if ok && profile.ID == id {
				profiles[id] = profile
			} else {
				partial = true
			}

			if result.reputationErr == nil {
				if value, ok := result.reputations[id]; ok {
					reputations[id] = value
				} else {
					partial = true
				}
			}
		}
	}

	return profiles, reputations, partial, nil
}

func readBatch(
	ctx context.Context,
	source Source,
	ids []string,
) batchResult {
	profiles, err := source.GetProfiles(ctx, ids)

	if err != nil {
		return batchResult{profileErr: err}
	}

	reputations, err := source.GetReputations(ctx, ids)

	return batchResult{
		profiles:      profiles,
		reputations:   reputations,
		reputationErr: err,
	}
}

func skillLevel(level domain.Level) int {
	switch level {
	case domain.LevelBeginner:
		return 1
	case domain.LevelIntermediate:
		return 2
	case domain.LevelAdvanced:
		return 3
	default:
		return 0
	}
}

func countMatches(first, second []domain.Skill) int {
	names := make(map[string]bool)

	for _, skill := range first {
		names[skill.Name] = true
	}

	count := 0

	for _, skill := range second {
		if names[skill.Name] {
			count++
			delete(names, skill.Name)
		}
	}

	return count
}

func makeCandidate(
	user domain.User,
	offer domain.Offer,
	author domain.User,
	reputations map[string]int,
) Candidate {
	candidate := Candidate{
		ID:         offer.ID,
		SkillLevel: skillLevel(offer.Skill.Level),
		MutualSkills: countMatches(user.Offers, author.Needs) +
			countMatches(user.Needs, author.Offers),
		ExactFormat: user.Format == offer.Format,
	}

	if reputation, ok := reputations[author.ID]; ok {
		candidate.Reputation = &reputation
	}

	return candidate
}
