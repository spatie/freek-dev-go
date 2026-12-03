package services_test

import (
	"testing"

	"github.com/spatie/freek-dev-go/services"
	"go.laravel.com/config"
)

func TestPreviewWriteModesRequireExplicitOptIn(t *testing.T) {
	for _, test := range []struct {
		name    string
		vars    map[string]string
		allowed bool
	}{
		{"read only default", map[string]string{}, true},
		{"purge cannot use live environment", map[string]string{"BLOG_EDGE_PURGES": "true", "GO_CLOUD_ENVIRONMENT_ID": "env-live", "GO_CLOUD_API_TOKEN": "fake-token"}, false},
		{"purge needs a dedicated credential", map[string]string{"BLOG_EDGE_PURGES": "true", "GO_CLOUD_ENVIRONMENT_ID": "env-a35f041b-3e1c-466f-929a-ed206b26d076"}, false},
		{"unapproved writes", map[string]string{"BLOG_READONLY": "false"}, false},
		{"approved experiment", map[string]string{"BLOG_READONLY": "false", "BLOG_EXPERIMENTAL": "true"}, true},
		{"reset links cannot be logged", map[string]string{"BLOG_PASSWORD_RESETS": "true", "MAIL_MAILER": "log"}, false},
		{"disposable mysql rejected", map[string]string{"BLOG_DISPOSABLE": "true", "DATABASE_URL": "mysql://localhost/fixture"}, false},
		{"production fixture rejected", map[string]string{"BLOG_DISPOSABLE": "true", "DATABASE_URL": "sqlite:fixture.sqlite", "APP_ENV": "production"}, false},
		{"local fixture", map[string]string{"BLOG_READONLY": "false", "BLOG_DISPOSABLE": "true", "DATABASE_URL": "sqlite:fixture.sqlite", "APP_ENV": "local"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := services.Validate(config.NewEnv(test.vars))
			if (err == nil) != test.allowed {
				t.Fatalf("startup allowed=%t, error=%v", test.allowed, err)
			}
		})
	}
}
