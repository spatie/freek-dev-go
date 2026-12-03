package feature_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
	"github.com/spatie/freek-dev-go/tests"
	medialibrary "github.com/spatie/laravel-medialibrary-go"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"
)

func TestSubmissionAndSignedModerationGates(t *testing.T) {
	client := tests.New(t)
	mailtest.New(client).AssertNothingSent()
	client.Get("/newsletter/recommend").AssertOK().AssertSee("Recommendations are disabled").AssertSeeHTML("<fieldset disabled>").AssertDontSeeHTML(`type="file"`).AssertHeader("Cache-Control", "private, no-store")
	client.Post("/newsletter/recommend", nil).AssertStatus(503)
	user := models.User{ID: 1, Email: "freek@spatie.be", Admin: true}
	client.ActingAs(&user).Get("/community/link/create").AssertOK().AssertSee("Link submissions are disabled")
	client.ActingAs(&user).Post("/community/link/create", nil).AssertStatus(503)
	link := client.TemporarySignedRoute("testimonial.approve", time.Hour, "testimonial", 123)
	client.Get(link).AssertForbidden().AssertHeader("Cache-Control", "private, no-store")
	services.From(client.Context()).Moderation = true
	services.From(client.Context()).ReadOnly = true
	client.Get(link).AssertForbidden()
	client.Post("/newsletter/recommend", nil).AssertForbidden()
	for _, table := range []string{"links", "newsletter_testimonials", "media"} {
		count, err := db.Table(table).Count(client.Context())
		if err != nil || count != 0 {
			t.Fatalf("disabled handler changed %s: %d, %v", table, count, err)
		}
	}
}

func TestVerifiedLinkSubmissionAndSignedModerationLifecycle(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_SUBMISSIONS": "true", "BLOG_MODERATION": "true", "BLOG_NOTIFICATIONS": "true"})).TravelTo(time.Date(2026, 12, 4, 16, 23, 45, 0, time.UTC))
	ctx := client.Context()
	emails := mailtest.New(client)
	user := models.User{ID: 2, Name: "Contributor", Email: "contributor@example.test", Password: "unused"}
	if err := model.Create(ctx, &user); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"title": {"A community article"}, "url": {"https://example.test/article"}, "text": {"A **useful** article."}, "status": {"approved"}, "user_id": {"1"}}
	client.Post("/community/link/create", form).AssertRedirectContains("/login")
	contributor := client.ActingAs(&user)
	contributor.Post("/community/link/create", form).AssertForbidden()
	verified := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	user.EmailVerifiedAt = &verified
	contributor = client.ActingAs(&user)
	contributor.Post("/community/link/create", form).AssertRedirect("/community/thanks")
	link, err := model.Query[models.Link]().First(ctx)
	if err != nil || link.Status != "pending" || link.UserID != user.ID || link.PublishDate != nil {
		t.Fatalf("wrong submission: %+v, %v", link, err)
	}
	contributor.From("/community/link/create").Post("/community/link/create", form).AssertRedirectBackWithErrors("url")
	form.Set("url", "javascript:alert(1)")
	contributor.From("/community/link/create").Post("/community/link/create", form).AssertRedirectBackWithErrors("url")
	sent := emails.Sent[services.ModerationMail]()
	if len(sent) != 1 || !sent[0].HasTo("freek@spatie.be") || len(sent[0].Mailable.Actions) != 3 {
		t.Fatal("submission did not send private moderation links")
	}
	var approval string
	for _, action := range sent[0].Mailable.Actions {
		if action.Label == "Approve and create post" {
			approval = action.URL
		}
	}
	client.Get("/links/" + strconv.FormatInt(link.ID, 10) + "/approve").AssertForbidden()
	client.Get(approval + "&extra=tampered").AssertForbidden()
	client.Travel(32 * 24 * time.Hour).Get(approval).AssertForbidden()
	client.Travel(-32 * 24 * time.Hour)
	if err := db.Table("posts").Insert(ctx, db.Values{"title": "Friday occupied", "slug": "occupied", "publish_date": "2026-12-04 08:00:00"}); err != nil {
		t.Fatal(err)
	}
	client.Get(approval).AssertOK().AssertSee("Link approved and post created").AssertHeader("Cache-Control", "private, no-store")
	client.Get(approval).AssertOK().AssertSee("Link already approved")
	created, err := model.Query[models.Post]().Where("external_url", "=", link.URL).Get(ctx)
	if err != nil || len(created) != 1 {
		t.Fatalf("approval created duplicate or missing draft: %v, %v", created, err)
	}
	post := created[0]
	if post.Published || post.PublishDate == nil || post.PublishDate.Format("2006-01-02 15:04:05") != "2026-12-07 14:23:45" || !strings.Contains(services.Value(post.HTML), "<strong>useful</strong>") {
		t.Fatalf("draft did not preserve scheduling and Markdown: %+v", post)
	}
	emails.AssertSentTimes[services.ModerationMail](2)
	client.Get(client.TemporarySignedRoute("link.reject", time.Hour, "link", link.ID)).AssertOK().AssertSee("Link rejected")
	link, err = model.Find[models.Link](ctx, link.ID)
	if err != nil || link.Status != "rejected" {
		t.Fatalf("link was not rejected: %+v, %v", link, err)
	}
}

