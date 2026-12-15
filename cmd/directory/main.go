package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"skillswap/internal/directory"
	"skillswap/internal/httpapp"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	addr := os.Getenv("DIRECTORY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}

	grace := 5 * time.Second
	if value, ok := os.LookupEnv("DIRECTORY_SHUTDOWN_TIMEOUT"); ok {
		var err error
		grace, err = time.ParseDuration(value)
		if err != nil || grace <= 0 {
			return fmt.Errorf("DIRECTORY_SHUTDOWN_TIMEOUT must be a positive duration")
		}
	}
	stop, release := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer release()

	var db *sql.DB
	if dsn := os.Getenv("SKILLSWAP_DATABASE_URL"); dsn != "" {
		var err error
		db, err = sql.Open("pgx", dsn)
		if err != nil {
			return fmt.Errorf("invalid SKILLSWAP_DATABASE_URL")
		}
		defer db.Close()
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           directory.NewHandler(db),
		ReadHeaderTimeout: 2 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16384,
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	defer listener.Close()

	log.Printf("directory listening on %s", listener.Addr())
	return httpapp.Serve(stop, listener, server, grace)
}
