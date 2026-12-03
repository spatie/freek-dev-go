package feature_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
	"github.com/spatie/freek-dev-go/tests"
	analytics "github.com/spatie/laravel-analytics-go"
	tags "github.com/spatie/laravel-tags-go"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	data "google.golang.org/api/analyticsdata/v1beta"
	"google.golang.org/api/option"
)

func TestAdminAnalyticsAggregatesURLVariantsAndHandlesProviderFailure(t *testing.T) {
	var calls atomic.Int64
	var failing atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if failing.Load() {
			w.WriteHeader(400)
			return
		}
		var query data.RunReportRequest
		if err := json.NewDecoder(r.Body).Decode(&query); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if query.DateRanges[0].EndDate != "2026-12-04" {
			t.Errorf("analytics did not use the Brussels calendar: %s", query.DateRanges[0].EndDate)
		}
		var values [][]string
		switch query.Dimensions[0].Name {
		case "date":
			values = [][]string{{"20261204", "8", "110"}, {"20261203", "5", "100"}}
		case "pageTitle":
			values = [][]string{{"Old title", "freek.dev/41-old-slug?ref=one", "140"}, {"Current title", "https://freek.dev/41-current-slug?ref=two", "130"}, {"Competitor", "https://freek.dev/42-competitor", "250"}, {"Draft", "https://freek.dev/43-draft", "999"}, {"Topics", "https://freek.dev/topics", "9999"}}
		case "pageReferrer":
			values = [][]string{{"", "123"}, {"javascript:alert(1)", "77"}, {"https://example.test/source", "42"}}
		case "country":
			values = [][]string{{"Belgium", "100"}, {"Canada", "40"}}
		default:
			t.Errorf("unexpected report dimension: %s", query.Dimensions[0].Name)
		}
		response := data.RunReportResponse{}
		for _, value := range values {
			row := &data.Row{}
			for _, dimension := range value[:len(query.Dimensions)] {
				row.DimensionValues = append(row.DimensionValues, &data.DimensionValue{Value: dimension})
			}
			for _, metric := range value[len(query.Dimensions):] {
				row.MetricValues = append(row.MetricValues, &data.MetricValue{Value: metric})
			}
			response.Rows = append(response.Rows, row)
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
				options.Packages[i] = analytics.New(func(c *analytics.Config) { c.PropertyID, c.Service, c.CacheLifetime = "123", provider, time.Hour })
			}
		}
	})).TravelTo(time.Date(2026, 12, 3, 23, 30, 0, 0, time.UTC))
	ctx := client.Context()
	for _, row := range []db.Values{
		{"id": 41, "title": "Aggregated article", "slug": "current-slug", "published": true, "original_content": true, "publish_date": "2026-12-04 00:00:00"},
		{"id": 42, "title": "Single URL competitor", "slug": "competitor", "published": true, "publish_date": "2026-11-01 12:00:00"},
		{"id": 43, "title": "Private draft", "slug": "draft", "published": false},
	} {
		if err := db.Table("posts").Insert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	client.Get("/admin/analytics").AssertRedirectContains("/login")
	client.ActingAs(&models.User{ID: 2, Email: "other@example.test", Admin: true}).Get("/admin/analytics").AssertForbidden()
	admin := client.ActingAs(&models.User{ID: 1, Email: "freek@spatie.be"})
	admin.Get("/admin/dashboard").AssertOK().AssertSee("Analytics requests are disabled").AssertDontSee("<strong>0</strong>")
	if calls.Load() != 0 {
		t.Fatal("disabled analytics contacted the provider")
	}
	services.From(ctx).Analytics = true
	response := admin.Get("/admin/analytics").AssertOK().AssertHeader("Cache-Control", "private, no-store").AssertSeeHTML("<strong>210</strong>").AssertSeeHTML("<strong>13</strong>").AssertSeeHTML("<strong>7</strong>").AssertSeeHTML("<strong>1</strong>").AssertSeeInOrder("Aggregated article", "270", "Single URL competitor", "250").AssertDontSee("Private draft").AssertDontSeeHTML(`href="javascript:`).AssertSee("Belgium").AssertSee("(direct)")
	response.AssertSeeInOrder("2026-12-03", "2026-12-04")
	before := calls.Load()
	admin.Get("/admin/analytics?direction=asc").AssertOK().AssertSeeInOrder("Single URL competitor", "Aggregated article")
	if calls.Load() != before {
		t.Fatal("the cached report contacted the provider again")
	}
	failing.Store(true)
	admin.Get("/admin/analytics?chart_days=180").AssertOK().AssertSee("Analytics is unavailable").AssertDontSee("Aggregated article").AssertDontSeeHTML("<strong>0</strong>")
}

