package main

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"skillswap/internal/rankingpb"
)

func TestRankingConfig(t *testing.T) {
	t.Setenv("SKILLSWAP_RANKING_ADDR", "0.0.0.0:9090")
	t.Setenv("SKILLSWAP_RANKING_SHUTDOWN_TIMEOUT", "750ms")
	cfg, err := loadConfig()
	if err != nil || cfg.Addr != "0.0.0.0:9090" || cfg.ShutdownTimeout != 750*time.Millisecond {
		t.Fatalf("configuration = %+v, error = %v", cfg, err)
	}
	for _, tt := range []struct{ key, value string }{
		{"SKILLSWAP_RANKING_ADDR", "localhost"},
		{"SKILLSWAP_RANKING_ADDR", "localhost:0"},
		{"SKILLSWAP_RANKING_SHUTDOWN_TIMEOUT", "0s"},
		{"SKILLSWAP_RANKING_SHUTDOWN_TIMEOUT", "invalid"},
	} {
		t.Run(tt.key+"/"+tt.value, func(t *testing.T) {
			t.Setenv(tt.key, tt.value)
			if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), tt.key) {
				t.Fatalf("expected configuration error for %s, got %v", tt.key, err)
			}
		})
	}
}

func TestRankingHealthcheck(t *testing.T) {
	listener := listen(t)
	server := grpc.NewServer()
	t.Cleanup(server.Stop)
	healthSrv := health.NewServer()
	healthpb.RegisterHealthServer(server, healthSrv)
	go server.Serve(listener)

	addr := listener.Addr().String()
	if err := checkHealth(addr); err != nil {
		t.Fatalf("serving gRPC health check failed: %v", err)
	}
	healthSrv.Shutdown()
	if err := checkHealth(addr); err == nil || err.Error() != "ranking is not serving" {
		t.Fatalf("expected NOT_SERVING, got %v", err)
	}
	server.Stop()
	if err := checkHealth(addr); err == nil {
		t.Fatal("health check succeeded after server stopped")
	}
}

func TestRankingShutdown(t *testing.T) {
	t.Run("drains active request", func(t *testing.T) { testShutdown(t, false) })
	t.Run("cancels request after deadline", func(t *testing.T) { testShutdown(t, true) })
}

type blockingRanker struct {
	rankingpb.UnimplementedRankingServiceServer
	entered  chan struct{}
	release  chan struct{}
	canceled chan struct{}
}

func (s *blockingRanker) Rank(ctx context.Context, _ *rankingpb.RankRequest) (*rankingpb.RankResponse, error) {
	close(s.entered)
	select {
	case <-s.release:
		return &rankingpb.RankResponse{}, nil
	case <-ctx.Done():
		close(s.canceled)
		return nil, ctx.Err()
	}
}

func testShutdown(t *testing.T, force bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	stop, signal := context.WithCancel(ctx)
	defer signal()
	listener := listen(t)
	server := grpc.NewServer()
	service := &blockingRanker{entered: make(chan struct{}), release: make(chan struct{}), canceled: make(chan struct{})}
	rankingpb.RegisterRankingServiceServer(server, service)
	healthSrv := health.NewServer()
	healthpb.RegisterHealthServer(server, healthSrv)
	t.Cleanup(server.Stop)

	grace := 4 * time.Second
	if force {
		grace = 50 * time.Millisecond
	}
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- serve(stop, listener, server, healthSrv, grace, slog.New(slog.DiscardHandler))
	}()
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	rpcDone := make(chan error, 1)
	go func() {
		_, err := rankingpb.NewRankingServiceClient(conn).Rank(ctx, &rankingpb.RankRequest{})
		rpcDone <- err
	}()

	receive(t, ctx, service.entered)
	signal()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, err := healthSrv.Check(ctx, &healthpb.HealthCheckRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if state.GetStatus() == healthpb.HealthCheckResponse_NOT_SERVING {
			break
		}
		receive(t, ctx, ticker.C)
	}
	if !force {
		select {
		case err := <-serveDone:
			t.Fatalf("server exited while RPC was active: %v", err)
		default:
		}
		close(service.release)
	}
	if err := receive(t, ctx, serveDone); err != nil {
		t.Fatalf("unexpected shutdown error: %v", err)
	}
	if force {
		receive(t, ctx, service.canceled)
	}
	err = receive(t, ctx, rpcDone)
	if (force && (err == nil || ctx.Err() != nil)) || (!force && err != nil) {
		t.Fatalf("unexpected RPC result with forced shutdown %t: %v", force, err)
	}
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener
}

func receive[T any](t *testing.T, ctx context.Context, c <-chan T) T {
	t.Helper()
	select {
	case value := <-c:
		return value
	case <-ctx.Done():
		t.Fatal("timed out waiting for ranking service")
		var zero T
		return zero
	}
}
