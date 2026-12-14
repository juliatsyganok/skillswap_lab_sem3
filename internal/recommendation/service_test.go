package recommendation

import (
	"context"
	"errors"
	"reflect"
	"skillswap/domain"
	"testing"
)

type testSource struct {
	user                                  domain.User
	offers                                []domain.Offer
	profiles                              map[string]domain.User
	reputations                           map[string]int
	catalogErr, profileErr, reputationErr error
}

func (s *testSource) GetUser(ctx context.Context, id string) (domain.User, error) {
	return s.user, ctx.Err()
}
func (s *testSource) GetCandidates(ctx context.Context, u domain.User, skill string, window int) ([]domain.Offer, error) {
	if s.catalogErr != nil {
		return nil, s.catalogErr
	}
	return s.offers, ctx.Err()
}
func (s *testSource) GetProfiles(ctx context.Context, ids []string) (map[string]domain.User, error) {
	if s.profileErr != nil {
		return nil, s.profileErr
	}
	m := map[string]domain.User{}
	for _, id := range ids {
		if v, ok := s.profiles[id]; ok {
			m[id] = v
		}
	}
	return m, ctx.Err()
}
func (s *testSource) GetReputations(ctx context.Context, ids []string) (map[string]int, error) {
	if s.reputationErr != nil {
		return nil, s.reputationErr
	}
	m := map[string]int{}
	for _, id := range ids {
		if v, ok := s.reputations[id]; ok {
			m[id] = v
		}
	}
	return m, ctx.Err()
}

type testRanker struct {
	ids  []string
	seen []Candidate
}

func (r *testRanker) Rank(ctx context.Context, c []Candidate) (RankResult, error) {
	r.seen = append([]Candidate(nil), c...)
	return RankResult{IDs: r.ids}, ctx.Err()
}
func fixture() *testSource {
	u := domain.User{ID: "learner", Offers: []domain.Skill{{Name: "python"}}, Needs: []domain.Skill{{Name: "go"}}, Format: domain.FormatOnline}
	offer := func(id, a string) domain.Offer {
		return domain.Offer{ID: id, AuthorID: a, Skill: domain.Skill{Name: "go", Level: domain.LevelAdvanced}, WantsInReturn: []domain.Skill{{Name: "python"}}, Format: domain.FormatOnline, Status: domain.OfferActive}
	}
	excluded := offer("10", "author-c")
	excluded.Status = domain.OfferClosed
	return &testSource{user: u, offers: []domain.Offer{offer("11", "author-a"), offer("12", "author-a"), offer("13", "author-b"), excluded}, profiles: map[string]domain.User{"author-a": {ID: "author-a"}, "author-b": {ID: "author-b"}, "author-c": {ID: "author-c"}}, reputations: map[string]int{"author-a": 3, "author-b": 5, "author-c": 5}}
}
func newTestService(t *testing.T, s Source, r Ranker, w int) *Service {
	t.Helper()
	v, e := NewService(s, r, Config{Window: 100, Workers: w, BatchSize: 1})
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func resultIDs(r Result) []string {
	ids := []string{}
	for _, o := range r.Items {
		ids = append(ids, o.ID)
	}
	return ids
}
func TestRankingBeforePagination(t *testing.T) {
	r := &testRanker{ids: []string{"13", "11", "12"}}
	s := newTestService(t, fixture(), r, 4)
	for _, tc := range []struct {
		offset int
		want   []string
	}{{0, []string{"13", "11"}}, {2, []string{"12"}}} {
		v, e := s.Search(context.Background(), Query{ActorID: "learner", Limit: 2, Offset: tc.offset})
		if e != nil || !reflect.DeepEqual(resultIDs(v), tc.want) {
			t.Fatalf("page: %v, %v", resultIDs(v), e)
		}
	}
	if len(r.seen) != 3 {
		t.Fatal("expected three candidates")
	}
	for _, c := range r.seen {
		if c.ID == "10" {
			t.Fatal("excluded offer reached ranker")
		}
	}
}
func TestSequentialAndConcurrentEqual(t *testing.T) {
	f := fixture()
	q := Query{ActorID: "learner", Limit: 10}
	a, e := newTestService(t, f, LocalRanker{}, 1).Search(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	b, e := newTestService(t, f, LocalRanker{}, 4).Search(context.Background(), q)
	if e != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("results differ: %v", e)
	}
}
func TestOptionalFeatureFailure(t *testing.T) {
	f := fixture()
	f.reputationErr = errors.New("reputation unavailable")
	r, e := newTestService(t, f, LocalRanker{}, 4).Search(context.Background(), Query{ActorID: "learner", Limit: 10})
	if e != nil || !r.Partial || len(r.Items) != 3 {
		t.Fatalf("expected partial result: %v %v", r, e)
	}
}
func TestMissingMandatoryProfile(t *testing.T) {
	f := fixture()
	delete(f.profiles, "author-a")
	r, e := newTestService(t, f, LocalRanker{}, 4).Search(context.Background(), Query{ActorID: "learner", Limit: 10})
	if e != nil || !r.Partial || !reflect.DeepEqual(resultIDs(r), []string{"13"}) {
		t.Fatalf("unexpected result: %v %v", r, e)
	}
}
func TestCatalogFailure(t *testing.T) {
	f := fixture()
	f.catalogErr = domain.ErrStorageUnavailable
	_, e := newTestService(t, f, LocalRanker{}, 4).Search(context.Background(), Query{ActorID: "learner", Limit: 10})
	if !errors.Is(e, domain.ErrStorageUnavailable) {
		t.Fatal(e)
	}
}
func TestInvalidRanking(t *testing.T) {
	for _, ids := range [][]string{{"11", "11", "13"}, {"11", "12", "unknown"}, {"11", "12"}} {
		_, e := newTestService(t, fixture(), &testRanker{ids: ids}, 4).Search(context.Background(), Query{ActorID: "learner", Limit: 10})
		if !errors.Is(e, ErrInvalidRanking) {
			t.Fatalf("invalid ranking accepted: %v, %v", ids, e)
		}
	}
}
func TestCanceledSearch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e := newTestService(t, fixture(), LocalRanker{}, 4).Search(ctx, Query{ActorID: "learner", Limit: 10})
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
