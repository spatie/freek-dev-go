package routes

import (
	responsecache "github.com/spatie/laravel-responsecache-go"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/spatie/freek-dev-go/handlers/feeds"
	"github.com/spatie/freek-dev-go/handlers/newsletter"
	"github.com/spatie/freek-dev-go/handlers/pages"
	"github.com/spatie/freek-dev-go/handlers/posts"
	blogmiddleware "github.com/spatie/freek-dev-go/middleware"
	"github.com/spatie/freek-dev-go/resources"
)

func Public(route *routing.Router, cfg *config.Config) {
	public := route.Middleware(blogmiddleware.PublicCache{}, responsecache.CacheResponse{})
	public.Get("/", posts.Index)
	public.Get("/originals", posts.Index)
	public.Get("/topics", posts.Topics)
	public.Get("/topics/{slug}", posts.Topic)
	public.Get("/tags/{slug}", posts.Topic)
	public.Get("/archive/{year?}", posts.Archive)
	public.Get("/uses", posts.Uses)
	for _, path := range []string{"/feed", "/feed/php", "/feed/originals"} {
		public.Get(path, feeds.Show)
	}
	public.Get("/newsletter", newsletter.Index)
	public.Get("/newsletter/archive", newsletter.Archive)
	public.Get("/newsletter/archive/{slug}", newsletter.Show)
	public.Get("/about", pages.About)
	public.Get("/music", pages.Music)
	public.Get("/speaking", pages.Speaking)
	public.Get("/community", pages.Community)
	for path, view := range map[string]string{"/advertising": "advertising", "/legal": "legal", "/newsletter/confirm": "newsletter-confirm", "/newsletter/confirmed": "newsletter-confirmed", "/newsletter/already-subscribed": "newsletter-already-subscribed", "/newsletter/dislike": "newsletter-dislike", "/newsletter/like": "newsletter-like", "/newsletter/recommend/thanks": "newsletter-testimonial-thanks"} {
		public.Get(path, page(view))
	}
	route.Middleware(blogmiddleware.NoStore{}).Get("/search", posts.Search)
	route.Get("/links", func(r *web.Request) *web.Response { return web.Redirect("/community") })
	route.Get("/me", func(r *web.Request) *web.Response { return web.Redirect("/about") })
	public.Get("/{post}", posts.Show)
	route.Get("/robots.txt", func(r *web.Request) *web.Response { return web.Text("User-agent: *\nDisallow: /\n") })
}

func Web(route *routing.Router, cfg *config.Config) {
	for path, view := range map[string]string{"/login": "login", "/register": "register", "/password/reset": "password-email", "/newsletter/recommend": "newsletter-recommend"} {
		route.Get(path, page(view))
	}
	route.Get("/community/link/create", func(r *web.Request) *web.Response { return web.Redirect("/login") })
	route.Get("/admin", func(r *web.Request) *web.Response { return web.Redirect("/login") })
	route.Get("/admin/{path...}", func(r *web.Request) *web.Response { return web.Redirect("/login") })
	for _, path := range []string{"/login", "/register", "/newsletter/recommend", "/admin/{path...}"} {
		route.Post(path, func(r *web.Request) *web.Response {
			return web.Text("Writes are not enabled in this read-only preview.").WithStatus(403)
		})
	}
}

func page(name string) web.Handler {
	return func(r *web.Request) *web.Response { return resources.Render(r, name, nil) }
}
