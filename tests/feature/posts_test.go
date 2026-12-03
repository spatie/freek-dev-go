package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/spatie/freek-dev-go/bootstrap"
	"github.com/spatie/freek-dev-go/services"
	"github.com/spatie/freek-dev-go/tests"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

func TestPublicListingsAndDraftVisibility(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	for i := 0; i < 23; i++ {
		err := db.Table("posts").Insert(ctx, db.Values{"title": fmt.Sprintf("Post %02d", i), "slug": fmt.Sprintf("post-%d", i), "text": "Public content", "html": "<p>Public content</p>", "published": true, "original_content": i%2 == 0, "publish_date": time.Date(2026, 7, 1+i, 12, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
	}
	draft, err := db.Table("posts").InsertGetID(ctx, db.Values{"title": "Secret draft", "slug": "secret-draft", "html": "<p>Unpublished text</p>", "preview_secret": "example-preview", "published": false})
	if err != nil {
		t.Fatal(err)
	}
	archived, err := db.Table("posts").InsertGetID(ctx, db.Values{"title": "Archived post", "slug": "archived", "html": "<p>Archived text</p>", "published": true, "archived": true})
	if err != nil {
		t.Fatal(err)
	}
	client.Get("/").AssertOK().AssertSee("Post 22").AssertDontSee("Post 02").AssertDontSee("Secret draft").AssertDontSee("Archived post").AssertSeeHTML(`href="?page=2"`).AssertDontSee("1.0 minute").AssertHeader("Cache-Control", "public, max-age=60, s-maxage=300").AssertHeaderMissing("Set-Cookie")
	client.Get("/?page=2").AssertOK().AssertSee("Post 02").AssertDontSee("Post 22")
	client.Get("/originals").AssertOK().AssertSee("Post 22").AssertDontSee("Post 21")
	client.Get(fmt.Sprintf("/%d-secret-draft", draft)).AssertNotFound()
	client.Get(fmt.Sprintf("/%d-secret-draft?preview_secret=example-preview", draft)).AssertOK().AssertSee("Unpublished text").AssertHeader("Cache-Control", "private, no-store")
	client.Get(fmt.Sprintf("/%d-archived", archived)).AssertOK().AssertSee("Archived text").AssertHeader("site-search-do-not-index", "true")
	client.Get("/not-a-post").AssertNotFound()
	client.Get("/feed/originals").AssertOK().AssertSee("★ Post 22").AssertDontSee("Post 21").AssertDontSee("Secret draft")
}

func TestReadOnlyPreviewRejectsWritesAndUsesGuestCache(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	services.From(ctx).ReadOnly = true
	for _, path := range []string{"/login", "/newsletter/recommend", "/admin/posts"} {
		client.Post(path, url.Values{"title": {"Must not write"}}).AssertForbidden().AssertHeader("Cache-Control", "private, no-store").AssertHeader("X-Robots-Tag", "noindex, nofollow")
	}
	client.WithHeader("CF-Ray", "request-one").Get("/").AssertOK().AssertDontSee("New content")
	if err := db.Table("posts").Insert(ctx, db.Values{"title": "New content", "slug": "new-content", "published": true}); err != nil {
		t.Fatal(err)
	}
	client.WithHeader("CF-Ray", "request-two").WithCookie("admin", "preview-hint").Get("/").AssertOK().AssertDontSee("New content")
	client.Travel(301 * time.Second).Get("/").AssertOK().AssertSee("New content")
	reader := laraveltest.New(t, bootstrap.Options(), laraveltest.Env(map[string]string{"APP_ENV": "testing", "DATABASE_URL": config.From(ctx).Database.URL, "BLOG_DISPOSABLE": "true", "BLOG_READONLY": "true", "OTEL_SDK_DISABLED": "true"}))
	reader.Get("/").AssertOK().AssertSee("New content")
	if err := db.Table("posts").Insert(reader.Context(), db.Values{"title": "Forbidden database write", "slug": "forbidden"}); err == nil {
		t.Fatal("read-only database connection accepted a write")
	}
}

func TestSearchTagsAndTemplateEscaping(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	id, err := db.Table("posts").InsertGetID(ctx, db.Values{"title": "Laravel <script>alert(1)</script>", "slug": "laravel", "text": "A 100% useful guide under_score \\folder !marked " + strings.Repeat("word ", 197) + "&amp;", "html": "<p>Safe editorial HTML</p>", "published": true, "original_content": true, "publish_date": time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Table("posts").Insert(ctx, db.Values{"title": "Wildcard decoy", "slug": "decoy", "text": "A 1000 useful guide underXscore folder marked", "published": true}); err != nil {
		t.Fatal(err)
	}
	tag, err := db.Table("tags").InsertGetID(ctx, db.Values{"name": `{"en":"laravel"}`, "slug": `{"en":"laravel"}`})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Table("taggables").Insert(ctx, db.Values{"tag_id": tag, "taggable_id": id, "taggable_type": `App\Models\Post`}); err != nil {
		t.Fatal(err)
	}
	client.Get("/tags/laravel").AssertOK().AssertSeeHTML("Laravel &lt;script&gt;").AssertDontSeeHTML("<script>alert(1)").AssertSee("2 minute read")
	for _, query := range []string{"100%25", "under_score", "%5Cfolder", "%21marked"} {
		client.Get("/search?query="+query).AssertOK().AssertSee("Laravel &lt;script&gt;").AssertDontSee("Wildcard decoy").AssertDontSeeHTML(`src="/images/avatar.webp"`).AssertHeader("Cache-Control", "private, no-store")
	}
	client.Get("/search?query=missing").AssertOK().AssertSee("No posts match")
	client.Get("/tags/unknown").AssertNotFound()
	client.Get("/feed/php").AssertOK().AssertDontSee("Laravel &lt;script&gt;")
}
