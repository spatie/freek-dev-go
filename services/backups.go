package services

import (
	"context"
	"fmt"
	"io"

	backup "github.com/spatie/laravel-backup-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/storage"
)

type BackupPackage struct{}

func (BackupPackage) Register(app *laravel.Registrar) error {
	enabled := app.Env().Bool("BLOG_BACKUPS", false) && !app.Env().Bool("BLOG_READONLY", true)
	fixture := app.Env().Bool("BLOG_DISPOSABLE", false)
	return backup.New(func(c *backup.Config) {
		c.Name = "freek-dev-go"
		c.Disks = []string{"backups"}
		c.Files = backup.FileSelection{Include: []string{"public"}, RelativePath: "."}
		c.VerifyBackup = true
		c.Notifications.Channels = map[string][]string{}
		if !enabled {
			c.Run = func(context.Context, *backup.Service, backup.RunOptions) (backup.Report, error) {
				return backup.Report{}, fmt.Errorf("backups are disabled")
			}
		}
		if !enabled || !fixture {
			c.Clean = func(context.Context, *backup.Service, bool) error {
				return fmt.Errorf("backup deletion requires an enabled disposable fixture")
			}
		}
		c.ResolveDisk = func(ctx context.Context, name string) (backup.Disk, error) {
			if !enabled || name != "backups" {
				return nil, fmt.Errorf("backups require an enabled dedicated private disk")
			}
			disk := config.From(ctx).Filesystems.Disks[name]
			if fixture {
				if local, ok := disk.(config.LocalDisk); ok && !local.Public {
					return storage.From(ctx).Disk(name), nil
				}
			}
			var assetsBucket, assetsEndpoint string
			switch assets := config.From(ctx).Filesystems.Disks["object-storage"].(type) {
			case config.CloudDisk:
				assetsBucket, assetsEndpoint = assets.Bucket, assets.Endpoint
			case config.S3Disk:
				assetsBucket, assetsEndpoint = assets.Bucket, assets.Endpoint
			}
			switch disk := disk.(type) {
			case config.CloudDisk:
				if disk.URL == "" {
					if assetsBucket == disk.Bucket && assetsEndpoint == disk.Endpoint {
						return nil, fmt.Errorf("backups cannot use the assets bucket")
					}
					return appendOnlyBackup{storage.From(ctx).Disk(name)}, nil
				}
			case config.S3Disk:
				if disk.URL == "" {
					if assetsBucket == disk.Bucket && assetsEndpoint == disk.Endpoint {
						return nil, fmt.Errorf("backups cannot use the assets bucket")
					}
					return appendOnlyBackup{storage.From(ctx).Disk(name)}, nil
				}
			}
			return nil, fmt.Errorf("backups require a dedicated private disk, never the assets bucket")
		}
	}).Register(app)
}

type appendOnlyBackup struct{ *storage.Disk }

func (disk appendOnlyBackup) WriteStream(ctx context.Context, path string, input io.Reader) error {
	exists, err := disk.Exists(ctx, path)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("backup destination already exists")
	}
	return disk.Disk.WriteStream(ctx, path, input)
}

func (appendOnlyBackup) Delete(context.Context, string) error {
	return fmt.Errorf("backup deletion is disabled")
}
