package ranking

import (
	"context"
	"io"
	"log/slog"
	"net"
	"reflect"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"skillswap/internal/rankingpb"
)

func int32Ptr(v int32) *int32 {
	return &v
}

func TestServerRankOrderingAndTieBreak(t *testing.T) {
	srv := NewServer(slog.New(slog.NewJSONHandler(io.Discard, nil)))

	// Input IDs are ordered 11, 12, 13, 14.
	// Expected scores:
	// - offer-12: 2*20 + 2*10 + 8 + (3*5 + 2) = 85
	// - offer-11: 1*20 + 3*10 + 8 + (4*5 + 2) = 80
	// - offer-14: 1*20 + 1*10 + 0 + (0*5 + 2) = 32 (known zero reputation)
	// - offer-13: 1*20 + 1*10 + 0 + 0         = 30 (unknown reputation)
	// And tie-break check: offer-15a vs offer-15b both score 30 -> 15a before 15b.
	resp, err := srv.Rank(context.Background(), &rankingpb.RankRequest{
		Candidates: []*rankingpb.Candidate{
			{Id: "offer-11", SkillLevel: 3, MutualSkills: 1, ExactFormat: true, Reputation: int32Ptr(4)},
			{Id: "offer-12", SkillLevel: 2, MutualSkills: 2, ExactFormat: true, Reputation: int32Ptr(3)},
			{Id: "offer-13", SkillLevel: 1, MutualSkills: 1, ExactFormat: false, Reputation: nil},
			{Id: "offer-14", SkillLevel: 1, MutualSkills: 1, ExactFormat: false, Reputation: int32Ptr(0)},
			{Id: "offer-15b", SkillLevel: 1, MutualSkills: 1, ExactFormat: false, Reputation: nil},
			{Id: "offer-15a", SkillLevel: 1, MutualSkills: 1, ExactFormat: false, Reputation: nil},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"offer-12", "offer-11", "offer-14", "offer-13", "offer-15a", "offer-15b"}
	if !reflect.DeepEqual(resp.GetRankedIds(), want) {
		t.Fatalf("got order %v, want %v", resp.GetRankedIds(), want)
	}
}

func TestServerRankValidation(t *testing.T) {
	srv := NewServer(nil)

	cases := []struct {
		name string
		req  *rankingpb.RankRequest
	}{
		{name: "nil request", req: nil},
		{name: "empty id", req: &rankingpb.RankRequest{Candidates: []*rankingpb.Candidate{{Id: ""}}}},
		{name: "duplicate id", req: &rankingpb.RankRequest{Candidates: []*rankingpb.Candidate{{Id: "offer-1"}, {Id: "offer-1"}}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.Rank(context.Background(), tc.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("got code %v (%v), want InvalidArgument", status.Code(err), err)
			}
		})
	}
}

func TestServerRankCanceled(t *testing.T) {
	srv := NewServer(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := srv.Rank(ctx, &rankingpb.RankRequest{
		Candidates: []*rankingpb.Candidate{{Id: "offer-1"}},
	})
	if status.Code(err) != codes.Canceled {
		t.Fatalf("got code %v (%v), want Canceled", status.Code(err), err)
	}
}

func TestServerRankOverGRPC(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lis.Close()

	grpcSrv := grpc.NewServer()
	rankingpb.RegisterRankingServiceServer(grpcSrv, NewServer(nil))
	go func() {
		_ = grpcSrv.Serve(lis)
	}()
	defer grpcSrv.Stop()

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	client := rankingpb.NewRankingServiceClient(conn)
	resp, err := client.Rank(context.Background(), &rankingpb.RankRequest{
		Candidates: []*rankingpb.Candidate{
			{Id: "offer-11", SkillLevel: 3, MutualSkills: 1, ExactFormat: true, Reputation: int32Ptr(3)},
			{Id: "offer-13", SkillLevel: 3, MutualSkills: 2, ExactFormat: true, Reputation: int32Ptr(5)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"offer-13", "offer-11"}
	if !reflect.DeepEqual(resp.GetRankedIds(), want) {
		t.Fatalf("got %v, want %v", resp.GetRankedIds(), want)
	}
}
