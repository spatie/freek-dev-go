package sitemaps

import (
	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
	sitemap "github.com/spatie/laravel-sitemap-go"
	"go.laravel.com/config"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	document := sitemap.NewSitemap(config.From(r).App.URL).AddURLs(
		"/", "/originals", "/topics", "/archive", "/uses", "/about", "/music", "/speaking", "/community", "/newsletter", "/newsletter/archive",
	)
	posts, err := models.Published().WhereNotNull("publish_date").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for _, post := range posts {
		if services.Value(post.ExternalURL) != "" {
			continue
		}
		document.Add(sitemap.NewURL(post.Path()).SetLastModificationDate(services.PublicationTime(*post.PublishDate)))
	}
	topics, err := services.Topics(r)
	if err != nil {
		return web.Fail(err)
	}
	for _, topic := range topics {
		document.Add(sitemap.NewURL("/topics/" + topic.Slug))
	}
	return document.Response()
}
