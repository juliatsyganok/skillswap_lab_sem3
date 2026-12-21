package httpapp

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"skillswap/domain"
	"skillswap/internal/admission"
	"skillswap/internal/agreement"
	"skillswap/internal/discovery"
	"skillswap/internal/health"
	"skillswap/internal/matching"
	"skillswap/internal/storage"
)

type AgreementStore interface {
	agreement.Store
	agreement.EngagementReader

	GetOffers() ([]domain.Offer, error)
	ListResponses() ([]domain.Response, error)
	GetResponsesByUser(string) ([]domain.Response, error)
}

type Stores struct {
	Agreements AgreementStore
	Profiles   matching.ProfileReader
	Readiness  func(context.Context) error
}

type Dependencies struct {
	Agreement  *agreement.Service
	Responses  agreement.EngagementReader
	Profiles   matching.ProfileReader
	Matching   *matching.Service
	Discovery  *discovery.Service
	Config     Config
	HTTPClient *http.Client
}

func NewServer(
	cfg Config,
	logger *slog.Logger,
	register func(*http.ServeMux, Dependencies),
	stores ...Stores,
) (*http.Server, error) {
	var state AgreementStore
	var profiles matching.ProfileReader
	var readiness func(context.Context) error

	if len(stores) > 0 {
		state = stores[0].Agreements
		profiles = stores[0].Profiles
		readiness = stores[0].Readiness

		if state == nil || profiles == nil {
			return nil, fmt.Errorf("incomplete storage configuration")
		}
	} else {
		memory := storage.NewInMemoryAgreementStore()
		users := storage.NewInMemoryMatchingStore()

		if err := seedDemo(memory, users); err != nil {
			return nil, fmt.Errorf("seed demo data: %w", err)
		}

		if cfg.DemoMode {
			readiness = func(context.Context) error { return fmt.Errorf("demo storage is not ready for full API") }
		}
		state = memory
		profiles = users
	}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: cfg.UpstreamDialTimeout,
		}).DialContext,
		ResponseHeaderTimeout: cfg.UpstreamResponseHeaderTimeout,
		TLSHandshakeTimeout:   cfg.UpstreamDialTimeout,
		IdleConnTimeout:       30 * time.Second,
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   cfg.UpstreamTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	mux := http.NewServeMux()

	health.Register(mux, readiness)

	if register != nil {
		register(mux, Dependencies{
			Agreement:  agreement.NewService(state),
			Responses:  state,
			Profiles:   profiles,
			Matching:   matching.NewService(profiles, state),
			Discovery:  discovery.NewService(state, state),
			Config:     cfg,
			HTTPClient: client,
		})
	}

	settings := cfg.RecommendationSettings()

	limiter := admission.NewLimiter(
		settings.MaxActive,
		settings.MaxQueue,
	)

	server := &http.Server{
		Addr: cfg.Addr,
		Handler: observeRequests(
			mux,
			logger,
			cfg.CommandTimeout,
			limiter.Middleware(mux),
		),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
	}

	server.RegisterOnShutdown(client.CloseIdleConnections)

	return server, nil
}

func seedDemo(
	state *storage.InMemoryAgreementStore,
	profiles *storage.InMemoryMatchingStore,
) error {
	goSkill := domain.Skill{Name: "go"}
	python := domain.Skill{Name: "python"}

	for _, id := range []string{"author", "mentor"} {
		profiles.AddUser(domain.User{
			ID:     id,
			Offers: []domain.Skill{goSkill},
			Needs:  []domain.Skill{python},
			Format: domain.FormatOnline,
		})
	}

	profiles.AddUser(domain.User{
		ID:     "learner",
		Offers: []domain.Skill{python},
		Needs:  []domain.Skill{goSkill},
		Format: domain.FormatOnline,
	})

	for i, author := range []string{
		"author", "mentor", "mentor", "mentor", "mentor",
	} {
		err := state.SaveOffer(domain.Offer{
			ID:            fmt.Sprintf("offer-%d", i+1),
			AuthorID:      author,
			Skill:         goSkill,
			WantsInReturn: []domain.Skill{python},
			Format:        domain.FormatOnline,
			Status:        domain.OfferActive,
		})

		if err != nil {
			return err
		}
	}

	return state.SaveResponse(domain.Response{
		ID:      "response-1",
		OfferID: "offer-1",
		UserID:  "learner",
		Status:  domain.ResponsePending,
	})
}
