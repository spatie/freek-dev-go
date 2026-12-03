# Freek.dev Go preview

This was an experimental Go port of freek.dev. It is no longer maintained. The preview app has been retired, and this public repository is archived for reference.

An experimental port of freek.dev to Laravel for Go. This is not the active blog and is not ready to replace it.

The PHP application defines behavior and design. The Rust port supplies the current HTML, styles, scripts, assets, and porting fixtures. Gonja renders the existing Jinja templates with autoescaping enabled, so porting the backend does not require a frontend rewrite.

## Run locally

Requires Go 1.27 and Node.js 22 or newer. `.agents/setup` installs the pinned Go toolchain in an Amp orb and builds the application.

```sh
npm ci
npm run build
go build -o storage/freek-dev-go .
cp .env.example .env
./storage/freek-dev-go key:generate
BLOG_READONLY=false ./storage/freek-dev-go preview:fixtures
./storage/freek-dev-go serve --host 0.0.0.0 --port 8080
```

The fixture command creates an empty, disposable SQLite schema. It does not import production content. In an orb, run `amp orb services ensure` after configuring `.env` and creating that schema.

## Safety boundary

- Read-only mode is the default. HTTP writes are rejected and database connections use MySQL session read-only transactions or SQLite `query_only`.
- Local writable mode requires `BLOG_DISPOSABLE=true`, a SQLite database path containing `fixture`, and an environment other than `production`.
- Freek explicitly approved the Cloud experiment using the existing database with normal read/write access. It requires `BLOG_EXPERIMENTAL=true` and `BLOG_READONLY=false`. Only `freek@spatie.be` may log in or make web writes in this mode. Admin edits affect the live blog database.
- No application migrations are registered. Never run generic migrations against the PHP migration ledger.
- Sessions, response caching, and other application cache entries use memory. The preview uses its own session cookie name.
- Subscription forms cannot contact the live Mailcoach list. Password resets are disabled by default with `BLOG_PASSWORD_RESETS=false`. Enabling them outside disposable fixtures requires a real mail transport, so reset links cannot leak into the log mailer. Experimental post saves disable automated tweets. No workers, scheduled tasks, backups, edge purges or other background writes run.
- Responses carry `X-Robots-Tag: noindex, nofollow`. The preview's robots file disallows all crawling.
- No production credentials are included. Use a separate bucket-scoped read-only key when object storage is connected.

## Current coverage

Public posts, original posts, draft-secret visibility, tags, topics, search, archives, uses, community links, music, speaking, static pages, newsletter archives, active testimonials, and page-specific advertisements have read paths. The homepage reads the existing popular-post ranking without refreshing or changing it. The three Atom feeds use Spatie Feed. Tags, Markdown, response caching, sitemap generation, and health checks use their Spatie Go packages. Guest pages use five-minute shared caching and 60-second browser caching. Forms and search use `no-store`.

Login, logout, remember-me sessions, login throttling and admin resource editing are implemented. Posts support Markdown, tags, draft previews and Brussels scheduling. Links support approval, rejection and conversion to scheduled draft posts without email. The admin also edits ads, tags, talks, videos, testimonials and users, with search and bulk deletion. Registration is available only in disposable local mode, not the Cloud experiment.

Password resets use the existing PHP token table, with hashed one-time tokens, expiration, throttling and remember-token rotation. The complete flow is tested with disposable fixtures and fake mail. It remains disabled in Cloud.

Still missing are public submissions and signed moderation, MCP, media uploads, automatic tweet loading, admin analytics/newsletter generation, full SEO/OG behavior, embeddings, GA4 popularity refresh, durable edge-purge retries, server ticks, backups, suspicious-login reporting, and production health integrations. Permission, Media Library, CSP, Schedule Monitor, and Ray still need integration.

Templates for unfinished features have been retained as porting inputs, not as evidence that those features work. Only a subset of the PHP and Rust tests has been ported. Pixel parity is not yet established. A small public-content fixture cannot reproduce production's topics, popular posts, campaigns, or random testimonials.

## Error reporting

Laravel Go logs reported errors through its configured logger. The framework's `laravel.Options.Errors.Report` callback in `bootstrap/app.go` is the integration point for the future Flare Go client. Both failed requests and `laravel.Report(ctx, err)` use that hook. Logging happens independently of the callback, so adding Flare will not replace local or Cloud logs.

The Flare team is building its Go client. This app does not implement a separate client or send errors to an improvised endpoint.

## Cloud preview

The separate Laravel Cloud app is `freek.dev (Go)`, with a `preview` environment on this repository's `main` branch. It has no custom domain. Push-to-deploy, deploy hooks and the scheduler are disabled. Deploy and post-deploy commands are empty, and startup and readiness probes use `/up`.

Cloud detects `go.laravel.com` and builds the app with `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o app .` after building frontend assets. The start command is `./app`. Runtime configuration uses `BLOG_EXPERIMENTAL=true`, `BLOG_READONLY=false` and `BLOG_DISPOSABLE=false`.

The initial preview used `DATABASE_URL=sqlite:database/fixtures/public-preview.sqlite`. This bundled, read-only snapshot contains published content imported from public freek.dev pages, not a production database export. Its user records have placeholder emails and unusable passwords. It contains no drafts or production credentials, and remains available for isolated local previews.

The Cloud experiment attaches the existing `freek_dev` schema through Laravel Cloud, which supplies the connection credentials without copying them into source or chat. Attaching a database must leave deploy and post-deploy commands empty. Never run migrations or modify the PHP migration ledger. The `object-storage` disk has a separate bucket-scoped read-only key named `freek-dev-go-assets`, not the Rust app's key.

## Checks

```sh
go test ./...
go test -race ./...
go vet ./...
npm run build
npm test
```

HTTP tests create their own PHP-shaped SQLite fixtures in temporary directories. They do not connect to production or run generic migrations. Date fixtures copied from the Rust port check PHP's Brussels DST gap and fold behavior through the Atom feed.
