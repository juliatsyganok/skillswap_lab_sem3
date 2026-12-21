//go:build integration

package main

import (
	"context"
	"fmt"
	"reflect"
	"skillswap/domain"
	"skillswap/internal/recommendation"
	"skillswap/internal/storage"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type measuredSource struct {
	recommendation.Source
	active, peak atomic.Int64
}

func (s *measuredSource) enter() func() {
	n := s.active.Add(1)
	for p := s.peak.Load(); n > p; p = s.peak.Load() {
		if s.peak.CompareAndSwap(p, n) {
			break
		}
	}
	return func() { s.active.Add(-1) }
}
func (s *measuredSource) GetProfiles(ctx context.Context, ids []string) (map[string]domain.User, error) {
	defer s.enter()()
	return s.Source.GetProfiles(ctx, ids)
}
func (s *measuredSource) GetReputations(ctx context.Context, ids []string) (map[string]int, error) {
	defer s.enter()()
	return s.Source.GetReputations(ctx, ids)
}
func (s *measuredSource) GetUser(ctx context.Context, id string) (domain.User, error) {
	defer s.enter()()
	return s.Source.GetUser(ctx, id)
}
func (s *measuredSource) GetCandidates(ctx context.Context, u domain.User, skill string, window int) ([]domain.Offer, error) {
	defer s.enter()()
	return s.Source.GetCandidates(ctx, u, skill, window)
}

type checkingRanker struct {
	expected []recommendation.Candidate
	capture  bool
}

func (r *checkingRanker) Rank(ctx context.Context, c []recommendation.Candidate) (recommendation.RankResult, error) {
	if r.capture {
		r.expected = append([]recommendation.Candidate(nil), c...)
	} else if !reflect.DeepEqual(r.expected, c) {
		return recommendation.RankResult{}, fmt.Errorf("features differ from sequential baseline")
	}
	return (recommendation.LocalRanker{}).Rank(ctx, c)
}
func TestRecommendationWorkersMeasurement(t *testing.T) {
	sc := newScenario(t)
	db := sc.db
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(8)
	// Isolated schema; unique skill excludes the ordinary demo offers.
	for _, q := range []string{
		`INSERT INTO profiles(id,offers,needs,format) VALUES ('bench-client','[{"Name":"python"}]','[{"Name":"bench-go"}]','online')`,
		`INSERT INTO profiles(id,offers,needs,format) SELECT 'bench-author-'||i,'[{"Name":"bench-go"}]','[{"Name":"python"}]','online' FROM generate_series(1,100) i`,
		`INSERT INTO offers(id,author_id,skill_name,skill_level,wants_in_return,format,status) SELECT 'bench-offer-'||i,'bench-author-'||i,'bench-go','advanced','[{"Name":"python"}]','online','active' FROM generate_series(1,100) i`,
		`INSERT INTO agreements(id,initiator_id,partner_id,status,result_summary,result_rating) SELECT 'bench-agreement-'||i,'bench-client','bench-author-'||i,'completed','benchmark',1+i%5 FROM generate_series(1,100) i`,
		`INSERT INTO agreement_ratings(agreement_id,rater_id,rated_id,rating) SELECT 'bench-agreement-'||i,'bench-client','bench-author-'||i,1+i%5 FROM generate_series(1,100) i`,
	} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	source := storage.NewPostgresRecommendationSource(db)
	rank := &checkingRanker{capture: true}
	query := recommendation.Query{ActorID: "bench-client", Skill: "bench-go", Limit: 100}
	base, err := recommendation.NewService(source, rank, recommendation.Config{Window: 100, BatchSize: 10, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	expected, err := base.Search(ctx, query)
	cancel()
	if err != nil || len(expected.Items) != 100 || expected.Partial {
		t.Fatalf("baseline: items=%d partial=%v err=%v", len(expected.Items), expected.Partial, err)
	}
	rank.capture = false
	fmt.Println("workers,clients,repeat,requests,errors,p50_ms,p95_ms,success_rps,peak_storage_calls,peak_pool_in_use")
	for _, clients := range []int{1, 8} {
		for _, workers := range []int{1, 2, 4, 8, 16} {
			measured := &measuredSource{Source: source}
			svc, err := recommendation.NewService(measured, rank, recommendation.Config{Window: 100, BatchSize: 10, Workers: workers})
			if err != nil {
				t.Fatal(err)
			}
			run := func() (time.Duration, error) {
				start := time.Now()
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				defer cancel()
				got, err := svc.Search(ctx, query)
				if err == nil && !reflect.DeepEqual(expected, got) {
					err = fmt.Errorf("result differs from baseline")
				}
				return time.Since(start), err
			}
			for i := 0; i < 5; i++ {
				if _, err := run(); err != nil {
					t.Fatal(err)
				}
			}
			for repeat := 1; repeat <= 3; repeat++ {
				measured.peak.Store(0)
				const requests = 120
				times := make([]time.Duration, requests)
				errs := make([]error, requests)
				var wg sync.WaitGroup
				startGate := make(chan struct{})
				done := make(chan struct{})
				var sampler sync.WaitGroup
				var peakPool atomic.Int64
				sampler.Add(1)
				go func() {
					defer sampler.Done()
					tick := time.NewTicker(time.Millisecond)
					defer tick.Stop()
					for {
						select {
						case <-done:
							return
						case <-tick.C:
							n := int64(db.Stats().InUse)
							if n > peakPool.Load() {
								peakPool.Store(n)
							}
						}
					}
				}()
				for c := 0; c < clients; c++ {
					wg.Add(1)
					go func(c int) {
						defer wg.Done()
						<-startGate
						for i := c; i < requests; i += clients {
							times[i], errs[i] = run()
						}
					}(c)
				}
				start := time.Now()
				close(startGate)
				wg.Wait()
				elapsed := time.Since(start)
				close(done)
				sampler.Wait()
				fail := 0
				for _, err := range errs {
					if err != nil {
						fail++
						t.Log(err)
					}
				}
				sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
				fmt.Printf("%d,%d,%d,%d,%d,%.3f,%.3f,%.2f,%d,%d\n", workers, clients, repeat, requests, fail, float64(times[59])/1e6, float64(times[113])/1e6, float64(requests-fail)/elapsed.Seconds(), measured.peak.Load(), peakPool.Load())
				if fail > 0 {
					t.Errorf("workers=%d clients=%d: %d failed requests", workers, clients, fail)
				}
			}
		}
	}
}
