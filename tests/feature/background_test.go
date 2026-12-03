package feature_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spatie/freek-dev-go/services"
	"github.com/spatie/freek-dev-go/tests"
	analytics "github.com/spatie/laravel-analytics-go"
	health "github.com/spatie/laravel-health-go"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	data "google.golang.org/api/analyticsdata/v1beta"
	"google.golang.org/api/option"
)

func TestDisabledBackgroundTicksDoNotNeedSharedTablesOrContactProviders(t *testing.T) {
	client := tests.New(t)
	for _, table := range []string{"rust_cache", "rust_cache_locks", "rust_edge_invalidations"} {
		if _, err := db.Exec(client.Context(), "DROP TABLE "+table); err != nil {
			t.Fatal(err)
		}
	}
	http := httpclienttest.New(client).PreventStrayRequests()
	for _, tick := range services.BackgroundTicks() {
		if !tick.When(laravel.Host{Kind: laravel.HostServer}) || tick.When(laravel.Host{Kind: laravel.HostWorker}) || tick.When(laravel.Host{Kind: laravel.HostCommand}) {
			t.Fatalf("%s is not server-only", tick.Name)
		}
		if err := client.Tick(tick.Name); err != nil {
			t.Fatal(err)
		}
	}
	if err := services.RequestEdgePurge(client.Context()); err != nil {
		t.Fatal(err)
	}
	http.AssertNothingSent()
}

