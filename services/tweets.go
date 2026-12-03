package services

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"go.laravel.com/httpclient"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

var tweetURL = regexp.MustCompile(`^https://(?:www\.)?(?:x|twitter)\.com/[a-zA-Z0-9_]{1,15}/status/[0-9]+(?:[/?#][^\s]*)?$`)

func ValidTweetURL(value string) bool { return tweetURL.MatchString(value) }

func FetchTweet(ctx context.Context, url string) (map[string]string, error) {
	invalid := func(message string) error {
		return &web.InputError{Fields: validation.Errors{{Field: "shared_tweet_url", Messages: []string{message}}}}
	}
	if !ValidTweetURL(url) {
		return nil, invalid("Use an X or twitter.com status URL.")
	}
	response, err := httpclient.Timeout(10*time.Second).QueryParam("url", url).QueryParam("omit_script", "true").Get(ctx, "https://publish.x.com/oembed")
	if err != nil || !response.Successful() {
		return nil, invalid("X could not load this tweet. Enter the author and tweet text.")
	}
	snapshot, err := response.JSON[struct {
		Author string `json:"author_name"`
		HTML   string `json:"html"`
	}]()
	if err != nil {
		return nil, invalid("X returned no tweet text. Enter the author and tweet text.")
	}
	html := strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n").Replace(snapshot.HTML)
	document, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(document.Find("blockquote p").First().Text())
	if text == "" || strings.TrimSpace(snapshot.Author) == "" || utf8.RuneCountInString(text) > 20000 || utf8.RuneCountInString(snapshot.Author) > 255 {
		return nil, invalid("X returned incomplete tweet text. Enter the author and tweet text.")
	}
	return map[string]string{"shared_tweet_author": snapshot.Author, "shared_tweet_text": text}, nil
}
