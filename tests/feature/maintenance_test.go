package feature_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/spatie/freek-dev-go/services"
	"github.com/spatie/freek-dev-go/tests"
	backup "github.com/spatie/laravel-backup-go"
	health "github.com/spatie/laravel-health-go"
	suspiciouslogin "github.com/spatie/laravel-suspicious-login-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
)

func TestOGTemplatesAndDisabledGenerationDoNotWriteOrCapture(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("object-storage"))
	ctx := client.Context()
	for _, row := range []db.Values{
		{"id": 1, "title": strings.Repeat("界", 90), "slug": "short", "published": true},
		{"id": 2, "title": strings.Repeat("界", 91), "slug": "long", "published": true},
		{"id": 3, "title": "Secret draft title", "slug": "draft", "preview_secret": "private-preview"},
		{"id": 4, "title": "Archived title", "slug": "archive", "published": true, "archived": true},
	} {
		if err := db.Table("posts").Insert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	http := httpclienttest.New(client).PreventStrayRequests()
	response := client.Get("/1-short").AssertOK().AssertSeeHTML(`font-size:72px`).AssertSeeHTML(`<template data-og-image>`)
	if strings.Count(response.Body, `property="og:image"`) != 1 {
		t.Fatal("public page has missing or duplicate OG metadata")
	}
	match := regexp.MustCompile(`property="og:image" content="https://preview.example.test(/og-image/[a-f0-9]+.jpeg)"`).FindStringSubmatch(response.Body)
	if len(match) != 2 {
		t.Fatal("post has no content-hashed OG endpoint")
	}
	client.Get("/2-long?ogimage").AssertOK().AssertSeeHTML(`font-size:56px`).AssertSeeHTML(`width: 1200px; height: 630px`).AssertDontSee("Skip to content").AssertHeader("Cache-Control", "private, no-store")
	client.Get("/3-draft?preview_secret=private-preview").AssertOK().AssertDontSeeHTML(`<template data-og-image>`)
	client.Get("/4-archive").AssertOK().AssertDontSeeHTML(`<template data-og-image>`)
	client.WithoutRedirects().Get(match[1]).AssertRedirect("/images/og-image.jpg").AssertHeader("Cache-Control", "private, no-store")
	client.Get("/og-image/../../escape.jpeg").AssertNotFound()
	client.Command("og-image:generate https://foreign.example.test/").AssertFailed()
	client.Command("og-image:clear").AssertFailed()
	client.Command("app:preheat-og-images").AssertFailed()
	client.AssertDatabaseCount("rust_post_image_requests", 0)
	client.AssertDatabaseCount("rust_cache_locks", 0)
	for path, err := range client.Disk("object-storage").AllFiles(ctx, "") {
		t.Fatalf("disabled OG generation wrote %s: %v", path, err)
	}
	http.AssertNothingSent()
}

