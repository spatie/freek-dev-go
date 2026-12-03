package submissions

import (
	"context"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	medialibrary "github.com/spatie/laravel-medialibrary-go"
	responsecache "github.com/spatie/laravel-responsecache-go"
	"go.laravel.com/auth"
	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type LinkInput struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Text  string `json:"text"`
}

func (f *LinkInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Title, rule.Required, rule.Max(255)), rule.Field(&f.URL, rule.Required, rule.URL, rule.Max(2048)), rule.Field(&f.Text, rule.Max(100000)))
}

func LinkForm(r *web.Request) *web.Response {
	return resources.Render(r, "link-form", map[string]any{"submissions": services.From(r).Submissions})
}

func Link(r *web.Request) *web.Response {
	if !services.From(r).Submissions {
		return web.Text("Public submissions are disabled in this preview.").WithStatus(503)
	}
	user := auth.User[models.User](r)
	if user.EmailVerifiedAt == nil {
		return web.Text("Verify your email before submitting a link.").WithStatus(403)
	}
	input, err := r.Validate[LinkInput]()
	if err != nil {
		return web.Fail(err)
	}
	if !httpURL(input.URL) {
		return web.Invalid("url", "Use an HTTP or HTTPS URL.")
	}
	duplicate, err := db.Table("links").Where("url", "=", input.URL).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if duplicate {
		return web.Invalid("url", "This link has already been submitted.")
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		id, err := db.Table("links").InsertGetID(ctx, db.Values{"user_id": user.ID, "title": input.Title, "url": input.URL, "text": input.Text, "slug": str.Slug(input.Title), "status": "pending", "created_at": date.Now(ctx), "updated_at": date.Now(ctx)})
		if err != nil {
			return err
		}
		return services.NotifySubmission(ctx, "link", id, services.ModerationMail{Subject: "A link was submitted", Text: input.Title + "\n" + input.Text, Author: user.Email, URL: input.URL})
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/community/thanks")
}

type TestimonialInput struct {
	Text        string      `json:"text"`
	AuthorName  string      `json:"author_name"`
	AuthorTitle string      `json:"author_title"`
	AuthorURL   string      `json:"author_url"`
	Avatar      *web.Upload `json:"avatar"`
}

func (f *TestimonialInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Text, rule.Required, rule.Max(500)),
		rule.Field(&f.AuthorName, rule.Required, rule.Max(255)),
		rule.Field(&f.AuthorTitle, rule.Max(255)),
		rule.Field(&f.AuthorURL, rule.URL, rule.Max(255)),
		rule.Field(&f.Avatar, rule.File, rule.Mimes("jpg", "png", "gif", "webp", "bmp"), rule.Max(1024)),
	)
}

func TestimonialForm(r *web.Request) *web.Response {
	return resources.Render(r, "newsletter-recommend", map[string]any{"submissions": services.From(r).Submissions})
}

