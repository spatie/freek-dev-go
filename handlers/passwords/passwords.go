package passwords

import (
	"context"
	"errors"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/str"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

func Create(r *web.Request) *web.Response {
	return resources.Render(r, "password-email", map[string]any{"password_resets": services.From(r).PasswordResets})
}

type Email struct {
	Email string `json:"email" transform:"lowercase"`
}

func (f *Email) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)))
}

func Store(r *web.Request) *web.Response {
	if !services.From(r).PasswordResets {
		return web.Text("Password reset emails are disabled in this preview.").WithStatus(503)
	}
	form, err := r.Validate[Email]()
	if err != nil {
		return web.Fail(err)
	}
	if err := rate.Hit(r, "password-email:"+r.IP(), rate.PerHour(5)); err != nil {
		return web.Fail(err)
	}
	status := web.Redirect("/password/reset").With("status", "If that email has an account, we've sent it a reset link.")
	if services.From(r).Experimental && form.Email != "freek@spatie.be" {
		return status
	}
	user, err := model.Query[models.User]().Where("email", "=", form.Email).First(r)
	if db.IsNotFound(err) {
		return status
	}
	if err != nil {
		return web.Fail(err)
	}
	now := date.Now(r).UTC()
	previous, err := db.Table("password_reset_tokens").Where("email", "=", user.Email).First[resetToken](r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if previous.CreatedAt != nil && now.Sub(*previous.CreatedAt) < time.Minute {
		return status
	}
	token := str.Random(64)
	hashed, err := hash.Make(r, token)
	if err != nil {
		return web.Fail(err)
	}
	link, err := urls.Route(r, "password.reset", "token", token, "email", user.Email)
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if _, err := db.Table("password_reset_tokens").Upsert(ctx, []db.Values{{"email": user.Email, "token": hashed, "created_at": now}}, []string{"email"}, []string{"token", "created_at"}); err != nil {
			return err
		}
		return mail.To(mail.Addr(user.Email, user.Name)).Send(ctx, auth.ResetPasswordEmail{URL: link})
	})
	if err != nil {
		return web.Fail(err)
	}
	return status
}

func Edit(r *web.Request) *web.Response {
	return resources.Render(r, "password-reset", map[string]any{"token": r.PathValue("token"), "email": r.URL.Query().Get("email"), "password_resets": services.From(r).PasswordResets})
}

type Reset struct {
	Email                string `json:"email" transform:"lowercase"`
	Token                string `json:"token"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func (f *Reset) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
		rule.Field(&f.Token, rule.Required, rule.Max(255)),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, rule.Confirmed),
	)
}

type resetToken struct {
	Email     string
	Token     string
	CreatedAt *time.Time
}

func Update(r *web.Request) *web.Response {
	if !services.From(r).PasswordResets {
		return web.Text("Password resets are disabled in this preview.").WithStatus(503)
	}
	form, err := r.Validate[Reset]()
	if err != nil {
		return web.Fail(err)
	}
	if err := rate.Hit(r, "password-reset:"+r.IP(), rate.PerMinute(5)); err != nil {
		return web.Fail(err)
	}
	invalid := errors.New("This password reset token is invalid.")
	err = db.Transaction(r, func(ctx context.Context) error {
		entry, err := db.Table("password_reset_tokens").Where("email", "=", form.Email).First[resetToken](ctx)
		if db.IsNotFound(err) {
			return invalid
		}
		if err != nil {
			return err
		}
		if services.From(r).Experimental && form.Email != "freek@spatie.be" {
			return invalid
		}
		if entry.CreatedAt == nil || date.Now(ctx).Sub(*entry.CreatedAt) > time.Hour || !hash.Check(form.Token, entry.Token) {
			return invalid
		}
		consumed, err := db.Table("password_reset_tokens").Where("email", "=", form.Email).Where("token", "=", entry.Token).Where("created_at", "=", *entry.CreatedAt).Delete(ctx)
		if err != nil {
			return err
		}
		if consumed != 1 {
			return invalid
		}
		password, err := hash.Make(ctx, form.Password)
		if err != nil {
			return err
		}
		changed, err := db.Table("users").Where("email", "=", form.Email).Update(ctx, db.Values{"password": password, "remember_token": str.Random(60), "updated_at": date.Now(ctx)})
		if err != nil {
			return err
		}
		if changed != 1 {
			return invalid
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, invalid) {
			return web.Invalid("email", "This password reset token is invalid.")
		}
		return web.Fail(err)
	}
	return web.Redirect("/login").With("status", "Your password has been reset.")
}
