package services

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/spatie/freek-dev-go/models"
	analytics "github.com/spatie/laravel-analytics-go"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/str"
)

func PopularPosts(ctx context.Context, limit int) ([]map[string]any, error) {
	entry, err := popularCache(ctx, "go-blog.popular-posts.v1")
	if err == nil && entry == "" {
		entry, err = popularCache(ctx, "freekdev_cache_freekdev.popular-posts.v1")
	}
	if err != nil {
		return nil, err
	}
	if entry == "" {
		return nil, nil
	}
	var ids []int64
	if err := json.Unmarshal([]byte(entry), &ids); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	posts, err := models.Published().WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	ranks := make(map[int64]int, len(ids))
	for rank, id := range ids {
		ranks[id] = rank
	}
	sort.Slice(posts, func(i, j int) bool { return ranks[posts[i].ID] < ranks[posts[j].ID] })
	if len(posts) > limit {
		posts = posts[:limit]
	}
	result := make([]map[string]any, len(posts))
	for i, post := range posts {
		result[i] = map[string]any{"title": post.Title, "path": post.Path()}
	}
	return result, nil
}

func RefreshPopularPosts(ctx context.Context) (result error) {
	settings := From(ctx)
	if !settings.PopularRefresh || !settings.Analytics || settings.ReadOnly {
		return nil
	}
	zone, err := time.LoadLocation("Europe/Brussels")
	if err != nil {
		return err
	}
	now := date.Now(ctx).In(zone)
	slot := now.Format("2006-01-02") + "-16"
	if now.Hour() < 4 {
		slot = now.AddDate(0, 0, -1).Format("2006-01-02") + "-16"
	} else if now.Hour() < 16 {
		slot = now.Format("2006-01-02") + "-04"
	}
	completed, err := popularCache(ctx, "go-blog.popular-posts.slot")
	if err != nil || completed == slot {
		return err
	}
	owner := str.UUID()
	acquired, err := claimPopularLease(ctx, "go-blog.popular-posts.refresh", owner, 3*time.Minute)
	if err != nil || !acquired {
		return err
	}
	defer func() {
		_, err := db.Table("rust_cache_locks").Where("key", "=", "go-blog.popular-posts.refresh").Where("owner", "=", owner).Delete(ctx)
		result = errors.Join(result, err)
	}()
	acquired, err = claimPopularLease(ctx, "go-blog.popular-posts.attempt", owner, 5*time.Minute)
	if err != nil || !acquired {
		return err
	}
	work, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	period, err := analytics.Days(30, now)
	if err != nil {
		return err
	}
	ranked, err := RankedPosts(work, period, 50)
	if err != nil || len(ranked) == 0 {
		return err
	}
	ids := make([]int64, len(ranked))
	for i, item := range ranked {
		ids[i] = item.Post.ID
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if _, err := db.Table("rust_cache").Upsert(work, []db.Values{{"key": "go-blog.popular-posts.v1", "value": string(encoded), "expiration": date.Now(ctx).UTC().Add(24 * time.Hour)}}, []string{"key"}, nil); err != nil {
		return err
	}
	if err := Invalidate(work); err != nil {
		return err
	}
	_, err = db.Table("rust_cache").Upsert(work, []db.Values{{"key": "go-blog.popular-posts.slot", "value": slot, "expiration": date.Now(ctx).UTC().Add(48 * time.Hour)}}, []string{"key"}, nil)
	return err
}

func popularCache(ctx context.Context, key string) (string, error) {
	value, err := db.Table("rust_cache").Select("value").Where("key", "=", key).
		Where("expiration", ">", date.Now(ctx).UTC().Format("2006-01-02 15:04:05")).First[string](ctx)
	if db.IsNotFound(err) {
		return "", nil
	}
	return value, err
}

func claimPopularLease(ctx context.Context, key, owner string, duration time.Duration) (bool, error) {
	expires := date.Now(ctx).UTC().Add(duration)
	inserted, err := db.Table("rust_cache_locks").InsertOrIgnore(ctx, db.Values{"key": key, "owner": owner, "expiration": expires})
	if err != nil || inserted > 0 {
		return inserted > 0, err
	}
	claimed, err := db.Table("rust_cache_locks").Where("key", "=", key).Where("expiration", "<=", date.Now(ctx).UTC()).Update(ctx, db.Values{"owner": owner, "expiration": expires})
	return claimed > 0, err
}
