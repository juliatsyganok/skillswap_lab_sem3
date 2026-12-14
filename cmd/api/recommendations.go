package main

import (
	"context"
	"database/sql"
	"net/http"

	"skillswap/internal/httpapi"
	"skillswap/internal/httpapp"
	"skillswap/internal/recommendation"
	"skillswap/internal/storage"
)

func registerRecommendations(
	mux *http.ServeMux,
	deps httpapp.Dependencies,
	db *sql.DB,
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

	service, err := recommendation.NewService(
		source,
		recommendation.LocalRanker{},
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
