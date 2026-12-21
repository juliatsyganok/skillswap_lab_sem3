package main

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"skillswap/internal/httpapp"
	"testing"
)

func TestStorageConfig(t *testing.T) {
	for _, c := range []struct {
		name, mode, dsn, want string
		explicit, fail        bool
	}{
		{"missing", "", "", "", false, true},
		{"default postgres", "", "postgres://example/db", "postgres", false, false},
		{"explicit postgres", "postgres", "postgres://example/db", "postgres", true, false},
		{"missing postgres", "postgres", "", "", true, true},
		{"memory", "memory", "", "memory", true, false},
		{"ambiguous", "memory", "postgres://example/db", "", true, true},
		{"typo", "memroy", "", "", true, true},
		{"empty", "", "", "", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			mode, _, err := storageConfig(func(k string) (string, bool) {
				if k == "SKILLSWAP_STORAGE_MODE" {
					return c.mode, c.explicit
				}
				return c.dsn, true
			})
			if (err != nil) != c.fail || mode != c.want {
				t.Fatalf("mode=%q error=%v", mode, err)
			}
		})
	}
}
func TestExplicitDemoProbes(t *testing.T) {
	cfg, err := httpapp.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DemoMode = true
	srv, err := httpapp.NewServer(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{"/livez": 200, "/readyz": 503} {
		r := httptest.NewRecorder()
		srv.Handler.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		if r.Code != want {
			t.Fatalf("%s: %d", path, r.Code)
		}
	}
}
