package directory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"skillswap/internal/health"
)

type Offer struct {
	ID     string `json:"id"`
	Active bool   `json:"active"`
}

func NewHandler(db *sql.DB) http.Handler {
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
		if db != nil {
			err := db.QueryRowContext(r.Context(), "SELECT status IN ('active','paused') FROM offers WHERE id=$1", id).Scan(&active)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				http.Error(w, "directory unavailable", 503)
				return
			}
			exists = err == nil
		}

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

	var readiness func(context.Context) error
	if db != nil {
		readiness = db.PingContext
	}
	health.Register(mux, readiness)

	return mux
}
