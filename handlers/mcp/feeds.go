package mcp

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/services"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

type monitoredFeed struct {
	ID                                                  int64
	Name, URL, Type                                     string
	URLHash                                             string
	Enabled                                             bool
	BaselineBefore, LastCheckedAt, CreatedAt, UpdatedAt *time.Time
	LastError                                           *string
}

func (monitoredFeed) TableName() string { return "monitored_feeds" }

type seenItem struct {
	ID, MonitoredFeedID                       int64
	Identifier, URL                           string
	Title                                     *string
	PublishedAt, SeenAt, CreatedAt, UpdatedAt *time.Time
}

func (seenItem) TableName() string { return "seen_feed_items" }

func feed(ctx context.Context, id int64) (monitoredFeed, error) {
	value, err := model.Find[monitoredFeed](ctx, id)
	if db.IsNotFound(err) {
		return value, invalid("feed_id", "The selected feed does not exist.")
	}
	return value, err
}

func utcJSON(value *time.Time) any {
	if value == nil {
		return nil
	}
	return services.PublicationTime(*value).UTC().Format("2006-01-02T15:04:05.000000Z")
}

func feedResource(value monitoredFeed) map[string]any {
	return map[string]any{"id": value.ID, "name": value.Name, "url": value.URL, "type": value.Type, "enabled": value.Enabled,
		"baseline_before": utcJSON(value.BaselineBefore), "last_checked_at": utcJSON(value.LastCheckedAt), "last_error": value.LastError,
		"created_at": utcJSON(value.CreatedAt), "updated_at": utcJSON(value.UpdatedAt)}
}

func itemResource(value seenItem) map[string]any {
	return map[string]any{"id": value.ID, "monitored_feed_id": value.MonitoredFeedID, "identifier": value.Identifier, "url": value.URL, "title": value.Title,
		"published_at": utcJSON(value.PublishedAt), "seen_at": utcJSON(value.SeenAt), "created_at": utcJSON(value.CreatedAt), "updated_at": utcJSON(value.UpdatedAt)}
}

func listFeeds(ctx context.Context, input arguments) (any, error) {
	query := model.Query[monitoredFeed]()
	for _, field := range []string{"enabled", "type"} {
		if input.has(field) {
			query = query.Where(field, "=", input[field])
		}
	}
	values, err := query.OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	feeds := []map[string]any{}
	for _, value := range values {
		resource := feedResource(value)
		resource["seen_items_count"], err = db.Table("seen_feed_items").Where("monitored_feed_id", "=", value.ID).Count(ctx)
		if err != nil {
			return nil, err
		}
		feeds = append(feeds, resource)
	}
	return map[string]any{"feeds": feeds}, nil
}

