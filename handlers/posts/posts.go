package posts

import (
	"crypto/subtle"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
)

func Index(r *web.Request) *web.Response {
	page := Page(r)
	query := models.Published()
	originals := r.URL.Path == "/originals"
	if originals {
		query = query.Where("original_content", "=", true)
	}
	posts, err := query.Offset((page - 1) * 20).Limit(21).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	hasMore := len(posts) > 20
	if hasMore {
		posts = posts[:20]
	}
	articles, err := services.Articles(r, posts, false)
	if err != nil {
		return web.Fail(err)
	}
	data := map[string]any{"posts": articles, "page": page, "has_more": hasMore, "originals": originals, "wide": page > 1 && r.URL.Path == "/"}
	if page == 1 && r.URL.Path == "/" {
		topics, err := services.Topics(r)
		if err != nil {
			return web.Fail(err)
		}
		priority := []string{"laravel", "php", "ai", "testing", "performance", "architecture"}
		rank := func(name string) int {
			for i, p := range priority {
				if name == p {
					return i
				}
			}
			return len(priority)
		}
		sort.SliceStable(topics, func(i, j int) bool { return rank(topics[i].Name) < rank(topics[j].Name) })
		if len(topics) > 10 {
			topics = topics[:10]
		}
		data["top_topics"] = topics
		popular, err := services.PopularPosts(r, 8)
		if err != nil {
			return web.Fail(err)
		}
		data["popular_posts"] = popular
	}
	return resources.Render(r, "home", data)
}

func Show(r *web.Request) *web.Response {
	idText, _, _ := strings.Cut(r.PathValue("post"), "-")
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil {
		return web.Abort(404)
	}
	p, err := model.Find[models.Post](r, id)
	if err != nil {
		return web.Fail(err)
	}
	secret := r.URL.Query().Get("preview_secret")
	if !p.Published && (p.PreviewSecret == "" || subtle.ConstantTimeCompare([]byte(secret), []byte(p.PreviewSecret)) != 1) {
		return web.Abort(404)
	}
	return render(r, p)
}

func Uses(r *web.Request) *web.Response {
	p, err := model.Find[models.Post](r, 3006)
	if db.IsNotFound(err) {
		return resources.Render(r, "uses-not-found", nil)
	}
	if err != nil {
		return web.Fail(err)
	}
	return render(r, p)
}

func render(r *web.Request, p models.Post) *web.Response {
	articles, err := services.Articles(r, []models.Post{p}, true)
	if err != nil {
		return web.Fail(err)
	}
	base := strings.TrimRight(config.From(r).App.URL, "/")
	canonical := base + p.Path()
	if p.ID == 3006 {
		canonical = base + "/uses"
	} else if p.ID != 2918 && !p.Archived && services.Value(p.ExternalURL) != "" {
		canonical = *p.ExternalURL
	}
	shareURL := base + p.Path()
	data := map[string]any{"post": articles[0], "og_disabled": !p.Published || p.Archived, "archived": p.Archived, "canonical": canonical, "share_url": shareURL, "share_x": "https://x.com/intent/tweet?" + url.Values{"url": {shareURL}, "text": {p.Title}}.Encode(), "share_linkedin": "https://www.linkedin.com/sharing/share-offsite/?" + url.Values{"url": {shareURL}}.Encode()}
	if p.PublishDate != nil {
		for _, dir := range []struct{ Name, Op, Order string }{{"previous", "<", "desc"}, {"next", ">", "asc"}} {
			query := models.Published().Where("publish_date", dir.Op, *p.PublishDate).Reorder()
			if dir.Order == "desc" {
				query = query.OrderByDesc("publish_date")
			} else {
				query = query.OrderBy("publish_date")
			}
			neighbor, err := query.First(r)
			if err != nil && !db.IsNotFound(err) {
				return web.Fail(err)
			}
			if err == nil {
				data[dir.Name] = map[string]any{"title": neighbor.Title, "path": neighbor.Path()}
			}
		}
	}
	if p.RelatedPostIDs != nil && len(p.RelatedPostIDs.V) > 0 {
		related, err := models.Published().WhereIn("id", p.RelatedPostIDs.V).Limit(5).Get(r)
		if err != nil {
			return web.Fail(err)
		}
		data["keep_reading"], err = services.Articles(r, related, false)
		if err != nil {
			return web.Fail(err)
		}
	}
	res := resources.Render(r, "post", data)
	if p.Archived {
		res.WithHeader("site-search-do-not-index", "true")
	}
	if !p.Published || r.URL.Query().Has("preview_secret") {
		res.WithHeader("Cache-Control", "private, no-store")
	}
	return res
}

