package admin

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/resources"
	"github.com/spatie/freek-dev-go/services"
	mailcoach "github.com/spatie/laravel-mailcoach-sdk-go"
	mailcoachlaravel "github.com/spatie/laravel-mailcoach-sdk-go/laravel"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Newsletter(r *web.Request) *web.Response {
	return resources.Render(r, "admin.newsletter", map[string]any{"resources": Resources, "enabled": services.From(r).NewsletterDrafts && !services.From(r).ReadOnly, "result": r.Session().Get("newsletter_result"), "failure": r.Session().Get("newsletter_failure")})
}

func GenerateNewsletter(r *web.Request) *web.Response {
	if !services.From(r).NewsletterDrafts || services.From(r).ReadOnly {
		return web.Text("Newsletter draft creation is disabled in this preview.").WithStatus(403)
	}
	ctx, cancel := context.WithTimeout(r, 60*time.Second)
	defer cancel()
	acquired, err := cache.Lock(ctx, "generate-newsletter", 2*time.Minute).Run(ctx, func(ctx context.Context) error {
		result, err := generateNewsletter(ctx)
		if err != nil {
			return err
		}
		r.Session().Flash("newsletter_result", result)
		return nil
	})
	if err != nil {
		r.Report(err)
		return web.Redirect("/admin/generate-newsletter").With("newsletter_failure", "Newsletter generation failed. Check Mailcoach before trying again, as a draft may have been created. No automatic retry was attempted.")
	}
	if !acquired {
		return web.Text("A newsletter draft is already being generated.").WithStatus(409)
	}
	return web.Redirect("/admin/generate-newsletter")
}

var newsletterEdition = regexp.MustCompile(`#(\d+)`)
var newsletterLinks = regexp.MustCompile(`\]\(([^)\s]+)((?:\s+[^)]*)?)\)`)

func generateNewsletter(ctx context.Context) (map[string]any, error) {
	if services.From(ctx).MailcoachList == "" {
		return nil, fmt.Errorf("newsletter email list is not configured")
	}
	client := mailcoachlaravel.From(ctx)
	page, err := client.Campaigns(ctx, mailcoach.ListOptions{})
	if err != nil {
		return nil, err
	}
	var latest *mailcoach.Campaign
	for page != nil && latest == nil {
		for _, campaign := range page.Data {
			if strings.HasPrefix(campaign.Name, "freek.dev newsletter") {
				latest = &campaign
				break
			}
		}
		if latest == nil {
			page, err = page.Next(ctx)
			if err != nil {
				return nil, err
			}
		}
	}
	if latest == nil {
		return nil, fmt.Errorf("could not find a freek.dev newsletter campaign")
	}
	match := newsletterEdition.FindStringSubmatch(latest.Name)
	if len(match) != 2 {
		return nil, fmt.Errorf("the latest newsletter has no edition number")
	}
	edition, err := strconv.Atoi(match[1])
	if err != nil {
		return nil, err
	}
	edition++
	created, err := time.Parse(time.RFC3339Nano, services.Value(latest.CreatedAt))
	if err != nil {
		return nil, fmt.Errorf("parse latest newsletter creation time: %w", err)
	}
	zone, err := time.LoadLocation("Europe/Brussels")
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx).In(zone)
	start := time.Date(created.Year(), created.Month(), created.Day()+1, 0, 0, 0, 0, created.Location())
	end := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, zone)
	posts, tweets, err := newsletterPosts(ctx, start, end)
	if err != nil {
		return nil, err
	}
	oldEnd := time.Date(now.Year()-1, now.Month(), now.Day()+1, 0, 0, 0, 0, zone)
	oldPosts, _, err := newsletterPosts(ctx, oldEnd.AddDate(0, 0, -15), oldEnd)
	if err != nil {
		return nil, err
	}
	links, err := model.Query[models.Link]().Where("status", "=", "approved").Where("publish_date", ">=", start.Format("2006-01-02 15:04:05")).Where("publish_date", "<", end.Format("2006-01-02 15:04:05")).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	linkURLs, userIDs := []string{}, []int64{}
	for _, link := range links {
		linkURLs = append(linkURLs, link.URL)
		userIDs = append(userIDs, link.UserID)
	}
	existingPosts, err := model.Query[models.Post]().WhereIn("external_url", linkURLs).Get(ctx)
	if err != nil {
		return nil, err
	}
	existingURLs := map[string]bool{}
	for _, post := range existingPosts {
		existingURLs[services.Value(post.ExternalURL)] = true
	}
	users, err := model.Query[models.User]().WhereIn("id", userIDs).Get(ctx)
	if err != nil {
		return nil, err
	}
	authors := map[int64]string{}
	for _, user := range users {
		authors[user.ID] = user.Name
	}
	community := []map[string]any{}
	for _, link := range links {
		if existingURLs[link.URL] {
			continue
		}
		community = append(community, map[string]any{"title": html.UnescapeString(link.Title), "url": link.URL, "author": authors[link.UserID]})
	}
	suffix := "th"
	if edition%100 < 11 || edition%100 > 13 {
		switch edition % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	base := strings.TrimRight(config.From(ctx).App.URL, "/")
	markdown, err := resources.NewsletterMarkdown(map[string]any{"recent_posts": posts, "recent_tweets": tweets, "community_links": community, "old_posts": oldPosts, "edition_number": fmt.Sprint(edition) + suffix, "url": func(path string) string { return base + path }})
	if err != nil {
		return nil, err
	}
	markdown = newsletterLinks.ReplaceAllStringFunc(markdown, func(link string) string {
		parts := newsletterLinks.FindStringSubmatch(link)
		return "](" + services.TaggedURL(parts[1], "newsletter", "email", fmt.Sprintf("freek-dev-issue-%d", edition), services.From(ctx).TrackedDomains) + parts[2] + ")"
	})
	title := fmt.Sprintf("freek.dev newsletter #%d", edition)
	campaign, err := client.CreateCampaign(ctx, mailcoach.Attributes{"name": title, "subject": title, "fields": map[string]string{"title": title, "content": markdown}, "from_email": "freek@spatie.be", "from_name": "Freek Van der Herten", "email_list_uuid": services.From(ctx).MailcoachList, "template_uuid": "86232043-4924-40a1-a0c6-6c9568c4e540"})
	if err != nil {
		return nil, err
	}
	return map[string]any{"edition": edition, "start": start.Format("2006-01-02"), "end": now.Format("2006-01-02"), "url": strings.TrimSuffix(client.Endpoint(), "/api/") + "/campaigns/" + url.PathEscape(campaign.UUID)}, nil
}

