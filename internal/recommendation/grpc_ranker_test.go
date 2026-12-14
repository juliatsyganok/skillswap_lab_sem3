package recommendation

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"reflect"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"skillswap/internal/ranking"
	"skillswap/internal/rankingpb"
)

type stubRankingServer struct {
	rankingpb.UnimplementedRankingServiceServer
	fn func(context.Context, *rankingpb.RankRequest) (*rankingpb.RankResponse, error)
}

func (s *stubRankingServer) Rank(
	ctx context.Context,
	req *rankingpb.RankRequest,
) (*rankingpb.RankResponse, error) {
	return s.fn(ctx, req)
}

func startTestGRPCRanking(
	t *testing.T,
	srv rankingpb.RankingServiceServer,
) (string, *grpc.Server, *grpc.ClientConn) {
	t.Helper()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	grpcSrv := grpc.NewServer()
	rankingpb.RegisterRankingServiceServer(grpcSrv, srv)

	go func() {
		_ = grpcSrv.Serve(lis)
	}()
	t.Cleanup(grpcSrv.Stop)

	conn, err := grpc.NewClient(
		lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return lis.Addr().String(), grpcSrv, conn
}

func TestGRPCRankerSuccessAndMetadata(t *testing.T) {
	var seenReqID string
	var seenReputationNil bool
	var seenReputationVal int32

	realSrv := ranking.NewServer(nil)
	_, _, conn := startTestGRPCRanking(t, &stubRankingServer{
		fn: func(ctx context.Context, req *rankingpb.RankRequest) (*rankingpb.RankResponse, error) {
			if md, ok := metadata.FromIncomingContext(ctx); ok {
				if vals := md.Get("x-request-id"); len(vals) > 0 {
					seenReqID = vals[0]
				}
			}
			for _, c := range req.GetCandidates() {
				if c.GetId() == "11" && c.Reputation == nil {
					seenReputationNil = true
				}
				if c.GetId() == "13" && c.Reputation != nil {
					seenReputationVal = *c.Reputation
				}
			}
			return realSrv.Rank(ctx, req)
		},
	})

	ranker, err := NewGRPCRanker(
		rankingpb.NewRankingServiceClient(conn),
		GRPCRankerConfig{
			Timeout:       time.Second,
			AllowFallback: true,
			RequestID:     func(context.Context) string { return "req-42" },
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	rep5 := 5
	res, err := ranker.Rank(context.Background(), []Candidate{
		{ID: "11", SkillLevel: 3, MutualSkills: 1, ExactFormat: true, Reputation: nil},
		{ID: "12", SkillLevel: 2, MutualSkills: 2, ExactFormat: true, Reputation: &rep5},
		{ID: "13", SkillLevel: 3, MutualSkills: 2, ExactFormat: true, Reputation: &rep5},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if res.Fallback {
		t.Fatal("expected remote ranking (Fallback=false)")
	}
	if seenReqID != "req-42" {
		t.Fatalf("expected x-request-id req-42, got %q", seenReqID)
	}
	if !seenReputationNil || seenReputationVal != 5 {
		t.Fatalf("reputation presence mismatch: nil=%v val=%d", seenReputationNil, seenReputationVal)
	}

	want := []string{"13", "12", "11"}
	if !reflect.DeepEqual(res.IDs, want) {
		t.Fatalf("got %v, want %v", res.IDs, want)
	}
}

func TestGRPCRankerRejectsCorruptedPermutations(t *testing.T) {
	badResponses := []struct {
		name string
		ids  []string
	}{
		{name: "unknown id", ids: []string{"11", "12", "unknown"}},
		{name: "duplicate id", ids: []string{"11", "11", "13"}},
		{name: "missing id", ids: []string{"11", "12"}},
		{name: "extra id", ids: []string{"11", "12", "13", "14"}},
	}

	candidates := []Candidate{
		{ID: "11", SkillLevel: 1},
		{ID: "12", SkillLevel: 2},
		{ID: "13", SkillLevel: 3},
	}

	for _, tc := range badResponses {
		t.Run(tc.name, func(t *testing.T) {
			_, _, conn := startTestGRPCRanking(t, &stubRankingServer{
				fn: func(context.Context, *rankingpb.RankRequest) (*rankingpb.RankResponse, error) {
					return &rankingpb.RankResponse{RankedIds: tc.ids}, nil
				},
			})

			client := rankingpb.NewRankingServiceClient(conn)

			strict, err := NewGRPCRanker(client, GRPCRankerConfig{
				Timeout:       time.Second,
				AllowFallback: false,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := strict.Rank(context.Background(), candidates); !errors.Is(err, ErrInvalidRanking) {
				t.Fatalf("strict mode: got %v, want ErrInvalidRanking", err)
			}

			withFallback, err := NewGRPCRanker(client, GRPCRankerConfig{
				Timeout:       time.Second,
				AllowFallback: true,
				Logger:        slog.New(slog.NewJSONHandler(io.Discard, nil)),
			})
			if err != nil {
				t.Fatal(err)
			}
			res, err := withFallback.Rank(context.Background(), candidates)
			if err != nil {
				t.Fatalf("fallback mode failed: %v", err)
			}
			if !res.Fallback {
				t.Fatal("expected Fallback=true on invalid permutation")
			}
			wantFallback := []string{"13", "12", "11"}
			if !reflect.DeepEqual(res.IDs, wantFallback) {
				t.Fatalf("got %v, want %v", res.IDs, wantFallback)
			}
		})
	}
}

func TestGRPCRankerUnavailableAndRecovery(t *testing.T) {
	_, grpcSrv, conn := startTestGRPCRanking(t, ranking.NewServer(nil))

	ranker, err := NewGRPCRanker(
		rankingpb.NewRankingServiceClient(conn),
		GRPCRankerConfig{
			Timeout:       300 * time.Millisecond,
			AllowFallback: true,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	candidates := []Candidate{
		{ID: "11", SkillLevel: 3, MutualSkills: 1, ExactFormat: true},
		{ID: "12", SkillLevel: 2, MutualSkills: 2, ExactFormat: true},
	}

	// While server is up: remote ranking puts 12 before 11 (mutual*20 dominates).
	upRes, err := ranker.Rank(context.Background(), candidates)
	if err != nil || upRes.Fallback {
		t.Fatalf("expected remote success, got %+v, err=%v", upRes, err)
	}
	if !reflect.DeepEqual(upRes.IDs, []string{"12", "11"}) {
		t.Fatalf("remote order got %v, want [12 11]", upRes.IDs)
	}

	// Stop server: fallback puts 11 before 12 (LocalRanker weights skill*10 > mutual*5).
	grpcSrv.Stop()

	downRes, err := ranker.Rank(context.Background(), candidates)
	if err != nil || !downRes.Fallback {
		t.Fatalf("expected fallback result, got %+v, err=%v", downRes, err)
	}
	if !reflect.DeepEqual(downRes.IDs, []string{"11", "12"}) {
		t.Fatalf("fallback order got %v, want [11 12]", downRes.IDs)
	}

	// Strict mode returns ErrRankingUnavailable when server is stopped.
	strict, err := NewGRPCRanker(
		rankingpb.NewRankingServiceClient(conn),
		GRPCRankerConfig{
			Timeout:       300 * time.Millisecond,
			AllowFallback: false,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strict.Rank(context.Background(), candidates); !errors.Is(err, ErrRankingUnavailable) {
		t.Fatalf("got %v, want ErrRankingUnavailable", err)
	}
}

func TestGRPCRankerRPCTimeoutFallsBackWithinParentBudget(t *testing.T) {
	_, _, conn := startTestGRPCRanking(t, &stubRankingServer{
		fn: func(ctx context.Context, _ *rankingpb.RankRequest) (*rankingpb.RankResponse, error) {
			select {
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			case <-time.After(2 * time.Second):
				return &rankingpb.RankResponse{}, nil
			}
		},
	})

	ranker, err := NewGRPCRanker(
		rankingpb.NewRankingServiceClient(conn),
		GRPCRankerConfig{
			Timeout:       50 * time.Millisecond,
			AllowFallback: true,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	parentCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	res, err := ranker.Rank(parentCtx, []Candidate{
		{ID: "11", SkillLevel: 1},
		{ID: "12", SkillLevel: 2},
	})
	if err != nil {
		t.Fatalf("expected fallback after short RPC timeout, got %v", err)
	}
	if !res.Fallback {
		t.Fatal("expected Fallback=true on RPC timeout")
	}
	if !reflect.DeepEqual(res.IDs, []string{"12", "11"}) {
		t.Fatalf("got %v, want [12 11]", res.IDs)
	}
}

func TestGRPCRankerParentCancelStopsRPCWithoutFallback(t *testing.T) {
	started := make(chan struct{})
	srvCanceled := make(chan struct{})

	_, _, conn := startTestGRPCRanking(t, &stubRankingServer{
		fn: func(ctx context.Context, _ *rankingpb.RankRequest) (*rankingpb.RankResponse, error) {
			close(started)
			<-ctx.Done()
			close(srvCanceled)
			return nil, status.FromContextError(ctx.Err()).Err()
		},
	})

	ranker, err := NewGRPCRanker(
		rankingpb.NewRankingServiceClient(conn),
		GRPCRankerConfig{
			Timeout:       5 * time.Second,
			AllowFallback: true,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)

	go func() {
		_, err := ranker.Rank(ctx, []Candidate{{ID: "11", SkillLevel: 1}})
		errCh <- err
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("RPC did not reach ranking server")
	}

	cancel()

	select {
	case <-srvCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("ranking server did not observe cancellation")
	}

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("client did not return after cancel")
	}
}

func TestServiceDistinctPartialAndFallbackOutcomes(t *testing.T) {
	_, grpcSrv, conn := startTestGRPCRanking(t, ranking.NewServer(nil))

	ranker, err := NewGRPCRanker(
		rankingpb.NewRankingServiceClient(conn),
		GRPCRankerConfig{
			Timeout:       300 * time.Millisecond,
			AllowFallback: true,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// Outcome 1: Remote ranking OK + optional reputation failed -> Partial=true, Fallback=false.
	srcPartial := fixture()
	srcPartial.reputationErr = errors.New("reputation store down")

	svcPartial := newTestService(t, srcPartial, ranker, 2)
	resPartial, err := svcPartial.Search(context.Background(), Query{ActorID: "learner", Limit: 10})
	if err != nil {
		t.Fatalf("partial remote search failed: %v", err)
	}
	if !resPartial.Partial || resPartial.Fallback {
		t.Fatalf("expected Partial=true, Fallback=false; got Partial=%v Fallback=%v", resPartial.Partial, resPartial.Fallback)
	}
	if len(resPartial.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(resPartial.Items))
	}

	// Outcome 2: Remote ranking stopped + all features known -> Partial=false, Fallback=true.
	grpcSrv.Stop()

	srcFull := fixture()
	svcFallback := newTestService(t, srcFull, ranker, 2)
	resFallback, err := svcFallback.Search(context.Background(), Query{ActorID: "learner", Limit: 10})
	if err != nil {
		t.Fatalf("fallback search failed: %v", err)
	}
	if resFallback.Partial || !resFallback.Fallback {
		t.Fatalf("expected Partial=false, Fallback=true; got Partial=%v Fallback=%v", resFallback.Partial, resFallback.Fallback)
	}
	if !reflect.DeepEqual(resultIDs(resFallback), []string{"13", "11", "12"}) {
		t.Fatalf("unexpected fallback items: %v", resultIDs(resFallback))
	}
}

func TestGRPCRankerReusesSingleConnConcurrently(t *testing.T) {
	_, _, conn := startTestGRPCRanking(t, ranking.NewServer(nil))

	ranker, err := NewGRPCRanker(
		rankingpb.NewRankingServiceClient(conn),
		GRPCRankerConfig{
			Timeout:       time.Second,
			AllowFallback: false,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	svc := newTestService(t, fixture(), ranker, 2)

	var wg sync.WaitGroup
	errs := make(chan error, 8)

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := svc.Search(context.Background(), Query{ActorID: "learner", Limit: 2})
			if err != nil {
				errs <- err
				return
			}
			if res.Fallback || !reflect.DeepEqual(resultIDs(res), []string{"13", "11"}) {
				errs <- errors.New("unexpected concurrent search result")
			}
		}()
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
