package services

import (
	"fmt"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Presentation(r *web.Request) (map[string]any, error) {
	data := map[string]any{}
	zone, err := time.LoadLocation("Europe/Brussels")
	if err != nil {
		return nil, err
	}
	today := date.Now(r).In(zone)
	current := model.Query[models.Ad]().Where("starts_at", "<", today.AddDate(0, 0, 1).Format("2006-01-02")).Where("ends_at", ">=", today.Format("2006-01-02"))
	ad, err := current.Where("display_on_url", "=", strings.Trim(r.URL.Path, "/")).First(r)
	if db.IsNotFound(err) {
		ad, err = current.WhereRaw("(display_on_url = '' OR display_on_url IS NULL)").First(r)
	}
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil {
		data["advertisement"] = TaggedHTML(Value(ad.HTML), "banner", fmt.Sprintf("ad-%d", ad.ID), From(r).TrackedDomains)
	}
	testimonial, err := model.Query[models.NewsletterTestimonial]().Where("is_active", "=", true).InRandomOrder().First(r)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil {
		avatar, err := TestimonialAvatar(r, testimonial)
		if err != nil {
			return nil, err
		}
		testimonial.AvatarURL = &avatar
		data["testimonial"] = testimonial
	}
	return data, nil
}
