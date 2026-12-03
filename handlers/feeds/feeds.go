package feeds

import (
	"fmt"
	"strings"

	feed "github.com/spatie/laravel-feed-go"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/web"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
)

func Show(r *web.Request) *web.Response {
	query := models.Published()
	title, description := "all blogposts", "All blogposts on freek.dev"
	if r.URL.Path == "/feed/originals" {
		query = query.Where("original_content", "=", true)
		title, description = "all originally written blogposts", "All originally written blogposts on freek.dev"
	}
	if r.URL.Path == "/feed/php" {
		topics, err := services.Topics(r)
		if err != nil {
			return web.Fail(err)
		}
		id := int64(-1)
		for _, t := range topics {
			if t.Name == "php" {
				id = t.ID
			}
		}
		query = query.WhereRaw(`EXISTS (SELECT 1 FROM taggables WHERE taggables.taggable_id=posts.id AND taggables.taggable_type=? AND taggables.tag_id=?)`, `App\Models\Post`, id)
		title, description = "all PHP blogposts", "All PHP blogposts on freek.dev"
	}
	posts, err := query.Limit(20).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	base := strings.TrimRight(config.From(r).App.URL, "/")
	f := feed.Feed{Title: "freek.dev - " + title, Description: description, URL: base + r.URL.Path, HomePageURL: base, Language: "en-US", Stylesheet: "/vendor/feed/atom.xsl", Updated: date.Now(r)}
	for _, p := range posts {
		if p.PublishDate == nil {
			continue
		}
		title := p.Title
		if p.OriginalContent {
			title = "★ " + title
		}
		body := services.TaggedHTML(services.Value(p.HTML), "referral", fmt.Sprintf("blogpost-%d-%s", p.ID, p.Slug), services.From(r).TrackedDomains)
		f.Items = append(f.Items, feed.Item{ID: fmt.Sprint(p.ID), Title: title, Link: base + p.Path(), Summary: body, Updated: services.PublicationTime(*p.PublishDate), AuthorName: "Freek Van der Herten", AuthorEmail: "freek@spatie.be"})
	}
	return f.Response(r)
}
