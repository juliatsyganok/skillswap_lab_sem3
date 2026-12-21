//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"skillswap/internal/directory"
	"skillswap/internal/httpapi"
	"skillswap/internal/httpapp"
	"skillswap/internal/offeredit"
	"skillswap/internal/storage"
	"skillswap/migrations"
)

type scenario struct {
	db      *sql.DB
	handler http.Handler
}

func newScenario(t *testing.T) scenario {
	t.Helper()
	dsn := os.Getenv("SKILLSWAP_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set SKILLSWAP_TEST_DATABASE_URL")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { admin.Close() })
	var schema string
	if err := admin.QueryRow("SELECT 'mvp_' || replace(gen_random_uuid()::text,'-','')").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg = cfg.Copy()
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { db.Close() })
	if err := migrations.Apply(t.Context(), db, 0, true); err != nil {
		t.Fatal(err)
	}

	upstream := httptest.NewServer(directory.NewHandler(db))
	t.Cleanup(upstream.Close)
	config, err := httpapp.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	config.UpstreamURL = upstream.URL
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := storage.NewPostgresAgreementStore(db)
	server, err := httpapp.NewServer(config, logger, func(mux *http.ServeMux, deps httpapp.Dependencies) {
		registerOffers(mux, deps)
		registerRecommendations(mux, deps, db, nil, logger)
		registerEngagements(mux, deps, logger)
		registerAgreements(mux, db, config, logger)
		httpapi.RegisterPublication(mux, store, httpapp.ActorID)
		(&httpapi.OfferEditHandler{
			Service: offeredit.NewService(&offeredit.PostgresRepository{DB: db}),
			Actor: func(ctx context.Context) (string, bool) {
				id := httpapp.ActorID(ctx)
				return id, id != ""
			},
		}).Register(mux)
	}, httpapp.Stores{Agreements: store, Profiles: storage.NewPostgresProfileStore(db)})
	if err != nil {
		t.Fatal(err)
	}
	return scenario{db, server.Handler}
}

const (
	offers          = "/v1/offers"
	responses       = offers + "/mvp/responses"
	acceptance      = "/v1/engagements/reply/acceptance"
	publicationBody = `{"id":"mvp","skill":"go","format":"online","level":"advanced"}`
	replyBody       = `{"id":"reply","offer_version":1,"author_slot_id":"mvp-author","learner_slot_id":"mvp-learner"}`
)

