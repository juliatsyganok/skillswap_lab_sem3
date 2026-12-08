package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"skillswap/internal/httpapp"
)

func TestEngagementRoutesOnAppServer(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet ||
				r.URL.Path != "/v1/offers/offer-1" {
				http.NotFound(w, r)
				return
			}

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"offer-1","active":true}`))
		},
	))
	defer upstream.Close()

	cfg, err := httpapp.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}

	cfg.UpstreamURL = upstream.URL

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	server, err := httpapp.NewServer(
		cfg,
		logger,
		func(mux *http.ServeMux, deps httpapp.Dependencies) {
			registerEngagements(mux, deps, logger)
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(server.Handler)
	defer ts.Close()

	steps := []struct {
		user, method, path string
		status             int
		field, want        string
	}{
		{"learner", http.MethodGet, "/v1/engagements/response-1", 200, "status", "pending"},
		{"", http.MethodPut, "/v1/engagements/response-1/acceptance", 400, "code", "invalid_demo_user"},
		{"learner", http.MethodPut, "/v1/engagements/response-1/acceptance", 403, "code", "not_offer_author"},
		{"author", http.MethodPut, "/v1/engagements/response-1/acceptance", 200, "changed", "true"},
		{"author", http.MethodPut, "/v1/engagements/response-1/acceptance", 200, "changed", "false"},
		{"learner", http.MethodGet, "/v1/engagements/response-1", 200, "status", "accepted"},
		{"mentor", http.MethodGet, "/v1/engagements/response-1", 403, "code", "not_participant"},
	}

	for _, s := range steps {
		checkResponse(t, ts, s.user, s.method, s.path,
			s.status, s.field, s.want)
	}
}

func TestDirectoryFailuresOnAppServer(t *testing.T) {
	var mode atomic.Value
	mode.Store("ok")

	upstream := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet ||
				r.URL.Path != "/v1/offers/offer-1" {
				http.NotFound(w, r)
				return
			}

			switch mode.Load().(string) {
			case "missing":
				http.NotFound(w, r)
				return

			case "error":
				w.WriteHeader(http.StatusInternalServerError)
				return

			case "slow":
				select {
				case <-r.Context().Done():
					return
				case <-time.After(5 * time.Second):
					return
				}

			case "large":
				_, _ = w.Write([]byte(strings.Repeat("x", 2048)))
				return
			}

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"offer-1","active":true}`))
		},
	))
	defer upstream.Close()

	cfg, err := httpapp.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}

	cfg.UpstreamURL = upstream.URL
	cfg.CommandTimeout = 500 * time.Millisecond
	cfg.UpstreamTimeout = 3 * time.Second
	cfg.UpstreamDialTimeout = time.Second
	cfg.UpstreamResponseHeaderTimeout = 2 * time.Second
	cfg.UpstreamMaxBody = 1024

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	server, err := httpapp.NewServer(
		cfg,
		logger,
		func(mux *http.ServeMux, deps httpapp.Dependencies) {
			registerEngagements(mux, deps, logger)
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(server.Handler)
	defer ts.Close()

	path := "/v1/engagements/response-1"
	accept := path + "/acceptance"

	checkResponse(t, ts, "learner", http.MethodGet,
		path, 200, "status", "pending")

	tests := []struct {
		mode   string
		status int
		code   string
	}{
		{"missing", 404, "offer_not_found"},
		{"error", 502, "dependency_failed"},
		{"slow", 504, "dependency_timeout"},
		{"large", 502, "dependency_failed"},
	}

	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			mode.Store(tc.mode)

			checkResponse(t, ts, "author", http.MethodPut,
				accept, tc.status, "code", tc.code)

			checkResponse(t, ts, "learner", http.MethodGet,
				path, 200, "status", "pending")
		})
	}

	mode.Store("ok")

	checkResponse(t, ts, "author", http.MethodPut,
		accept, 200, "changed", "true")

	checkResponse(t, ts, "author", http.MethodPut,
		accept, 200, "changed", "false")

	checkResponse(t, ts, "learner", http.MethodGet,
		path, 200, "status", "accepted")
}

func checkResponse(
	t *testing.T,
	ts *httptest.Server,
	user, method, path string,
	status int,
	field, want string,
) {
	t.Helper()

	req, err := http.NewRequest(method, ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}

	if user != "" {
		req.Header.Set("X-Demo-User", user)
	}

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var body map[string]any

	err = json.NewDecoder(resp.Body).Decode(&body)

	if err != nil || resp.StatusCode != status ||
		resp.Header.Get("X-Request-ID") == "" {
		t.Fatalf("%s %s as %q: %d %v %v",
			method, path, user, resp.StatusCode, body, err)
	}

	if got := fmtValue(body[field]); got != want {
		t.Fatalf("%s %s as %q: %s=%s, want %s",
			method, path, user, field, got, want)
	}
}

func fmtValue(v any) string {
	b, _ := json.Marshal(v)
	s := string(b)

	if len(s) >= 2 && s[0] == '"' {
		return s[1 : len(s)-1]
	}

	return s
}
