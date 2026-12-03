package services

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	ogimage "github.com/spatie/laravel-og-image-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/str"
	"go.laravel.com/web"
)

var ErrOGBusy = errors.New("OG screenshot capture is cooling down")

type OGImagePackage struct{}

func (OGImagePackage) Register(app *laravel.Registrar) error {
	disk := "public"
	if _, ok := app.Config().Filesystems.Disks["object-storage"]; ok {
		disk = "object-storage"
	}
	capture := ogimage.CloudflareDriver{APIToken: app.Env().String("CLOUDFLARE_API_TOKEN", ""), AccountID: app.Env().String("CLOUDFLARE_ACCOUNT_ID", "")}
	return ogimage.New(func(c *ogimage.Config) {
		c.Disk, c.Path = disk, "storage/og-images"
		c.Width, c.Height, c.Format = 1200, 630, "jpeg"
		c.Driver = ogimage.DriverFunc(func(ctx context.Context, shot ogimage.Screenshot) ([]byte, error) {
			if !From(ctx).OGImages || From(ctx).ReadOnly {
				return nil, fmt.Errorf("OG image generation is disabled")
			}
			base, _ := url.Parse(config.From(ctx).App.URL)
			target, err := url.Parse(shot.URL)
			if err != nil || target.Scheme != base.Scheme || target.Host != base.Host || target.User != nil {
				return nil, fmt.Errorf("OG captures must use this application's origin")
			}
			owner := str.UUID()
			claimed, err := claimPopularLease(ctx, "go-blog.og.capture", owner, 90*time.Second)
			if err != nil {
				return nil, err
			}
			if !claimed {
				return nil, ErrOGBusy
			}
			work, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			bytes, captureErr := capture.Capture(work, shot)
			_, releaseErr := db.Table("rust_cache_locks").WhereEq("key", "go-blog.og.capture").WhereEq("owner", owner).
				Update(context.WithoutCancel(ctx), db.Values{"expiration": date.Now(ctx).UTC().Add(20 * time.Second)})
			return bytes, errors.Join(captureErr, releaseErr)
		})
		c.Actions.Generate = func(r *web.Request, service *ogimage.Service, filename string) *web.Response {
			exists, err := storage.Use(disk).Exists(r, "storage/og-images/"+filename)
			if err != nil {
				return web.Fail(err)
			}
			if exists {
				return service.DefaultResponse(r, filename)
			}
			if From(r).OGImages && !From(r).ReadOnly {
				hash, _, _ := strings.Cut(filename, ".")
				metadata, ok, err := service.Metadata(r, hash)
				if err != nil {
					return web.Fail(err)
				}
				if ok {
					u, err := url.Parse(metadata.URL)
					if err != nil {
						return web.Fail(err)
					}
					id, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "-")
					postID, _ := strconv.ParseInt(id, 10, 64)
					if err := RequestOGImage(r, postID); err != nil {
						return web.Fail(err)
					}
				}
			}
			return web.Redirect("/images/og-image.jpg").WithHeader("Cache-Control", "private, no-store")
		}
	}).Register(app)
}

func RequestOGImage(ctx context.Context, postID int64) error {
	if !From(ctx).OGImages || From(ctx).ReadOnly || postID <= 0 {
		return nil
	}
	_, err := db.Table("rust_post_image_requests").UpsertSet(ctx,
		[]db.Values{{"post_id": -postID, "generation": 1, "completed_generation": 0, "available_at": date.Now(ctx).Unix()}}, []string{"post_id"},
		db.Values{"generation": db.Raw("rust_post_image_requests.generation + 1")})
	return err
}

func ReconcileOGImages(ctx context.Context) error {
	if !From(ctx).OGImages || From(ctx).ReadOnly {
		return nil
	}
	now := date.Now(ctx).Unix()
	pending := db.Table("rust_post_image_requests").Where("post_id", "<", 0).
		WhereColumn("generation", ">", "completed_generation").Where("available_at", "<=", now)
	row, err := pending.OrderBy("available_at").OrderBy("post_id").First[struct{ PostID, Generation, AvailableAt int64 }](ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	owner := str.UUID()
	claimed, err := pending.WhereEq("post_id", row.PostID).WhereEq("generation", row.Generation).WhereEq("available_at", row.AvailableAt).
		Update(ctx, db.Values{"owner": owner, "available_at": now + 90})
	if err != nil || claimed == 0 {
		return err
	}
	work, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	post, generateErr := model.Find[models.Post](work, -row.PostID)
	if db.IsNotFound(generateErr) {
		generateErr = nil
	} else if generateErr == nil && post.Published && !post.Archived {
		_, generateErr = ogimage.From(work).GenerateForURL(work, strings.TrimRight(config.From(ctx).App.URL, "/")+post.Path())
	}
	values := db.Values{"owner": nil, "available_at": date.Now(ctx).Unix() + 300}
	if errors.Is(generateErr, ErrOGBusy) {
		values["available_at"] = date.Now(ctx).Unix() + 20
	}
	if generateErr == nil {
		values["completed_generation"], values["available_at"] = row.Generation, date.Now(ctx).Unix()
	}
	_, releaseErr := db.Table("rust_post_image_requests").WhereEq("post_id", row.PostID).WhereEq("owner", owner).
		Update(context.WithoutCancel(ctx), values)
	if errors.Is(generateErr, ErrOGBusy) {
		generateErr = nil
	}
	return errors.Join(generateErr, releaseErr)
}
