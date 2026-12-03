package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	responsecache "github.com/spatie/laravel-responsecache-go"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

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
	if resource.Slug == "links" && slices.Contains([]string{"approve", "reject", "approve-and-create-post"}, action) {
		if _, err := services.ModerateLink(r, id, action); err != nil {
			return web.Fail(err)
		}
		message := "Action completed. No email was sent."
		if services.From(r).Notifications {
			message = "Action completed."
		}
		return web.Redirect(fmt.Sprintf("/admin/links/%d/edit", id)).With("status", message)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if resource.Slug == "posts" && action == "schedule" {
			post, err := model.Find[models.Post](ctx, id)
			if err != nil {
				return err
			}
			if post.PublishDate != nil {
				return nil
			}
			scheduled, err := services.NextPublishDate(ctx)
			if err != nil {
				return err
			}
			_, err = db.Table("posts").Where("id", "=", id).WhereNull("publish_date").Update(ctx, db.Values{"publish_date": scheduled.Format("2006-01-02 15:04:05"), "updated_at": date.Now(ctx)})
			return err
		}
		return web.Errorf(404, "Unknown admin action")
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