func newsletterPosts(ctx context.Context, start, end time.Time) ([]map[string]any, []map[string]any, error) {
	posts, err := models.Published().With("tags").Where("publish_date", ">=", start.Format("2006-01-02 15:04:05")).Where("publish_date", "<", end.Format("2006-01-02 15:04:05")).Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	hasTag := func(post models.Post, name string) bool {
		for _, tag := range post.Tags {
			if tag.Name.V["en"] == name {
				return true
			}
		}
		return false
	}
	sort.SliceStable(posts, func(i, j int) bool {
		if posts[i].OriginalContent != posts[j].OriginalContent {
			return posts[i].OriginalContent
		}
		return !hasTag(posts[i], "php") && hasTag(posts[j], "php")
	})
	articles, tweets := []map[string]any{}, []map[string]any{}
	for _, post := range posts {
		excerpt, _, _ := strings.Cut(services.AutomaticExcerpt(post), "<blockquote>")
		excerpt = strings.TrimSpace(services.PlainHTML(excerpt))
		link := strings.TrimRight(config.From(ctx).App.URL, "/") + post.Path()
		if services.Value(post.ExternalURL) != "" {
			link = *post.ExternalURL
		}
		tweet := services.Value(post.SharedTweetURL)
		handle := ""
		if tweet != "" {
			link = tweet
			parsed, err := url.Parse(tweet)
			if err != nil {
				return nil, nil, err
			}
			handle, _, _ = strings.Cut(strings.Trim(parsed.Path, "/"), "/")
		}
		item := map[string]any{"title": html.UnescapeString(post.Title), "url": link, "excerpt": excerpt, "original": post.OriginalContent, "tweet_url": tweet, "tweet_author": services.Value(post.SharedTweetAuthor), "tweet_handle": handle, "tweet_lines": strings.Split(services.Value(post.SharedTweetText), "\n"), "has_comment": strings.TrimSpace(services.Value(post.Text)) != ""}
		if tweet != "" || hasTag(post, "tweet") {
			tweets = append(tweets, item)
		} else {
			articles = append(articles, item)
		}
	}
	return articles, tweets, nil
}
