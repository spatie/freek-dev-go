package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	tags "github.com/spatie/laravel-tags-go"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type Authorize struct{}

func (Authorize) Handle(r *web.Request, next web.Next) *web.Response {
	if err := auth.Authorize(r, models.ManageBlog()); err != nil {
		return web.Fail(err)
	}
	return next(r)
}

type Input struct {
	Title               *string `json:"title"`
	Text                *string `json:"text"`
	PublishDate         *string `json:"publish_date"`
	Tags                *string `json:"tags" db:"-"`
	ExternalURL         *string `json:"external_url"`
	SharedTweetURL      *string `json:"shared_tweet_url"`
	SharedTweetAuthor   *string `json:"shared_tweet_author"`
	SharedTweetText     *string `json:"shared_tweet_text"`
	Published           bool    `json:"published"`
	OriginalContent     bool    `json:"original_content"`
	SendAutomatedTweet  bool    `json:"send_automated_tweet"`
	SubmittedByUserID   *int64  `json:"submitted_by_user_id"`
	AuthorTwitterHandle *string `json:"author_twitter_handle"`
	URL                 *string `json:"url"`
	Status              *string `json:"status"`
	DisplayOnURL        *string `json:"display_on_url"`
	StartsAt            *string `json:"starts_at"`
	EndsAt              *string `json:"ends_at"`
	Name                *string `json:"name"`
	Email               *string `json:"email"`
	Location            *string `json:"location"`
	PresentedAt         *string `json:"presented_at"`
	VideoLink           *string `json:"video_link"`
	SlidesLink          *string `json:"slides_link"`
	JoindinLink         *string `json:"joindin_link"`
	Embed               *string `json:"embed"`
	AuthorName          *string `json:"author_name"`
	AuthorTitle         *string `json:"author_title"`
	AuthorURL           *string `json:"author_url"`
	AvatarURL           *string `json:"avatar_url"`
	IsActive            bool    `json:"is_active"`
	SortOrder           int64   `json:"sort_order"`
	Intent              string  `json:"intent" db:"-"`
}

func (f *Input) Rules(r *web.Request) (validation.Rules, error) {
	resource, ok := resource(r.PathValue("resource"))
	if !ok {
		return validation.Rules{}, web.Errorf(404, "Unknown admin resource")
	}
	text := map[string]**string{"title": &f.Title, "text": &f.Text, "publish_date": &f.PublishDate, "tags": &f.Tags, "external_url": &f.ExternalURL, "shared_tweet_url": &f.SharedTweetURL, "shared_tweet_author": &f.SharedTweetAuthor, "shared_tweet_text": &f.SharedTweetText, "author_twitter_handle": &f.AuthorTwitterHandle, "url": &f.URL, "status": &f.Status, "display_on_url": &f.DisplayOnURL, "starts_at": &f.StartsAt, "ends_at": &f.EndsAt, "name": &f.Name, "email": &f.Email, "location": &f.Location, "presented_at": &f.PresentedAt, "video_link": &f.VideoLink, "slides_link": &f.SlidesLink, "joindin_link": &f.JoindinLink, "embed": &f.Embed, "author_name": &f.AuthorName, "author_title": &f.AuthorTitle, "author_url": &f.AuthorURL, "avatar_url": &f.AvatarURL}
	fields := []validation.FieldRules{rule.Field(&f.SortOrder, rule.Min(0)), rule.Field(&f.SubmittedByUserID, model.Exists[models.User]())}
	for _, field := range resource.Fields {
		ptr, ok := text[field.Name]
		if !ok {
			continue
		}
		rules := []validation.Rule{}
		if field.Required {
			rules = append(rules, rule.Required)
		}
		if slices.Contains([]string{"text", "url", "email", "tags"}, field.Kind) {
			rules = append(rules, rule.Max(255))
		}
		if field.Kind == "url" {
			rules = append(rules, rule.URL)
		}
		if field.Kind == "email" {
			rules = append(rules, rule.Email)
		}
		if field.Kind == "date" {
			rules = append(rules, rule.DateFormat("2006-01-02"))
		}
		if field.Kind == "datetime-local" {
			rules = append(rules, rule.DateFormat("2006-01-02T15:04", "2006-01-02T15:04:05"))
		}
		fields = append(fields, rule.Field(ptr, rules...))
	}
	return validation.For(f, fields...), nil
}