func TestTestimonialSubmissionValidationModerationAndFixedWindow(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_SUBMISSIONS": "true", "BLOG_MODERATION": "true", "BLOG_NOTIFICATIONS": "true"})).TravelTo(time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC))
	ctx := client.Context()
	emails := mailtest.New(client)
	form := url.Values{"text": {"Helpful <script>unsafe()</script> insights"}, "author_name": {"A reader"}, "author_url": {"https://example.test/me"}, "is_active": {"true"}, "avatar_url": {"https://injected.test/avatar.jpg"}}
	client.From("/newsletter/recommend").Post("/newsletter/recommend", url.Values{"text": {strings.Repeat("x", 501)}}).AssertRedirectBackWithErrors("text", "author_name")
	client.Post("/newsletter/recommend", form).AssertRedirect("/newsletter/recommend/thanks")
	entry, err := model.Query[models.NewsletterTestimonial]().First(ctx)
	if err != nil || entry.IsActive || services.Value(entry.AvatarURL) != "" {
		t.Fatalf("unmoderated content leaked: %+v, %v", entry, err)
	}
	sent := emails.Sent[services.ModerationMail]()
	if len(sent) != 1 || strings.Contains(sent[0].Mailable.Build().HTML, "<script>") {
		t.Fatal("submission mail was missing or contained unescaped markup")
	}
	client.Get(sent[0].Mailable.Actions[0].URL).AssertOK().AssertSee("Testimonial approved")
	client.Get("/newsletter").AssertOK().AssertSee("A reader")
	client.Get(sent[0].Mailable.Actions[1].URL).AssertOK().AssertSee("Testimonial rejected")
	client.Get("/newsletter").AssertOK().AssertDontSee("A reader")
	for range 14 {
		client.Post("/newsletter/recommend", form).AssertRedirect("/newsletter/recommend/thanks")
	}
	client.Travel(59*time.Minute).Post("/newsletter/recommend", form).AssertStatus(429)
	client.Travel(time.Minute).Post("/newsletter/recommend", form).AssertRedirect("/newsletter/recommend/thanks")
}

