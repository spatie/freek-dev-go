package services

import (
	"context"
	"errors"
	"time"

	responsecache "github.com/spatie/laravel-responsecache-go"
	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/str"
)

func Invalidate(ctx context.Context) error {
	return errors.Join(responsecache.From(ctx).Clear(ctx), RequestEdgePurge(ctx))
}

func RequestEdgePurge(ctx context.Context) error {
	settings := From(ctx)
	if !settings.EdgePurges || settings.ReadOnly {
		return nil
	}
	_, err := db.Table("rust_edge_invalidations").UpsertSet(ctx,
		[]db.Values{{"target": edgeTarget(ctx), "generation": 1, "purged_generation": 0, "available_at": date.Now(ctx).Unix() + 65}},
		[]string{"target"},
		db.Values{
			"available_at": db.Raw("CASE WHEN rust_edge_invalidations.generation = rust_edge_invalidations.purged_generation THEN ? ELSE rust_edge_invalidations.available_at END", date.Now(ctx).Unix()+65),
			"generation":   db.Raw("rust_edge_invalidations.generation + 1"),
		})
	return err
}

func RetryEdgePurge(ctx context.Context) error {
	settings := From(ctx)
	if !settings.EdgePurges || settings.ReadOnly {
		return nil
	}
	now := date.Now(ctx).Unix()
	pending := db.Table("rust_edge_invalidations").Where("target", "=", edgeTarget(ctx)).
		WhereColumn("generation", ">", "purged_generation").Where("available_at", "<=", now)
	row, err := pending.First[struct{ Generation, AvailableAt int64 }](ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	owner := str.UUID()
	claimed, err := pending.Where("generation", "=", row.Generation).Where("available_at", "=", row.AvailableAt).
		Update(ctx, db.Values{"owner": owner, "available_at": now + 75})
	if err != nil || claimed == 0 {
		return err
	}
	response, purgeErr := httpclient.Token(settings.EdgeToken).AcceptJSON().JSON(map[string]any{}).
		Retry(0).Timeout(10*time.Second).TotalTimeout(10*time.Second).Post(ctx, edgeTarget(ctx))
	if purgeErr == nil {
		purgeErr = response.EnsureSuccessful()
	}
	values := db.Values{"available_at": date.Now(ctx).Unix() + 65, "owner": nil}
	if purgeErr == nil {
		values["purged_generation"] = row.Generation
	}
	_, releaseErr := db.Table("rust_edge_invalidations").Where("target", "=", edgeTarget(ctx)).Where("owner", "=", owner).Update(ctx, values)
	return errors.Join(purgeErr, releaseErr)
}

func edgeTarget(ctx context.Context) string {
	return "https://cloud.laravel.com/api/environments/" + From(ctx).EdgeEnvironment + "/purge-edge-cache"
}

func BackgroundTicks() []laravel.Tick {
	serverOnly := func(host laravel.Host) bool { return host.IsServer() }
	return []laravel.Tick{
		{Name: "blog:edge-purge", Every: 5 * time.Second, When: serverOnly, Run: RetryEdgePurge},
		{Name: "blog:popular-posts", Every: time.Minute, When: serverOnly, Run: RefreshPopularPosts},
		{Name: "blog:og-images", Every: 5 * time.Second, When: serverOnly, Run: ReconcileOGImages},
	}
}
