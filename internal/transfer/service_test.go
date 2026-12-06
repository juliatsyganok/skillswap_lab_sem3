package transfer

import (
	"context"
	"errors"
	"testing"
)

type stubRepo struct {
	calls  int
	result Result
	err    error
}

func (s *stubRepo) Cancel(_ context.Context, _ CancellationCommand) (CancellationResult, error) {
	s.calls++
	return CancellationResult{Result: s.result, Changed: true}, s.err
}

func (s *stubRepo) Complete(_ context.Context, _ CompletionCommand) (CompletionResult, error) {
	return CompletionResult{}, s.err
}

func (s *stubRepo) Transfer(_ context.Context, _ Command) (Result, error) {
	s.calls++
	return s.result, s.err
}
func (s *stubRepo) GetAgreement(_ context.Context, _, _ string) (Result, error) {
	return s.result, s.err
}
func (s *stubRepo) GetCommand(_ context.Context, _, _ string) (Result, error) { return s.result, s.err }
func TestTransferValidation(t *testing.T) {
	repo := &stubRepo{}
	svc := NewService(repo)
	_, err := svc.Transfer(context.Background(), Command{ActorID: "u1", AgreementID: "a1", CommandID: "cmd1", ProposalID: "p1"})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected invalid request, got %v", err)
	}
	if repo.calls != 0 {
		t.Fatal("repository called for invalid command")
	}
}

func TestCancellationValidation(t *testing.T) {
	for _, cmd := range []CancellationCommand{{AgreementID: "agreement-1"}, {ActorID: "author"}, {AgreementID: " ", ActorID: "author"}, {AgreementID: "agreement-1", ActorID: " "}} {
		repo := &stubRepo{}
		if _, err := NewService(repo).Cancel(context.Background(), cmd); !errors.Is(err, ErrInvalidRequest) || repo.calls != 0 {
			t.Fatalf("invalid cancellation = %v, repository calls = %d", err, repo.calls)
		}
	}
}
func TestTransferCallsRepository(t *testing.T) {
	repo := &stubRepo{result: Result{AgreementID: "a1", Revision: 2}}
	result, err := NewService(repo).Transfer(context.Background(), Command{ActorID: "u1", AgreementID: "a1", CommandID: "cmd1", ProposalID: "p1", ExpectedRevision: 1})
	if err != nil || result.Revision != 2 || repo.calls != 1 {
		t.Fatalf("result=%+v err=%v calls=%d", result, err, repo.calls)
	}
}
