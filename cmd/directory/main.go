package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"
	"time"

	"skillswap/internal/directory"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	addr := os.Getenv("DIRECTORY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}

	var db *sql.DB
	if dsn := os.Getenv("SKILLSWAP_DATABASE_URL"); dsn != "" {
		var err error
		db, err = sql.Open("pgx", dsn)
		if err != nil {
			log.Fatal("invalid database configuration")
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

	log.Printf("directory listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}
