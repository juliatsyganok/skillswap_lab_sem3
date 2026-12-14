package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/credentials/insecure"

	"skillswap/internal/agreement"
	"skillswap/internal/engagementapi"
	"skillswap/internal/httpapi"
	"skillswap/internal/httpapp"
	"skillswap/internal/offeredit"
	"skillswap/internal/rankingpb"
	"skillswap/internal/storage"
	"skillswap/internal/transfer"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	if err := run(logger); err != nil {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := httpapp.LoadConfig()

	if err != nil {
		return err
	}

	stop, releaseSignals := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer releaseSignals()

	var db *sql.DB
	var stores []httpapp.Stores

	if dsn := os.Getenv("SKILLSWAP_DATABASE_URL"); dsn != "" {
		db, err = sql.Open("pgx", dsn)

		if err != nil {
			return fmt.Errorf("invalid SKILLSWAP_DATABASE_URL")
		}
		defer db.Close()

		ctx, cancel := context.WithTimeout(stop, cfg.CommandTimeout)
		err = db.PingContext(ctx)
		cancel()

		if err != nil {
			return fmt.Errorf("PostgreSQL unavailable: check SKILLSWAP_DATABASE_URL and database status")
		}

		stores = append(stores, httpapp.Stores{
			Agreements: storage.NewPostgresAgreementStore(db),
			Profiles:   storage.NewPostgresProfileStore(db),
		})

		logger.Info("using PostgreSQL storage")
	} else {
		logger.Info("using in-memory storage")
	}

	rankingConn, err := grpc.NewClient(
		cfg.RecommendationSettings().RankingAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff: backoff.Config{
				BaseDelay:  100 * time.Millisecond,
				Multiplier: 1.5,
				Jitter:     0.2,
				MaxDelay:   time.Second,
			},
			MinConnectTimeout: 200 * time.Millisecond,
		}),
	)
	if err != nil {
		return fmt.Errorf("invalid SKILLSWAP_RANKING_ADDR: %w", err)
	}
	defer rankingConn.Close()

	rankingClient := rankingpb.NewRankingServiceClient(rankingConn)

	server, err := httpapp.NewServer(
		cfg,
		logger,
		func(mux *http.ServeMux, deps httpapp.Dependencies) {
			registerOffers(mux, deps)
			registerEngagements(mux, deps, logger)
			registerRecommendations(mux, deps, db, rankingClient, logger)

			if db != nil {
				registerAgreements(mux, db, cfg, logger)
				httpapi.RegisterPublication(mux, storage.NewPostgresAgreementStore(db), httpapp.ActorID)
				(&httpapi.OfferEditHandler{
					Service: offeredit.NewService(&offeredit.PostgresRepository{DB: db}),
					Actor: func(ctx context.Context) (string, bool) {
						id := httpapp.ActorID(ctx)
						return id, id != ""
					},
					LogError: func(ctx context.Context, err error) {
						logger.ErrorContext(ctx, "offer edit failed", "request_id", httpapp.RequestID(ctx), "error", err)
					},
				}).Register(mux)
			}
		},
		stores...,
	)

	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", server.Addr)

	if err != nil {
		return fmt.Errorf("listen on %s: %w", server.Addr, err)
	}
	defer listener.Close()

	logger.Info(
		"server listening",
		"addr", listener.Addr().String(),
	)

	if err := httpapp.Serve(
		stop,
		listener,
		server,
		cfg.ShutdownTimeout,
	); err != nil {
		return err
	}

	logger.Info("server stopped")

	return nil
}

func registerOffers(
	mux *http.ServeMux,
	deps httpapp.Dependencies,
) {
	adapter := httpapi.NewOffersAdapter(
		deps.Profiles,
		deps.Discovery,
	)

	handler := httpapi.NewOffersHandler(
		adapter,
		func(ctx context.Context) (string, bool) {
			id := httpapp.ActorID(ctx)
			return id, id != ""
		},
	)

	mux.HandleFunc("/v1/offers", handler.GetOffers)
}

func registerEngagements(
	mux *http.ServeMux,
	deps httpapp.Dependencies,
	logger *slog.Logger,
) {
	directory := &agreement.HTTPDirectory{
		Client:  deps.HTTPClient,
		BaseURL: deps.Config.UpstreamURL,
		MaxBody: deps.Config.UpstreamMaxBody,
	}

	handler := &engagementapi.Handler{
		UseCase: agreement.NewEngagements(
			deps.Responses,
			directory,
			deps.Agreement,
		),
		Actor:     httpapp.ActorID,
		RequestID: httpapp.RequestID,
		Logger:    logger,
	}

	handler.Register(mux)
}

func registerAgreements(
	mux *http.ServeMux,
	db *sql.DB,
	cfg httpapp.Config,
	logger *slog.Logger,
) {
	handler := httpapi.NewTransferHandler(
		transfer.NewService(
			transfer.NewPostgresRepository(db),
		),
		func(ctx context.Context) (string, bool) {
			id := httpapp.ActorID(ctx)
			return id, id != ""
		},
	)

	handler.Timeout = cfg.CommandTimeout

	handler.LogError = func(ctx context.Context, err error) {
		logger.ErrorContext(
			ctx,
			"agreement operation failed",
			"request_id", httpapp.RequestID(ctx),
			"error", err,
		)
	}

	handler.Register(mux)
}
