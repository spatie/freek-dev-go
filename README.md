# Freek.dev Go preview

An unfinished, read-only port of freek.dev to Laravel for Go. This is not the active blog and is not ready to replace it.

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
- Writable mode requires `BLOG_DISPOSABLE=true`, a SQLite database path containing `fixture`, and an environment other than `production`.
- No application migrations are registered. Never run generic migrations against the PHP migration ledger.
- Sessions, response caching, and other application cache entries use memory. The preview uses its own session cookie name.
- Subscription forms cannot contact the live Mailcoach list. Authentication, moderation, and other submissions are not implemented.
- Responses carry `X-Robots-Tag: noindex, nofollow`. The preview's robots file disallows all crawling.
- No production credentials are included. Use a separate bucket-scoped read-only key when object storage is connected.

## Current coverage

Public posts, original posts, draft-secret visibility, tags, topics, search, archives, uses, community links, music, speaking, static pages, newsletter archives, active testimonials, and page-specific advertisements have read paths. The three Atom feeds use Spatie Feed. Tags, Markdown, response caching, and health checks use their Spatie Go packages. Guest pages use five-minute shared caching and 60-second browser caching. Forms and search use `no-store`.

Still missing are the admin, authentication, registration and password resets, submissions and signed moderation, MCP, media uploads and object-storage delivery, sitemap and full SEO/OG behavior, embeddings, GA4 popularity refresh, durable edge-purge retries, server ticks, backups, suspicious-login reporting, and production health integrations. Permission, Media Library, Sitemap, CSP, Schedule Monitor, and Ray still need integration. Flare has no released Go package in the current rollout and needs a decision before implementation.

Templates for unfinished features have been retained as porting inputs, not as evidence that those features work. Only a subset of the PHP and Rust tests has been ported. Pixel parity is not yet established. A small public-content fixture cannot reproduce production's topics, popular posts, campaigns, or random testimonials.

## Checks

```sh
go test ./...
go test -race ./...
go vet ./...
npm test
npm run build
```

HTTP tests create their own PHP-shaped SQLite fixtures in temporary directories. They do not connect to production or run generic migrations. Date fixtures copied from the Rust port check PHP's Brussels DST gap and fold behavior through the Atom feed.
