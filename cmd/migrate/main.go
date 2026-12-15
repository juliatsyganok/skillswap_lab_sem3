package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"skillswap/migrations"
)

func main() {
	baseline := flag.Int("baseline", 0, "number of schema migrations already applied manually")
	seed := flag.Bool("seed", false, "load the demo fixtures once")
	flag.Parse()
	if err := run(*baseline, *seed); err != nil {
		log.Fatal(err)
	}
	log.Print("database migrations complete")
}

func run(baseline int, seed bool) error {
	dsn := os.Getenv("SKILLSWAP_DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("SKILLSWAP_DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("invalid SKILLSWAP_DATABASE_URL")
	}
	defer db.Close()

	stop, release := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer release()
	ctx, cancel := context.WithTimeout(stop, 60*time.Second)
	defer cancel()
	return migrations.Apply(ctx, db, baseline, seed)
}
