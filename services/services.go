package services

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	ray "github.com/spatie/ray-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	ReadOnly         bool
	Fixture          bool
	Experimental     bool
	PasswordResets   bool
	Uploads          bool
	Submissions      bool
	Moderation       bool
	Notifications    bool
	Analytics        bool
	NewsletterDrafts bool
	PopularRefresh   bool
	EdgePurges       bool
	EdgeEnvironment  string
	EdgeToken        string
	Embeddings       bool
	RelatedPosts     bool
	OpenAIKey        string
	MailcoachList    string
	TrackedDomains   []string
	AssetURL         string
	HealthSecret     string
	OGImages         bool
	LoginMonitoring  bool
	Ray              *ray.Client
}

func New(env *config.Env, app *laravel.App) Services {
	s := Services{
		ReadOnly:         env.Bool("BLOG_READONLY", true),
		Fixture:          env.Bool("BLOG_DISPOSABLE", false),
		Experimental:     env.Bool("BLOG_EXPERIMENTAL", false),
		PasswordResets:   env.Bool("BLOG_PASSWORD_RESETS", false),
		Uploads:          env.Bool("BLOG_UPLOADS", false),
		Submissions:      env.Bool("BLOG_SUBMISSIONS", false),
		Moderation:       env.Bool("BLOG_MODERATION", false),
		Notifications:    env.Bool("BLOG_NOTIFICATIONS", false),
		Analytics:        env.Bool("BLOG_ANALYTICS", false),
		NewsletterDrafts: env.Bool("BLOG_NEWSLETTER_DRAFTS", false),
		PopularRefresh:   env.Bool("BLOG_POPULAR_REFRESH", false),
		EdgePurges:       env.Bool("BLOG_EDGE_PURGES", false),
		EdgeEnvironment:  env.String("GO_CLOUD_ENVIRONMENT_ID", ""),
		EdgeToken:        env.String("GO_CLOUD_API_TOKEN", ""),
		Embeddings:       env.Bool("BLOG_EMBEDDINGS", false),
		RelatedPosts:     env.Bool("BLOG_RELATED_POSTS", false),
		OpenAIKey:        env.String("OPENAI_API_KEY", ""),
		MailcoachList:    env.String("MAILCOACH_EMAIL_LIST_UUID", ""),
		TrackedDomains:   env.List("UTM_TRACKED_DOMAINS"),
		AssetURL:         strings.TrimRight(env.String("OBJECT_STORAGE_URL", ""), "/"),
		HealthSecret:     env.String("OH_DEAR_HEALTH_CHECK_SECRET", ""),
		OGImages:         env.Bool("BLOG_OG_IMAGES", false),
		LoginMonitoring:  env.Bool("BLOG_LOGIN_MONITORING", false),
	}
	rayConfig := ray.DefaultConfig()
	rayConfig.Enabled = env.Bool("BLOG_RAY", false) && app.Config().App.Env != config.Production
	s.Ray, _ = ray.New(rayConfig)
	return s
}

func Validate(env *config.Env) error {
	if env.Bool("BLOG_EDGE_PURGES", false) && (env.String("GO_CLOUD_ENVIRONMENT_ID", "") != "env-a35f041b-3e1c-466f-929a-ed206b26d076" || env.String("GO_CLOUD_API_TOKEN", "") == "") {
		return fmt.Errorf("edge purges require a dedicated token and the inactive Go preview environment")
	}
	if env.Bool("BLOG_NOTIFICATIONS", false) && !env.Bool("BLOG_DISPOSABLE", false) && env.String("MAIL_MAILER", "log") == "log" {
		return fmt.Errorf("submission notifications require a real mail transport outside disposable fixtures")
	}
	if env.Bool("BLOG_PASSWORD_RESETS", false) && !env.Bool("BLOG_DISPOSABLE", false) && env.String("MAIL_MAILER", "log") == "log" {
		return fmt.Errorf("password resets require a real mail transport outside disposable fixtures")
	}
	if env.Bool("BLOG_DISPOSABLE", false) {
		u, err := url.Parse(env.String("DATABASE_URL", ""))
		if err != nil || u.Scheme != "sqlite" || !strings.Contains(u.Path+u.Opaque, "fixture") || env.String("APP_ENV", "") == "production" {
			return fmt.Errorf("disposable mode requires a non-production SQLite fixture database")
		}
	}
	if !env.Bool("BLOG_READONLY", true) && !env.Bool("BLOG_DISPOSABLE", false) && !env.Bool("BLOG_EXPERIMENTAL", false) {
		return fmt.Errorf("writes require disposable fixture mode or explicitly enabled experimental mode")
	}
	return env.Err()
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