func TestNewsletterDraftUsesMailcoachAndPreservesContentSelection(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_NEWSLETTER_DRAFTS": "true", "MAILCOACH_API_TOKEN": "disposable-token", "MAILCOACH_API_ENDPOINT": "https://mailcoach.example.test", "MAILCOACH_EMAIL_LIST_UUID": "fixture-list"})).TravelTo(time.Date(2026, 12, 3, 23, 30, 0, 0, time.UTC))
	ctx := client.Context()
	if err := db.Table("users").Insert(ctx, db.Values{"id": 1, "name": "A reader", "email": "reader@example.test", "password": "not-a-real-password"}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []db.Values{
		{"id": 1, "title": "Original &amp; practical", "slug": "original", "text": "Manual snippet<!--more-->ignored", "html": "<p>Automatic newsletter excerpt.</p><blockquote>Omit quote</blockquote>", "published": true, "original_content": true, "publish_date": "2026-12-01 00:00:00"},
		{"id": 2, "title": "PHP resource", "slug": "php", "html": "<p>A resource</p>", "published": true, "external_url": "https://spatie.be/docs?ref=fixture#intro", "publish_date": "2026-12-04 23:59:59"},
		{"id": 3, "title": "Non-PHP resource", "slug": "other", "html": "<p>Another resource</p>", "published": true, "external_url": "https://example.test/other", "publish_date": "2026-12-02 10:00:00"},
		{"id": 4, "title": "Shared tweet", "slug": "tweet", "text": "Comment", "html": "<p>My comment</p>", "published": true, "shared_tweet_url": "https://x.com/developer/status/123", "shared_tweet_text": "Safe <script> text", "shared_tweet_author": "An author", "publish_date": "2026-12-02 10:00:00"},
		{"id": 5, "title": "Too early", "slug": "early", "published": true, "publish_date": "2026-11-30 23:59:59"},
		{"id": 6, "title": "Too late", "slug": "late", "published": true, "publish_date": "2026-12-05 00:00:00"},
		{"id": 7, "title": "Unpublished draft", "slug": "draft", "publish_date": "2026-12-03 12:00:00"},
		{"id": 8, "title": "A year ago", "slug": "old", "published": true, "publish_date": "2025-11-20 00:00:00"},
		{"id": 9, "title": "Too old", "slug": "old-boundary", "published": true, "publish_date": "2025-11-19 23:59:59"},
	} {
		if err := db.Table("posts").Insert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	post, err := model.Find[models.Post](ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := tags.For(ctx, &post)
	if err != nil {
		t.Fatal(err)
	}
	if err := bound.Sync(ctx, tags.Names("php")); err != nil {
		t.Fatal(err)
	}
	for _, row := range []db.Values{
		{"user_id": 1, "title": "Community contribution", "slug": "community", "url": "https://example.test/community", "status": "approved", "publish_date": "2026-12-02 12:00:00"},
		{"user_id": 1, "title": "Duplicate community link", "slug": "duplicate", "url": "https://example.test/other", "status": "approved", "publish_date": "2026-12-02 12:00:00"},
		{"user_id": 1, "title": "Unapproved community link", "slug": "pending", "url": "https://example.test/pending", "status": "pending", "publish_date": "2026-12-02 12:00:00"},
	} {
		if err := db.Table("links").Insert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	var markdown string
	var creates int
	http := httpclienttest.New(client).PreventStrayRequests().Respond("mailcoach.example.test/api/campaigns", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		if req.Method == "GET" {
			return httpclienttest.JSON(map[string]any{"data": []map[string]any{{"uuid": "other", "name": "Another campaign"}, {"uuid": "previous", "name": "freek.dev newsletter #110", "created_at": "2026-11-30T23:30:00-05:00"}}})
		}
		creates++
		payload := req.Data()
		if req.Method != "POST" || payload["name"] != "freek.dev newsletter #111" || payload["template_uuid"] != "86232043-4924-40a1-a0c6-6c9568c4e540" || payload["email_list_uuid"] != "fixture-list" {
			t.Errorf("unexpected campaign payload: %v", payload)
		}
		markdown = payload["fields"].(map[string]any)["content"].(string)
		return httpclienttest.JSON(map[string]any{"data": map[string]any{"uuid": "created-draft", "name": "freek.dev newsletter #111", "status": "draft"}})
	}))
	client.Post("/admin/generate-newsletter", nil).AssertRedirectContains("/login")
	admin := client.ActingAs(&models.User{ID: 1, Email: "freek@spatie.be"})
	services.From(ctx).NewsletterDrafts = false
	admin.Get("/admin/generate-newsletter").AssertOK().AssertSee("Newsletter draft creation is disabled").AssertSeeHTML("disabled")
	admin.Post("/admin/generate-newsletter", nil).AssertForbidden()
	http.AssertNothingSent()
	services.From(ctx).NewsletterDrafts = true
	admin.Post("/admin/generate-newsletter", url.Values{}).AssertRedirect("/admin/generate-newsletter").AssertOK().AssertSee("Newsletter #111 created").AssertSee("2026-12-01").AssertSee("2026-12-04").AssertSeeHTML(`href="https://mailcoach.example.test/campaigns/created-draft"`)
	for _, expected := range []string{"111th freek.dev newsletter", "Original & practical", "Automatic newsletter excerpt.", "Non-PHP resource", "PHP resource", "# Noteworthy tweets", "@developer", "Safe &lt;script&gt; text", "Community contribution", "submitted by A reader", "A year ago", "utm_source=newsletter&utm_medium=email&utm_campaign=freek-dev-issue-111#intro", "::unsubscribeUrl::"} {
		if !strings.Contains(markdown, expected) {
			t.Errorf("newsletter missing %q", expected)
		}
	}
	for _, excluded := range []string{"Manual snippet", "Omit quote", "Too early", "Too late", "Unpublished draft", "Too old", "Duplicate community link", "Unapproved community link", "<script>"} {
		if strings.Contains(markdown, excluded) {
			t.Errorf("newsletter leaked %q", excluded)
		}
	}
	if strings.Index(markdown, "[Non-PHP resource]") > strings.Index(markdown, "[PHP resource]") {
		t.Fatal("newsletter did not order non-PHP resources first")
	}
	if creates != 1 {
		t.Fatalf("created %d campaigns instead of one draft", creates)
	}
	http.AssertNotSent(func(req *httpclienttest.Request) bool { return strings.Contains(req.URL, "/send") })
}

func TestNewsletterFailureDoesNotRetryCampaignCreation(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_NEWSLETTER_DRAFTS": "true", "MAILCOACH_API_TOKEN": "disposable-token", "MAILCOACH_API_ENDPOINT": "https://mailcoach.example.test", "MAILCOACH_EMAIL_LIST_UUID": "fixture-list"}))
	var creates int
	http := httpclienttest.New(client).PreventStrayRequests().Respond("mailcoach.example.test/api/campaigns", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		if req.Method == "GET" {
			return httpclienttest.JSON(map[string]any{"data": []map[string]any{{"uuid": "previous", "name": "freek.dev newsletter #110", "created_at": "2026-11-30T12:00:00Z"}}})
		}
		creates++
		return httpclienttest.Status(503)
	}))
	admin := client.ActingAs(&models.User{ID: 1, Email: "freek@spatie.be"})
	admin.Post("/admin/generate-newsletter", nil).AssertRedirect("/admin/generate-newsletter").AssertSee("a draft may have been created").AssertDontSee("Newsletter #111 created")
	if creates != 1 {
		t.Fatalf("ambiguous failure caused %d creation attempts", creates)
	}
	http.AssertNotSent(func(req *httpclienttest.Request) bool { return strings.Contains(req.URL, "/send") })
	services.From(client.Context()).ReadOnly = true
	admin.Post("/admin/generate-newsletter", nil).AssertForbidden()
	if creates != 1 {
		t.Fatal("read-only mode created a campaign")
	}
}