type Record struct {
	Input
	ID            int64   `json:"id"`
	Slug          *string `json:"slug"`
	PreviewSecret *string `json:"preview_secret"`
	CreatedAt     *string `json:"created_at"`
}

func query(resource Resource) *db.Query {
	columns := []string{"id"}
	for _, field := range resource.Fields {
		if field.Name != "tags" {
			columns = append(columns, field.Name)
		}
	}
	for _, column := range resource.Columns {
		if column != "formatted_type" && !slices.Contains(columns, column) {
			columns = append(columns, column)
		}
	}
	if resource.Slug == "posts" {
		columns = append(columns, "slug", "preview_secret")
	}
	return db.Table(resource.Table).Select(columns...)
}

func data(value any) (map[string]any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var values map[string]any
	err = json.Unmarshal(encoded, &values)
	return values, err
}

func Index(r *web.Request) *web.Response {
	resource, ok := resource(r.PathValue("resource"))
	if !ok {
		return web.Abort(404)
	}
	listing := r.URL.Query()
	page, _ := strconv.Atoi(listing.Get("page"))
	page = max(1, min(page, 100000))
	perPage, _ := strconv.Atoi(listing.Get("per_page"))
	if !slices.Contains([]int{10, 25, 50, 100}, perPage) {
		perPage = 25
	}
	sort := listing.Get("sort")
	if !slices.Contains(append(slices.Clone(resource.Columns), "id"), sort) || sort == "formatted_type" {
		sort = resource.Sort
	}
	descending := resource.Descending
	if direction := listing.Get("direction"); direction == "asc" || direction == "desc" {
		descending = direction == "desc"
	}
	q := query(resource)
	if search := strings.TrimSpace(listing.Get("q")); search != "" && len(resource.Searchable) > 0 {
		q = q.WhereGroup(func(q *db.Query) *db.Query {
			for _, column := range resource.Searchable {
				q = q.OrWhereLike(column, "%"+search+"%", false)
			}
			return q
		})
	}
	count, err := q.Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if descending {
		q = q.OrderByDesc(sort)
	} else {
		q = q.OrderBy(sort)
	}
	records, err := q.OrderByDesc("id").Offset((page - 1) * perPage).Limit(perPage).Get[Record](r)
	if err != nil {
		return web.Fail(err)
	}
	items := []map[string]any{}
	for _, record := range records {
		values, err := data(record)
		if err != nil {
			return web.Fail(err)
		}
		if resource.Slug == "tags" {
			var translations map[string]string
			if err := json.Unmarshal([]byte(services.Value(record.Name)), &translations); err != nil {
				return web.Fail(err)
			}
			values["name"] = translations["en"]
		}
		values["formatted_type"] = "Post"
		if record.ExternalURL != nil && *record.ExternalURL != "" {
			values["formatted_type"] = "Link"
		}
		if record.SharedTweetURL != nil && *record.SharedTweetURL != "" {
			values["formatted_type"] = "Tweet"
		}
		cells := []map[string]any{}
		for _, name := range resource.Columns {
			cells = append(cells, map[string]any{"name": name, "value": values[name]})
		}
		item := map[string]any{"id": record.ID, "cells": cells}
		if resource.Slug == "posts" {
			item["preview"] = fmt.Sprintf("/%d-%s?preview_secret=%s", record.ID, services.Value(record.Slug), url.QueryEscape(services.Value(record.PreviewSecret)))
		}
		items = append(items, item)
	}
	columns := []map[string]string{}
	for _, column := range resource.Columns {
		columns = append(columns, map[string]string{"name": column, "label": label(column)})
	}
	listing.Set("sort", sort)
	listing.Set("direction", map[bool]string{true: "desc", false: "asc"}[descending])
	listing.Set("per_page", strconv.Itoa(perPage))
	listing.Del("page")
	return resources.Render(r, "admin.index", map[string]any{"resource": resource, "resources": Resources, "items": items, "columns": columns, "count": count, "page": page, "per_page": perPage, "listing": map[string]string{"q": listing.Get("q")}, "suffix": listing.Encode(), "descending": descending, "sort": sort, "has_more": page*perPage < count})
}