func TestOGReconcilerKeepsConcurrentEditsAndRetriesWithoutTouchingRustRows(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_OG_IMAGES": "true", "CLOUDFLARE_API_TOKEN": "fixture-token", "CLOUDFLARE_ACCOUNT_ID": "fixture-account"}), laraveltest.FakeDisk("object-storage")).TravelTo(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	ctx := client.Context()
	if err := db.Table("posts").Insert(ctx, db.Values{"id": 7, "title": "First title", "slug": "post", "published": true}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("rust_post_image_requests").Insert(ctx, db.Values{"post_id": 7, "generation": 8, "completed_generation": 0, "available_at": 0}); err != nil {
		t.Fatal(err)
	}
	page := client.Get("/7-post").AssertOK().Body
	var picture bytes.Buffer
	if err := jpeg.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 1200, 630)), nil); err != nil {
		t.Fatal(err)
	}
	captures, fail := 0, false
	httpclienttest.New(client).PreventStrayRequests().Respond("preview.example.test/7-post", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
		return httpclienttest.Text(page)
	})).
		Respond("api.cloudflare.com/client/v4/accounts/fixture-account/browser-rendering/screenshot", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			captures++
			if req.Data()["url"] != "https://preview.example.test/7-post?ogimage=" {
				t.Error("capture did not use the application OG preview")
			}
			if captures == 1 {
				if err := services.RequestOGImage(ctx, 7); err != nil {
					t.Error(err)
				}
				if err := client.Tick("blog:og-images"); err != nil {
					t.Error(err)
				}
			}
			if fail {
				return httpclienttest.Status(503)
			}
			return httpclienttest.Text(picture.String())
		}))
	if err := services.RequestOGImage(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if err := client.Tick("blog:og-images"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_post_image_requests", db.Values{"post_id": -7, "generation": 2, "completed_generation": 1, "owner": nil})
	if err := client.Tick("blog:og-images"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_post_image_requests", db.Values{"post_id": -7, "generation": 2, "completed_generation": 2})
	if captures != 1 {
		t.Fatalf("existing image was recaptured %d times", captures)
	}
	if _, err := db.Table("posts").WhereEq("id", 7).Update(ctx, db.Values{"title": "Second title"}); err != nil {
		t.Fatal(err)
	}
	if err := services.Invalidate(ctx); err != nil {
		t.Fatal(err)
	}
	page = client.Get("/7-post").AssertOK().Body
	if err := services.RequestOGImage(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if err := client.Tick("blog:og-images"); err != nil {
		t.Fatal(err)
	}
	if captures != 1 {
		t.Fatal("a second page bypassed the shared screenshot cooldown")
	}
	client.Travel(20 * time.Second)
	fail = true
	if err := client.Tick("blog:og-images"); err == nil {
		t.Fatal("provider failure was swallowed")
	}
	client.AssertDatabaseHas("rust_post_image_requests", db.Values{"post_id": -7, "generation": 3, "completed_generation": 2})
	client.Travel(5 * time.Minute)
	fail = false
	if err := client.Tick("blog:og-images"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("rust_post_image_requests", db.Values{"post_id": -7, "generation": 3, "completed_generation": 3})
	client.AssertDatabaseHas("rust_post_image_requests", db.Values{"post_id": 7, "generation": 8, "completed_generation": 0, "available_at": 0})
	if captures != 3 {
		t.Fatalf("expected initial, failed and retried capture, got %d", captures)
	}
}

func TestLoginMonitoringIsOptInAndReportsWithoutMailOrGeolocation(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "monitor only"}[enabled], func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_LOGIN_MONITORING": map[bool]string{false: "false", true: "true"}[enabled], "BCRYPT_ROUNDS": "4"})).TravelTo(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
			ctx := client.Context()
			password, err := hash.Make(ctx, "disposable-test-password")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Table("users").Insert(ctx, db.Values{"id": 1, "name": "Freek", "email": "freek@spatie.be", "password": password, "admin": true}); err != nil {
				t.Fatal(err)
			}
			if !enabled {
				if _, err := db.Exec(ctx, "DROP TABLE suspicious_login_attempts"); err != nil {
					t.Fatal(err)
				}
			}
			http := httpclienttest.New(client).PreventStrayRequests()
			client.From("/login").Post("/login", url.Values{"email": {"freek@spatie.be"}, "password": {"wrong-password"}}).AssertRedirectBackWithErrors("email")
			client.Post("/login", url.Values{"email": {"freek@spatie.be"}, "password": {"disposable-test-password"}}).AssertRedirect("/admin")
			result, err := (services.SuspiciousLoginCheck{}).Run(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !enabled {
				if result.Status != health.Skipped {
					t.Fatal("disabled monitoring did not skip database reads")
				}
				http.AssertNothingSent()
				return
			}
			client.AssertDatabaseCount("suspicious_login_attempts", 2)
			rows, err := db.Table("suspicious_login_attempts").Get[struct{ ID, Data string }](ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				var payload map[string]any
				if err := json.Unmarshal([]byte(row.Data), &payload); err != nil {
					t.Fatal(err)
				}
				if !strings.HasPrefix(row.ID, "go-blog:") || payload["context"] == nil || payload["created_at"] != float64(1796299200) || strings.Contains(row.Data, "disposable-test-password") || strings.Contains(row.Data, "wrong-password") {
					t.Fatal("history is not isolated, compatible or credential-free")
				}
			}
			level := suspiciouslogin.High
			attempt := &suspiciouslogin.LoginAttempt{UserType: `go-blog:App\Models\User`, UserID: "1", Successful: true, IPAddress: "192.0.2.4", RiskLevel: &level, CreatedAt: time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)}
			if err := (services.LoginHistory{}).Save(ctx, attempt); err != nil {
				t.Fatal(err)
			}
			result, err = (services.SuspiciousLoginCheck{}).Run(ctx)
			if err != nil || result.Status != health.Failed || result.Meta["high"] != 1 {
				t.Fatalf("high risk login not reported: %+v, %v", result, err)
			}
			client.Travel(24 * time.Hour)
			result, err = (services.SuspiciousLoginCheck{}).Run(ctx)
			if err != nil || result.Status != health.OK {
				t.Fatalf("expired risk still reported: %+v, %v", result, err)
			}
			http.AssertNothingSent()
		})
	}
}

