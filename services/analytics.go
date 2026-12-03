package services

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	analytics "github.com/spatie/laravel-analytics-go"
	laravel "go.laravel.com"
	"go.laravel.com/model"
)

type AnalyticsPackage struct{}

func (AnalyticsPackage) Register(app *laravel.Registrar) error {
	return analytics.New(func(c *analytics.Config) {
		c.CacheLifetime = time.Hour
		c.CredentialsJSON = []byte(app.Env().String("ANALYTICS_SERVICE_ACCOUNT_CREDENTIALS", ""))
		c.CredentialsFile = app.Env().String("ANALYTICS_SERVICE_ACCOUNT_PATH", c.CredentialsFile)
	}).Register(app)
}

type RankedPost struct {
	Post  models.Post
	Views int64
}

func RankedPosts(ctx context.Context, period analytics.Period, limit int) ([]RankedPost, error) {
	pages, err := analytics.From(ctx).FetchMostVisitedPages(ctx, period, analytics.Limit(int64(max(limit*4, 200))))
	if err != nil {
		return nil, err
	}
	counts := map[int64]int64{}
	for _, page := range pages {
		raw := page["fullPageUrl"].(string)
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		parsed, err := url.Parse(raw)
		if err != nil {
			continue
		}
		prefix, _, found := strings.Cut(strings.TrimLeft(parsed.Path, "/"), "-")
		id, err := strconv.ParseInt(prefix, 10, 64)
		if found && err == nil && id > 0 {
			counts[id] += page["screenPageViews"].(int64)
		}
	}
	ids := make([]int64, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return []RankedPost{}, nil
	}
	posts, err := model.Query[models.Post]().Where("published", "=", true).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	ranked := make([]RankedPost, len(posts))
	for i, post := range posts {
		ranked[i] = RankedPost{Post: post, Views: counts[post.ID]}
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Views == ranked[j].Views {
			return ranked[i].Post.ID > ranked[j].Post.ID
		}
		return ranked[i].Views > ranked[j].Views
	})
	return ranked[:min(limit, len(ranked))], nil
}
