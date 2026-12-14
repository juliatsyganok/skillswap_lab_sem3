package main

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"

	"skillswap/internal/httpapi"
	"skillswap/internal/httpapp"
	"skillswap/internal/rankingpb"
	"skillswap/internal/recommendation"
	"skillswap/internal/storage"
)

func registerRecommendations(
	mux *http.ServeMux,
	deps httpapp.Dependencies,
	db *sql.DB,
	rankingClient rankingpb.RankingServiceClient,
	logger *slog.Logger,
) {
	var source recommendation.Source

	if db != nil {
		source = storage.NewPostgresRecommendationSource(db)
	} else {
		source = storage.NewMemoryRecommendationSource(
			deps.Profiles,
			deps.Discovery,
		)
	}

	settings := deps.Config.RecommendationSettings()

	var ranker recommendation.Ranker = recommendation.LocalRanker{}
	if rankingClient != nil {
		grpcRanker, err := recommendation.NewGRPCRanker(
			rankingClient,
			recommendation.GRPCRankerConfig{
				Timeout:       settings.RankingTimeout,
				AllowFallback: settings.RankingFallback,
				Fallback:      recommendation.LocalRanker{},
				Logger:        logger,
				RequestID:     httpapp.RequestID,
			},
		)
		if err != nil {
			panic(err)
		}
		ranker = grpcRanker
	}

	service, err := recommendation.NewService(
		source,
		ranker,
		recommendation.Config{
			Window:    settings.Window,
			Workers:   settings.Workers,
			BatchSize: settings.BatchSize,
		},
	)

	if err != nil {
		panic(err)
	}

	handler := httpapi.NewRecommendationsHandler(
		service,
		func(ctx context.Context) (string, bool) {
			id := httpapp.ActorID(ctx)
			return id, id != ""
		},
	)

	mux.HandleFunc(
		"/v1/recommendations",
		handler.GetRecommendations,
	)
}
