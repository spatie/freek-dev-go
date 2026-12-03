package fixtures

import (
	"context"
	"fmt"

	"github.com/spatie/freek-dev-go/services"
	"go.laravel.com/db"
)

func Create(ctx context.Context) error {
	if !services.From(ctx).Fixture || services.From(ctx).ReadOnly {
		return fmt.Errorf("fixture creation requires BLOG_DISPOSABLE=true and BLOG_READONLY=false")
	}
	for _, sql := range []string{
		`CREATE TABLE IF NOT EXISTS suspicious_login_attempts (id TEXT PRIMARY KEY, user_type TEXT NOT NULL, user_id TEXT, identifier TEXT, successful BOOLEAN NOT NULL, blocked BOOLEAN NOT NULL, observed_at BIGINT NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS rust_post_image_requests (post_id BIGINT PRIMARY KEY, generation BIGINT NOT NULL, completed_generation BIGINT NOT NULL, available_at BIGINT NOT NULL, owner TEXT)`,
		`CREATE TABLE IF NOT EXISTS media (id INTEGER PRIMARY KEY AUTOINCREMENT, uuid TEXT, model_type TEXT NOT NULL, model_id INTEGER NOT NULL, collection_name TEXT NOT NULL, name TEXT NOT NULL, file_name TEXT NOT NULL, mime_type TEXT, disk TEXT NOT NULL, conversions_disk TEXT, size INTEGER NOT NULL, manipulations JSON NOT NULL, custom_properties JSON NOT NULL, responsive_images JSON NOT NULL, generated_conversions JSON NOT NULL, order_column INTEGER, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS personal_access_tokens (id INTEGER PRIMARY KEY AUTOINCREMENT, tokenable_type TEXT NOT NULL, tokenable_id INTEGER NOT NULL, name TEXT NOT NULL, token TEXT NOT NULL UNIQUE, abilities TEXT, last_used_at DATETIME, expires_at DATETIME, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS monitored_feeds (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, url TEXT NOT NULL, url_hash TEXT NOT NULL UNIQUE, type TEXT NOT NULL, enabled BOOLEAN NOT NULL DEFAULT TRUE, baseline_before DATETIME, last_checked_at DATETIME, last_error TEXT, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS seen_feed_items (id INTEGER PRIMARY KEY AUTOINCREMENT, monitored_feed_id INTEGER NOT NULL, identifier TEXT NOT NULL, identifier_hash TEXT NOT NULL, url TEXT NOT NULL, url_hash TEXT NOT NULL, title TEXT, published_at DATETIME, seen_at DATETIME NOT NULL, created_at DATETIME, updated_at DATETIME, UNIQUE(monitored_feed_id, identifier_hash))`,
		`CREATE TABLE IF NOT EXISTS password_reset_tokens (email TEXT PRIMARY KEY, token TEXT NOT NULL, created_at DATETIME)`,
		"CREATE TABLE IF NOT EXISTS rust_cache (`key` TEXT PRIMARY KEY, value TEXT NOT NULL, expiration DATETIME NOT NULL)",
		"CREATE TABLE IF NOT EXISTS rust_cache_locks (`key` TEXT PRIMARY KEY, owner TEXT NOT NULL, expiration DATETIME NOT NULL)",
		`CREATE TABLE IF NOT EXISTS rust_edge_invalidations (target TEXT PRIMARY KEY, generation BIGINT NOT NULL, purged_generation BIGINT NOT NULL, available_at BIGINT NOT NULL, owner TEXT)`,
		`CREATE TABLE IF NOT EXISTS posts (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, slug TEXT NOT NULL, text TEXT, html TEXT, author TEXT NOT NULL DEFAULT 'Freek Van der Herten', publish_date DATETIME, published BOOLEAN NOT NULL DEFAULT FALSE, archived BOOLEAN NOT NULL DEFAULT FALSE, original_content BOOLEAN NOT NULL DEFAULT FALSE, external_url TEXT, submitted_by_user_id INTEGER, shared_tweet_url TEXT, shared_tweet_text TEXT, shared_tweet_author TEXT, series_slug TEXT, related_post_ids JSON, embedding JSON, preview_secret TEXT NOT NULL DEFAULT '', send_automated_tweet BOOLEAN NOT NULL DEFAULT FALSE, author_twitter_handle TEXT, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS tags (id INTEGER PRIMARY KEY AUTOINCREMENT, name JSON NOT NULL, slug JSON NOT NULL, type TEXT, order_column INTEGER, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS taggables (tag_id INTEGER NOT NULL, taggable_id INTEGER NOT NULL, taggable_type TEXT NOT NULL, PRIMARY KEY(tag_id, taggable_id, taggable_type))`,
		`CREATE TABLE IF NOT EXISTS users (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, email TEXT NOT NULL, password TEXT NOT NULL, remember_token TEXT, email_verified_at DATETIME, twitter_handle TEXT, admin BOOLEAN NOT NULL DEFAULT FALSE, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS newsletter_campaigns (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, slug TEXT NOT NULL, edition_number INTEGER NOT NULL, web_view_html TEXT NOT NULL, sent_at DATETIME NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS newsletter_testimonials (id INTEGER PRIMARY KEY AUTOINCREMENT, text TEXT NOT NULL, author_name TEXT NOT NULL, author_title TEXT, author_url TEXT, avatar_url TEXT, is_active BOOLEAN NOT NULL DEFAULT FALSE, sort_order INTEGER NOT NULL DEFAULT 0, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS talks (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, location TEXT NOT NULL, presented_at DATETIME NOT NULL, video_link TEXT, slides_link TEXT, joindin_link TEXT, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS videos (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, text TEXT NOT NULL, embed TEXT NOT NULL, html TEXT, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS links (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, title TEXT NOT NULL, slug TEXT NOT NULL, text TEXT, url TEXT NOT NULL, status TEXT NOT NULL, publish_date DATETIME, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE IF NOT EXISTS ads (id INTEGER PRIMARY KEY AUTOINCREMENT, text TEXT, html TEXT, starts_at DATETIME NOT NULL, ends_at DATETIME NOT NULL, display_on_url TEXT, created_at DATETIME, updated_at DATETIME)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}
