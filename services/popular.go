package services

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/spatie/freek-dev-go/models"
	"go.laravel.com/date"
	"go.laravel.com/db"
)

func PopularPosts(ctx context.Context, limit int) ([]map[string]any, error) {
	entry, err := db.Table("rust_cache").Select("value").Where("key", "=", "freekdev_cache_freekdev.popular-posts.v1").
		Where("expiration", ">", date.Now(ctx).UTC().Format("2006-01-02 15:04:05")).First[string](ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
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
