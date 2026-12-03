package feature_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spatie/freek-dev-go/bootstrap"
	"github.com/spatie/freek-dev-go/tests"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

func TestBundledPublicFixtureRemainsUsableReadOnly(t *testing.T) {
	data, err := os.ReadFile("../../database/fixtures/public-preview.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "public-fixture.sqlite")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Env(map[string]string{
		"APP_ENV": "testing", "DATABASE_URL": "sqlite:" + path, "BLOG_DISPOSABLE": "false", "BLOG_READONLY": "true", "OTEL_SDK_DISABLED": "true",
	}))
	client.Get("/").AssertOK().AssertDontSee("Popular articles")
	client.Get("/sitemap.xml").AssertOK()
	client.Get("/password/reset").AssertOK().AssertSee("disabled in this preview")
}

func TestSitemapIncludesPublicArticlesWithBrusselsDates(t *testing.T) {
	client := tests.New(t)
	for _, values := range []db.Values{
		{"id": 41, "title": "Public article", "slug": "public-article", "published": true, "publish_date": "2026-07-07 10:30:00"},
		{"id": 42, "title": "Draft", "slug": "secret-draft", "published": false, "publish_date": "2026-07-07 10:30:00"},
		{"id": 43, "title": "Archived", "slug": "archived", "published": true, "archived": true, "publish_date": "2026-07-07 10:30:00"},
		{"id": 44, "title": "External link", "slug": "external", "published": true, "external_url": "https://example.test", "publish_date": "2026-07-07 10:30:00"},
	} {
		if err := db.Table("posts").Insert(client.Context(), values); err != nil {
			t.Fatal(err)
		}
	}
	client.Get("/sitemap.xml").AssertOK().AssertSee("https://preview.example.test/41-public-article").AssertSee("2026-07-07T10:30:00+02:00").AssertDontSee("secret-draft").AssertDontSee("43-archived").AssertDontSee("44-external").AssertDontSee("/admin")
}

