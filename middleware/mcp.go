package middleware

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/web"
)

type MCP struct{}

func (MCP) Handle(r *web.Request, next web.Next) *web.Response {
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		app, appErr := url.Parse(config.From(r).App.URL)
		if err != nil || appErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			(parsed.Host != app.Host || parsed.Scheme != app.Scheme) && parsed.Hostname() != "localhost" && parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "::1" {
			return web.JSON(map[string]string{"message": "Forbidden origin."}).WithStatus(403).WithHeader("Cache-Control", "private, no-store")
		}
	}
	if r.Method != http.MethodPost {
		return web.Text("").WithStatus(405).WithHeader("Allow", "POST").WithHeader("Cache-Control", "private, no-store")
	}
	unauthorized := func() *web.Response {
		return web.JSON(map[string]string{"message": "Unauthenticated."}).WithStatus(401).
			WithHeader("WWW-Authenticate", `Bearer realm="mcp", error="invalid_token"`).WithHeader("Cache-Control", "private, no-store")
	}
	bearer := r.BearerToken()
	if bearer == "" {
		return unauthorized()
	}
	query := db.Table("personal_access_tokens").Where("tokenable_type", "=", models.User{}.MorphName())
	if id, secret, found := strings.Cut(bearer, "|"); found {
		number, err := strconv.ParseInt(id, 10, 64)
		if err != nil || number < 1 || secret == "" {
			return unauthorized()
		}
		query = query.Where("id", "=", number)
		bearer = secret
	}
	token, err := query.Where("token", "=", fmt.Sprintf("%x", sha256.Sum256([]byte(bearer)))).First[struct {
		TokenableID int64
		ExpiresAt   *time.Time
	}](r)
	if db.IsNotFound(err) {
		return unauthorized()
	}
	if err != nil {
		return web.Fail(err).WithHeader("Cache-Control", "private, no-store")
	}
	if token.ExpiresAt != nil && !services.PublicationTime(*token.ExpiresAt).After(date.Now(r)) {
		return unauthorized()
	}
	user, err := model.Find[models.User](r, token.TokenableID)
	if db.IsNotFound(err) {
		return unauthorized()
	}
	if err != nil {
		return web.Fail(err).WithHeader("Cache-Control", "private, no-store")
	}
	if !user.Admin || services.From(r).Experimental && user.Email != "freek@spatie.be" {
		return web.JSON(map[string]string{"message": "Forbidden."}).WithStatus(403).WithHeader("Cache-Control", "private, no-store")
	}
	if err := rate.Hit(r, fmt.Sprintf("mcp-posts:%d", user.ID), rate.PerMinute(60)); err != nil {
		return web.Fail(err).WithHeader("Cache-Control", "private, no-store")
	}
	return next(r).WithHeader("Cache-Control", "private, no-store")
}