func Form(r *web.Request) *web.Response {
	resource, ok := resource(r.PathValue("resource"))
	if !ok {
		return web.Abort(404)
	}
	values := map[string]any{"send_automated_tweet": true, "is_active": true}
	id := r.PathValue("id")
	if id != "" {
		record, err := query(resource).Where("id", "=", id).First[Record](r)
		if err != nil {
			return web.Fail(err)
		}
		values, err = data(record)
		if err != nil {
			return web.Fail(err)
		}
		if resource.Slug == "tags" {
			var translated map[string]string
			if err := json.Unmarshal([]byte(services.Value(record.Name)), &translated); err != nil {
				return web.Fail(err)
			}
			values["name"] = translated["en"]
		}
		if resource.Slug == "posts" {
			owner := models.Post{ID: record.ID}
			bound, err := tags.For(r, &owner)
			if err != nil {
				return web.Fail(err)
			}
			attached, err := bound.Query().Get(r)
			if err != nil {
				return web.Fail(err)
			}
			names := []string{}
			for _, tag := range attached {
				names = append(names, tag.Name.V["en"])
			}
			values["tags"] = strings.Join(names, ", ")
			values["preview"] = fmt.Sprintf("/%d-%s?preview_secret=%s", record.ID, services.Value(record.Slug), url.QueryEscape(services.Value(record.PreviewSecret)))
		}
	}
	sections := []string{}
	for _, field := range resource.Fields {
		if !slices.Contains(sections, field.Section) {
			sections = append(sections, field.Section)
		}
		if value, ok := values[field.Name].(string); ok && slices.Contains([]string{"date", "datetime-local"}, field.Kind) {
			for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05", "2006-01-02"} {
				if parsed, err := time.Parse(layout, value); err == nil {
					if field.Kind == "date" {
						values[field.Name] = parsed.Format("2006-01-02")
					} else {
						values[field.Name] = parsed.Format("2006-01-02T15:04:05")
					}
					break
				}
			}
		}
		if old := r.Session().Get("_old_input." + field.Name); old != nil {
			values[field.Name] = old
		}
	}
	if services.From(r).Experimental {
		values["send_automated_tweet"] = false
	}
	users, err := model.Query[models.User]().OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return resources.Render(r, "admin.form", map[string]any{"resource": resource, "resources": Resources, "id": id, "values": values, "users": users, "sections": sections})
}