func TestHomepageReadsSharedPopularRankingWithoutExposingDrafts(t *testing.T) {
	client := tests.New(t).TravelTo(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	ctx := client.Context()
	for _, values := range []db.Values{
		{"id": 1, "title": "Ranked second", "slug": "second", "published": true},
		{"id": 2, "title": "Private draft", "slug": "draft", "published": false},
		{"id": 3, "title": "Archived article", "slug": "archived", "published": true, "archived": true},
		{"id": 4, "title": "Ranked first", "slug": "first", "published": true},
	} {
		if err := db.Table("posts").Insert(ctx, values); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Table("rust_cache").Insert(ctx, db.Values{"key": "freekdev_cache_freekdev.popular-posts.v1", "value": "[2,3,4,1,999]", "expiration": "2026-12-04 12:00:00"}); err != nil {
		t.Fatal(err)
	}
	response := client.Get("/").AssertOK().AssertSee("Popular articles").AssertDontSee("Private draft").AssertDontSee("Archived article")
	_, sidebar, found := strings.Cut(response.Body, `aria-labelledby="popular-articles-heading"`)
	if !found || strings.Index(sidebar, "Ranked first") > strings.Index(sidebar, "Ranked second") {
		t.Fatal("popular articles lost their analytics ranking")
	}
	client.Get("/?page=2").AssertOK().AssertDontSee("Popular articles")
	client.Travel(24 * time.Hour).Get("/").AssertOK().AssertDontSee("Popular articles")
	value, err := db.Table("rust_cache").Select("value").First[string](ctx)
	if err != nil || value != "[2,3,4,1,999]" {
		t.Fatalf("reading the sidebar changed the shared cache: %q, %v", value, err)
	}
}

func TestFeedDatesMatchPHPAtBrusselsDSTBoundaries(t *testing.T) {
	client := tests.New(t)
	data, err := os.ReadFile("../fixtures/php-auth-dates.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Dates []struct{ Stored, Atom string }
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for i, date := range fixture.Dates {
		stored, err := time.Parse("2006-01-02 15:04:05", date.Stored)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Table("posts").Insert(client.Context(), db.Values{"title": fmt.Sprintf("Date %d", i), "slug": fmt.Sprintf("date-%d", i), "html": "<p>Date boundary</p>", "published": true, "publish_date": stored}); err != nil {
			t.Fatal(err)
		}
	}
	response := client.Get("/feed").AssertOK()
	for _, date := range fixture.Dates {
		response.AssertSee(date.Atom)
	}
}

func TestCommunityOnlyShowsApprovedLinksAndAttribution(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	user, err := db.Table("users").InsertGetID(ctx, db.Values{"name": "Example author", "email": "author@example.test", "password": "unused", "twitter_handle": "example"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 23; i++ {
		status := "approved"
		if i == 22 {
			status = "pending"
		}
		if err := db.Table("links").Insert(ctx, db.Values{"user_id": user, "title": fmt.Sprintf("Community %02d", i), "slug": fmt.Sprintf("community-%d", i), "text": "Useful resource", "url": "https://spatie.be/docs?language=en#guide", "status": status, "created_at": time.Date(2026, 7, 1+i, 12, 0, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
	client.Get("/community").AssertOK().AssertSee("Community 21").AssertDontSee("Community 22").AssertDontSee("Community 01").AssertSee("Example author").AssertSeeHTML(`href="https://twitter.com/example"`).AssertSee("utm_campaign=community-link-22-community-21#guide").AssertSeeHTML(`href="?page=2"`)
	client.Get("/community?page=2").AssertOK().AssertSee("Community 01").AssertDontSee("Community 21")
}

func TestSpeakingAndMusicContent(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	for i, location := range []string{"First event", "Second event"} {
		if err := db.Table("talks").Insert(ctx, db.Values{"title": "Practical Laravel", "location": location, "presented_at": time.Date(2026, 7, i+1, 12, 0, 0, 0, time.UTC), "slides_link": "https://example.test/slides"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Table("videos").Insert(ctx, db.Values{"title": "Video title", "text": "Description", "embed": `<iframe width="560" height="315" src="https://example.test/video"></iframe>`, "html": `<p><a href="https://spatie.be/docs">Docs</a></p>`}); err != nil {
		t.Fatal(err)
	}
	client.Get("/speaking").AssertOK().AssertSee("First event").AssertSee("Second event").AssertSee("Jul 2nd 2026").AssertSee("2026-07-02T12:00:00+02:00").AssertSee("utm_campaign=video-1-video-title").AssertSeeHTML(`<iframe  src="https://example.test/video">`).AssertDontSeeHTML(`width="560"`)
	client.Get("/music").AssertOK().AssertSee("Beach Architecture").AssertSee("Current").AssertSeeHTML(`alt="Even artwork"`)
}

func TestSharedTestimonialAndPageSpecificAdUsePHPDateRules(t *testing.T) {
	client := tests.New(t).TravelTo(time.Date(2026, 7, 1, 22, 30, 0, 0, time.UTC))
	ctx := client.Context()
	for _, values := range []db.Values{
		{"html": `<a href="https://spatie.be/docs">Sitewide ad</a>`, "starts_at": "2026-07-01 00:00:00", "ends_at": "2026-07-02 00:00:00", "display_on_url": nil},
		{"html": `<a href="https://spatie.be/docs">Page ad</a>`, "starts_at": "2026-07-02 23:59:00", "ends_at": "2026-07-02 23:59:00", "display_on_url": "newsletter"},
		{"html": "Tomorrow ad", "starts_at": "2026-07-03 00:00:00", "ends_at": "2026-07-04 00:00:00", "display_on_url": "newsletter"},
	} {
		if err := db.Table("ads").Insert(ctx, values); err != nil {
			t.Fatal(err)
		}
	}
	for _, active := range []bool{true, false} {
		if err := db.Table("newsletter_testimonials").Insert(ctx, db.Values{"text": fmt.Sprintf("Review active %t", active), "author_name": "Example reader", "is_active": active}); err != nil {
			t.Fatal(err)
		}
	}
	client.Get("/newsletter").AssertOK().AssertSee("Page ad").AssertDontSee("Sitewide ad").AssertDontSee("Tomorrow ad").AssertSee("Review active true").AssertDontSee("Review active false").AssertSee("utm_medium=banner").AssertSee("utm_campaign=ad-2").AssertSeeHTML(`property="og:url" content="https://preview.example.test/newsletter"`)
	client.Get("/about").AssertOK().AssertSee("Sitewide ad").AssertDontSee("Page ad")
	client.Travel(24 * time.Hour).Get("/newsletter").AssertOK().AssertSee("Tomorrow ad").AssertDontSee("Page ad")
}
