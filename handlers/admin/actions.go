package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	responsecache "github.com/spatie/laravel-responsecache-go"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

func nextPublishDate(ctx context.Context) (time.Time, error) {
	zone, err := time.LoadLocation("Europe/Brussels")
	if err != nil {
		return time.Time{}, err
	}
	now := date.Now(ctx).In(zone)
	day := time.Date(now.Year(), now.Month(), now.Day(), 14, now.Minute(), now.Second(), 0, zone)
	for {
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
			exists, err := db.Table("posts").Where("publish_date", ">=", day.Format("2006-01-02")+" 00:00:00").Where("publish_date", "<", day.AddDate(0, 0, 1).Format("2006-01-02")+" 00:00:00").Exists(ctx)
			if err != nil {
				return time.Time{}, err
			}
			if !exists {
				return day, nil
			}
		}
		day = day.AddDate(0, 0, 1)
	}
}

func Action(r *web.Request) *web.Response {
	resource, ok := resource(r.PathValue("resource"))
	if !ok {
		return web.Abort(404)
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return web.Abort(404)
	}
	action := r.PathValue("action")
	err = db.Transaction(r, func(ctx context.Context) error {
		if resource.Slug == "posts" && action == "schedule" {
			post, err := model.Find[models.Post](ctx, id)
			if err != nil {
				return err
			}
			if post.PublishDate != nil {
				return nil
			}
			scheduled, err := nextPublishDate(ctx)
			if err != nil {
				return err
			}
			_, err = db.Table("posts").Where("id", "=", id).WhereNull("publish_date").Update(ctx, db.Values{"publish_date": scheduled.Format("2006-01-02 15:04:05"), "updated_at": date.Now(ctx)})
			return err
		}
		if resource.Slug != "links" || !slices.Contains([]string{"approve", "reject", "approve-and-create-post"}, action) {
			return web.Errorf(404, "Unknown admin action")
		}
		link, err := db.Table("links").Where("id", "=", id).LockForUpdate().First[struct {
			ID     int64
			UserID int64
			Title  string
			Text   *string
			URL    string
			Status string
		}](ctx)
		if err != nil {
			return err
		}
		if action != "reject" && link.Status == "approved" {
			return nil
		}
		values := db.Values{"status": "approved", "publish_date": date.Now(ctx), "updated_at": date.Now(ctx)}
		if action == "reject" {
			values = db.Values{"status": "rejected", "updated_at": date.Now(ctx)}
		}
		if action == "approve-and-create-post" {
			scheduled, err := nextPublishDate(ctx)
			if err != nil {
				return err
			}
			html, err := services.Editorial(ctx, services.Value(link.Text))
			if err != nil {
				return err
			}
			if err := db.Table("posts").Insert(ctx, db.Values{"title": link.Title, "slug": str.Slug(link.Title), "text": link.Text, "html": html, "author": "Freek Van der Herten", "external_url": link.URL, "submitted_by_user_id": link.UserID, "published": false, "archived": false, "original_content": false, "send_automated_tweet": false, "preview_secret": str.Random(32), "publish_date": scheduled.Format("2006-01-02 15:04:05"), "created_at": date.Now(ctx), "updated_at": date.Now(ctx)}); err != nil {
				return err
			}
		}
		_, err = db.Table("links").Where("id", "=", id).Update(ctx, values)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := responsecache.From(r).Clear(r); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(fmt.Sprintf("/admin/%s/%d/edit", resource.Slug, id)).With("status", "Action completed. No email was sent.")
}

type Selection struct {
	IDs []int64 `json:"ids"`
}

func (f *Selection) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.IDs, rule.Required, rule.Max(100), rule.Each(rule.Min(1))))
}

func BulkDelete(r *web.Request) *web.Response {
	resource, ok := resource(r.PathValue("resource"))
	if !ok {
		return web.Abort(404)
	}
	selection, err := r.Validate[Selection]()
	if err != nil {
		return web.Fail(err)
	}
	if resource.Slug == "users" && slices.Contains(selection.IDs, auth.User[models.User](r).ID) {
		return web.Invalid("ids", "You cannot delete your own account.")
	}
	if err := destroy(r, resource, selection.IDs); err != nil {
		return web.Fail(err)
	}
	if err := responsecache.From(r).Clear(r); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/admin/"+resource.Slug).With("status", "Selected records deleted.")
}

func Search(r *web.Request) *web.Response {
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	results := []map[string]string{}
	if search != "" {
		for _, resource := range Resources {
			if len(resource.Searchable) == 0 {
				continue
			}
			records, err := query(resource).WhereGroup(func(q *db.Query) *db.Query {
				for _, column := range resource.Searchable {
					q = q.OrWhereLike(column, "%"+search+"%", false)
				}
				return q
			}).Limit(10).Get[Record](r)
			if err != nil {
				return web.Fail(err)
			}
			for _, record := range records {
				values, err := data(record)
				if err != nil {
					return web.Fail(err)
				}
				title, _ := values[resource.Searchable[0]].(string)
				if resource.Slug == "tags" {
					var names map[string]string
					if err := json.Unmarshal([]byte(title), &names); err != nil {
						return web.Fail(err)
					}
					title = names["en"]
				}
				results = append(results, map[string]string{"title": title, "resource": resource.Label, "url": fmt.Sprintf("/admin/%s/%d/edit", resource.Slug, record.ID)})
			}
		}
	}
	return resources.Render(r, "admin.search", map[string]any{"resources": Resources, "listing": map[string]string{"q": search}, "results": results})
}