func Save(r *web.Request) *web.Response {
	resource, ok := resource(r.PathValue("resource"))
	if !ok {
		return web.Abort(404)
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if r.PathValue("id") != "" && id <= 0 {
		return web.Abort(404)
	}
	if id > 0 {
		if _, err := query(resource).Where("id", "=", id).First[Record](r); err != nil {
			return web.Fail(err)
		}
	}
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	bound, err := data(input)
	if err != nil {
		return web.Fail(err)
	}
	values := db.Values{}
	for _, field := range resource.Fields {
		if field.Kind == "readonly" || field.Name == "tags" {
			continue
		}
		value := bound[field.Name]
		if text, ok := value.(string); ok {
			text = strings.TrimSpace(text)
			value = text
			if text == "" && !field.Required && !slices.Contains([]string{"title", "url", "text"}, field.Name) {
				value = nil
			}
			if text != "" && field.Kind == "datetime-local" {
				parsed, err := time.Parse("2006-01-02T15:04:05", text)
				if err != nil {
					parsed, err = time.Parse("2006-01-02T15:04", text)
				}
				if err != nil {
					return web.Invalid(field.Name, "Enter a valid date.")
				}
				value = services.PublicationTime(parsed).Format("2006-01-02 15:04:05")
			}
		}
		values[field.Name] = value
	}
	if resource.Slug == "posts" {
		if services.Value(input.SharedTweetURL) == "" && services.Value(input.Text) == "" {
			return web.Invalid("text", "Text is required for a regular post.")
		}
		if tweet := services.Value(input.SharedTweetURL); tweet != "" {
			parsed, err := url.Parse(tweet)
			if err != nil || !slices.Contains([]string{"x.com", "www.x.com", "twitter.com", "www.twitter.com"}, strings.ToLower(parsed.Hostname())) || !strings.Contains(parsed.Path, "/status/") {
				return web.Invalid("shared_tweet_url", "Use an X or twitter.com status URL.")
			}
			if services.Value(input.SharedTweetAuthor) == "" || services.Value(input.SharedTweetText) == "" {
				return web.Invalid("shared_tweet_text", "Enter the tweet author and text before saving.")
			}
			values["original_content"] = false
		}
		values["slug"] = str.Slug(services.Value(input.Title))
		if services.From(r).Experimental {
			values["send_automated_tweet"] = false
		}
		if input.Intent == "schedule" {
			scheduled, err := services.NextPublishDate(r)
			if err != nil {
				return web.Fail(err)
			}
			values["publish_date"] = scheduled.Format("2006-01-02 15:04:05")
		}
		if id == 0 {
			values["preview_secret"] = str.Random(32)
			values["archived"] = false
			values["author"] = "Freek Van der Herten"
		}
	}
	if slices.Contains([]string{"posts", "ads", "videos"}, resource.Slug) {
		html, err := services.Editorial(r, services.Value(input.Text))
		if err != nil {
			return web.Fail(err)
		}
		values["html"] = html
	}
	if resource.Slug == "users" {
		exists, err := db.Table("users").Where("email", "=", input.Email).Where("id", "!=", id).Exists(r)
		if err != nil {
			return web.Fail(err)
		}
		if exists {
			return web.Invalid("email", "This email address is already in use.")
		}
		if id == 0 {
			password, err := hash.Make(r, str.Random(64))
			if err != nil {
				return web.Fail(err)
			}
			values["password"] = password
			values["admin"] = false
		}
	}
	if resource.Slug == "links" && id == 0 {
		values["user_id"] = auth.User[models.User](r).ID
		values["slug"] = str.Slug(services.Value(input.Title))
		values["status"] = "pending"
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if resource.Slug == "tags" {
			manager := tags.From(ctx)
			if id == 0 {
				tag, err := manager.Create(ctx, map[string]string{"en": services.Value(input.Name)}, nil)
				if err != nil {
					return err
				}
				id = tag.ID
			} else {
				tag, err := model.Find[tags.Tag](ctx, id)
				if err != nil {
					return err
				}
				tag.Name.V["en"] = services.Value(input.Name)
				if err := manager.Save(ctx, &tag); err != nil {
					return err
				}
			}
		} else {
			values["updated_at"] = date.Now(ctx)
			if id == 0 {
				values["created_at"] = date.Now(ctx)
				var err error
				id, err = db.Table(resource.Table).InsertGetID(ctx, values)
				if err != nil {
					return err
				}
			} else {
				if _, err := db.Table(resource.Table).Where("id", "=", id).Update(ctx, values); err != nil {
					return err
				}
			}
		}
		if resource.Slug == "posts" {
			owner := models.Post{ID: id}
			bound, err := tags.For(ctx, &owner)
			if err != nil {
				return err
			}
			names := []string{}
			for _, name := range strings.Split(services.Value(input.Tags), ",") {
				if name = strings.TrimSpace(name); name != "" {
					names = append(names, name)
				}
			}
			if err := bound.Sync(ctx, tags.Names(names...)); err != nil {
				return err
			}
			return services.RequestOGImage(ctx, id)
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := services.Invalidate(r); err != nil {
		return web.Fail(err)
	}
	r.Session().Flash("status", "Saved.")
	return web.Redirect(fmt.Sprintf("/admin/%s/%d/edit", resource.Slug, id))
}

func Delete(r *web.Request) *web.Response {
	resource, ok := resource(r.PathValue("resource"))
	if !ok {
		return web.Abort(404)
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return web.Abort(404)
	}
	if _, err := query(resource).Where("id", "=", id).First[Record](r); err != nil {
		return web.Fail(err)
	}
	if resource.Slug == "users" && id == auth.User[models.User](r).ID {
		return web.Invalid("id", "You cannot delete your own account.")
	}
	err = destroy(r, resource, []int64{id})
	if err != nil {
		return web.Fail(err)
	}
	if err := services.Invalidate(r); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/admin/" + resource.Slug)
}

func destroy(ctx context.Context, resource Resource, ids []int64) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if resource.Slug == "newsletter-testimonials" {
			for _, id := range ids {
				if err := services.DeleteTestimonial(ctx, id); err != nil {
					return err
				}
			}
			return nil
		}
		if resource.Slug == "posts" {
			for _, id := range ids {
				owner := models.Post{ID: id}
				bound, err := tags.For(ctx, &owner)
				if err != nil {
					return err
				}
				if err := bound.DetachAll(ctx); err != nil {
					return err
				}
			}
		}
		if resource.Slug == "tags" {
			if _, err := db.Table("taggables").WhereIn("tag_id", ids).Delete(ctx); err != nil {
				return err
			}
		}
		_, err := db.Table(resource.Table).WhereIn("id", ids).Delete(ctx)
		return err
	})
}

func Markdown(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Text string `json:"text"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	html, err := services.Editorial(r, form.Text)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]string{"html": html})
}
