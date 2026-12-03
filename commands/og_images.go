package commands

import (
	"context"
	"fmt"
	"net/url"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
	ogimage "github.com/spatie/laravel-og-image-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
)

type GenerateOGImages struct{ ogimage.GenerateCommand }

func (c *GenerateOGImages) Run(ctx context.Context, output *console.Console) error {
	if !services.From(ctx).OGImages || services.From(ctx).ReadOnly {
		return fmt.Errorf("OG image generation is disabled")
	}
	base, _ := url.Parse(config.From(ctx).App.URL)
	for _, value := range output.Args {
		target, err := url.Parse(value)
		if err != nil || target.Host != base.Host || target.Scheme != base.Scheme || target.User != nil || target.RawQuery != "" {
			return fmt.Errorf("OG generation requires public URLs on this application's origin")
		}
	}
	return c.GenerateCommand.Run(ctx, output)
}

type ClearOGImages struct{ ogimage.ClearCommand }

func (c *ClearOGImages) Run(ctx context.Context, output *console.Console) error {
	if !services.From(ctx).OGImages || !services.From(ctx).Fixture || services.From(ctx).ReadOnly {
		return fmt.Errorf("OG image deletion requires an enabled disposable fixture")
	}
	return c.ClearCommand.Run(ctx, output)
}

type PreheatOGImages struct{}

func (*PreheatOGImages) Name() string { return "app:preheat-og-images" }
func (*PreheatOGImages) Description() string {
	return "Request published post OG images for server-only reconciliation"
}
func (*PreheatOGImages) Run(ctx context.Context, output *console.Console) error {
	if !services.From(ctx).OGImages || services.From(ctx).ReadOnly {
		return fmt.Errorf("OG image generation is disabled")
	}
	posts, err := models.Published().Get(ctx)
	if err != nil {
		return err
	}
	for _, post := range posts {
		if err := services.RequestOGImage(ctx, post.ID); err != nil {
			return err
		}
	}
	output.Successf("Requested %d published post images.", len(posts))
	return nil
}

var _ laravel.Command = (*GenerateOGImages)(nil)
