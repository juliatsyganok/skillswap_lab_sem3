package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skillswap/internal/transfer"
)

type cancellationSpy struct {
	transferStub
	cmd      transfer.CancellationCommand
	err      error
	deadline bool
}

func (s *cancellationSpy) Cancel(ctx context.Context, cmd transfer.CancellationCommand) (transfer.CancellationResult, error) {
	s.called, s.cmd = true, cmd
	_, s.deadline = ctx.Deadline()
	return transfer.CancellationResult{Result: transfer.Result{AgreementID: cmd.AgreementID, Status: "canceled", Revision: 2}, Changed: true}, s.err
}

func TestCancellationHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, target, body string
		status             int
		code               string
	}{
		{"valid", "/v1/agreements/agreement-1/cancellation", "", 200, ""},
		{"bad id", "/v1/agreements/-bad/cancellation", "", 400, "invalid_id"},
		{"long id", "/v1/agreements/" + strings.Repeat("a", 65) + "/cancellation", "", 400, "invalid_id"},
		{"query", "/v1/agreements/agreement-1/cancellation?actor=outsider", "", 400, "query_not_allowed"},
		{"empty query", "/v1/agreements/agreement-1/cancellation?", "", 400, "query_not_allowed"},
		{"body", "/v1/agreements/agreement-1/cancellation", `{"actor":"outsider"}`, 400, "body_not_allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &cancellationSpy{}
			h := NewTransferHandler(s, func(context.Context) (string, bool) { return "learner", true })
			mux := http.NewServeMux()
			h.Register(mux)
			req := httptest.NewRequest(http.MethodPut, tc.target, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.status || rec.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("response = %d %s", rec.Code, rec.Body)
			}
			if tc.status == 200 {
				var result transfer.CancellationResult
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || !result.Changed || result.Status != "canceled" || result.Revision != 2 {
					t.Fatalf("result = %+v, %v", result, err)
				}
				if !s.called || !s.deadline || s.cmd != (transfer.CancellationCommand{AgreementID: "agreement-1", ActorID: "learner"}) {
					t.Fatalf("call = %+v", s)
				}
			} else {
				if s.called {
					t.Fatal("invalid input called use case")
				}
				var result ErrorResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Code != tc.code {
					t.Fatalf("error = %+v, %v", result, err)
				}
			}
		})
	}
}

func TestCancellationWrappedErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{transfer.ErrNotFound, 404, "not_found"},
		{transfer.ErrForbidden, 403, "forbidden"},
		{transfer.ErrInvalidTransition, 409, "invalid_transition"},
		{transfer.ErrRetryable, 503, "transaction_retryable"},
		{transfer.ErrCommitUnconfirmed, 503, "commit_unconfirmed"},
		{transfer.ErrInvariant, 500, "internal_error"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			s := &cancellationSpy{err: fmt.Errorf("private details: %w", tc.err)}
			h := NewTransferHandler(s, func(context.Context) (string, bool) { return "author", true })
			h.LogError = func(context.Context, error) {}
			mux := http.NewServeMux()
			h.Register(mux)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/agreements/agreement-1/cancellation", nil))
			var body ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != tc.status || body.Code != tc.code || strings.Contains(body.Message, "private details") {
				t.Fatalf("response = %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestCancellationUnknownLengthBody(t *testing.T) {
	s := &cancellationSpy{}
	h := NewTransferHandler(s, func(context.Context) (string, bool) { return "author", true })
	mux := http.NewServeMux()
	h.Register(mux)
	body := strings.NewReader(strings.Repeat("x", 4096))
	req := httptest.NewRequest(http.MethodPut, "/v1/agreements/agreement-1/cancellation", body)
	req.ContentLength = -1
	req.TransferEncoding = []string{"chunked"}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 400 || s.called || body.Len() != 4095 {
		t.Fatalf("chunked body: status=%d called=%v unread=%d", rec.Code, s.called, body.Len())
	}
}
