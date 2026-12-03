package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
	"github.com/spatie/freek-dev-go/tests"
	tags "github.com/spatie/laravel-tags-go"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
)

func TestLoginLogoutAndExperimentalAccess(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BCRYPT_ROUNDS": "4", "BLOG_EXPERIMENTAL": "true"}))
	ctx := client.Context()
	password, err := hash.Make(ctx, "a-local-test-password")
	if err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"freek@spatie.be", "other@example.test"} {
		if err := db.Table("users").Insert(ctx, db.Values{"name": "Test user", "email": email, "password": password, "admin": true}); err != nil {
			t.Fatal(err)
		}
	}
	client.Get("/admin/posts").AssertRedirectContains("/login")
	client.From("/login").Post("/login", url.Values{"email": {"freek@spatie.be"}, "password": {"wrong"}}).AssertRedirectBackWithErrors("email").AssertSee("These credentials do not match our records.").AssertDontSee("wrong")
	client.From("/login").Post("/login", url.Values{"email": {"other@example.test"}, "password": {"a-local-test-password"}}).AssertForbidden()
	client.Post("/register", url.Values{"name": {"New user"}, "email": {"new@example.test"}, "password": {"a-local-test-password"}, "password_confirmation": {"a-local-test-password"}}).AssertRedirectContains("/login")
	count, err := db.Table("users").Count(ctx)
	if err != nil || count != 2 {
		t.Fatalf("registration changed users: %d, %v", count, err)
	}
	client.Post("/login", url.Values{"email": {"FREEK@SPATIE.BE"}, "password": {"a-local-test-password"}}).AssertRedirect("/admin")
	client.Get("/admin/posts").AssertOK().AssertSee("Create post").AssertHeader("Cache-Control", "private, no-store")
	client.Post("/logout", nil).AssertRedirect("/")
	client.Get("/admin/posts").AssertRedirectContains("/login")
	other, err := model.Query[models.User]().Where("email", "=", "other@example.test").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&other).Get("/admin/posts").AssertForbidden()
	client.ActingAs(&other).Post("/admin/posts", url.Values{"title": {"Unauthorized"}, "text": {"Must not save"}}).AssertForbidden()
}

func TestAdminPostLifecycleTagsValidationAndGuestCache(t *testing.T) {
	client := tests.New(t)
	user := models.User{ID: 77, Email: "freek@spatie.be", Admin: true}
	client = client.ActingAs(&user)
	ctx := client.Context()
	client.Get("/").AssertOK().AssertDontSee("A new post")
	client.From("/admin/posts/create").Post("/admin/posts", url.Values{"title": {"A new post"}}).AssertRedirectBackWithErrors("text")
	client.Post("/admin/posts", url.Values{"title": {"A new post"}, "text": {"# Heading\n\nWritten **here**."}, "tags": {"Go, Laravel"}, "publish_date": {"2026-07-07T10:30"}, "original_content": {"true"}, "published": {"true"}, "archived": {"true"}, "preview_secret": {"injected"}}).AssertRedirectContains("/edit")
	post, err := model.Query[models.Post]().Where("title", "=", "A new post").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if post.Slug != "a-new-post" || post.Archived || post.PreviewSecret == "injected" || len(post.PreviewSecret) != 32 || !strings.Contains(services.Value(post.HTML), "<strong>here</strong>") {
		t.Fatalf("unexpected persisted post: slug=%s archived=%t html=%s", post.Slug, post.Archived, services.Value(post.HTML))
	}
	if post.PublishDate == nil || !post.PublishDate.Equal(time.Date(2026, 7, 7, 10, 30, 0, 0, time.UTC)) || !services.PublicationTime(*post.PublishDate).Equal(time.Date(2026, 7, 7, 8, 30, 0, 0, time.UTC)) {
		t.Fatalf("wrong Brussels date: %v", post.PublishDate)
	}
	bound, err := tags.For(ctx, &post)
	if err != nil {
		t.Fatal(err)
	}
	attached, err := bound.Query().Get(ctx)
	if err != nil || len(attached) != 2 {
		t.Fatalf("tags: %v, %v", attached, err)
	}
	path := fmt.Sprintf("/admin/posts/%d", post.ID)
	client.Get(path + "/edit").AssertOK().AssertSeeHTML(`value="2026-07-07T10:30:00"`).AssertSee("Go, Laravel")
	client.Get("/").AssertOK().AssertSee("A new post")
	client.Post(path, url.Values{"title": {"Edited post"}, "text": {"A draft."}, "tags": {"Go"}}).AssertRedirect(path + "/edit")
	post, err = model.Find[models.Post](ctx, post.ID)
	if err != nil {
		t.Fatal(err)
	}
	if post.Published || post.OriginalContent || post.PublishDate != nil {
		t.Fatalf("unchecked fields were not cleared: %+v", post)
	}
	client.Get("/admin/posts?q=Edited").AssertOK().AssertSee("Edited post").AssertDontSee("A new post")
	client.Get(post.Path()).AssertNotFound()
	client.Get(post.Path()+"?preview_secret="+post.PreviewSecret).AssertOK().AssertSee("A draft.").AssertHeader("Cache-Control", "private, no-store")
	client.Post(path+"/delete", nil).AssertRedirect("/admin/posts")
	client.Get(path + "/edit").AssertNotFound()
	count, err := db.Table("taggables").Where("taggable_id", "=", post.ID).Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("orphaned tag assignments: %d, %v", count, err)
	}
}

