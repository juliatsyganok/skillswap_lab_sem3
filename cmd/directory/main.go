package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type Offer struct {
	ID     string `json:"id"`
	Active bool   `json:"active"`
}

func main() {
	addr := os.Getenv("DIRECTORY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}

	var mode atomic.Value
	mode.Store("ok")

	offers := map[string]bool{
		"offer-1": true,
		"offer-2": true,
		"offer-3": true,
		"offer-4": true,
		"offer-5": true,
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /v1/offers/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")

		switch mode.Load().(string) {
		case "missing":
			http.Error(w, "offer not found", http.StatusNotFound)
			return

		case "error":
			http.Error(w, "directory error", http.StatusInternalServerError)
			return

		case "slow":
			timer := time.NewTimer(10 * time.Second)
			defer timer.Stop()

			select {
			case <-r.Context().Done():
				return
			case <-timer.C:
			}

		case "large":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     id,
				"active": true,
				"extra":  strings.Repeat("x", 1024*1024),
			})
			return
		}

		active, exists := offers[id]

		if !exists {
			http.Error(w, "offer not found", http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(Offer{
			ID:     id,
			Active: active,
		})
	})

	mux.HandleFunc("PUT /admin/mode/{mode}", func(w http.ResponseWriter, r *http.Request) {
		next := r.PathValue("mode")

		switch next {
		case "ok", "missing", "error", "slow", "large":
			mode.Store(next)
		default:
			http.Error(w, "invalid mode", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"mode": next,
		})
	})

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 2 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16384,
	}

	log.Printf("directory listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}
