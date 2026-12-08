package agreement

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skillswap/domain"
)

func TestHTTPDirectory(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		active bool
		err    error
	}{
		{
			"ok",
			200,
			`{"id":"offer-1","active":true}`,
			true,
			nil,
		},
		{
			"inactive",
			200,
			`{"id":"offer-1","active":false}`,
			false,
			nil,
		},
		{
			"missing",
			404,
			"",
			false,
			domain.ErrNotFound,
		},
		{
			"error",
			500,
			"",
			false,
			ErrDirectoryFailed,
		},
		{
			"large",
			200,
			strings.Repeat("x", 1025),
			false,
			ErrDirectoryFailed,
		},
		{
			"invalid JSON",
			200,
			`{"id":`,
			false,
			ErrDirectoryFailed,
		},
		{
			"missing active",
			200,
			`{"id":"offer-1"}`,
			false,
			ErrDirectoryFailed,
		},
		{
			"missing id",
			200,
			`{"active":true}`,
			false,
			ErrDirectoryFailed,
		},
		{
			"wrong id",
			200,
			`{"id":"offer-2","active":true}`,
			false,
			ErrDirectoryFailed,
		},
		{
			"null active",
			200,
			`{"id":"offer-1","active":null}`,
			false,
			ErrDirectoryFailed,
		},
		{
			"multiple JSON values",
			200,
			`{"id":"offer-1","active":true}{}`,
			false,
			ErrDirectoryFailed,
		},
		{
			"empty body",
			200,
			"",
			false,
			ErrDirectoryFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet {
						t.Error("expected GET")
					}

					if r.URL.Path != "/v1/offers/offer-1" {
						t.Errorf("unexpected path: %s", r.URL.Path)
					}

					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tt.status)
					_, _ = w.Write([]byte(tt.body))
				},
			))
			defer server.Close()

			directory := &HTTPDirectory{
				Client:  server.Client(),
				BaseURL: server.URL,
				MaxBody: 1024,
			}

			info, err := directory.OfferInfo(
				context.Background(),
				"offer-1",
			)

			if !errors.Is(err, tt.err) {
				t.Fatalf("got error %v, want %v", err, tt.err)
			}

			if tt.err == nil {
				if info.ID != "offer-1" || info.Active != tt.active {
					t.Fatalf("unexpected result: %+v", info)
				}
			}
		})
	}
}

func TestHTTPDirectoryTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		},
	))
	defer server.Close()

	directory := &HTTPDirectory{
		Client:  server.Client(),
		BaseURL: server.URL,
		MaxBody: 1024,
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Millisecond,
	)
	defer cancel()

	_, err := directory.OfferInfo(ctx, "offer-1")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}

func TestHTTPDirectoryCancellation(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			close(started)

			select {
			case <-r.Context().Done():
				close(stopped)
			case <-time.After(5 * time.Second):
			}
		},
	))
	defer server.Close()

	directory := &HTTPDirectory{
		Client:  server.Client(),
		BaseURL: server.URL,
		MaxBody: 1024,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result := make(chan error, 1)

	go func() {
		_, err := directory.OfferInfo(ctx, "offer-1")
		result <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}

	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("client did not stop")
	}

	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("server did not detect cancellation")
	}
}

func TestHTTPDirectoryNetworkError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {},
	))

	directory := &HTTPDirectory{
		Client:  server.Client(),
		BaseURL: server.URL,
		MaxBody: 1024,
	}

	server.Close()

	_, err := directory.OfferInfo(
		context.Background(),
		"offer-1",
	)

	if !errors.Is(err, ErrDirectoryFailed) {
		t.Fatalf("expected directory failure, got %v", err)
	}
}
