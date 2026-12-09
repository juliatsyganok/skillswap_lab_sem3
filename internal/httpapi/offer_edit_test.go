package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skillswap/internal/offeredit"
)

type offerEditSpy struct {
	calls int
	cmd   offeredit.Command
	err   error
}

func (s *offerEditSpy) Get(context.Context, string, string) (offeredit.Offer, error) {
	s.calls++
	return offeredit.Offer{ID: "offer-1", Version: 1}, s.err
}
func (s *offerEditSpy) Update(_ context.Context, cmd offeredit.Command) (offeredit.Offer, error) {
	s.calls++
	s.cmd = cmd
	return offeredit.Offer{ID: cmd.ID, AuthorID: cmd.ActorID, Version: cmd.ExpectedVersion + 1, Description: *cmd.Description}, s.err
}

func TestOfferEditHTTPValidation(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body, media string
		status                          int
		calls                           int
	}{
		{"read", "GET", "/v1/offers/offer-1", "", "", 200, 1},
		{"save", "PUT", "/v1/offers/offer-1", `{"expected_version":1,"description":"new"}`, "application/json; charset=utf-8", 200, 1},
		{"clear", "PUT", "/v1/offers/offer-1", `{"expected_version":1,"description":""}`, "application/json", 200, 1},
		{"no version", "PUT", "/v1/offers/offer-1", `{"description":"new"}`, "application/json", 400, 0},
		{"no description", "PUT", "/v1/offers/offer-1", `{"expected_version":1}`, "application/json", 400, 0},
		{"null description", "PUT", "/v1/offers/offer-1", `{"expected_version":1,"description":null}`, "application/json", 400, 0},
		{"actor injection", "PUT", "/v1/offers/offer-1", `{"expected_version":1,"description":"new","actor_id":"other"}`, "application/json", 400, 0},
		{"bad media", "PUT", "/v1/offers/offer-1", `{}`, "text/plain", 415, 0},
		{"null", "PUT", "/v1/offers/offer-1", `null`, "application/json", 400, 0},
		{"array", "PUT", "/v1/offers/offer-1", `[]`, "application/json", 400, 0},
		{"trailing", "PUT", "/v1/offers/offer-1", `{"expected_version":1,"description":"new"} {}`, "application/json", 400, 0},
		{"negative version", "PUT", "/v1/offers/offer-1", `{"expected_version":-1,"description":"new"}`, "application/json", 400, 0},
		{"long description", "PUT", "/v1/offers/offer-1", `{"expected_version":1,"description":"` + strings.Repeat("я", 2001) + `"}`, "application/json", 400, 0},
		{"over body limit", "PUT", "/v1/offers/offer-1", `{"expected_version":1,"description":"` + strings.Repeat("x", 16384) + `"}`, "application/json", 400, 0},
		{"bad id", "GET", "/v1/offers/-bad", "", "", 400, 0},
		{"query", "GET", "/v1/offers/offer-1?", "", "", 400, 0},
		{"get body", "GET", "/v1/offers/offer-1", "x", "", 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spy := &offerEditSpy{}
			mux := http.NewServeMux()
			(&OfferEditHandler{Service: spy, Actor: func(context.Context) (string, bool) { return "author", true }}).Register(mux)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.media != "" {
				req.Header.Set("Content-Type", tc.media)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.status || spy.calls != tc.calls || rec.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("response %d %s, calls %d", rec.Code, rec.Body, spy.calls)
			}
			if tc.method == "PUT" && tc.status == 200 {
				var got offeredit.Offer
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Version != 2 || spy.cmd.ActorID != "author" || spy.cmd.ID != "offer-1" {
					t.Fatalf("saved %+v, %v", got, err)
				}
			}
		})
	}
}

func TestOfferEditHTTPWrappedErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{offeredit.ErrNotFound, 404, "not_found"}, {offeredit.ErrForbidden, 403, "forbidden"},
		{offeredit.ErrVersionConflict, 409, "version_conflict"}, {offeredit.ErrRetryable, 503, "transaction_retryable"},
		{offeredit.ErrCommitUnconfirmed, 503, "commit_unconfirmed"}, {fmt.Errorf("private database details"), 500, "internal_error"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			spy := &offerEditSpy{err: fmt.Errorf("private wrapper: %w", tc.err)}
			mux := http.NewServeMux()
			(&OfferEditHandler{Service: spy, Actor: func(context.Context) (string, bool) { return "author", true }}).Register(mux)
			req := httptest.NewRequest("PUT", "/v1/offers/offer-1", strings.NewReader(`{"expected_version":1,"description":"new"}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			var body ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != tc.status || body.Code != tc.code || strings.Contains(body.Message, "private") {
				t.Fatalf("response %d %s", rec.Code, rec.Body)
			}
		})
	}
}