func (s scenario) call(user, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Demo-User", user)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}
func (s scenario) expect(t *testing.T, user, method, path, body string, status int) map[string]any {
	t.Helper()
	w := s.call(user, method, path, body)
	if w.Code != status {
		t.Fatalf("%s %s as %s: got %d %s, want %d", method, path, user, w.Code, w.Body, status)
	}
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func (s scenario) exec(t *testing.T, q string) {
	t.Helper()
	if _, err := s.db.Exec(q); err != nil {
		t.Fatal(err)
	}
}
func (s scenario) checkState(t *testing.T, accepted, pending, reserved int) {
	t.Helper()
	var a, p, r, g int
	err := s.db.QueryRow(`SELECT
 (SELECT count(*) FROM responses WHERE offer_id='mvp' AND status='accepted'),
 (SELECT count(*) FROM responses WHERE offer_id='mvp' AND status='pending' AND agreement_id IS NULL),
 (SELECT count(*) FROM reservations WHERE slot_id LIKE 'mvp-%'),
 (SELECT count(*) FROM agreements WHERE id LIKE 'agreement-reply%')`).Scan(&a, &p, &r, &g)
	if err != nil || a != accepted || p != pending || r != reserved || g != accepted {
		t.Fatalf("accepted=%d pending=%d reservations=%d agreements=%d err=%v", a, p, r, g, err)
	}
}

func TestRecommendationUsesCompletionRating(t *testing.T) {
	s := newScenario(t)
	const path = "/v1/agreements/agreement-1/completion"
	source := storage.NewPostgresRecommendationSource(s.db)
	checkReputations := func(want map[string]int) {
		t.Helper()
		ratings, err := source.GetReputations(t.Context(), []string{"author", "learner", "mentor"})
		if err != nil || len(ratings) != len(want) {
			t.Fatalf("reputation = %v, error = %v, want %v", ratings, err, want)
		}
		for id, rating := range want {
			if ratings[id] != rating {
				t.Fatalf("reputation = %v, want %v", ratings, want)
			}
		}
	}
	checkAuthorLast := func(partial bool) {
		t.Helper()
		result := s.expect(t, "learner", "GET", "/v1/recommendations?limit=10", "", http.StatusOK)
		items, ok := result["items"].([]any)
		if !ok || len(items) != 5 || result["partial"] != partial {
			t.Fatalf("unexpected recommendations: %v", result)
		}
		last, ok := items[len(items)-1].(map[string]any)
		if !ok || last["id"] != "offer-1" {
			t.Fatalf("offer-1 should be last: %v", items)
		}
	}

	// Rating 5 from author belongs to learner, never to author.
	first := s.expect(t, "author", "POST", path, `{"summary":"Finished","rating":5}`, http.StatusOK)
	if first["changed"] != true {
		t.Fatalf("first: %v", first)
	}
	checkReputations(map[string]int{"learner": 5})

	// Give the otherwise equivalent mentor offers a reputation of 3.
	s.expect(t, "author", "POST", "/v1/agreements/agreement-2/completion", `{"summary":"Finished","rating":3}`, http.StatusOK)
	checkReputations(map[string]int{"learner": 5, "mentor": 3})
	checkAuthorLast(true)

	// The second party really records its own rating of the author.
	second := s.expect(t, "learner", "POST", path, `{"summary":"Other summary","rating":1}`, http.StatusOK)
	if second["changed"] != true || second["revision"] != float64(2) {
		t.Fatalf("second: %v", second)
	}
	checkReputations(map[string]int{"author": 1, "learner": 5, "mentor": 3})
	checkAuthorLast(false)

	repeat := s.expect(t, "learner", "POST", path, `{"summary":"Other summary","rating":1}`, http.StatusOK)
	if repeat["changed"] != false {
		t.Fatalf("repeat: %v", repeat)
	}
	conflict := s.expect(t, "learner", "POST", path, `{"summary":"Other summary","rating":5}`, http.StatusConflict)
	if conflict["code"] != "rating_conflict" {
		t.Fatalf("conflict: %v", conflict)
	}
	s.expect(t, "mentor", "POST", path, `{"summary":"Forbidden","rating":5}`, http.StatusForbidden)
	s.expect(t, "author", "POST", path, `{"summary":"Spoof","rating":5,"rated_id":"author"}`, http.StatusBadRequest)
	checkReputations(map[string]int{"author": 1, "learner": 5, "mentor": 3})

	// A second agreement contributes another received rating to author's average.
	s.expect(t, "mentor", "POST", "/v1/agreements/agreement-2/completion", `{"summary":"Finished","rating":3}`, http.StatusOK)
	checkReputations(map[string]int{"author": 2, "learner": 5, "mentor": 3})

	var count, reservations int
	err := s.db.QueryRow(`SELECT (SELECT count(*) FROM agreement_ratings),
		(SELECT count(*) FROM reservations WHERE agreement_id IN ('agreement-1', 'agreement-2'))`).Scan(&count, &reservations)
	if err != nil || count != 4 || reservations != 0 {
		t.Fatalf("ratings=%d reservations=%d err=%v", count, reservations, err)
	}
}

func TestLegacyCompletionRatingDoesNotAffectReputation(t *testing.T) {
	s := newScenario(t)
	s.exec(t, `DELETE FROM reservations WHERE agreement_id = 'agreement-1';
		UPDATE agreements SET status = 'completed', revision = 2,
		result_summary = 'Legacy completion', result_rating = 5 WHERE id = 'agreement-1'`)
	source := storage.NewPostgresRecommendationSource(s.db)
	ratings, err := source.GetReputations(t.Context(), []string{"author", "learner"})
	if err != nil || len(ratings) != 0 {
		t.Fatalf("legacy reputation = %v, error = %v", ratings, err)
	}
	s.expect(t, "learner", "POST", "/v1/agreements/agreement-1/completion", `{"summary":"Finished","rating":1}`, http.StatusOK)
	ratings, err = source.GetReputations(t.Context(), []string{"author", "learner"})
	if err != nil || len(ratings) != 1 || ratings["author"] != 1 {
		t.Fatalf("new reputation = %v, error = %v", ratings, err)
	}
}

func TestRecommendationCandidateVersion(t *testing.T) {
	s := newScenario(t)
	s.expect(t, "author", "POST", offers, publicationBody, 201)
	s.exec(t, "UPDATE offers SET description = 'updated' WHERE id = 'mvp'")

	source := storage.NewPostgresRecommendationSource(s.db)
	user, err := source.GetUser(t.Context(), "learner")
	if err != nil {
		t.Fatal(err)
	}
	candidates, err := source.GetCandidates(t.Context(), user, "go", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, offer := range candidates {
		if offer.ID == "mvp" {
			if offer.Version != 2 {
				t.Fatalf("candidate version = %d, want 2", offer.Version)
			}
			return
		}
	}
	t.Fatal("published offer missing from recommendations")
}

func TestPublicationToAgreement(t *testing.T) {
	s := newScenario(t)
	s.expect(t, "author", "POST", offers, `{"id":"mvp","author_id":"mentor","skill":"go","format":"online"}`, 400)
	s.expect(t, "unknown", "POST", offers, publicationBody, 404)
	s.expect(t, "author", "POST", offers, publicationBody, 201)
	s.expect(t, "author", "POST", offers, publicationBody, 200)
	s.expect(t, "mentor", "POST", offers, publicationBody, 409)
	s.expect(t, "author", "POST", offers, strings.Replace(publicationBody, "go", "sql", 1), 409)
	list := s.expect(t, "learner", "GET", offers+"?skill=go", "", 200)
	found := false
	for _, item := range list["items"].([]any) {
		o := item.(map[string]any)
		if o["id"] == "mvp" && o["version"] == float64(1) && o["author_id"] == "author" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing offer: %v", list)
	}
	s.expect(t, "author", "POST", responses, replyBody, 403)
	s.expect(t, "mentor", "POST", responses, replyBody, 409)
	s.expect(t, "learner", "POST", responses, replyBody, 201)
	s.expect(t, "learner", "POST", responses, replyBody, 200)
	s.expect(t, "learner", "POST", responses, strings.Replace(replyBody, "reply", "duplicate", 1), 409)
	s.expect(t, "learner", "PUT", acceptance, "", 403)
	s.expect(t, "mentor", "GET", "/v1/engagements/reply", "", 403)
	s.checkState(t, 0, 1, 0)
	result := s.expect(t, "author", "PUT", acceptance, "", 200)
	if result["changed"] != true || result["agreement_id"] != "agreement-reply" {
		t.Fatal(result)
	}
	again := s.expect(t, "author", "PUT", acceptance, "", 200)
	if again["changed"] != false || again["agreement_id"] != result["agreement_id"] {
		t.Fatal(again)
	}
	s.expect(t, "learner", "POST", responses, replyBody, 200)
	path := "/v1/agreements/" + result["agreement_id"].(string)
	s.expect(t, "mentor", "GET", path, "", 403)
	for _, user := range []string{"learner", "author"} {
		a := s.expect(t, user, "GET", path, "", 200)
		if a["status"] != "active" || a["initiator_slot_id"] != "mvp-author" || a["partner_slot_id"] != "mvp-learner" {
			t.Fatal(a)
		}
	}
	s.checkState(t, 1, 0, 2)
}

func TestStaleRecommendation(t *testing.T) {
	s := newScenario(t)
	s.expect(t, "author", "POST", offers, publicationBody, 201)
	s.exec(t, "UPDATE offers SET status='paused' WHERE id='mvp'")
	s.expect(t, "learner", "POST", responses, strings.Replace(replyBody, "1", "2", 1), 409)
	s.exec(t, "UPDATE offers SET status='active' WHERE id='mvp'")
	stale := s.expect(t, "learner", "POST", responses, replyBody, 409)
	if stale["code"] != "stale_offer" {
		t.Fatal(stale)
	}
	s.checkState(t, 0, 0, 0)
	s.expect(t, "learner", "POST", responses, strings.Replace(replyBody, "1", "3", 1), 201)
	s.exec(t, "UPDATE offers SET description='changed' WHERE id='mvp'")
	s.expect(t, "author", "PUT", acceptance, "", 409)
	s.checkState(t, 0, 1, 0)
}

func TestAcceptanceRollback(t *testing.T) {
	s := newScenario(t)
	s.expect(t, "author", "POST", offers, publicationBody, 201)
	s.expect(t, "learner", "POST", responses, replyBody, 201)
	// Fail the last SQL statement, after both reservations have been inserted.
	s.exec(t, `ALTER TABLE responses ADD CONSTRAINT fail_accept CHECK (id <> 'reply' OR status <> 'accepted')`)
	s.expect(t, "author", "PUT", acceptance, "", 500)
	s.checkState(t, 0, 1, 0)
	s.exec(t, "ALTER TABLE responses DROP CONSTRAINT fail_accept")
	s.expect(t, "author", "PUT", acceptance, "", 200)
	s.checkState(t, 1, 0, 2)
}

func TestConcurrentAcceptanceSharedSlot(t *testing.T) {
	s := newScenario(t)
	s.expect(t, "author", "POST", offers, publicationBody, 201)
	s.expect(t, "learner", "POST", responses, replyBody, 201)
	second := strings.NewReplacer("reply", "reply2", "mvp-learner", "mvp-mentor").Replace(replyBody)
	s.expect(t, "mentor", "POST", responses, second, 201)
	start := make(chan struct{})
	results := make(chan int, 2)
	for _, path := range []string{acceptance, "/v1/engagements/reply2/acceptance"} {
		go func() { <-start; results <- s.call("author", "PUT", path, "").Code }()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatalf("statuses %d %d", a, b)
	}
	s.checkState(t, 1, 1, 2)
}

func TestConcurrentRetries(t *testing.T) {
	s := newScenario(t)
	for _, step := range []struct{ user, method, path, body string }{
		{"author", "POST", offers, publicationBody},
		{"learner", "POST", responses, replyBody},
		{"author", "PUT", acceptance, ""},
	} {
		const requests = 8
		start := make(chan struct{})
		results := make(chan *httptest.ResponseRecorder, requests)
		for range requests {
			go func() { <-start; results <- s.call(step.user, step.method, step.path, step.body) }()
		}
		close(start)
		changes := 0
		for range requests {
			w := <-results
			if w.Code != 200 && w.Code != 201 {
				t.Fatalf("%s: %d %s", step.path, w.Code, w.Body)
			}
			var result struct {
				Changed bool `json:"changed"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Changed || w.Code == 201 {
				changes++
			}
		}
		if changes != 1 {
			t.Fatalf("%s: %d changes", step.path, changes)
		}
	}
	s.checkState(t, 1, 0, 2)
}

func TestPublicationEditInvalidatesResponse(t *testing.T) {
	s := newScenario(t)
	s.expect(t, "author", "POST", offers, publicationBody, 201)
	s.expect(t, "learner", "POST", responses, replyBody, 201)
	s.expect(t, "author", "GET", offers+"/mvp", "", 200)
	s.expect(t, "author", "PUT", offers+"/mvp", `{"expected_version":1,"description":"Updated lesson"}`, 200)
	s.expect(t, "author", "PUT", acceptance, "", 409)
	s.checkState(t, 0, 1, 0)
}

func TestRespondAgainAfterCancellation(t *testing.T) {
	s := newScenario(t)
	s.expect(t, "author", "POST", offers, publicationBody, 201)
	s.expect(t, "learner", "POST", responses, replyBody, 201)
	s.expect(t, "author", "PUT", acceptance, "", 200)
	s.expect(t, "author", "PUT", "/v1/agreements/agreement-reply/cancellation", "", 200)
	for _, path := range []string{offers, "/v1/recommendations"} {
		result := s.expect(t, "learner", "GET", path+"?skill=go", "", 200)
		found := false
		for _, item := range result["items"].([]any) {
			if item.(map[string]any)["id"] == "mvp" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing canceled offer in %s", path)
		}
	}
	s.expect(t, "learner", "POST", responses, replyBody, 200)
	s.expect(t, "learner", "POST", responses, strings.Replace(replyBody, "reply", "reply2", 1), 201)
	s.expect(t, "learner", "POST", responses, strings.Replace(replyBody, "reply", "reply3", 1), 409)
	s.expect(t, "author", "PUT", "/v1/engagements/reply2/acceptance", "", 200)
	s.checkState(t, 2, 0, 2)
}

func TestOffersDatabaseLockTimeout(t *testing.T) {
	s := newScenario(t)
	gate, err := s.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback()
	if _, err = gate.Exec("LOCK TABLE offers IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest("GET", offers, nil).WithContext(ctx)
	req.Header.Set("X-Demo-User", "learner")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { s.handler.ServeHTTP(w, req); close(done) }()
	select {
	case <-done:
		if w.Code != 504 {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request ignored deadline")
	}
	if err = gate.Rollback(); err != nil {
		t.Fatal(err)
	}
	s.expect(t, "learner", "GET", offers, "", 200)
}
