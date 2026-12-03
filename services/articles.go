package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	tags "github.com/spatie/laravel-tags-go"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/spatie/freek-dev-go/models"
)

type Topic struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	Count          int64  `json:"count"`
	FormattedCount string `json:"formatted_count"`
}

func Topics(ctx context.Context) ([]Topic, error) {
	counts, err := db.Select[struct {
		TagID int64 `json:"tag_id"`
		Count int64 `json:"count"`
	}](ctx,
		`SELECT taggables.tag_id, COUNT(*) AS count FROM taggables JOIN posts ON posts.id = taggables.taggable_id WHERE taggables.taggable_type = ? AND posts.published = TRUE AND posts.archived = FALSE AND posts.publish_date IS NOT NULL GROUP BY taggables.tag_id`, `App\Models\Post`)
	if err != nil {
		return nil, err
	}
	records, err := tags.From(ctx).Query(tags.Selection{AnyType: true}).Get(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]int64{}
	for _, count := range counts {
		byID[count.TagID] = count.Count
	}
	var topics []Topic
	for _, tag := range records {
		if count := byID[tag.ID]; count > 0 {
			topics = append(topics, Topic{tag.ID, tag.Name.V["en"], tag.Slug.V["en"], count, formatCount(count)})
		}
	}
	sort.SliceStable(topics, func(i, j int) bool { return topics[i].Count > topics[j].Count })
	return topics, nil
}

func formatCount(n int64) string {
	digits := fmt.Sprint(n)
	var result strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			result.WriteByte(' ')
		}
		result.WriteRune(r)
	}
	return result.String()
}

func Articles(ctx context.Context, posts []models.Post, full bool) ([]map[string]any, error) {
	if len(posts) == 0 {
		return []map[string]any{}, nil
	}
	ids := make([]int64, len(posts))
	for i, p := range posts {
		ids[i] = p.ID
	}
	pivots, err := db.Table("taggables").Where("taggable_type", "=", `App\Models\Post`).WhereIn("taggable_id", ids).
		Get[struct {
		TagID      int64 `json:"tag_id"`
		TaggableID int64 `json:"taggable_id"`
	}](ctx)
	if err != nil {
		return nil, err
	}
	tagIDs := make([]int64, len(pivots))
	for i, p := range pivots {
		tagIDs[i] = p.TagID
	}
	byID := map[int64]Topic{}
	if len(tagIDs) > 0 {
		records, err := tags.From(ctx).Query(tags.Selection{AnyType: true}).WhereIn("id", tagIDs).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, tag := range records {
			byID[tag.ID] = Topic{ID: tag.ID, Name: tag.Name.V["en"], Slug: tag.Slug.V["en"]}
		}
	}
	byPost := map[int64][]Topic{}
	for _, p := range pivots {
		if tag, ok := byID[p.TagID]; ok {
			byPost[p.TaggableID] = append(byPost[p.TaggableID], tag)
		}
	}
	userIDs := []int64{}
	for _, p := range posts {
		if p.SubmittedByUserID != nil {
			userIDs = append(userIDs, *p.SubmittedByUserID)
		}
	}
	users := map[int64]models.User{}
	if len(userIDs) > 0 {
		records, err := model.Query[models.User]().WhereIn("id", userIDs).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, u := range records {
			users[u.ID] = u
		}
	}
	articles := make([]map[string]any, 0, len(posts))
	for _, p := range posts {
		excerpt, err := Excerpt(ctx, p)
		if err != nil {
			return nil, err
		}
		html := excerpt
		if full {
			html = Value(p.HTML)
		}
		campaign := fmt.Sprintf("blogpost-%d-%s", p.ID, p.Slug)
		theme := "#cbd5e0"
		postTags := byPost[p.ID]
		if postTags == nil {
			postTags = []Topic{}
		}
		sort.Slice(postTags, func(i, j int) bool { return postTags[i].Name < postTags[j].Name })
		isTweet := Value(p.SharedTweetURL) != ""
		for _, tag := range postTags {
			if tag.Name == "tweet" {
				isTweet = true
			}
		}
		for _, color := range []struct{ Name, Color string }{{"javascript", "#f7df1e"}, {"php", "#7578ab"}, {"laravel", "#f16563"}} {
			for _, tag := range postTags {
				if tag.Name == color.Name {
					theme = color.Color
				}
			}
		}
		external := TaggedURL(Value(p.ExternalURL), "freek.dev", "referral", campaign, From(ctx).TrackedDomains)
		u, _ := url.Parse(external)
		host := ""
		if u != nil {
			host = u.Hostname()
		}
		article := map[string]any{"id": p.ID, "title": p.Title, "path": p.Path(), "html": TaggedHTML(html, "referral", campaign, From(ctx).TrackedDomains), "author": p.Author, "original": p.OriginalContent && !isTweet, "external_url": external, "external_host": host, "theme": theme, "tags": postTags, "reading_time": ReadingTime(Value(p.Text)), "description": PlainHTML(excerpt), "is_tweet": isTweet}
		if p.PublishDate != nil {
			date := PublicationTime(*p.PublishDate)
			article["published_at"] = date.Format(time.RFC3339)
			article["date"] = DisplayDate(date)
			article["search_date"] = date.Format("Jan 2, 2006")
		}
		if Value(p.SharedTweetURL) != "" {
			u, _ := url.Parse(Value(p.SharedTweetURL))
			handle := ""
			if u != nil {
				handle = strings.Split(strings.Trim(u.Path, "/"), "/")[0]
			}
			initial := ""
			if name := []rune(Value(p.SharedTweetAuthor)); len(name) > 0 {
				initial = string(name[0])
			}
			article["tweet"] = map[string]any{"url": Value(p.SharedTweetURL), "author": Value(p.SharedTweetAuthor), "initial": initial, "handle": handle, "text": Value(p.SharedTweetText)}
		}
		if p.SubmittedByUserID != nil {
			if user, ok := users[*p.SubmittedByUserID]; ok {
				article["submitted_by"] = Map(user)
			}
		}
		articles = append(articles, article)
	}
	return articles, nil
}

func Map(value any) map[string]any {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		panic(err)
	}
	return result
}
