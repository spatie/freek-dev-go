package pages

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/handlers/posts"
	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	"go.laravel.com/model"
	"go.laravel.com/str"
	"go.laravel.com/web"
)

func About(r *web.Request) *web.Response {
	records, err := models.Published().Where("original_content", "=", true).Limit(5).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	articles, err := services.Articles(r, records, false)
	if err != nil {
		return web.Fail(err)
	}
	return resources.Render(r, "about", map[string]any{"recent_originals": articles, "hide_bio": true})
}

func Music(r *web.Request) *web.Response {
	var releases map[string]any
	if err := json.Unmarshal(resources.Music, &releases); err != nil {
		return web.Fail(err)
	}
	return resources.Render(r, "music", map[string]any{"releases": releases})
}

func Speaking(r *web.Request) *web.Response {
	talks, err := model.Query[models.Talk]().OrderByDesc("presented_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	type group struct {
		Title string           `json:"title"`
		Talks []map[string]any `json:"talks"`
	}
	groups := []group{}
	byTitle := map[string]int{}
	for _, talk := range talks {
		date := services.PublicationTime(talk.PresentedAt)
		entry := map[string]any{"location": talk.Location, "date": services.DisplayDate(date), "datetime": date.Format(time.RFC3339), "video_link": talk.VideoLink, "slides_link": talk.SlidesLink, "joindin_link": talk.JoindinLink}
		i, found := byTitle[talk.Title]
		if !found {
			i = len(groups)
			byTitle[talk.Title] = i
			groups = append(groups, group{Title: talk.Title})
		}
		groups[i].Talks = append(groups[i].Talks, entry)
	}
	records, err := model.Query[models.Video]().OrderByDesc("created_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	videos := []map[string]any{}
	for _, video := range records {
		campaign := fmt.Sprintf("video-%d-%s", video.ID, str.Slug(video.Title))
		videos = append(videos, map[string]any{"title": video.Title, "embed": strings.ReplaceAll(video.Embed, `width="560" height="315"`, ""), "html": services.TaggedHTML(services.Value(video.HTML), "referral", campaign, services.From(r).TrackedDomains)})
	}
	return resources.Render(r, "speaking", map[string]any{"talks": groups, "videos": videos})
}

func Community(r *web.Request) *web.Response {
	page := posts.Page(r)
	records, err := model.Query[models.Link]().Where("status", "=", "approved").OrderByDesc("created_at").OrderByDesc("id").Offset((page - 1) * 20).Limit(21).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	hasMore := len(records) > 20
	if hasMore {
		records = records[:20]
	}
	links := []map[string]any{}
	for _, link := range records {
		author, err := model.Find[models.User](r, link.UserID)
		if err != nil {
			return web.Fail(err)
		}
		u, err := url.Parse(link.URL)
		if err != nil {
			return web.Fail(err)
		}
		date := ""
		if link.CreatedAt != nil {
			date = services.DisplayDate(*link.CreatedAt)
		}
		campaign := fmt.Sprintf("community-link-%d-%s", link.ID, link.Slug)
		links = append(links, map[string]any{"title": link.Title, "text": services.Value(link.Text), "url": services.TaggedURL(link.URL, "freek.dev", "referral", campaign, services.From(r).TrackedDomains), "host": u.Hostname(), "date": date, "author": author.Name, "twitter_handle": author.TwitterHandle})
	}
	return resources.Render(r, "community", map[string]any{"links": links, "page": page, "has_more": hasMore})
}
