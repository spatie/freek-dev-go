package feature_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/spatie/freek-dev-go/tests"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
)

func TestPreviewPasswordResetsDefaultToDisabled(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_EXPERIMENTAL": "true"}))
	sent := mailtest.New(client)
	client.Get("/password/reset").AssertOK().AssertSee("Password reset emails are disabled").AssertSeeHTML("<fieldset disabled>").AssertHeader("Cache-Control", "private, no-store")
	client.Post("/password/email", url.Values{"email": {"freek@spatie.be"}}).AssertStatus(503)
	client.Post("/password/reset", nil).AssertStatus(503)
	sent.AssertNothingSent()
}

func TestPasswordResetSendsPrivateOneTimeLinkAndChangesLogin(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_PASSWORD_RESETS": "true", "BLOG_EXPERIMENTAL": "true", "BCRYPT_ROUNDS": "4"})).TravelTo(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	ctx := client.Context()
	sent := mailtest.New(client)
	password, err := hash.Make(ctx, "old-fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Table("users").Insert(ctx, db.Values{"name": "Freek", "email": "freek@spatie.be", "password": password, "admin": true}); err != nil {
		t.Fatal(err)
	}
	client.Post("/password/email", url.Values{"email": {"unknown@example.test"}}).AssertRedirect("/password/reset")
	sent.AssertNothingSent()
	client.Post("/password/email", url.Values{"email": {"FREEK@SPATIE.BE"}}).AssertRedirect("/password/reset")
	emails := sent.Sent[auth.ResetPasswordEmail]()
	if len(emails) != 1 || !emails[0].HasTo("freek@spatie.be") {
		t.Fatal("reset link was not delivered to the account")
	}
	link, err := url.Parse(emails[0].Mailable.URL)
	if err != nil {
		t.Fatal(err)
	}
	token := link.Path[strings.LastIndex(link.Path, "/")+1:]
	stored, err := db.Table("password_reset_tokens").Select("token").First[string](ctx)
	if err != nil || stored == token || !hash.Check(token, stored) {
		t.Fatal("reset token must be stored as a hash")
	}
	client.Get(link.RequestURI()).AssertOK().AssertSeeHTML(`name="token" value="`+token+`"`).AssertHeader("Cache-Control", "private, no-store")
	form := url.Values{"email": {"freek@spatie.be"}, "token": {token}, "password": {"new-fixture-password"}, "password_confirmation": {"new-fixture-password"}}
	form.Set("token", "incorrect-token")
	client.From("/password/reset/incorrect-token").Post("/password/reset", form).AssertRedirectBackWithErrors("email")
	form.Set("token", token)
	client.Travel(61*time.Minute).From(link.RequestURI()).Post("/password/reset", form).AssertRedirectBackWithErrors("email")
	client.Travel(-61*time.Minute).Post("/password/reset", form).AssertRedirect("/login")
	client.From(link.RequestURI()).Post("/password/reset", form).AssertRedirectBackWithErrors("email")
	client.From("/login").Post("/login", url.Values{"email": {"freek@spatie.be"}, "password": {"old-fixture-password"}}).AssertRedirectBackWithErrors("email")
	client.Post("/login", url.Values{"email": {"freek@spatie.be"}, "password": {"new-fixture-password"}}).AssertRedirect("/admin")
	count, err := db.Table("password_reset_tokens").Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("used token remains: %d, %v", count, err)
	}
}