func TestTestimonialAvatarUsesPHPCompatibleMediaAndRemovesOnlyOwnedFiles(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_SUBMISSIONS": "true", "BLOG_MODERATION": "true", "BLOG_UPLOADS": "true", "BLOG_NOTIFICATIONS": "true", "MEDIA_LIBRARY_PATH_GENERATOR_SALT": "disposable-media-salt"}), laraveltest.FakeDisk("object-storage"))
	ctx := client.Context()
	emails := mailtest.New(client)
	var pixels bytes.Buffer
	bitmap := image.NewRGBA(image.Rect(0, 0, 1600, 800))
	for y := range 800 {
		for x := range 1600 {
			bitmap.Set(x, y, color.RGBA{R: 170, G: 30, A: 255})
		}
	}
	if err := png.Encode(&pixels, bitmap); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"text": {"A useful newsletter"}, "author_name": {"An avatar reader"}}
	client.Upload("/newsletter/recommend", form, webtest.File{Field: "avatar", Name: "../../face.png", Content: pixels.Bytes()}).AssertRedirect("/newsletter/recommend/thanks")
	entry, err := model.Query[models.NewsletterTestimonial]().First(ctx)
	if err != nil || !strings.Contains(services.Value(entry.AvatarURL), "/avatars/") || !strings.HasSuffix(services.Value(entry.AvatarURL), "-avatar.jpg") {
		t.Fatalf("avatar not stored: %+v, %v", entry, err)
	}
	media, err := medialibrary.From(ctx).First(ctx, services.TestimonialOwner(entry.ID), "avatar")
	if err != nil {
		t.Fatal(err)
	}
	file, err := storage.Use("object-storage").ReadStream(ctx, media.GeneratedConversions["avatar"])
	if err != nil {
		t.Fatal(err)
	}
	converted, err := io.ReadAll(file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	size, format, err := image.DecodeConfig(bytes.NewReader(converted))
	if err != nil || format != "jpeg" || size.Width != 1024 || size.Height != 512 {
		t.Fatalf("wrong conversion: %s %+v, %v", format, size, err)
	}
	if err := client.Disk("object-storage").Put(ctx, "avatars/unrelated.jpg", []byte("do not remove")); err != nil {
		t.Fatal(err)
	}
	sent := emails.Sent[services.ModerationMail]()
	services.From(ctx).Uploads = false
	client.Get(sent[0].Mailable.Actions[1].URL).AssertForbidden()
	services.From(ctx).Uploads = true
	client.Get(sent[0].Mailable.Actions[1].URL).AssertOK()
	client.Disk("object-storage").AssertMissing(media.OriginalPath).AssertMissing(media.GeneratedConversions["avatar"]).AssertExists("avatars/unrelated.jpg")
	client.From("/newsletter/recommend").Upload("/newsletter/recommend", form, webtest.File{Field: "avatar", Name: "spoof.png", Content: []byte("<script>unsafe</script>")}).AssertRedirectBackWithErrors("avatar")
	client.From("/newsletter/recommend").Upload("/newsletter/recommend", form, webtest.File{Field: "avatar", Name: "oversize.png", Content: append(pixels.Bytes(), make([]byte, 1024*1024)...)}).AssertRedirectBackWithErrors("avatar")
	services.From(ctx).Uploads = false
	client.From("/newsletter/recommend").Upload("/newsletter/recommend", form, webtest.File{Field: "avatar", Name: "photo.png", Content: pixels.Bytes()}).AssertRedirectBackWithErrors("avatar")
	services.From(ctx).Uploads = true
	client.Upload("/newsletter/recommend", form, webtest.File{Field: "avatar", Name: "another.png", Content: pixels.Bytes()}).AssertRedirect("/newsletter/recommend/thanks")
	remaining, err := model.Query[models.NewsletterTestimonial]().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	avatar, err := medialibrary.From(ctx).First(ctx, services.TestimonialOwner(remaining.ID), "avatar")
	if err != nil {
		t.Fatal(err)
	}
	admin := client.ActingAs(&models.User{ID: 1, Email: "freek@spatie.be"})
	services.From(ctx).Uploads = false
	admin.Post("/admin/newsletter-testimonials/"+strconv.FormatInt(remaining.ID, 10)+"/delete", nil).AssertForbidden()
	if _, err := model.Find[models.NewsletterTestimonial](ctx, remaining.ID); err != nil {
		t.Fatal("disabled admin deletion removed the testimonial")
	}
	client.Disk("object-storage").AssertExists(avatar.OriginalPath).AssertExists(avatar.GeneratedConversions["avatar"])
	services.From(ctx).Uploads = true
	services.From(ctx).Fixture = false
	admin.Post("/admin/newsletter-testimonials/"+strconv.FormatInt(remaining.ID, 10)+"/delete", nil).AssertForbidden()
	client.Disk("object-storage").AssertExists(avatar.OriginalPath).AssertExists(avatar.GeneratedConversions["avatar"])
	services.From(ctx).Fixture = true
	admin.Post("/admin/newsletter-testimonials/bulk-delete", url.Values{"ids[]": {strconv.FormatInt(remaining.ID, 10)}}).AssertRedirect("/admin/newsletter-testimonials")
	client.Disk("object-storage").AssertMissing(avatar.OriginalPath).AssertMissing(avatar.GeneratedConversions["avatar"]).AssertExists("avatars/unrelated.jpg")
	if count, err := db.Table("media").Count(ctx); err != nil || count != 0 {
		t.Fatalf("admin deletion left media rows: %d, %v", count, err)
	}
}

func TestLegacyPHPAvatarRowsRenderWithoutMigrationsOrStorageWrites(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"MEDIA_LIBRARY_PATH_GENERATOR_SALT": "disposable-media-salt", "OBJECT_STORAGE_URL": ""}))
	ctx := client.Context()
	if err := db.Table("newsletter_testimonials").Insert(ctx, db.Values{"id": 9, "text": "Legacy recommendation", "author_name": "Legacy reader", "is_active": true}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("media").Insert(ctx, db.Values{"id": 123, "model_type": `App\Models\NewsletterTestimonial`, "model_id": 9, "collection_name": "avatar", "name": "Portrait", "file_name": "portrait.png", "mime_type": "image/png", "disk": "avatars", "size": 100, "manipulations": "[]", "custom_properties": "[]", "responsive_images": "[]", "generated_conversions": `{"avatar":true}`, "order_column": 1}); err != nil {
		t.Fatal(err)
	}
	client.Get("/newsletter").AssertOK().AssertSeeHTML(`/preview-uploads/avatars/b79f0121dc19f3e82ca26eb2c367cde9/conversions/portrait-avatar.jpg"`)
	media, err := medialibrary.From(ctx).First(ctx, services.TestimonialOwner(9), "avatar")
	if err != nil {
		t.Fatal(err)
	}
	if err := medialibrary.From(ctx).Delete(ctx, media.ID); err == nil {
		t.Fatal("disabled upload gate allowed media deletion")
	}
	if _, err := medialibrary.From(ctx).Find(ctx, media.ID); err != nil {
		t.Fatal("disabled deletion removed the PHP record")
	}
}
