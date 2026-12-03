package sessions

import (
	"strconv"
	"strings"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	suspiciouslogin "github.com/spatie/laravel-suspicious-login-go"
	"go.laravel.com/auth"
	"go.laravel.com/cookie"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type Login struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *Login) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Email, rule.Required, rule.Email), rule.Field(&f.Password, rule.Required))
}

func Create(r *web.Request) *web.Response {
	if user := auth.User[models.User](r); user != nil {
		return redirect(user)
	}
	return resources.Render(r, "login", nil)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Login]()
	if err != nil {
		return web.Fail(err)
	}
	key := "login:" + strings.ToLower(form.Email) + "|" + r.IP()
	limit := rate.PerMinute(5)
	if _, err := rate.Check(r, key, limit); err != nil {
		return web.Fail(err)
	}
	if services.From(r).Experimental && form.Email != "freek@spatie.be" {
		return web.Abort(403)
	}
	authenticator := suspiciouslogin.Authenticator[models.User]{
		Users: auth.ModelUsers[models.User]{}, Guard: "web",
		Identify: func(user *models.User) suspiciouslogin.User {
			return suspiciouslogin.User{Type: "go-blog:" + user.MorphName(), ID: strconv.FormatInt(user.ID, 10)}
		},
	}
	if err := authenticator.Attempt(r, form.Email, form.Password, form.Remember); err != nil {
		if hitErr := rate.Hit(r, key, limit); hitErr != nil {
			return web.Fail(hitErr)
		}
		return web.Fail(err)
	}
	if err := rate.Clear(r, key); err != nil {
		return web.Fail(err)
	}
	user := auth.User[models.User](r)
	response := redirect(user)
	if user.Admin {
		hint := cookie.Forever("admin", "1")
		hint.HttpOnly = false
		response.WithCookie(hint)
	}
	return response
}

func redirect(user *models.User) *web.Response {
	if user.Admin {
		return web.Redirect("/admin")
	}
	return web.Redirect("/community")
}

func Destroy(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/").WithoutCookie("admin")
}

type Registration struct {
	Name                 string `json:"name"`
	Email                string `json:"email" transform:"lowercase"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func (f *Registration) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255), model.Unique[models.User]()),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, rule.Confirmed),
	)
}

func Register(r *web.Request) *web.Response {
	form, err := r.Validate[Registration]()
	if err != nil {
		return web.Fail(err)
	}
	password, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}
	user := models.User{Name: form.Name, Email: form.Email, Password: password}
	if err := model.Create(r, &user); err != nil {
		return web.Fail(err)
	}
	if err := auth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/community")
}
