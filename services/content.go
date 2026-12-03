package services

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"github.com/spatie/freek-dev-go/models"
	markdown "github.com/spatie/laravel-markdown-go"
)

var words = regexp.MustCompile(`[a-zA-Z'-]+`)
var links = regexp.MustCompile(`(?i)href=(["'])(.*?)["']`)
var htmlTags = regexp.MustCompile(`(?s)<!--.*?-->|<(?:"[^"]*"|'[^']*'|[^'">])*>`)

func Editorial(ctx context.Context, text string) (string, error) {
	renderer, err := markdown.NewRenderer(func(o *markdown.Options) { o.UnsafeHTML = true })
	if err != nil {
		return "", err
	}
	return renderer.ToHTML(ctx, text)
}

func PlainHTML(value string) string {
	document, err := goquery.NewDocumentFromReader(strings.NewReader(value))
	if err != nil {
		return ""
	}
	return document.Text()
}

func ReadingTime(text string) int {
	text = htmlTags.ReplaceAllString(text, "")
	if strings.HasPrefix(text, "-") || strings.HasPrefix(text, "'") {
		text = text[1:]
	}
	text = strings.TrimSuffix(text, "-")
	return (len(words.FindAllString(text, -1)) + 199) / 200
}

func Excerpt(ctx context.Context, p models.Post) (string, error) {
	if before, _, found := strings.Cut(Value(p.Text), "<!--more-->"); found {
		return Editorial(ctx, before)
	}
	return AutomaticExcerpt(p), nil
}

func AutomaticExcerpt(p models.Post) string {
	if !p.OriginalContent {
		return Value(p.HTML)
	}
	before, _, _ := strings.Cut(Value(p.HTML), "<blockquote>")
	text := strings.Join(strings.Fields(PlainHTML(before)), " ")
	var selected string
	for _, word := range strings.Fields(text) {
		candidate := word
		if selected != "" {
			candidate = selected + " " + word
		}
		if selected != "" && utf8.RuneCountInString(candidate) > 300 {
			break
		}
		selected = candidate
	}
	if len(selected) < len(text) {
		selected += "…"
	}
	return "<p>" + html.EscapeString(selected) + "</p>"
}

func TaggedURL(value, source, medium, campaign string, domains []string) string {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.Query().Has("utm_source") {
		return value
	}
	tracked := false
	for _, domain := range domains {
		if strings.EqualFold(u.Hostname(), domain) || strings.HasSuffix(strings.ToLower(u.Hostname()), "."+domain) {
			tracked = true
			break
		}
	}
	if !tracked {
		return value
	}
	before, fragment, hasFragment := strings.Cut(value, "#")
	separator := "?"
	if strings.Contains(before, "?") {
		separator = "&"
	}
	result := before + separator + "utm_source=" + url.QueryEscape(source) + "&utm_medium=" + url.QueryEscape(medium) + "&utm_campaign=" + url.QueryEscape(campaign)
	if hasFragment {
		result += "#" + fragment
	}
	return result
}

func TaggedHTML(value, medium, campaign string, domains []string) string {
	return links.ReplaceAllStringFunc(value, func(link string) string {
		match := links.FindStringSubmatch(link)
		original := html.UnescapeString(match[2])
		tagged := TaggedURL(original, "freek.dev", medium, campaign, domains)
		if tagged == original {
			return link
		}
		return "href=" + match[1] + html.EscapeString(tagged) + match[1]
	})
}

func Value(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func DisplayDate(t time.Time) string {
	day := t.Day()
	suffix := "th"
	if day%100 < 11 || day%100 > 13 {
		switch day % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%s %d%s %d", t.Format("Jan"), day, suffix, t.Year())
}

// PublicationTime interprets PHP DATETIME as Brussels wall time, choosing the later DST fold.
func PublicationTime(stored time.Time) time.Time {
	zone, _ := time.LoadLocation("Europe/Brussels")
	wall := stored.Format("2006-01-02 15:04:05")
	parsed, _ := time.ParseInLocation("2006-01-02 15:04:05", wall, zone)
	if later := parsed.Add(time.Hour); later.Format("2006-01-02 15:04:05") == wall {
		return later
	}
	if parsed.Format("2006-01-02 15:04:05") < wall {
		return parsed.Add(time.Hour)
	}
	return parsed
}
