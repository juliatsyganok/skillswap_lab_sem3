package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"skillswap/internal/httpapi"
	"skillswap/internal/httpapp"
	"skillswap/internal/ranking"
	"skillswap/internal/rankingpb"
)

type stubAPIRankingServer struct {
	rankingpb.UnimplementedRankingServiceServer
	fn func(context.Context, *rankingpb.RankRequest) (*rankingpb.RankResponse, error)
}

func (s *stubAPIRankingServer) Rank(
	ctx context.Context,
	req *rankingpb.RankRequest,
) (*rankingpb.RankResponse, error) {
	return s.fn(ctx, req)
}

func startAPITestRanking(
	t *testing.T,
	srv rankingpb.RankingServiceServer,
) (*grpc.Server, *grpc.ClientConn) {
	t.Helper()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	grpcSrv := grpc.NewServer()
	rankingpb.RegisterRankingServiceServer(grpcSrv, srv)
	go func() {
		_ = grpcSrv.Serve(lis)
	}()
	t.Cleanup(grpcSrv.Stop)

	conn, err := grpc.NewClient(
		lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return grpcSrv, conn
}

func TestRecommendationsHTTPWithGRPCRankingAndFallback(t *testing.T) {
	grpcSrv, conn := startAPITestRanking(t, ranking.NewServer(nil))

	cfg, err := httpapp.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Recommendations.RankingTimeout = 300 * time.Millisecond
	cfg.Recommendations.RankingFallback = true

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	client := rankingpb.NewRankingServiceClient(conn)

	server, err := httpapp.NewServer(
		cfg,
		logger,
		func(mux *http.ServeMux, deps httpapp.Dependencies) {
			registerRecommendations(mux, deps, nil, client, logger)
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(server.Handler)
	defer ts.Close()

	callRec := func() httpapi.RecommendationsResponse {
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/v1/recommendations?limit=5&offset=0", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Demo-User", "learner")

		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Request-ID") == "" {
			t.Fatalf("unexpected status %d or missing request id", resp.StatusCode)
		}

		var body httpapi.RecommendationsResponse
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}

	// 1. Remote gRPC ranking succeeds (in-memory source has no ratings -> partial=true, fallback=false).
	remote := callRec()
	if remote.Fallback || !remote.Partial {
		t.Fatalf("expected remote non-fallback with partial=true in memory mode, got fallback=%v partial=%v", remote.Fallback, remote.Partial)
	}
	wantIDs := []string{"offer-1", "offer-2", "offer-3", "offer-4", "offer-5"}
	if got := itemIDs(remote.Items); !reflect.DeepEqual(got, wantIDs) {
		t.Fatalf("remote IDs got %v, want %v", got, wantIDs)
	}

	// 2. Stop gRPC ranking -> fallback kicks in cleanly.
	grpcSrv.Stop()

	fb := callRec()
	if !fb.Fallback {
		t.Fatal("expected Fallback=true when ranking server is stopped")
	}
	if got := itemIDs(fb.Items); !reflect.DeepEqual(got, wantIDs) {
		t.Fatalf("fallback IDs got %v, want %v", got, wantIDs)
	}
}

func TestRecommendationsHTTPInvalidRankingFallbackAndStrict(t *testing.T) {
	_, conn := startAPITestRanking(t, &stubAPIRankingServer{
		fn: func(context.Context, *rankingpb.RankRequest) (*rankingpb.RankResponse, error) {
			return &rankingpb.RankResponse{RankedIds: []string{"unknown-offer"}}, nil
		},
	})

	client := rankingpb.NewRankingServiceClient(conn)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	for _, allowFallback := range []bool{true, false} {
		cfg, err := httpapp.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		cfg.Recommendations.RankingTimeout = 300 * time.Millisecond
		cfg.Recommendations.RankingFallback = allowFallback

		server, err := httpapp.NewServer(
			cfg,
			logger,
			func(mux *http.ServeMux, deps httpapp.Dependencies) {
				registerRecommendations(mux, deps, nil, client, logger)
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodGet, "/v1/recommendations?limit=2", nil)
		req.Header.Set("X-Demo-User", "learner")
		rec := httptest.NewRecorder()
		server.Handler.ServeHTTP(rec, req)

		if allowFallback {
			if rec.Code != http.StatusOK {
				t.Fatalf("fallback mode: got %d %s", rec.Code, rec.Body.String())
			}
			var body httpapi.RecommendationsResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if !body.Fallback || len(body.Items) != 2 {
				t.Fatalf("expected fallback with 2 items, got %+v", body)
			}
		} else {
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("strict mode: got %d %s, want 502", rec.Code, rec.Body.String())
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body["code"] != "invalid_ranking" {
				t.Fatalf("expected invalid_ranking, got %+v", body)
			}
		}
	}
}

func TestRecommendationsHTTPClientCancelStopsRPC(t *testing.T) {
	started := make(chan struct{})
	srvCanceled := make(chan struct{})

	_, conn := startAPITestRanking(t, &stubAPIRankingServer{
		fn: func(ctx context.Context, _ *rankingpb.RankRequest) (*rankingpb.RankResponse, error) {
			close(started)
			<-ctx.Done()
			close(srvCanceled)
			return nil, status.FromContextError(ctx.Err()).Err()
		},
	})

	cfg, err := httpapp.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.CommandTimeout = 5 * time.Second
	cfg.Recommendations.RankingTimeout = 5 * time.Second
	cfg.Recommendations.RankingFallback = true

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	server, err := httpapp.NewServer(
		cfg,
		logger,
		func(mux *http.ServeMux, deps httpapp.Dependencies) {
			registerRecommendations(mux, deps, nil, rankingpb.NewRankingServiceClient(conn), logger)
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(server.Handler)
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v1/recommendations?limit=2", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Demo-User", "learner")

	done := make(chan error, 1)
	go func() {
		resp, err := ts.Client().Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		done <- err
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("ranking RPC did not start")
	}

	cancel()

	select {
	case <-srvCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("ranking server did not observe cancellation")
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP client did not return after cancel")
	}
}

func TestLoadConfigRankingValidation(t *testing.T) {
	t.Setenv("SKILLSWAP_RANKING_ADDR", "ranking:9090")
	t.Setenv("SKILLSWAP_RANKING_TIMEOUT", "750ms")
	t.Setenv("SKILLSWAP_RANKING_FALLBACK", "false")

	cfg, err := httpapp.LoadConfig()
	if err != nil {
		t.Fatalf("valid ranking config failed: %v", err)
	}
	settings := cfg.RecommendationSettings()
	if settings.RankingAddr != "ranking:9090" ||
		settings.RankingTimeout != 750*time.Millisecond ||
		settings.RankingFallback {
		t.Fatalf("unexpected settings: %+v", settings)
	}

	for _, bad := range []struct {
		key, val string
	}{
		{"SKILLSWAP_RANKING_ADDR", "bad-addr"},
		{"SKILLSWAP_RANKING_ADDR", ":9090"},
		{"SKILLSWAP_RANKING_TIMEOUT", "0s"},
		{"SKILLSWAP_RANKING_FALLBACK", "not-a-bool"},
	} {
		t.Run(bad.key+"="+bad.val, func(t *testing.T) {
			t.Setenv(bad.key, bad.val)
			if _, err := httpapp.LoadConfig(); err == nil {
				t.Fatalf("expected error for %s=%s", bad.key, bad.val)
			}
		})
	}
}

func itemIDs(items []httpapi.OfferDTO) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}
