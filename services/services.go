package services

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	ReadOnly       bool
	Fixture        bool
	TrackedDomains []string
	AssetURL       string
	HealthSecret   string
}

func New(env *config.Env, app *laravel.App) Services {
	s := Services{
		ReadOnly:       env.Bool("BLOG_READONLY", true),
		Fixture:        env.Bool("BLOG_DISPOSABLE", false),
		TrackedDomains: env.List("UTM_TRACKED_DOMAINS"),
		AssetURL:       strings.TrimRight(env.String("OBJECT_STORAGE_URL", ""), "/"),
		HealthSecret:   env.String("OH_DEAR_HEALTH_CHECK_SECRET", ""),
	}
	return s
}

func Validate(env *config.Env) error {
	if env.Bool("BLOG_DISPOSABLE", false) {
		u, err := url.Parse(env.String("DATABASE_URL", ""))
		if err != nil || u.Scheme != "sqlite" || !strings.Contains(u.Path+u.Opaque, "fixture") || env.String("APP_ENV", "") == "production" {
			return fmt.Errorf("disposable mode requires a non-production SQLite fixture database")
		}
	}
	if !env.Bool("BLOG_READONLY", true) && !env.Bool("BLOG_DISPOSABLE", false) {
		return fmt.Errorf("writes are allowed only in disposable fixture mode during the Go preview")
	}
	return env.Err()
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