func Testimonial(r *web.Request) *web.Response {
	if !services.From(r).Submissions {
		return web.Text("Public submissions are disabled in this preview.").WithStatus(503)
	}
	input, err := r.Validate[TestimonialInput]()
	if err != nil {
		return web.Fail(err)
	}
	if input.AuthorURL != "" && !httpURL(input.AuthorURL) {
		return web.Invalid("author_url", "Use an HTTP or HTTPS URL.")
	}
	if input.Avatar != nil {
		if !services.From(r).Uploads {
			return web.Invalid("avatar", "Photo uploads are disabled in this preview.")
		}
		file, err := input.Avatar.Open()
		if err != nil {
			return web.Fail(err)
		}
		size, _, decodeErr := image.DecodeConfig(file)
		file.Close()
		if decodeErr != nil || size.Width > 8192 || size.Height > 8192 || int64(size.Width)*int64(size.Height) > 16*1024*1024 {
			return web.Invalid("avatar", "Choose a valid image up to 1 MB and 16 megapixels.")
		}
	}
	key := "testimonial-submission:" + r.IP()
	err = cache.Lock(r, key+":lock", time.Minute).BlockRun(r, 5*time.Second, func(ctx context.Context) error {
		count, _, err := cache.Get[int64](ctx, key)
		if err != nil {
			return err
		}
		if count >= 15 {
			return web.Errorf(429, "You have submitted too many recommendations. Please try again later.")
		}
		var stored medialibrary.Media
		err = db.Transaction(ctx, func(ctx context.Context) error {
			id, err := db.Table("newsletter_testimonials").InsertGetID(ctx, db.Values{"text": input.Text, "author_name": input.AuthorName, "author_title": input.AuthorTitle, "author_url": input.AuthorURL, "is_active": false, "sort_order": 0, "created_at": date.Now(ctx), "updated_at": date.Now(ctx)})
			if err != nil {
				return err
			}
			if input.Avatar != nil {
				stored, err = medialibrary.From(ctx).AddMedia(services.TestimonialOwner(id), input.Avatar.Path()).PreservingOriginal().UsingFileName(str.UUID7()+"."+input.Avatar.Extension()).ToMediaCollection(ctx, "avatar")
				if err != nil {
					return err
				}
				avatar, err := medialibrary.From(ctx).URL(ctx, stored, "avatar")
				if err != nil {
					return err
				}
				if _, err := db.Table("newsletter_testimonials").Where("id", "=", id).Update(ctx, db.Values{"avatar_url": avatar}); err != nil {
					return err
				}
			}
			return services.NotifySubmission(ctx, "testimonial", id, services.ModerationMail{Subject: "Testimonial submitted", Text: input.Text, Author: input.AuthorName + ", " + input.AuthorTitle, URL: input.AuthorURL})
		})
		if err != nil {
			if stored.OriginalPath != "" {
				err = errors.Join(err, storage.Use(stored.Disk).Delete(context.WithoutCancel(ctx), stored.OriginalPath))
				for _, conversion := range stored.GeneratedConversions {
					err = errors.Join(err, storage.Use(stored.ConversionsDisk).Delete(context.WithoutCancel(ctx), conversion))
				}
			}
			return err
		}
		_, err = cache.IncrementOrAdd(ctx, key, 1, time.Hour)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/newsletter/recommend/thanks")
}

func Moderate(r *web.Request) *web.Response {
	if !r.HasValidSignature() {
		return web.Text("This moderation link is invalid or expired.").WithStatus(403)
	}
	if !services.From(r).Moderation || services.From(r).ReadOnly {
		return web.Text("Signed moderation is disabled in this preview.").WithStatus(403)
	}
	if services.From(r).Experimental {
		if err := auth.Authorize(r, models.ManageBlog()); err != nil {
			return web.Fail(err)
		}
	}
	kind, parameter := "Link", "link"
	if r.PathValue("testimonial") != "" {
		kind, parameter = "Testimonial", "testimonial"
	}
	id, err := strconv.ParseInt(r.PathValue(parameter), 10, 64)
	if err != nil || id < 1 {
		return web.Abort(404)
	}
	action := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if action != "approve" && action != "reject" && action != "approve-and-create-post" {
		return web.Abort(404)
	}
	title, text := kind+" approved", "The testimonial can now appear on the site."
	if parameter == "link" {
		changed, err := services.ModerateLink(r, id, action)
		if err != nil {
			return web.Fail(err)
		}
		text = "You can view approved links on the community page."
		if !changed {
			title = "Link already approved"
		} else if action == "approve-and-create-post" {
			title, text = "Link approved and post created", "A draft post was scheduled for the next available weekday."
		}
	} else {
		if action == "approve-and-create-post" {
			return web.Abort(404)
		}
		if _, err := model.Find[models.NewsletterTestimonial](r, id); err != nil {
			return web.Fail(err)
		}
		if action == "reject" {
			if err := services.DeleteTestimonial(r, id); err != nil {
				return web.Fail(err)
			}
		} else {
			if _, err := db.Table("newsletter_testimonials").Where("id", "=", id).Update(r, db.Values{"is_active": true, "updated_at": date.Now(r)}); err != nil {
				return web.Fail(err)
			}
		}
		if err := responsecache.From(r).Clear(r); err != nil {
			return web.Fail(err)
		}
	}
	if action == "reject" {
		title, text = kind+" rejected", "The submission will not appear on the site."
	}
	return resources.Render(r, "notice", map[string]any{"title": title, "text": text})
}

func httpURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Host != "" && parsed.User == nil && (parsed.Scheme == "http" || parsed.Scheme == "https")
}
