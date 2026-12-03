package middleware

import (
	"net/http"
	"strings"

	responsecache "github.com/spatie/laravel-responsecache-go"
	suspiciouslogin "github.com/spatie/laravel-suspicious-login-go"
	"go.laravel.com/auth"
	"go.laravel.com/web"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
)

type Preview struct{}

func (Preview) Handle(r *web.Request, next web.Next) *web.Response {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.URL.Path != "/mcp/posts" && services.From(r).ReadOnly {
		return web.Text("This preview is read-only. No production data was changed.").WithStatus(http.StatusForbidden).WithHeader("Cache-Control", "private, no-store").WithHeader("X-Robots-Tag", "noindex, nofollow")
	}
	res := next(r)
	res.WithHeader("X-Robots-Tag", "noindex, nofollow")
	return res
}

type NoStore struct{}

type LoginDevice struct{}

func (LoginDevice) Handle(r *web.Request, next web.Next) *web.Response {
	if !services.From(r).LoginMonitoring || services.From(r).ReadOnly {
		return next(r)
	}
	return (suspiciouslogin.DeviceCookie{}).Handle(r, next)
}

type ExperimentalWrites struct{}

func (ExperimentalWrites) Handle(r *web.Request, next web.Next) *web.Response {
	if services.From(r).Experimental && r.Method != http.MethodGet && r.Method != http.MethodHead && r.URL.Path != "/login" && r.URL.Path != "/password/email" && r.URL.Path != "/password/reset" {
		if err := auth.Authenticated(r); err != nil {
			return web.Fail(err)
		}
		if err := auth.Authorize(r, models.ManageBlog()); err != nil {
			return web.Fail(err).WithHeader("Cache-Control", "private, no-store")
		}
	}
	return next(r)
}

func (NoStore) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r).WithHeader("Cache-Control", "private, no-store")
}

type PublicCache struct{}

func (PublicCache) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(responsecache.WithSuffix(r, ""))
	if (res.Status == 0 || res.Status == 200) && !strings.Contains(res.Header.Get("Cache-Control"), "no-store") {
		res.WithHeader("Cache-Control", "public, max-age=60, s-maxage=300")
	} else {
		res.WithHeader("Cache-Control", "private, no-store")
	}
	return res
}

type GuestProfile struct{ responsecache.DefaultProfile }

func (GuestProfile) Suffix(*web.Request) string { return "" }
func (GuestProfile) ShouldCacheRequest(r *web.Request) bool {
	return r.Method == http.MethodGet && !r.URL.Query().Has("preview_secret") && !r.URL.Query().Has("signature") && !r.URL.Query().Has("ogimage")
}
func (GuestProfile) ShouldCacheResponse(res *web.Response) bool {
	return (res.Status == 0 || res.Status == 200) && !strings.Contains(res.Header.Get("Cache-Control"), "no-store") && len(res.Cookies()) == 0
}
