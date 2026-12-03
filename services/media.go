package services

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	medialibrary "github.com/spatie/laravel-medialibrary-go"
	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/storage"
	"go.laravel.com/web"
	xdraw "golang.org/x/image/draw"
)

const testimonialModel = `App\Models\NewsletterTestimonial`

type AvatarLibrary struct{}

func (AvatarLibrary) Register(app *laravel.Registrar) error {
	salt := app.Env().String("MEDIA_LIBRARY_PATH_GENERATOR_SALT", "")
	return medialibrary.New(func(c *medialibrary.Config) {
		c.Migrations = nil
		c.Store = PHPMediaStore{Salt: salt}
		c.Paths = AvatarPaths{Salt: salt}
		c.URL = AvatarURL
		c.Disk = "object-storage"
		c.MaxFileSize = 1 << 20
		c.QueueConversions = false
		c.Processor = avatarProcessor{}
		c.Profiles = map[string]medialibrary.Profile{testimonialModel: medialibrary.StaticProfile{
			MediaCollections: []medialibrary.Collection{{Name: "avatar", Disk: "object-storage", OnlyKeepLatest: 1, AcceptsMIMETypes: []string{"image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "image/x-ms-bmp"}}},
			MediaConversions: []medialibrary.Conversion{{Name: "avatar", Width: 1024, Height: 1024, Format: "jpg", NonOptimized: true}},
		}}
	}).Register(app)
}

// Avatar conversions run without native executables in the Cloud runtime.
type avatarProcessor struct{}

func (avatarProcessor) Supports(m medialibrary.Media) bool {
	return strings.HasPrefix(m.MIMEType, "image/")
}

func (avatarProcessor) Convert(ctx context.Context, data []byte, _ medialibrary.Media, conversion medialibrary.Conversion) ([]byte, medialibrary.ImageInfo, error) {
	if err := avatarWrites(ctx); err != nil {
		return nil, medialibrary.ImageInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return nil, medialibrary.ImageInfo{}, err
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width < 1 || size.Height < 1 || size.Width > 8192 || size.Height > 8192 || int64(size.Width)*int64(size.Height) > 16*1024*1024 {
		return nil, medialibrary.ImageInfo{}, fmt.Errorf("invalid avatar dimensions")
	}
	pixels, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, medialibrary.ImageInfo{}, err
	}
	width, height := size.Width, size.Height
	if width > conversion.Width || height > conversion.Height {
		if width*conversion.Height > height*conversion.Width {
			height, width = max(1, height*conversion.Width/width), conversion.Width
		} else {
			width, height = max(1, width*conversion.Height/height), conversion.Height
		}
	}
	output := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(output, output.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(output, output.Bounds(), pixels, pixels.Bounds(), draw.Over, nil)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, output, &jpeg.Options{Quality: 90}); err != nil {
		return nil, medialibrary.ImageInfo{}, err
	}
	return encoded.Bytes(), medialibrary.ImageInfo{Width: width, Height: height}, nil
}

func TestimonialOwner(id int64) medialibrary.Owner {
	return medialibrary.Owner{Type: testimonialModel, ID: strconv.FormatInt(id, 10)}
}

// PHPMediaStore retains the existing PHP schema instead of installing the Go package's JSON schema.
type PHPMediaStore struct{ Salt string }

type phpMedia struct {
	ID                   int64
	UUID                 *string
	ModelType            string
	ModelID              string
	CollectionName       string
	Name                 string
	FileName             string
	MIMEType             *string
	Disk                 string
	ConversionsDisk      *string
	Size                 int64
	OrderColumn          *int64
	CustomProperties     string
	GeneratedConversions string
	CreatedAt            *time.Time
	UpdatedAt            *time.Time
}

type AvatarPaths struct{ Salt string }

func (p AvatarPaths) Directory(m medialibrary.Media, kind string) string {
	directory := fmt.Sprintf("%x", md5.Sum([]byte(strconv.FormatInt(m.ID, 10)+p.Salt)))
	if m.Disk == "object-storage" {
		directory = "avatars/" + directory
	}
	if kind != "" {
		directory += "/" + kind
	}
	return directory
}

func (s PHPMediaStore) snapshot(row phpMedia) (medialibrary.Media, error) {
	m := medialibrary.Media{ID: row.ID, UUID: Value(row.UUID), Owner: medialibrary.Owner{Type: row.ModelType, ID: row.ModelID}, CollectionName: row.CollectionName, Name: row.Name, FileName: row.FileName, MIMEType: Value(row.MIMEType), Disk: row.Disk, ConversionsDisk: Value(row.ConversionsDisk), Size: row.Size, GeneratedConversions: map[string]string{}, CustomProperties: map[string]any{}}
	if m.ConversionsDisk == "" {
		m.ConversionsDisk = m.Disk
	}
	if row.OrderColumn != nil {
		m.Order = *row.OrderColumn
	}
	if row.CreatedAt != nil {
		m.CreatedAt = *row.CreatedAt
	}
	if row.UpdatedAt != nil {
		m.UpdatedAt = *row.UpdatedAt
	}
	if len(row.CustomProperties) > 0 && row.CustomProperties != "[]" {
		if err := json.Unmarshal([]byte(row.CustomProperties), &m.CustomProperties); err != nil {
			return m, err
		}
	}
	if revision, ok := m.CustomProperties["go_media_revision"].(float64); ok {
		m.Revision = int64(revision)
	}
	paths := AvatarPaths{Salt: s.Salt}
	m.OriginalPath = paths.Directory(m, "") + "/" + m.FileName
	generated := map[string]bool{}
	if len(row.GeneratedConversions) > 0 && row.GeneratedConversions != "[]" {
		if err := json.Unmarshal([]byte(row.GeneratedConversions), &generated); err != nil {
			return m, err
		}
	}
	for name, ready := range generated {
		if ready {
			m.GeneratedConversions[name] = paths.Directory(m, "conversions") + "/" + medialibrary.DefaultFileName(m.FileName, name, "jpg")
		}
	}
	return m, nil
}

func (s PHPMediaStore) Find(ctx context.Context, id int64) (medialibrary.Media, error) {
	row, err := db.Table("media").Where("id", "=", id).First[phpMedia](ctx)
	if err != nil {
		return medialibrary.Media{}, err
	}
	return s.snapshot(row)
}

func (s PHPMediaStore) List(ctx context.Context, owner medialibrary.Owner, collection string) ([]medialibrary.Media, error) {
	query := db.Table("media").Where("model_type", "=", owner.Type).Where("model_id", "=", owner.ID)
	if collection != "*" {
		query = query.Where("collection_name", "=", collection)
	}
	return s.rows(ctx, query.OrderBy("order_column").OrderBy("id"))
}

func (s PHPMediaStore) Page(ctx context.Context, after int64, limit int) ([]medialibrary.Media, error) {
	return s.rows(ctx, db.Table("media").Where("model_type", "=", testimonialModel).Where("id", ">", after).OrderBy("id").Limit(limit))
}

func (s PHPMediaStore) rows(ctx context.Context, query *db.Query) ([]medialibrary.Media, error) {
	rows, err := query.Get[phpMedia](ctx)
	if err != nil {
		return nil, err
	}
	items := make([]medialibrary.Media, 0, len(rows))
	for _, row := range rows {
		item, err := s.snapshot(row)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func mediaValues(m medialibrary.Media) (db.Values, error) {
	properties := map[string]any{}
	for name, value := range m.CustomProperties {
		properties[name] = value
	}
	properties["go_media_revision"] = m.Revision
	custom, err := json.Marshal(properties)
	if err != nil {
		return nil, err
	}
	generated := map[string]bool{}
	for name := range m.GeneratedConversions {
		generated[name] = true
	}
	conversions, err := json.Marshal(generated)
	if err != nil {
		return nil, err
	}
	return db.Values{"uuid": m.UUID, "model_type": m.Owner.Type, "model_id": m.Owner.ID, "collection_name": m.CollectionName, "name": m.Name, "file_name": m.FileName, "mime_type": m.MIMEType, "disk": m.Disk, "conversions_disk": m.ConversionsDisk, "size": m.Size, "order_column": m.Order, "custom_properties": string(custom), "generated_conversions": string(conversions), "updated_at": m.UpdatedAt}, nil
}

func (s PHPMediaStore) Insert(ctx context.Context, m *medialibrary.Media) error {
	if err := avatarWrites(ctx); err != nil {
		return err
	}
	m.Revision, m.CreatedAt, m.UpdatedAt = 1, date.Now(ctx), date.Now(ctx)
	values, err := mediaValues(*m)
	if err != nil {
		return err
	}
	values["created_at"], values["manipulations"], values["responsive_images"] = m.CreatedAt, "[]", "[]"
	m.ID, err = db.Table("media").InsertGetID(ctx, values)
	return err
}

func (s PHPMediaStore) Save(ctx context.Context, m *medialibrary.Media) error {
	if err := avatarWrites(ctx); err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		row, err := db.Table("media").Where("id", "=", m.ID).LockForUpdate().First[phpMedia](ctx)
		if err != nil {
			return err
		}
		previous, err := s.snapshot(row)
		if err != nil {
			return err
		}
		if previous.Revision != m.Revision {
			return medialibrary.ErrConflict
		}
		next := *m
		next.Revision++
		next.UpdatedAt = date.Now(ctx)
		values, err := mediaValues(next)
		if err != nil {
			return err
		}
		if _, err = db.Table("media").Where("id", "=", m.ID).Update(ctx, values); err != nil {
			return err
		}
		*m = next
		return nil
	})
}

func (s PHPMediaStore) Delete(ctx context.Context, m medialibrary.Media) error {
	if err := avatarWrites(ctx); err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		row, err := db.Table("media").Where("id", "=", m.ID).LockForUpdate().First[phpMedia](ctx)
		if err != nil {
			return err
		}
		previous, err := s.snapshot(row)
		if err != nil {
			return err
		}
		if previous.Revision != m.Revision {
			return medialibrary.ErrConflict
		}
		_, err = db.Table("media").Where("id", "=", m.ID).Delete(ctx)
		return err
	})
}

func AvatarURL(ctx context.Context, m medialibrary.Media, conversion string) (string, error) {
	key := m.OriginalPath
	disk := m.Disk
	if conversion != "" {
		key, disk = m.GeneratedConversions[conversion], m.ConversionsDisk
		if key == "" {
			return "", medialibrary.ErrConversion
		}
	}
	if disk == "avatars" {
		disk = "object-storage"
		key = "avatars/" + strings.TrimLeft(key, "/")
	}
	return storage.Use(disk).URL(ctx, path.Clean(key))
}

func avatarWrites(ctx context.Context) error {
	if From(ctx).ReadOnly || !From(ctx).Uploads {
		return web.Errorf(403, "Avatar file changes are disabled in this preview.")
	}
	if !From(ctx).Fixture {
		return web.Errorf(403, "Avatar changes remain disabled outside disposable fixtures to protect existing objects.")
	}
	return nil
}

func DeleteTestimonial(ctx context.Context, id int64) error {
	if From(ctx).ReadOnly {
		return web.Errorf(403, "This preview is read-only.")
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table("newsletter_testimonials").Where("id", "=", id).LockForUpdate().First[models.NewsletterTestimonial](ctx); err != nil {
			return err
		}
		if err := medialibrary.From(ctx).ClearMediaCollection(ctx, TestimonialOwner(id), "*"); err != nil {
			return err
		}
		_, err := db.Table("newsletter_testimonials").Where("id", "=", id).Delete(ctx)
		return err
	})
}

func TestimonialAvatar(ctx context.Context, testimonial models.NewsletterTestimonial) (string, error) {
	if Value(testimonial.AvatarURL) != "" {
		return Value(testimonial.AvatarURL), nil
	}
	return medialibrary.From(ctx).FirstURL(ctx, TestimonialOwner(testimonial.ID), "avatar", "avatar")
}
