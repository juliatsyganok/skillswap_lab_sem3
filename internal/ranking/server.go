package ranking

import (
	"context"
	"log/slog"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"skillswap/internal/rankingpb"
)

// Server implements the gRPC RankingService for SkillSwap candidates.
type Server struct {
	rankingpb.UnimplementedRankingServiceServer
	logger *slog.Logger
}

// NewServer constructs a RankingService server with an optional structured logger.
func NewServer(logger *slog.Logger) *Server {
	return &Server{logger: logger}
}

// Rank scores and orders unique SkillSwap candidates deterministically.
func (s *Server) Rank(
	ctx context.Context,
	req *rankingpb.RankRequest,
) (*rankingpb.RankResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}

	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "missing rank request")
	}

	input := req.GetCandidates()
	seen := make(map[string]struct{}, len(input))
	items := make([]*rankingpb.Candidate, 0, len(input))

	for _, candidate := range input {
		if err := ctx.Err(); err != nil {
			return nil, status.FromContextError(err).Err()
		}

		if candidate == nil || candidate.GetId() == "" {
			return nil, status.Error(codes.InvalidArgument, "candidate id must not be empty")
		}

		id := candidate.GetId()
		if _, dup := seen[id]; dup {
			return nil, status.Errorf(codes.InvalidArgument, "duplicate candidate id: %s", id)
		}

		seen[id] = struct{}{}
		items = append(items, candidate)
	}

	sort.Slice(items, func(i, j int) bool {
		first := Score(items[i])
		second := Score(items[j])

		if first == second {
			return items[i].GetId() < items[j].GetId()
		}

		return first > second
	})

	rankedIDs := make([]string, 0, len(items))
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, status.FromContextError(err).Err()
		}
		rankedIDs = append(rankedIDs, item.GetId())
	}

	if s.logger != nil {
		s.logger.InfoContext(
			ctx,
			"ranked candidates",
			"request_id", requestIDFromMetadata(ctx),
			"candidates", len(rankedIDs),
		)
	}

	return &rankingpb.RankResponse{RankedIds: rankedIDs}, nil
}

// Score computes the relevance score for a SkillSwap offer candidate.
// Weights prioritize mutual skill match, offered skill level, format alignment,
// and known author reputation, keeping missing reputation non-fatal.
func Score(candidate *rankingpb.Candidate) int {
	if candidate == nil {
		return 0
	}

	score := int(candidate.GetMutualSkills())*20 + int(candidate.GetSkillLevel())*10

	if candidate.GetExactFormat() {
		score += 8
	}

	if candidate.Reputation != nil {
		score += int(*candidate.Reputation)*5 + 2
	}

	return score
}

func requestIDFromMetadata(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}

	values := md.Get("x-request-id")
	if len(values) == 0 {
		return ""
	}

	return values[0]
}