func TestEdgePurgePersistsEditsThroughCooldownFailureAndInFlightChanges(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_EDGE_PURGES": "true", "GO_CLOUD_API_TOKEN": "fake-preview-token", "GO_CLOUD_ENVIRONMENT_ID": "env-a35f041b-3e1c-466f-929a-ed206b26d076"})).TravelTo(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	ctx := client.Context()
	target := "https://cloud.laravel.com/api/environments/env-a35f041b-3e1c-466f-929a-ed206b26d076/purge-edge-cache"
	if err := db.Table("rust_edge_invalidations").Insert(ctx, db.Values{"target": "https://live.example.test/purge", "generation": 9, "purged_generation": 0, "available_at": 0}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	http := httpclienttest.New(client).PreventStrayRequests().Respond(target, httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		calls++
		if req.Method != "POST" || req.Header.Get("Authorization") != "Bearer fake-preview-token" {
			t.Error("purge did not use the dedicated preview credential")
		}
		if calls == 1 {
			if err := services.RequestEdgePurge(ctx); err != nil {
				t.Error(err)
			}
			if err := client.Tick("blog:edge-purge"); err != nil {
				t.Error(err)
			}
		}
		if calls == 2 {
			return httpclienttest.Status(503)
		}
		return httpclienttest.JSON(map[string]any{})
	}))
	if err := services.RequestEdgePurge(ctx); err != nil {
		t.Fatal(err)
	}
	client.Travel(10 * time.Second)
	if err := services.RequestEdgePurge(ctx); err != nil {
		t.Fatal(err)
	}
	client.Travel(54 * time.Second)
	if err := client.Tick("blog:edge-purge"); err != nil {
		t.Fatal(err)
	}
	http.AssertNothingSent()
	client.Travel(time.Second)
	if err := client.Tick("blog:edge-purge"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_edge_invalidations", db.Values{"target": target, "generation": 3, "purged_generation": 2, "owner": nil})
	if calls != 1 {
		t.Fatalf("concurrent claimant bypassed reservation: %d requests", calls)
	}
	client.Travel(64 * time.Second)
	if err := client.Tick("blog:edge-purge"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("provider cooldown was not respected")
	}
	client.Travel(time.Second)
	if err := client.Tick("blog:edge-purge"); err == nil {
		t.Fatal("failed purge was reported as successful")
	}
	client.AssertDatabaseHas("rust_edge_invalidations", db.Values{"target": target, "generation": 3, "purged_generation": 2})
	client.Travel(65 * time.Second)
	if err := client.Tick("blog:edge-purge"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_edge_invalidations", db.Values{"target": target, "generation": 3, "purged_generation": 3})
	client.AssertDatabaseHas("rust_edge_invalidations", db.Values{"target": "https://live.example.test/purge", "generation": 9, "purged_generation": 0, "available_at": 0})
	if calls != 3 {
		t.Fatalf("purge request count = %d, want 3", calls)
	}
}

func TestPopularRefreshUsesBrusselsSlotsAndKeepsRustRankingUntouched(t *testing.T) {
	var calls atomic.Int64
	var empty atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var report data.RunReportRequest
		if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
			t.Error(err)
		}
		if report.Limit != 200 || report.DateRanges[0].StartDate != "2026-02-27" || report.DateRanges[0].EndDate != "2026-03-29" {
			t.Errorf("wrong popular report: %+v", report)
		}
		response := data.RunReportResponse{}
		if !empty.Load() {
			for _, values := range [][]string{{"freek.dev/41-old?one", "140"}, {"https://freek.dev/41-new?two", "130"}, {"freek.dev/42-other", "250"}, {"freek.dev/43-draft", "999"}, {"freek.dev/44-archived", "900"}} {
				response.Rows = append(response.Rows, &data.Row{DimensionValues: []*data.DimensionValue{{Value: "Provider title"}, {Value: values[0]}}, MetricValues: []*data.MetricValue{{Value: values[1]}}})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()
	provider, err := data.NewService(context.Background(), option.WithEndpoint(server.URL+"/"), option.WithHTTPClient(server.Client()), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	client := tests.New(t, laraveltest.OptionFunc(func(t testing.TB, options *laravel.Options) {
		for i, installed := range options.Packages {
			if _, ok := installed.(services.AnalyticsPackage); ok {
				options.Packages[i] = analytics.New(func(c *analytics.Config) { c.PropertyID, c.Service, c.CacheLifetime = "123", provider, 0 })
			}
		}
	})).TravelTo(time.Date(2026, 3, 29, 1, 59, 0, 0, time.UTC))
	ctx := client.Context()
	for _, row := range []db.Values{
		{"id": 41, "title": "Aggregated winner", "slug": "winner", "published": true},
		{"id": 42, "title": "Runner up", "slug": "second", "published": true},
		{"id": 43, "title": "Private draft", "slug": "draft"},
		{"id": 44, "title": "Archived post", "slug": "archived", "published": true, "archived": true},
	} {
		if err := db.Table("posts").Insert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Table("rust_cache").Insert(ctx, db.Values{"key": "freekdev_cache_freekdev.popular-posts.v1", "value": "[42,41]", "expiration": "2026-03-30 12:00:00"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("rust_cache_locks").Insert(ctx, db.Values{"key": "rust-expired-lock", "owner": "rust-owner", "expiration": "2020-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	settings := services.From(ctx)
	settings.PopularRefresh = true
	if err := client.Tick("blog:popular-posts"); err != nil || calls.Load() != 0 {
		t.Fatalf("disabled analytics made a request: %v", err)
	}
	settings.Analytics = true
	if err := client.Tick("blog:popular-posts"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_cache", db.Values{"key": "go-blog.popular-posts.slot", "value": "2026-03-28-16"})
	client.AssertDatabaseHas("rust_cache", db.Values{"key": "go-blog.popular-posts.v1", "value": "[44,41,42]"})
	client.Get("/").AssertOK().AssertDontSee("Private draft").AssertDontSee("Archived post")
	posts, err := services.PopularPosts(ctx, 8)
	if err != nil || len(posts) != 2 || posts[0]["title"] != "Aggregated winner" {
		t.Fatalf("incorrect public ranking: %v, %v", posts, err)
	}
	client.Travel(time.Minute)
	if err := client.Tick("blog:popular-posts"); err != nil || calls.Load() != 1 {
		t.Fatalf("attempt throttle bypassed: %v", err)
	}
	client.Travel(4 * time.Minute)
	empty.Store(true)
	if err := client.Tick("blog:popular-posts"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_cache", db.Values{"key": "go-blog.popular-posts.v1", "value": "[44,41,42]"})
	empty.Store(false)
	client.Travel(5 * time.Minute)
	if err := client.Tick("blog:popular-posts"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_cache", db.Values{"key": "go-blog.popular-posts.slot", "value": "2026-03-29-04"})
	client.TravelTo(time.Date(2026, 3, 29, 14, 0, 0, 0, time.UTC))
	if err := client.Tick("blog:popular-posts"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_cache", db.Values{"key": "go-blog.popular-posts.slot", "value": "2026-03-29-16"})
	before := calls.Load()
	if err := client.Tick("blog:popular-posts"); err != nil || calls.Load() != before {
		t.Fatalf("completed slot repeated: %v", err)
	}
	client.AssertDatabaseHas("rust_cache", db.Values{"key": "freekdev_cache_freekdev.popular-posts.v1", "value": "[42,41]"})
	client.AssertDatabaseHas("rust_cache_locks", db.Values{"key": "rust-expired-lock", "owner": "rust-owner"})
	client.AssertDatabaseCount("rust_edge_invalidations", 0)
}

func TestOhDearHealthRequiresSecretAndRunsFreshReadOnlyChecks(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"OH_DEAR_HEALTH_CHECK_SECRET": "fixture-health-secret", "APP_DEBUG": "false"}))
	client.Get("/health").AssertForbidden()
	client.WithHeader("oh-dear-health-check-secret", "wrong").Get("/health").AssertForbidden()
	authorized := client.WithHeader("oh-dear-health-check-secret", "fixture-health-secret")
	authorized.Get("/health").AssertStatus(503).AssertSee("Environment").AssertHeader("Cache-Control", "no-store, no-cache, must-revalidate")
	if err := health.From(client.Context()).Fake("Environment", health.EnvironmentCheck{Expected: "testing"}); err != nil {
		t.Fatal(err)
	}
	authorized.Get("/health").AssertOK().AssertSee("Database")
	if err := health.From(client.Context()).Fake("Database", health.CheckFunc(func(context.Context) (health.Result, error) {
		return health.Result{Status: health.Failed}, nil
	})); err != nil {
		t.Fatal(err)
	}
	authorized.Get("/health").AssertStatus(503)
	client.AssertDatabaseCount("rust_cache", 0)
	httpclienttest.New(client).PreventStrayRequests().AssertNothingSent()
}