func TestAdminResourcePersistenceAndNoPrivilegeEscalation(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BCRYPT_ROUNDS": "4"}))
	client = client.ActingAs(&models.User{ID: 77, Email: "freek@spatie.be", Admin: true})
	for _, test := range []struct {
		resource, table, column, value string
		input                          url.Values
	}{
		{"ads", "ads", "text", "An ad", url.Values{"text": {"An ad"}, "starts_at": {"2026-01-01"}, "ends_at": {"2026-12-31"}}},
		{"tags", "tags", "name", `{"en":"A tag"}`, url.Values{"name": {"A tag"}}},
		{"talks", "talks", "title", "A talk", url.Values{"title": {"A talk"}, "location": {"Ghent"}, "presented_at": {"2026-07-07"}}},
		{"videos", "videos", "title", "A video", url.Values{"title": {"A video"}, "text": {"Video notes"}, "embed": {"<iframe></iframe>"}}},
		{"newsletter-testimonials", "newsletter_testimonials", "author_name", "A reader", url.Values{"text": {"A review"}, "author_name": {"A reader"}, "sort_order": {"3"}, "is_active": {"true"}}},
		{"users", "users", "email", "reader@example.test", url.Values{"name": {"A user"}, "email": {"reader@example.test"}, "admin": {"true"}, "password": {"injected"}}},
		{"links", "links", "title", "A link", url.Values{"title": {"A link"}, "url": {"https://example.test/article"}, "status": {"approved"}}},
	} {
		t.Run(test.resource, func(t *testing.T) {
			client.Get("/admin/" + test.resource).AssertOK()
			client.Get("/admin/" + test.resource + "/create").AssertOK()
			client.Post("/admin/"+test.resource, test.input).AssertRedirectContains("/edit")
			record, err := db.Table(test.table).Select("id").Where(test.column, "=", test.value).First[struct{ ID int64 }](client.Context())
			if err != nil {
				t.Fatal(err)
			}
			client.Get(fmt.Sprintf("/admin/%s/%d/edit", test.resource, record.ID)).AssertOK()
			if test.resource == "users" {
				user, err := model.Find[models.User](client.Context(), record.ID)
				if err != nil {
					t.Fatal(err)
				}
				if user.Admin || user.Password == "injected" {
					t.Fatal("user creation allowed privilege escalation")
				}
			}
			if test.resource == "links" {
				status, err := db.Table("links").Select("status").Where("id", "=", record.ID).First[string](client.Context())
				if err != nil || status != "pending" {
					t.Fatalf("link moderation bypassed: %s, %v", status, err)
				}
			}
		})
	}
}

