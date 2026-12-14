package recommendation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"google.golang.org/grpc/metadata"

	"skillswap/internal/rankingpb"
)

var ErrRankingUnavailable = errors.New("ranking service unavailable")

type GRPCRankerConfig struct {
	Timeout       time.Duration
	AllowFallback bool
	Fallback      Ranker
	Logger        *slog.Logger
	RequestID     func(context.Context) string
}

// GRPCRanker delegates candidate ordering to the ranking gRPC microservice,
// validating permutations and falling back to LocalRanker when configured.
type GRPCRanker struct {
	client        rankingpb.RankingServiceClient
	timeout       time.Duration
	allowFallback bool
	fallback      Ranker
	logger        *slog.Logger
	requestID     func(context.Context) string
}

func NewGRPCRanker(
	client rankingpb.RankingServiceClient,
	cfg GRPCRankerConfig,
) (*GRPCRanker, error) {
	if client == nil {
		return nil, errors.New("missing ranking gRPC client")
	}

	if cfg.Timeout <= 0 {
		return nil, errors.New("invalid ranking gRPC timeout")
	}

	fallback := cfg.Fallback
	if cfg.AllowFallback && fallback == nil {
		fallback = LocalRanker{}
	}

	return &GRPCRanker{
		client:        client,
		timeout:       cfg.Timeout,
		allowFallback: cfg.AllowFallback,
		fallback:      fallback,
		logger:        cfg.Logger,
		requestID:     cfg.RequestID,
	}, nil
}

func (r *GRPCRanker) Rank(
	ctx context.Context,
	candidates []Candidate,
) (RankResult, error) {
	if err := ctx.Err(); err != nil {
		return RankResult{}, err
	}

	if len(candidates) == 0 {
		return RankResult{IDs: []string{}, Fallback: false}, nil
	}

	req := buildRankRequest(candidates)

	rpcCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	var reqID string
	if r.requestID != nil {
		reqID = r.requestID(ctx)
		if reqID != "" {
			rpcCtx = metadata.AppendToOutgoingContext(rpcCtx, "x-request-id", reqID)
		}
	}

	resp, err := r.client.Rank(rpcCtx, req)

	// Incoming request cancellation or overall budget expiration must stop work
	// instead of masking cancellation behind a fallback response.
	if parentErr := ctx.Err(); parentErr != nil {
		return RankResult{}, parentErr
	}

	if err != nil {
		r.logFailure(ctx, reqID, "ranking RPC failed", err)
		return r.handleFailure(ctx, candidates, fmt.Errorf("%w: %w", ErrRankingUnavailable, err))
	}

	if resp == nil {
		r.logFailure(ctx, reqID, "ranking RPC returned nil response", ErrInvalidRanking)
		return r.handleFailure(ctx, candidates, ErrInvalidRanking)
	}

	ids := resp.GetRankedIds()
	if err := validateRanking(candidates, ids); err != nil {
		r.logFailure(ctx, reqID, "ranking RPC returned invalid permutation", err)
		return r.handleFailure(ctx, candidates, err)
	}

	return RankResult{
		IDs:      append([]string(nil), ids...),
		Fallback: false,
	}, nil
}

func (r *GRPCRanker) handleFailure(
	ctx context.Context,
	candidates []Candidate,
	cause error,
) (RankResult, error) {
	if !r.allowFallback || r.fallback == nil {
		return RankResult{}, cause
	}

	return r.fallback.Rank(ctx, candidates)
}

func (r *GRPCRanker) logFailure(
	ctx context.Context,
	reqID string,
	msg string,
	err error,
) {
	if r.logger == nil {
		return
	}

	r.logger.WarnContext(
		ctx,
		msg,
		"request_id", reqID,
		"fallback_enabled", r.allowFallback,
		"error", err,
	)
}

func buildRankRequest(candidates []Candidate) *rankingpb.RankRequest {
	pbCandidates := make([]*rankingpb.Candidate, 0, len(candidates))

	for _, candidate := range candidates {
		item := &rankingpb.Candidate{
			Id:           candidate.ID,
			SkillLevel:   int32(candidate.SkillLevel),
			MutualSkills: int32(candidate.MutualSkills),
			ExactFormat:  candidate.ExactFormat,
		}

		if candidate.Reputation != nil {
			rep := int32(*candidate.Reputation)
			item.Reputation = &rep
		}

		pbCandidates = append(pbCandidates, item)
	}

	return &rankingpb.RankRequest{
		Candidates: pbCandidates,
	}
}
