package admin

import (
	"strings"

	"github.com/spatie/freek-dev-go/services"
	"go.laravel.com/storage"
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type attachment struct {
	File *web.Upload `json:"file"`
}

func (input *attachment) Rules() validation.Rules {
	return validation.For(input, rule.Field(&input.File, rule.Required, rule.File, rule.Mimes("png", "jpg", "gif", "webp", "pdf"), rule.Max(10240)))
}

func Upload(r *web.Request) *web.Response {
	if !services.From(r).Uploads {
		return web.Text("Uploads are not enabled in this preview.").WithStatus(403)
	}
	input, err := r.Validate[attachment]()
	if err != nil {
		return web.Fail(err)
	}
	disk := storage.From(r).Disk("object-storage")
	name := str.Random(40) + "." + input.File.Extension()
	exists, err := disk.Exists(r, "admin-uploads/"+name)
	if err != nil {
		return web.Fail(err)
	}
	if exists {
		return web.Text("Upload name is already in use. Try again.").WithStatus(409)
	}
	path, err := input.File.StoreAs(r, disk, "admin-uploads", name)
	if err != nil {
		return web.Fail(err)
	}
	url, err := disk.URL(r, path)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"url": url, "image": strings.HasPrefix(input.File.ContentType(), "image/")})
}

func LoadTweet(r *web.Request) *web.Response {
	input, err := r.Bind[struct {
		URL string `json:"shared_tweet_url"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	snapshot, err := services.FetchTweet(r, input.URL)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(snapshot)
}
