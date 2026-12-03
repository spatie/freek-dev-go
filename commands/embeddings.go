package commands

import (
	"context"
	"flag"

	"github.com/spatie/freek-dev-go/services"
	"go.laravel.com/console"
)

type GenerateEmbeddings struct{ options services.EmbeddingOptions }

func (*GenerateEmbeddings) Name() string { return "app:generate-embeddings" }
func (*GenerateEmbeddings) Description() string {
	return "Generate missing post embeddings synchronously when explicitly enabled"
}
func (command *GenerateEmbeddings) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&command.options.Force, "force", false, "Regenerate existing embeddings")
	flags.BoolVar(&command.options.DryRun, "dry-run", false, "Count selected posts without API calls or writes")
	flags.IntVar(&command.options.Limit, "limit", 0, "Maximum number of posts, zero for all")
}
func (command *GenerateEmbeddings) Run(ctx context.Context, c *console.Console) error {
	count, err := services.GenerateEmbeddings(ctx, command.options)
	if err != nil {
		return err
	}
	if command.options.DryRun {
		c.Successf("Selected %d posts, no API calls or writes", count)
		return nil
	}
	c.Successf("Generated embeddings for %d posts", count)
	return nil
}

type ComputeRelatedPosts struct{}

func (*ComputeRelatedPosts) Name() string { return "app:compute-related-posts" }
func (*ComputeRelatedPosts) Description() string {
	return "Compute related posts from existing embeddings when explicitly enabled"
}
func (*ComputeRelatedPosts) Run(ctx context.Context, c *console.Console) error {
	count, err := services.ComputeRelatedPosts(ctx)
	if err != nil {
		return err
	}
	c.Successf("Updated related posts for %d posts", count)
	return nil
}
