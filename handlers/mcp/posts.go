package mcp

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
	responsecache "github.com/spatie/laravel-responsecache-go"
	tags "github.com/spatie/laravel-tags-go"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/str"
)

func findPost(ctx context.Context, id int64) (models.Post, error) {
	post, err := model.Find[models.Post](ctx, id)
	if db.IsNotFound(err) {
		return post, invalid("id", "The selected post does not exist.")
	}
	return post, err
}

func listPosts(ctx context.Context, input arguments) (any, error) {
	query := model.Query[models.Post]()
	for _, field := range []string{"published", "original_content"} {
		if input.has(field) {
			query = query.Where(field, "=", input[field])
		}
	}
	if input.has("search") {
		query = query.WhereLike("title", "%"+input.text("search")+"%", false)
	}
	if input.has("tag") {
		var err error
		query, err = tags.From(ctx).Filter(ctx, query, "posts.id", models.Post{}.MorphName(), tags.Names(input.text("tag")), tags.Selection{AnyType: true}, tags.Any)
		if err != nil {
			return nil, err
		}
	}
	total, err := query.Count(ctx)
	if err != nil {
		return nil, err
	}
	page, perPage := int(input.number("page", 1)), int(input.number("per_page", 15))
	posts, err := query.OrderByDesc("publish_date").OrderByDesc("id").Offset((page - 1) * perPage).Limit(perPage).Get(ctx)
	if err != nil {
		return nil, err
	}
	resources := []map[string]any{}
	for _, post := range posts {
		resource, err := postResource(ctx, post)
		if err != nil {
			return nil, err
		}
		resources = append(resources, resource)
	}
	return map[string]any{"posts": resources, "current_page": page, "last_page": max(1, (total+perPage-1)/perPage), "total": total}, nil
}

func postResource(ctx context.Context, post models.Post) (map[string]any, error) {
	metadata, err := db.Table("posts").Select("author_twitter_handle", "send_automated_tweet", "created_at", "updated_at").Where("id", "=", post.ID).First[struct {
		AuthorTwitterHandle  *string
		SendAutomatedTweet   bool
		CreatedAt, UpdatedAt *time.Time
	}](ctx)
	if err != nil {
		return nil, err
	}
	bound, err := tags.For(ctx, &post)
	if err != nil {
		return nil, err
	}
	attached, err := bound.Query().Get(ctx)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, tag := range attached {
		names = append(names, tag.Name.V["en"])
	}
	kind := "link"
	if post.OriginalContent {
		kind = "originalPost"
	}
	if services.Value(post.SharedTweetURL) != "" || slices.Contains(names, "tweet") {
		kind = "tweet"
	}
	link := strings.TrimRight(config.From(ctx).App.URL, "/") + post.Path()
	iso := func(value *time.Time) any {
		if value == nil {
			return nil
		}
		return services.PublicationTime(*value).Format(time.RFC3339)
	}
	return map[string]any{
		"id": post.ID, "title": post.Title, "slug": post.Slug, "text": post.Text, "html": post.HTML,
		"publish_date": iso(post.PublishDate), "published": post.Published, "original_content": post.OriginalContent,
		"external_url": post.ExternalURL, "type": kind, "shared_tweet_url": post.SharedTweetURL,
		"shared_tweet_author": post.SharedTweetAuthor, "shared_tweet_text": post.SharedTweetText,
		"series_slug": post.SeriesSlug, "author_twitter_handle": metadata.AuthorTwitterHandle,
		"send_automated_tweet": metadata.SendAutomatedTweet, "tags": names, "url": link,
		"preview_url": link + "?preview_secret=" + url.QueryEscape(post.PreviewSecret), "created_at": iso(metadata.CreatedAt), "updated_at": iso(metadata.UpdatedAt),
	}, nil
}

