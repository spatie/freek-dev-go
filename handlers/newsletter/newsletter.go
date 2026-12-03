package newsletter

import (
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
)

func Index(r *web.Request) *web.Response {
	campaign, err := model.Query[models.NewsletterCampaign]().OrderByDesc("sent_at").First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	data := map[string]any{}
	if err == nil {
		data["latest_campaign"] = services.Map(campaign)
		data["campaign_date"] = campaign.SentAt.Format("Mon, Jan 2, 2006 at 3:04 PM")
	}
	return resources.Render(r, "newsletter", data)
}

func Archive(r *web.Request) *web.Response {
	campaigns, err := model.Query[models.NewsletterCampaign]().OrderByDesc("sent_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	groups := []map[string]any{}
	year := 0
	for _, c := range campaigns {
		if c.SentAt.Year() != year {
			year = c.SentAt.Year()
			groups = append(groups, map[string]any{"year": year, "campaigns": []map[string]any{}})
		}
		data := services.Map(c)
		data["date"] = c.SentAt.Format("2006-01-02")
		data["short_date"] = c.SentAt.Format("Jan 2")
		group := groups[len(groups)-1]
		group["campaigns"] = append(group["campaigns"].([]map[string]any), data)
	}
	return resources.Render(r, "newsletter-archive", map[string]any{"campaign_years": groups})
}

func Show(r *web.Request) *web.Response {
	c, err := model.Query[models.NewsletterCampaign]().Where("slug", "=", r.PathValue("slug")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	return resources.Render(r, "newsletter-campaign", map[string]any{"campaign": services.Map(c), "campaign_month": c.SentAt.Format("January 2006"), "campaign_date": c.SentAt.Format("Mon, Jan 2, 2006 at 3:04 PM")})
}