func TestBackupGateAndPrivateFixtureArchive(t *testing.T) {
	client := tests.New(t)
	http := httpclienttest.New(client).PreventStrayRequests()
	client.Command("backup:run --only-files").AssertFailed()
	client.Command("backup:clean").AssertFailed()
	http.AssertNothingSent()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "public"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "public", "fixture.txt"), []byte("recover this fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	client = tests.New(t, laraveltest.Env(map[string]string{"BLOG_BACKUPS": "true"}), laraveltest.OptionFunc(func(t testing.TB, opts *laravel.Options) {
		previous := opts.Configure
		opts.Configure = func(cfg *config.Config, env *config.Env) {
			previous(cfg, env)
			cfg.App.BasePath = root
			cfg.Filesystems.Disks["backups"] = config.LocalDisk{Root: filepath.Join(root, "private-backups")}
		}
	}))
	ctx := client.Context()
	report, err := backup.From(ctx).Run(ctx, backup.RunOptions{OnlyFiles: true, Filename: "fixture.zip"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := client.Disk("backups").Get(ctx, report.Filename)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != 1 {
		t.Fatalf("invalid fixture archive: %v", err)
	}
	file, err := archive.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	recovered, err := io.ReadAll(file)
	if err != nil || string(recovered) != "recover this fixture" || archive.File[0].Name != "public/fixture.txt" {
		t.Fatalf("backup did not preserve the file: %q, %v", recovered, err)
	}
	config.From(ctx).Filesystems.Disks["backups"] = config.LocalDisk{Root: filepath.Join(root, "unsafe-public-backups"), Public: true}
	if _, err := backup.From(ctx).Run(ctx, backup.RunOptions{OnlyFiles: true}); err == nil {
		t.Fatal("backup accepted a public disk")
	}
}

func TestCSPReportingAndRayCannotSendFromThePreview(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_CSP_REPORT_ONLY": "true", "CSP_REPORT_URI": "https://must-not-receive.example.test"}))
	res := client.Get("/").AssertOK()
	policy := res.Header.Get("Content-Security-Policy-Report-Only")
	if !strings.Contains(policy, "object-src 'none'") || strings.Contains(policy, "report-uri") || res.Header.Get("Content-Security-Policy") != "" || res.Header.Get("Reporting-Endpoints") != "" {
		t.Fatalf("CSP unexpectedly enforces or sends reports: %s", policy)
	}
	if services.From(client.Context()).Ray.Enabled() {
		t.Fatal("Ray must be disabled by default")
	}
	if err := services.From(client.Context()).Ray.Send(context.Background(), "discarded fixture debug message").Err(); err != nil {
		t.Fatal(err)
	}
}
