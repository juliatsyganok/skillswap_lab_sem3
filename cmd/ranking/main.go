package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"skillswap/internal/ranking"
	"skillswap/internal/rankingpb"
)

type config struct {
	Addr            string
	ShutdownTimeout time.Duration
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	address := flag.String("healthcheck", "", "check gRPC health at the given address and exit")
	flag.Parse()
	var err error
	if *address != "" {
		err = checkHealth(*address)
	} else {
		err = run(logger)
	}
	if err != nil {
		logger.Error("ranking service failed", "error", err)
		os.Exit(1)
	}
}

func checkHealth(address string) error {
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	response, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		return err
	}
	if response.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("ranking is not serving")
	}
	return nil
}

func loadConfig() (config, error) {
	addr := env("SKILLSWAP_RANKING_ADDR", "127.0.0.1:9090")
	host, port, err := net.SplitHostPort(addr)
	if err != nil || strings.ContainsAny(host, "/ \t\r\n") {
		return config{}, fmt.Errorf("SKILLSWAP_RANKING_ADDR must be a host:port address")
	}

	portNum, err := strconv.ParseUint(port, 10, 16)
	if err != nil || portNum == 0 {
		return config{}, fmt.Errorf("SKILLSWAP_RANKING_ADDR port must be between 1 and 65535")
	}

	shutdownTimeout, err := time.ParseDuration(env("SKILLSWAP_RANKING_SHUTDOWN_TIMEOUT", "5s"))
	if err != nil || shutdownTimeout <= 0 {
		return config{}, fmt.Errorf("SKILLSWAP_RANKING_SHUTDOWN_TIMEOUT must be a positive duration")
	}

	return config{
		Addr:            addr,
		ShutdownTimeout: shutdownTimeout,
	}, nil
}

func run(logger *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	stop, releaseSignals := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer releaseSignals()

	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	}
	defer listener.Close()

	srv := grpc.NewServer()
	rankingpb.RegisterRankingServiceServer(srv, ranking.NewServer(logger))

	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthSrv.SetServingStatus("ranking.v1.RankingService", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, healthSrv)

	return serve(stop, listener, srv, healthSrv, cfg.ShutdownTimeout, logger)
}

func serve(stop context.Context, listener net.Listener, srv *grpc.Server, healthSrv *health.Server, grace time.Duration, logger *slog.Logger) error {
	serveErr := make(chan error, 1)
	go func() {
		logger.Info("ranking server listening", "addr", listener.Addr().String())
		serveErr <- srv.Serve(listener)
	}()

	select {
	case err := <-serveErr:
		return err
	case <-stop.Done():
		logger.Info("ranking server stopping")
		healthSrv.Shutdown()

		stopped := make(chan struct{})
		go func() {
			srv.GracefulStop()
			close(stopped)
		}()

		timer := time.NewTimer(grace)
		defer timer.Stop()

		select {
		case <-stopped:
		case <-timer.C:
			logger.Warn("ranking server forced stop after shutdown timeout")
			srv.Stop()
			<-stopped
		}

		err := <-serveErr
		if err != nil {
			return err
		}

		logger.Info("ranking server stopped")
		return nil
	}
}

func env(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
