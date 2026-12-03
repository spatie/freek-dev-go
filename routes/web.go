package routes

import (
	responsecache "github.com/spatie/laravel-responsecache-go"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/spatie/freek-dev-go/handlers/admin"
	"github.com/spatie/freek-dev-go/handlers/feeds"
	postsmcp "github.com/spatie/freek-dev-go/handlers/mcp"
	"github.com/spatie/freek-dev-go/handlers/newsletter"
	"github.com/spatie/freek-dev-go/handlers/pages"
	"github.com/spatie/freek-dev-go/handlers/passwords"
	"github.com/spatie/freek-dev-go/handlers/posts"
	"github.com/spatie/freek-dev-go/handlers/sessions"
	"github.com/spatie/freek-dev-go/handlers/sitemaps"
	"github.com/spatie/freek-dev-go/handlers/submissions"
	blogmiddleware "github.com/spatie/freek-dev-go/middleware"
	"github.com/spatie/freek-dev-go/resources"
)

func Public(route *routing.Router, cfg *config.Config) {
	route.Handle("/mcp/posts", postsmcp.Handler()).Middleware(blogmiddleware.MCP{})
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
	public.Get("/sitemap.xml", sitemaps.Show)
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
	route.Get("/login", sessions.Create).Name("login")
	route.Post("/login", sessions.Store)
	route.Post("/logout", sessions.Destroy)
	route.Post("/register", sessions.Register)
	route.Get("/password/reset", passwords.Create)
	route.Post("/password/email", passwords.Store)
	route.Get("/password/reset/{token}", passwords.Edit).Name("password.reset")
	route.Post("/password/reset", passwords.Update)
	route.Get("/register", page("register"))
	route.Get("/newsletter/recommend", submissions.TestimonialForm)
	route.Post("/newsletter/recommend", submissions.Testimonial)
	route.Get("/community/thanks", page("link-thanks"))
	route.Middleware(auth.Authenticate{}).Get("/community/link/create", submissions.LinkForm)
	route.Middleware(auth.Authenticate{}).Post("/community/link/create", submissions.Link)
	for _, action := range []string{"approve", "reject", "approve-and-create-post"} {
		route.Get("/links/{link}/"+action, submissions.Moderate).Name("link." + action)
		if action != "approve-and-create-post" {
			route.Get("/testimonials/{testimonial}/"+action, submissions.Moderate).Name("testimonial." + action)
		}
	}
	protected := route.Middleware(auth.Authenticate{}, admin.Authorize{})
	for _, path := range []string{"/admin", "/admin/dashboard"} {
		protected.Get(path, admin.Analytics)
	}
	protected.Get("/admin/analytics", admin.Analytics)
	protected.Get("/admin/generate-newsletter", admin.Newsletter)
	protected.Post("/admin/generate-newsletter", admin.GenerateNewsletter)
	protected.Post("/admin/markdown-preview", admin.Markdown)
	protected.Post("/admin/attachments", admin.Upload)
	protected.Post("/admin/load-tweet", admin.LoadTweet)
	protected.Get("/admin/search", admin.Search)
	protected.Get("/admin/{resource}", admin.Index)
	protected.Get("/admin/{resource}/create", admin.Form)
	protected.Get("/admin/{resource}/{id}/edit", admin.Form)
	protected.Post("/admin/{resource}", admin.Save)
	protected.Post("/admin/{resource}/bulk-delete", admin.BulkDelete)
	protected.Post("/admin/{resource}/{id}", admin.Save)
	protected.Post("/admin/{resource}/{id}/delete", admin.Delete)
	protected.Post("/admin/{resource}/{id}/{action}", admin.Action)
	route.Post("/admin/{path...}", func(r *web.Request) *web.Response {
		return web.Text("Writes are not enabled in this read-only preview.").WithStatus(403)
	})
}

func page(name string) web.Handler {
	return func(r *web.Request) *web.Response { return resources.Render(r, name, nil) }
}
