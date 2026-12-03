package tests

import (
	"path/filepath"
	"testing"

	"github.com/spatie/freek-dev-go/bootstrap"
	"github.com/spatie/freek-dev-go/database/fixtures"
	"go.laravel.com/laraveltest"
)

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"APP_ENV": "testing", "APP_DEBUG": "true", "APP_URL": "https://preview.example.test", "DATABASE_URL": "sqlite:" + filepath.Join(t.TempDir(), "fixture.sqlite"), "BLOG_DISPOSABLE": "true", "BLOG_READONLY": "false", "MAIL_MAILER": "log", "QUEUE_CONNECTION": "sync", "OTEL_SDK_DISABLED": "true", "WORKFLOW_STORE": "memory", "BROADCAST_CONNECTION": "discard", "UTM_TRACKED_DOMAINS": "spatie.be,ohdear.app",
	})}, with...)
	client := laraveltest.New(t, bootstrap.Options(), with...)
	if err := fixtures.Create(client.Context()); err != nil {
		t.Fatal(err)
	}
	return client
}
