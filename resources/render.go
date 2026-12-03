package resources

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/nikolalohinski/gonja/v2"
	"github.com/nikolalohinski/gonja/v2/exec"
	"github.com/nikolalohinski/gonja/v2/loaders"
	"github.com/spatie/freek-dev-go/services"
	ogimage "github.com/spatie/laravel-og-image-go"
	"go.laravel.com/config"
	"go.laravel.com/web"
)

//go:embed views
var files embed.FS

//go:embed music.json
var Music []byte

var templates = sync.OnceValues(func() (map[string]*exec.Template, error) {
	sources := map[string]string{}
	err := fs.WalkDir(files, "views", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		alias := strings.TrimSuffix(strings.TrimPrefix(name, "views/"), ".html")
		sources["/blog::"+strings.ReplaceAll(alias, "/", ".")] = string(data)
		return nil
	})
	if err != nil {
		return nil, err
	}
	loader, err := loaders.NewMemoryLoader(sources)
	if err != nil {
		return nil, err
	}
	loader, err = loader.Inherit("/blog::layout")
	if err != nil {
		return nil, err
	}
	cfg := gonja.DefaultConfig.Inherit()
	cfg.AutoEscape = true
	result := map[string]*exec.Template{}
	for name := range sources {
		t, err := exec.NewTemplate(name, cfg, loader, gonja.DefaultEnvironment)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		result[strings.TrimPrefix(name, "/blog::")] = t
	}
	return result, nil
})

func ValidateTemplates() error {
	_, err := templates()
	return err
}

func NewsletterMarkdown(data map[string]any) (string, error) {
	compiled, err := templates()
	if err != nil {
		return "", err
	}
	return compiled["newsletter-template"].ExecuteToString(exec.NewContext(data))
}

func Render(r *web.Request, name string, data map[string]any) *web.Response {
	compiled, err := templates()
	if err != nil {
		return web.Fail(err)
	}
	t, ok := compiled[name]
	if !ok {
		return web.Fail(fmt.Errorf("unknown view %s", name))
	}
	shared, err := services.Presentation(r)
	if err != nil {
		return web.Fail(err)
	}
	for key, value := range data {
		shared[key] = value
	}
	data = shared
	base := strings.TrimRight(config.From(r).App.URL, "/")
	normalized := map[string]any{}
	if data != nil {
		encoded, err := json.Marshal(data)
		if err != nil {
			return web.Fail(err)
		}
		decoder := json.NewDecoder(bytes.NewReader(encoded))
		decoder.UseNumber()
		if err := decoder.Decode(&normalized); err != nil {
			return web.Fail(err)
		}
		normalized = templateNumbers(normalized).(map[string]any)
	}
	context := exec.NewContext(map[string]any{
		"path":           r.URL.Path,
		"readonly_copy":  true,
		"experimental":   services.From(r).Experimental,
		"uploads":        services.From(r).Uploads,
		"page_canonical": base + r.URL.Path,
		"url": func(value string) string {
			if value == "" {
				return base
			}
			return base + "/" + strings.TrimLeft(value, "/")
		},
		"csrf_field": func() *exec.Value {
			if !r.HasSession() {
				return exec.AsSafeValue("")
			}
			return exec.AsSafeValue(`<input type="hidden" name="_token" value="` + html.EscapeString(r.Session().Token()) + `">`)
		},
		"old": func(name string, defaults ...any) any {
			if r.HasSession() {
				if value := r.Session().Get("_old_input." + name); value != nil {
					return value
				}
			}
			if len(defaults) > 0 {
				return defaults[0]
			}
			return ""
		},
		"error": func(field string) string {
			if r.HasSession() {
				for _, failure := range r.Session().Errors("") {
					if failure.Field == field && len(failure.Messages) > 0 {
						return failure.Messages[0]
					}
				}
			}
			return ""
		},
		"session": func(name string) any {
			if r.HasSession() {
				return r.Session().Get(name)
			}
			return nil
		},
		"vite": func(entries ...string) (*exec.Value, error) {
			manifest, err := fs.ReadFile(os.DirFS(config.From(r).App.BasePath), "public/build/.vite/manifest.json")
			if err != nil {
				return nil, err
			}
			var assets map[string]struct {
				File string `json:"file"`
			}
			if err := json.Unmarshal(manifest, &assets); err != nil {
				return nil, err
			}
			var result string
			for _, entry := range entries {
				asset := "/build/" + assets[entry].File
				if path.Ext(asset) == ".css" {
					result += `<link rel="stylesheet" href="` + html.EscapeString(asset) + `">`
				} else {
					result += `<script type="module" src="` + html.EscapeString(asset) + `"></script>`
				}
			}
			return exec.AsSafeValue(result), nil
		},
	})
	if r.HasSession() {
		errors := map[string][]string{}
		for _, failure := range r.Session().Errors("") {
			errors[failure.Field] = failure.Messages
		}
		context.Set("errors", errors)
		if strings.HasPrefix(name, "admin.") {
			messages := map[string]string{}
			for field, failures := range errors {
				messages[field] = strings.Join(failures, " ")
			}
			context.Set("errors", messages)
		}
	}
	context.Update(exec.NewContext(normalized))
	body, err := t.ExecuteToString(context)
	if err != nil {
		return web.Fail(err)
	}
	if !strings.HasPrefix(name, "admin.") && name != "login" && name != "register" && !strings.HasPrefix(name, "password") && data["og_disabled"] != true {
		imageView := "og-default"
		if name == "post" {
			imageView = "og-post"
			context.Set("title", normalized["post"].(map[string]any)["title"])
		}
		if name == "newsletter-campaign" {
			imageView = "og-newsletter"
		}
		image, err := compiled[imageView].ExecuteToString(context)
		if err != nil {
			return web.Fail(err)
		}
		wrapped, err := ogimage.HTML(image)
		if err != nil {
			return web.Fail(err)
		}
		body = strings.Replace(body, "</body>", string(wrapped)+"</body>", 1)
		if !r.HasSession() {
			body, err = ogimage.From(r).Prepare(r, body)
			if err != nil {
				return web.Fail(err)
			}
		}
	}
	if r.URL.Query().Has("ogimage") {
		return web.HTML(body).WithHeader("Cache-Control", "private, no-store")
	}
	return web.HTML(body)
}

func templateNumbers(value any) any {
	switch v := value.(type) {
	case json.Number:
		if integer, err := strconv.ParseInt(string(v), 10, 64); err == nil {
			return integer
		}
		decimal, err := strconv.ParseFloat(string(v), 64)
		if err != nil {
			panic(err)
		}
		return decimal
	case map[string]any:
		for key, item := range v {
			v[key] = templateNumbers(item)
		}
	case []any:
		for i, item := range v {
			v[i] = templateNumbers(item)
		}
	}
	return value
}
