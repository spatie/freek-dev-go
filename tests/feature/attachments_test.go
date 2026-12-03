package feature_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"strings"
	"testing"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/tests"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

func TestAdminUploadsValidateContentsStoreAndRemainGated(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"BLOG_UPLOADS": "true"}), laraveltest.FakeDisk("object-storage"))
	var encoded bytes.Buffer
	bitmap := image.NewRGBA(image.Rect(0, 0, 2, 1))
	bitmap.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&encoded, bitmap); err != nil {
		t.Fatal(err)
	}
	file := webtest.File{Field: "file", Name: "../../untrusted-name.png", Content: encoded.Bytes()}
	client.Upload("/admin/attachments", nil, file).AssertRedirectContains("/login")
	other := client.ActingAs(&models.User{ID: 2, Email: "other@example.test", Admin: true})
	other.Upload("/admin/attachments", nil, file).AssertForbidden()
	admin := client.ActingAs(&models.User{ID: 1, Email: "freek@spatie.be", Admin: true}).WithHeader("Accept", "application/json")
	admin.Get("/admin/posts/create").AssertOK().AssertSee("Attach image or PDF").AssertSee("Load tweet")
	response := admin.Upload("/admin/attachments", nil, file).AssertOK().AssertJSONPath("image", true).AssertHeader("Cache-Control", "private, no-store")
	link := response.JSON[struct {
		URL string `json:"url"`
	}]().URL
	parsed, err := url.Parse(link)
	if err != nil || parsed.Host != "example.com" || !strings.HasPrefix(parsed.Path, "/preview-uploads/admin-uploads/") || strings.Contains(parsed.Path, "untrusted") {
		t.Fatalf("unsafe upload URL: %s, %v", link, err)
	}
	path := strings.TrimPrefix(parsed.Path, "/preview-uploads/")
	client.Disk("object-storage").AssertContents(path, encoded.String())
	client.Get(parsed.Path).AssertOK()
	admin.Upload("/admin/attachments", nil, webtest.File{Field: "file", Name: "notes.pdf", Content: []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF")}).AssertOK().AssertJSONPath("image", false)
	for _, file := range []webtest.File{
		{Field: "file", Name: "fake.png", Content: []byte("<script>alert(1)</script>")},
		{Field: "file", Name: "image.svg", Content: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{Field: "file", Name: "large.png", Content: append(append([]byte{}, encoded.Bytes()...), make([]byte, 10*1024*1024)...)},
	} {
		admin.Upload("/admin/attachments", nil, file).AssertStatus(422)
	}
	admin.PostJSON("/admin/attachments", map[string]any{}).AssertStatus(422)
	disabled := tests.New(t)
	disabled.ActingAs(&models.User{ID: 1, Email: "freek@spatie.be", Admin: true}).Upload("/admin/attachments", nil, file).AssertForbidden()
	disabled.ActingAs(&models.User{ID: 1, Email: "freek@spatie.be", Admin: true}).Get("/admin/posts/create").AssertOK().AssertDontSee("Attach image or PDF")
}

func TestAdminTweetImportUsesValidatedURLAndPlainText(t *testing.T) {
	client := tests.New(t)
	fake := httpclienttest.New(client).PreventStrayRequests().Respond("publish.x.com/oembed*", httpclienttest.JSON(map[string]string{"author_name": "An author", "html": "<blockquote><p>First &amp; second<br>Another line <a href=\"https://example.test\">link</a></p><footer>Not tweet text</footer></blockquote><script>ignored()</script>"}))
	client.PostJSON("/admin/load-tweet", map[string]string{"shared_tweet_url": "https://x.com/freekmurze/status/123"}).AssertUnauthorized()
	admin := client.ActingAs(&models.User{ID: 1, Email: "freek@spatie.be", Admin: true})
	for _, invalid := range []string{"file:///etc/passwd", "https://x.com.attacker.test/user/status/123", "https://x.com/user", "https://localhost/user/status/123"} {
		admin.PostJSON("/admin/load-tweet", map[string]string{"shared_tweet_url": invalid}).AssertStatus(422)
	}
	fake.AssertNothingSent()
	admin.PostJSON("/admin/load-tweet", map[string]string{"shared_tweet_url": "https://x.com/freekmurze/status/123"}).AssertOK().AssertJSONPath("shared_tweet_author", "An author").AssertJSONPath("shared_tweet_text", "First & second\nAnother line link")
}
