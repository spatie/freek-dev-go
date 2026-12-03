package services

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	responsecache "github.com/spatie/laravel-responsecache-go"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/str"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

func NextPublishDate(ctx context.Context) (time.Time, error) {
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

type ModerationMail struct {
	Subject string
	Text    string
	Author  string
	URL     string
	Actions []MailAction
}

type MailAction struct{ Label, URL string }

func (m ModerationMail) Build() mail.Message {
	body := "<p>" + html.EscapeString(m.Text) + "</p><p>" + html.EscapeString(m.Author) + "</p>"
	if m.URL != "" {
		body += `<p><a href="` + html.EscapeString(m.URL) + `">` + html.EscapeString(m.URL) + `</a></p>`
	}
	for _, action := range m.Actions {
		body += `<p><a href="` + html.EscapeString(action.URL) + `">` + html.EscapeString(action.Label) + `</a></p>`
	}
	return mail.Message{Subject: m.Subject, HTML: body}
}

func NotifySubmission(ctx context.Context, kind string, id int64, message ModerationMail) error {
	if !From(ctx).Notifications {
		return nil
	}
	parameter := "link"
	actions := []MailAction{{Label: "Approve", URL: "approve"}, {Label: "Reject", URL: "reject"}}
	if kind == "testimonial" {
		parameter = "testimonial"
	} else {
		actions = append(actions, MailAction{Label: "Approve and create post", URL: "approve-and-create-post"})
	}
	for _, action := range actions {
		link, err := urls.TemporarySignedRouteUntil(ctx, kind+"."+action.URL, date.Now(ctx).AddDate(0, 1, 0), parameter, id)
		if err != nil {
			return err
		}
		message.Actions = append(message.Actions, MailAction{Label: action.Label, URL: link})
	}
	return mail.To(mail.Addr("freek@spatie.be")).Send(ctx, message)
}

func ModerateLink(ctx context.Context, id int64, action string) (bool, error) {
	if From(ctx).ReadOnly {
		return false, web.Errorf(403, "This preview is read-only.")
	}
	changed := false
	err := db.Transaction(ctx, func(ctx context.Context) error {
		link, err := db.Table("links").Where("id", "=", id).LockForUpdate().First[models.Link](ctx)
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
			scheduled, err := NextPublishDate(ctx)
			if err != nil {
				return err
			}
			html, err := Editorial(ctx, Value(link.Text))
			if err != nil {
				return err
			}
			if err := db.Table("posts").Insert(ctx, db.Values{"title": link.Title, "slug": str.Slug(link.Title), "text": link.Text, "html": html, "author": "Freek Van der Herten", "external_url": link.URL, "submitted_by_user_id": link.UserID, "published": false, "archived": false, "original_content": false, "send_automated_tweet": false, "preview_secret": str.Random(32), "publish_date": scheduled.Format("2006-01-02 15:04:05"), "created_at": date.Now(ctx), "updated_at": date.Now(ctx)}); err != nil {
				return err
			}
		}
		if _, err := db.Table("links").Where("id", "=", id).Update(ctx, values); err != nil {
			return err
		}
		if action != "reject" && From(ctx).Notifications {
			user, err := model.Find[models.User](ctx, link.UserID)
			if err != nil {
				return err
			}
			if err := mail.To(mail.Addr(user.Email, user.Name)).Send(ctx, ModerationMail{Subject: "Your link was approved", Text: fmt.Sprintf("Your link %q was approved. Thank you for sharing it!", link.Title), URL: strings.TrimRight(config.From(ctx).App.URL, "/") + "/community"}); err != nil {
				return err
			}
		}
		changed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, responsecache.From(ctx).Clear(ctx)
}