func digest(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

func storedTime(value time.Time) string {
	zone, _ := time.LoadLocation("Europe/Brussels")
	return value.In(zone).Format("2006-01-02 15:04:05")
}

var strictTimestamp = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[+-]\d{2}:\d{2}$`)

func timestamp(value, field string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil || !strictTimestamp.MatchString(value) {
		return time.Time{}, invalid(field, "Use ISO 8601 with seconds and a timezone offset.")
	}
	return parsed, nil
}

func saveFeed(ctx context.Context, input arguments) (any, error) {
	if input.has("url") && !validHTTPURL(input.text("url")) {
		return nil, invalid("url", "Use an HTTP(S) URL.")
	}
	previous := monitoredFeed{}
	var err error
	if input.has("id") {
		previous, err = feed(ctx, input.number("id", 0))
	} else {
		if !input.has("url") {
			return nil, invalid("url", "URL is required without id.")
		}
		previous, err = model.Query[monitoredFeed]().Where("url_hash", "=", digest(input.text("url"))).First(ctx)
		if db.IsNotFound(err) {
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	values := db.Values{"updated_at": storedTime(date.Now(ctx))}
	for _, field := range []string{"name", "url", "type"} {
		if previous.ID == 0 && strings.TrimSpace(input.text(field)) == "" {
			return nil, invalid(field, "This field is required for a new source.")
		}
		if input.has(field) {
			values[field] = input[field]
		}
	}
	if input.has("url") {
		hash := digest(input.text("url"))
		exists, err := db.Table("monitored_feeds").Where("url_hash", "=", hash).Where("id", "!=", previous.ID).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, invalid("url", "This URL already belongs to another monitored feed.")
		}
		values["url_hash"] = hash
	}
	if input.has("enabled") {
		values["enabled"] = input["enabled"]
	}
	if input.has("baseline_before") {
		if previous.ID != 0 {
			return nil, invalid("baseline_before", "The baseline is creation-only.")
		}
		baseline, err := timestamp(input.text("baseline_before"), "baseline_before")
		if err != nil {
			return nil, err
		}
		if baseline.After(date.Now(ctx)) {
			return nil, invalid("baseline_before", "Must not be in the future.")
		}
		values["baseline_before"] = storedTime(baseline)
	}
	id := previous.ID
	if id == 0 {
		values["created_at"] = values["updated_at"]
		if !input.has("enabled") {
			values["enabled"] = true
		}
		id, err = db.Table("monitored_feeds").InsertGetID(ctx, values)
	} else {
		_, err = db.Table("monitored_feeds").Where("id", "=", id).Update(ctx, values)
	}
	if err != nil {
		return nil, err
	}
	value, err := feed(ctx, id)
	return map[string]any{"feed": feedResource(value)}, err
}

func listItems(ctx context.Context, input arguments) (any, error) {
	value, err := feed(ctx, input.number("feed_id", 0))
	if err != nil {
		return nil, err
	}
	query := model.Query[seenItem]().Where("monitored_feed_id", "=", value.ID)
	total, err := query.Count(ctx)
	if err != nil {
		return nil, err
	}
	page, perPage := int(input.number("page", 1)), int(input.number("per_page", 50))
	values, err := query.OrderByDesc("id").Offset((page - 1) * perPage).Limit(perPage).Get(ctx)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, value := range values {
		items = append(items, itemResource(value))
	}
	return map[string]any{"items": items, "current_page": page, "last_page": max(1, (total+perPage-1)/perPage), "total": total}, nil
}

func recordCheck(ctx context.Context, input arguments) (any, error) {
	if input.has("error") == input.has("items") {
		return nil, invalid("items", "Send either items or error, not both.")
	}
	if input.has("error") && strings.TrimSpace(input.text("error")) == "" {
		return nil, invalid("error", "This field is required without items.")
	}
	items, _ := input["items"].([]any)
	for _, raw := range items {
		item := arguments(raw.(map[string]any))
		if strings.TrimSpace(item.text("identifier")) == "" {
			return nil, invalid("identifier", "An identifier is required.")
		}
		if !validHTTPURL(item.text("url")) {
			return nil, invalid("url", "Use an HTTP(S) URL.")
		}
		if item["published_at"] != nil {
			if _, err := timestamp(item.text("published_at"), "published_at"); err != nil {
				return nil, err
			}
		}
	}
	var output map[string]any
	err := db.Transaction(ctx, func(ctx context.Context) error {
		value, err := model.Query[monitoredFeed]().Where("id", "=", input.number("feed_id", 0)).LockForUpdate().First(ctx)
		if db.IsNotFound(err) {
			return invalid("feed_id", "The selected feed does not exist.")
		}
		if err != nil {
			return err
		}
		now := storedTime(date.Now(ctx))
		values := db.Values{"last_checked_at": now, "updated_at": now, "last_error": nil}
		newItems := []map[string]any{}
		initialized := false
		if input.has("error") {
			values["last_error"] = input["error"]
		} else {
			for _, raw := range items {
				item := arguments(raw.(map[string]any))
				identifierHash, urlHash := digest(item.text("identifier")), digest(item.text("url"))
				exists, err := db.Table("seen_feed_items").Where("monitored_feed_id", "=", value.ID).WhereGroup(func(query *db.Query) *db.Query {
					return query.Where("identifier_hash", "=", identifierHash).OrWhere("url_hash", "=", urlHash)
				}).Exists(ctx)
				if err != nil {
					return err
				}
				if exists {
					continue
				}
				row := db.Values{"monitored_feed_id": value.ID, "identifier": item.text("identifier"), "url": item.text("url"), "identifier_hash": identifierHash, "url_hash": urlHash,
					"title": item["title"], "published_at": nil, "seen_at": now, "created_at": now, "updated_at": now}
				var published time.Time
				if item["published_at"] != nil {
					published, _ = timestamp(item.text("published_at"), "published_at")
					row["published_at"] = storedTime(published)
				}
				id, err := db.Table("seen_feed_items").InsertGetID(ctx, row)
				if err != nil {
					return err
				}
				if value.BaselineBefore != nil && (published.IsZero() || published.After(services.PublicationTime(*value.BaselineBefore))) {
					saved, err := model.Find[seenItem](ctx, id)
					if err != nil {
						return err
					}
					newItems = append(newItems, itemResource(saved))
				}
			}
			initialized = value.BaselineBefore == nil && len(items) > 0
			if initialized {
				values["baseline_before"] = now
			}
		}
		if _, err := db.Table("monitored_feeds").Where("id", "=", value.ID).Update(ctx, values); err != nil {
			return err
		}
		value, err = feed(ctx, value.ID)
		if err != nil {
			return err
		}
		output = map[string]any{"feed": feedResource(value), "new_items": newItems}
		if !input.has("error") {
			output["initialized"] = initialized
		}
		return nil
	})
	return output, err
}
