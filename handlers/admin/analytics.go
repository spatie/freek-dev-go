package admin

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	analytics "github.com/spatie/laravel-analytics-go"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"
)

func Analytics(r *web.Request) *web.Response {
	period := func(key string) int {
		value, _ := strconv.Atoi(r.URL.Query().Get(key))
		if slices.Contains([]int{30, 180, 365}, value) {
			return value
		}
		return 30
	}
	chartDays, postDays := period("chart_days"), period("post_days")
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if !slices.Contains([]int{10, 25, 50}, perPage) {
		perPage = 10
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(1, min(5, page))
	ascending := r.URL.Query().Get("direction") == "asc"
	direction := "desc"
	if ascending {
		direction = "asc"
	}
	data := map[string]any{"resources": Resources, "dashboard": r.URL.Path != "/admin/analytics", "chart_days": chartDays, "post_days": postDays, "direction": direction, "enabled": services.From(r).Analytics}
	if services.From(r).Analytics {
		ctx, cancel := context.WithTimeout(r, 25*time.Second)
		defer cancel()
		result, err := analyticsReport(ctx, chartDays, postDays, page, perPage, ascending)
		if err != nil {
			r.Report(err)
			data["unavailable"] = true
		} else {
			data["report"] = result
		}
	}
	return resources.Render(r, "admin.analytics", data)
}

func analyticsReport(ctx context.Context, chartDays, postDays, page, perPage int, ascending bool) (map[string]any, error) {
	zone, err := time.LoadLocation("Europe/Brussels")
	if err != nil {
		return nil, err
	}
	today := date.Now(ctx).In(zone)
	period, err := analytics.Days(30, today)
	if err != nil {
		return nil, err
	}
	client := analytics.From(ctx)
	overview, err := client.FetchTotalVisitorsAndPageViews(ctx, period, analytics.Limit(31))
	if err != nil {
		return nil, err
	}
	var views, visitors int64
	for _, day := range overview {
		views += day["screenPageViews"].(int64)
		visitors += day["activeUsers"].(int64)
	}
	published, err := db.Table("posts").Where("published", "=", true).Where("publish_date", ">=", today.AddDate(0, 0, -30).Format("2006-01-02 15:04:05")).Count(ctx)
	if err != nil {
		return nil, err
	}
	chartPeriod, err := analytics.Days(chartDays, today)
	if err != nil {
		return nil, err
	}
	chart, err := client.FetchTotalVisitorsAndPageViews(ctx, chartPeriod, analytics.Limit(int64(chartDays+1)))
	if err != nil {
		return nil, err
	}
	sort.Slice(chart, func(i, j int) bool { return chart[i]["date"].(time.Time).Before(chart[j]["date"].(time.Time)) })
	maximum := int64(1)
	for _, day := range chart {
		maximum = max(maximum, day["screenPageViews"].(int64), day["activeUsers"].(int64))
	}
	var viewPoints, userPoints []string
	chartRows := []map[string]any{}
	for i, day := range chart {
		x := float64(i) * 900 / float64(max(1, len(chart)-1))
		point := func(metric string) string {
			return fmt.Sprintf("%.1f,%.1f", x, 180-float64(day[metric].(int64))*170/float64(maximum))
		}
		viewPoints, userPoints = append(viewPoints, point("screenPageViews")), append(userPoints, point("activeUsers"))
		chartRows = append(chartRows, map[string]any{"date": day["date"].(time.Time).Format("2006-01-02"), "screen_page_views": day["screenPageViews"], "active_users": day["activeUsers"]})
	}
	postPeriod, err := analytics.Days(postDays, today)
	if err != nil {
		return nil, err
	}
	posts, err := services.RankedPosts(ctx, postPeriod, 50)
	if err != nil {
		return nil, err
	}
	if ascending {
		slices.Reverse(posts)
	}
	postRows := [][]any{}
	for i := min((page-1)*perPage, len(posts)); i < min(page*perPage, len(posts)); i++ {
		post := posts[i].Post
		kind := "Link"
		if post.OriginalContent {
			kind = "Original"
		}
		if services.Value(post.SharedTweetURL) != "" {
			kind = "Tweet"
		}
		postRows = append(postRows, []any{i + 1, map[string]string{"text": post.Title, "url": post.Path()}, posts[i].Views, kind})
	}
	referrers, err := client.FetchTopReferrers(ctx, period, analytics.Limit(20))
	if err != nil {
		return nil, err
	}
	referrerRows := [][]any{}
	for _, row := range referrers {
		text := row["pageReferrer"].(string)
		if text == "" {
			text = "(direct)"
		}
		link := ""
		if parsed, err := url.Parse(text); err == nil && parsed.Host != "" && parsed.User == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") {
			link = text
		}
		referrerRows = append(referrerRows, []any{map[string]string{"text": text, "url": link}, row["screenPageViews"]})
	}
	countries, err := client.FetchTopCountries(ctx, period, analytics.Limit(15))
	if err != nil {
		return nil, err
	}
	countryRows := [][]any{}
	for _, row := range countries {
		countryRows = append(countryRows, []any{row["country"], row["screenPageViews"]})
	}
	return map[string]any{"views": views, "visitors": visitors, "average": math.Round(float64(views) / 30), "published": published, "chart": chartRows, "view_points": strings.Join(viewPoints, " "), "user_points": strings.Join(userPoints, " "), "posts": postRows, "referrers": referrerRows, "countries": countryRows, "page": page, "per_page": perPage, "has_more": page*perPage < len(posts)}, nil
}