func TestAdminSchedulingModerationAndSelectedDeletion(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_EXPERIMENTAL": "true"})).TravelTo(time.Date(2026, 7, 3, 11, 17, 23, 0, time.UTC))
	client = client.ActingAs(&models.User{ID: 77, Email: "freek@spatie.be", Admin: true})
	mail := mailtest.New(client)
	ctx := client.Context()
	if err := db.Table("users").Insert(ctx, db.Values{"id": 77, "name": "Freek", "email": "freek@spatie.be", "password": "unused", "admin": true}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []url.Values{
		{"title": {"Occupied Friday"}, "text": {"Existing post"}, "publish_date": {"2026-07-03T09:00"}},
		{"title": {"Scheduled draft"}, "text": {"**Draft**"}, "intent": {"schedule"}, "send_automated_tweet": {"true"}},
	} {
		client.Post("/admin/posts", input).AssertRedirectContains("/edit")
	}
	draft, err := model.Query[models.Post]().Where("title", "=", "Scheduled draft").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if draft.PublishDate == nil || draft.PublishDate.Format("2006-01-02 15:04:05") != "2026-07-06 14:17:23" || draft.Published {
		t.Fatalf("wrong scheduled draft: %+v", draft)
	}
	client.Post(fmt.Sprintf("/admin/posts/%d/schedule", draft.ID), nil).AssertRedirectContains("/edit")
	for _, title := range []string{"Approved resource", "Rejected resource", "Untouched resource"} {
		client.Post("/admin/links", url.Values{"title": {title}, "url": {"https://spatie.be/docs"}}).AssertRedirectContains("/edit")
	}
	client.Post("/admin/links/1/approve-and-create-post", nil).AssertRedirect("/admin/links/1/edit")
	client.Post("/admin/links/1/approve-and-create-post", nil).AssertRedirect("/admin/links/1/edit")
	created, err := model.Query[models.Post]().Where("title", "=", "Approved resource").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if created.PublishDate == nil || created.PublishDate.Format("2006-01-02 15:04:05") != "2026-07-07 14:17:23" || created.Published || services.Value(created.ExternalURL) != "https://spatie.be/docs" {
		t.Fatalf("wrong converted link: %+v", created)
	}
	for _, id := range []int64{draft.ID, created.ID} {
		tweet, err := db.Table("posts").Select("send_automated_tweet").Where("id", "=", id).First[bool](ctx)
		if err != nil || tweet {
			t.Fatalf("experimental save enabled automated tweets: %t, %v", tweet, err)
		}
	}
	count, err := db.Table("posts").Where("title", "=", "Approved resource").Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("duplicate approval created posts: %d, %v", count, err)
	}
	client.Post("/admin/links/2/reject", nil).AssertRedirect("/admin/links/2/edit")
	client.Get("/admin/search?q=resource").AssertOK().AssertSee("Approved resource").AssertSee("Untouched resource")
	client.From("/admin/links").Post("/admin/links/bulk-delete", url.Values{"ids[]": {"1", "2"}}).AssertRedirect("/admin/links")
	client.Get("/admin/links").AssertOK().AssertDontSee("Approved resource").AssertDontSee("Rejected resource").AssertSee("Untouched resource")
	client.From("/admin/users").Post("/admin/users/bulk-delete", url.Values{"ids[]": {"77"}}).AssertRedirectBackWithErrors("ids")
	mail.AssertNothingSent()
}

func TestFailedLoginLimitExpires(t *testing.T) {
	client := tests.New(t)
	for range 5 {
		client.From("/login").Post("/login", url.Values{"email": {"unknown@example.test"}, "password": {"wrong"}}).AssertRedirectBackWithErrors("email")
	}
	client.Post("/login", url.Values{"email": {"unknown@example.test"}, "password": {"wrong"}}).AssertStatus(429)
	client.Travel(time.Minute+time.Second).From("/login").Post("/login", url.Values{"email": {"unknown@example.test"}, "password": {"wrong"}}).AssertRedirectBackWithErrors("email")
}
