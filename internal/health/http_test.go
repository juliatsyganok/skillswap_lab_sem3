package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReadinessPassesRequestCancellationToStorage(t *testing.T) {
	mux := http.NewServeMux()
	called := false
	Register(mux, func(ctx context.Context) error {
		called = true
		return ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if !called || response.Code != http.StatusServiceUnavailable || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("readiness with canceled context: called=%t, status=%d, headers=%v", called, response.Code, response.Header())
	}
}

func TestReadinessUsesProbeTimeout(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > time.Second {
			t.Fatal("probe did not set a deadline")
		}
		<-ctx.Done()
		return ctx.Err()
	})
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("readiness after deadline returned %d", response.Code)
	}
}

func TestProbesInMemoryMode(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, nil)
	server := httptest.NewServer(mux)
	defer server.Close()
	for _, route := range []string{"/livez", "/healthz", "/readyz"} {
		response, err := server.Client().Head(server.URL + route)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK || response.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("HEAD %s: status=%d, headers=%v", route, response.StatusCode, response.Header)
		}
	}
}