func savePost(ctx context.Context, input arguments, id int64) (any, error) {
	previous := models.Post{}
	if id != 0 {
		var err error
		previous, err = findPost(ctx, id)
		if err != nil {
			return nil, err
		}
	}
	values := db.Values{}
	if id == 0 {
		values = db.Values{"text": "", "published": false, "original_content": false, "send_automated_tweet": false}
	}
	for _, field := range []string{"title", "text", "shared_tweet_url", "shared_tweet_author", "shared_tweet_text", "external_url", "author_twitter_handle", "series_slug", "published", "original_content", "send_automated_tweet"} {
		if input.has(field) {
			values[field] = input[field]
		}
	}
	effective := map[string]any{"title": previous.Title, "text": services.Value(previous.Text), "shared_tweet_url": services.Value(previous.SharedTweetURL), "shared_tweet_author": services.Value(previous.SharedTweetAuthor), "shared_tweet_text": services.Value(previous.SharedTweetText)}
	for field := range effective {
		if input.has(field) {
			effective[field] = input[field]
		}
	}
	text := func(field string) string { value, _ := effective[field].(string); return value }
	if strings.TrimSpace(text("title")) == "" {
		return nil, invalid("title", "The title field is required.")
	}
	if tweet := text("shared_tweet_url"); tweet != "" {
		if !services.ValidTweetURL(tweet) {
			return nil, invalid("shared_tweet_url", "Use an X or twitter.com status URL.")
		}
		if services.Value(previous.SharedTweetURL) != tweet && (input.text("shared_tweet_author") == "" || input.text("shared_tweet_text") == "") {
			snapshot, err := services.FetchTweet(ctx, tweet)
			if err != nil {
				return nil, err
			}
			for field, value := range snapshot {
				if input[field] == nil {
					values[field] = value
					effective[field] = value
				}
			}
		}
		if strings.TrimSpace(text("shared_tweet_author")) == "" || strings.TrimSpace(text("shared_tweet_text")) == "" {
			return nil, invalid("shared_tweet_text", "Tweet author and text are required.")
		}
		values["original_content"] = false
		values["send_automated_tweet"] = false
		if effective["text"] == nil {
			values["text"] = ""
		}
	} else if strings.TrimSpace(text("text")) == "" {
		return nil, invalid("text", "Text is required for a regular post.")
	}
	if input["external_url"] != nil && !validHTTPURL(input.text("external_url")) {
		return nil, invalid("external_url", "Use an HTTP(S) URL.")
	}
	if input.has("publish_date") {
		values["publish_date"] = nil
		if value := input.text("publish_date"); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return nil, invalid("publish_date", "Use ISO 8601 with a timezone.")
			}
			zone, _ := time.LoadLocation("Europe/Brussels")
			values["publish_date"] = parsed.In(zone).Format("2006-01-02 15:04:05")
		}
	}
	if input.has("title") || id == 0 {
		values["slug"] = str.Slug(text("title"))
	}
	if input.has("text") || id == 0 {
		html, err := services.Editorial(ctx, text("text"))
		if err != nil {
			return nil, err
		}
		values["html"] = html
	}
	if services.From(ctx).Experimental {
		values["send_automated_tweet"] = false
	}
	zone, _ := time.LoadLocation("Europe/Brussels")
	values["updated_at"] = date.Now(ctx).In(zone).Format("2006-01-02 15:04:05")
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if id == 0 {
			values["created_at"] = values["updated_at"]
			values["preview_secret"] = str.Random(32)
			values["archived"] = false
			values["author"] = "Freek Van der Herten"
			var err error
			id, err = db.Table("posts").InsertGetID(ctx, values)
			if err != nil {
				return err
			}
		} else if _, err := db.Table("posts").Where("id", "=", id).Update(ctx, values); err != nil {
			return err
		}
		if input.has("tags") {
			names := []string{}
			for _, value := range input["tags"].([]any) {
				names = append(names, value.(string))
			}
			return tags.Sync(ctx, &models.Post{ID: id}, tags.Names(names...))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := responsecache.From(ctx).Clear(ctx); err != nil {
		return nil, err
	}
	post, err := findPost(ctx, id)
	if err != nil {
		return nil, err
	}
	resource, err := postResource(ctx, post)
	return map[string]any{"post": resource}, err
}

func deletePost(ctx context.Context, input arguments) (any, error) {
	post, err := findPost(ctx, input.number("id", 0))
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		bound, err := tags.For(ctx, &post)
		if err != nil {
			return err
		}
		if err := bound.DetachAll(ctx); err != nil {
			return err
		}
		_, err = db.Table("posts").Where("id", "=", post.ID).Delete(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := responsecache.From(ctx).Clear(ctx); err != nil {
		return nil, err
	}
	return map[string]any{"deleted_post_id": post.ID}, nil
}

func validHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != ""
}
