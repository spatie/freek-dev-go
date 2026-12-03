package bootstrap

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	csp "github.com/spatie/laravel-csp-go"
	health "github.com/spatie/laravel-health-go"
	mailcoachmailer "github.com/spatie/laravel-mailcoach-mailer-go"
	mailcoachlaravel "github.com/spatie/laravel-mailcoach-sdk-go/laravel"
	responsecache "github.com/spatie/laravel-responsecache-go"
	tags "github.com/spatie/laravel-tags-go"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/sqlite"

	"github.com/spatie/freek-dev-go/commands"
	blogmiddleware "github.com/spatie/freek-dev-go/middleware"
	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/routes"
	"github.com/spatie/freek-dev-go/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes:  laravel.Routes{Bare: routes.Public, Web: routes.Web, Health: "/up"},
		Drivers: []db.Driver{mysql.Driver, sqlite.Driver},
		Ticks:   services.BackgroundTicks(),
		Configure: func(cfg *config.Config, env *config.Env) {
			cfg.Session.Driver = "memory"
			cfg.Session.Cookie = "freek_go_preview_session"
			cfg.Cache.Store = "memory"
			cfg.Queue.Default = "sync"
			if env.Bool("BLOG_DISPOSABLE", false) {
				cfg.Filesystems.Disks["object-storage"] = config.LocalDisk{Root: "storage/app/preview-uploads", Mount: "/preview-uploads", Public: true}
			}
			if !env.Bool("BLOG_PASSWORD_RESETS", false) && !env.Bool("BLOG_NOTIFICATIONS", false) {
				cfg.Mail.Mailer = "log"
			}
			if env.Bool("BLOG_READONLY", true) {
				if strings.HasPrefix(cfg.Database.URL, "mysql:") {
					cfg.Database.Init = []string{"SET SESSION TRANSACTION READ ONLY"}
				}
				if strings.HasPrefix(cfg.Database.URL, "sqlite:") {
					cfg.Database.Init = []string{"PRAGMA query_only = ON"}
				}
			}
		},
		Services: laravel.BuildServices(services.New),
		Register: func(app *laravel.Registrar) error {
			if app.Env().Bool("BLOG_NEWSLETTER_DRAFTS", false) {
				if err := mailcoachlaravel.New().Register(app); err != nil {
					return err
				}
			}
			if app.Config().Mail.Mailer == "mailcoach" {
				if err := mailcoachmailer.New(func(c *mailcoachmailer.Config) {
					c.Token = app.Env().String("MAILCOACH_TOKEN", c.Token)
					if parsed, err := url.Parse(c.Domain); err == nil && parsed.Host != "" {
						c.APIBaseURL, c.Domain = strings.TrimRight(c.Domain, "/"), parsed.Hostname()
					}
				}).Register(app); err != nil {
					return err
				}
			}
			if app.Env().Bool("BLOG_UPLOADS", false) && !app.Env().Bool("BLOG_DISPOSABLE", false) {
				disk, ok := app.Config().Filesystems.Disks["object-storage"].(config.CloudDisk)
				if !ok || disk.URL == "" {
					return fmt.Errorf("uploads require a public object-storage Cloud disk outside disposable fixtures")
				}
			}
			return services.Validate(app.Env())
		},
		Packages: []laravel.Package{
			services.OGImagePackage{},
			services.LoginMonitoringPackage{},
			services.BackupPackage{},
			services.CSPPackage{},
			services.AvatarLibrary{},
			services.AnalyticsPackage{},
			tags.New(func(c *tags.Config) { c.Migrate = false }),
			responsecache.New(func(c *responsecache.Config) {
				c.Store = "memory"
				c.Lifetime = 5 * time.Minute
				c.Profile = blogmiddleware.GuestProfile{}
				c.Replacers = nil
			}),
			health.New(func(c *health.Config) {
				c.NotificationsEnabled = false
				c.Stores = []health.ResultStore{&health.MemoryStore{}}
				c.FreshResults = true
				c.TreatSkippedAsFailure = false
				c.JSONFailureStatus = 503
				if c.OhDearSecret != "" {
					c.OhDearPath = "/health"
				}
				c.Checks = []health.Registration{health.Register("Database", health.DatabaseCheck{}), health.Register("DebugMode", health.DebugModeCheck{Expected: false}), health.Register("Environment", health.EnvironmentCheck{Expected: "production"}), health.Register("SuspiciousLogin", services.SuspiciousLoginCheck{})}
			}),
		},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Global.Append(blogmiddleware.Preview{})
			m.Global.Append(csp.AddCspHeaders{})
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(blogmiddleware.LoginDevice{})
			m.Web.Append(blogmiddleware.NoStore{})
			m.Web.Append(blogmiddleware.ExperimentalWrites{})
		},
		Commands: []laravel.Command{&commands.Fixtures{}, &commands.GenerateEmbeddings{}, &commands.ComputeRelatedPosts{}, &commands.GenerateOGImages{}, &commands.ClearOGImages{}, &commands.PreheatOGImages{}},
	}
}
