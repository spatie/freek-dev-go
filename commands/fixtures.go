package commands

import (
	"context"
	"github.com/spatie/freek-dev-go/database/fixtures"
	"go.laravel.com/console"
)

type Fixtures struct{}

func (*Fixtures) Name() string { return "preview:fixtures" }
func (*Fixtures) Description() string {
	return "Create the isolated SQLite preview schema, never a production schema"
}
func (*Fixtures) Run(ctx context.Context, c *console.Console) error {
	if err := fixtures.Create(ctx); err != nil {
		return err
	}
	c.Success("Disposable preview schema created")
	return nil
}