func Page(r *web.Request) int {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return max(1, min(page, 100000))
}

func Search(r *web.Request) *web.Response {
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	var articles []map[string]any
	if query != "" {
		like := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(query) + "%"
		posts, err := models.Published().WhereRaw("(title LIKE ? ESCAPE '!' OR text LIKE ? ESCAPE '!')", like, like).Limit(50).Get(r)
		if err != nil {
			return web.Fail(err)
		}
		articles, err = services.Articles(r, posts, false)
		if err != nil {
			return web.Fail(err)
		}
	}
	return resources.Render(r, "search", map[string]any{"query": query, "posts": articles, "hide_bio": true}).WithHeader("Cache-Control", "private, no-store")
}

func Archive(r *web.Request) *web.Response {
	posts, err := models.Published().WhereNotNull("publish_date").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	year, _ := strconv.Atoi(r.PathValue("year"))
	if year == 0 && len(posts) > 0 {
		year = posts[0].PublishDate.Year()
	}
	available := []int{}
	for _, p := range posts {
		y := p.PublishDate.Year()
		if len(available) == 0 || available[len(available)-1] != y {
			available = append(available, y)
		}
	}
	start := -1
	for i, y := range available {
		if y == year {
			start = i
			break
		}
	}
	groups := []map[string]any{}
	previous, next := 0, 0
	if start >= 0 {
		if start > 0 {
			next = available[start-1]
		}
		end := min(start+3, len(available))
		if end < len(available) {
			previous = available[end]
		}
		for _, y := range available[start:end] {
			months := [][]map[string]any{}
			month := 0
			for _, p := range posts {
				if p.PublishDate.Year() != y {
					continue
				}
				if int(p.PublishDate.Month()) != month {
					months = append(months, []map[string]any{})
					month = int(p.PublishDate.Month())
				}
				months[len(months)-1] = append(months[len(months)-1], map[string]any{"title": p.Title, "path": p.Path(), "original": p.OriginalContent, "month": p.PublishDate.Format("January"), "date": p.PublishDate.Format("Jan 2")})
			}
			groups = append(groups, map[string]any{"year": y, "months": months})
		}
	}
	return resources.Render(r, "archive", map[string]any{"years": groups, "year": year, "previous_year": previous, "next_year": next})
}

func Topic(r *web.Request) *web.Response {
	topics, err := services.Topics(r)
	if err != nil {
		return web.Fail(err)
	}
	var topic *services.Topic
	for i, t := range topics {
		if t.Slug == r.PathValue("slug") {
			topic = &topics[i]
			break
		}
	}
	if topic == nil {
		return web.Abort(404)
	}
	page := Page(r)
	query := models.Published().WhereRaw(`EXISTS (SELECT 1 FROM taggables WHERE taggables.taggable_id=posts.id AND taggables.taggable_type=? AND taggables.tag_id=?)`, `App\Models\Post`, topic.ID)
	posts, err := query.Offset((page - 1) * 20).Limit(21).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	hasMore := len(posts) > 20
	if hasMore {
		posts = posts[:20]
	}
	articles, err := services.Articles(r, posts, false)
	if err != nil {
		return web.Fail(err)
	}
	counts, err := db.SelectOne[struct {
		Total     int64 `json:"total"`
		Originals int64 `json:"originals"`
	}](r, `SELECT COUNT(*) total, COALESCE(SUM(posts.original_content),0) originals FROM posts JOIN taggables ON posts.id=taggables.taggable_id WHERE taggables.tag_id=? AND taggables.taggable_type=? AND posts.published=TRUE AND posts.archived=FALSE`, topic.ID, `App\Models\Post`)
	if err != nil {
		return web.Fail(err)
	}
	return resources.Render(r, "home", map[string]any{"topic": *topic, "posts": articles, "tagged": strings.HasPrefix(r.URL.Path, "/tags/"), "page": page, "has_more": hasMore, "total_count": counts.Total, "original_count": counts.Originals})
}

func Topics(r *web.Request) *web.Response {
	topics, err := services.Topics(r)
	if err != nil {
		return web.Fail(err)
	}
	visible := []services.Topic{}
	for _, topic := range topics {
		if topic.Count > 20 {
			visible = append(visible, topic)
		}
	}
	return resources.Render(r, "topics", map[string]any{"topics": visible})
}
