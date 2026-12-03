package feature_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/spatie/freek-dev-go/models"
	"github.com/spatie/freek-dev-go/services"
	"github.com/spatie/freek-dev-go/tests"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func mcpClient(t *testing.T, options ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	client := tests.New(t, options...)
	ctx := client.Context()
	if err := db.Table("users").Insert(ctx, db.Values{"id": 1, "name": "Freek", "email": "freek@spatie.be", "password": "unused", "admin": true}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("personal_access_tokens").Insert(ctx, db.Values{"id": 1, "tokenable_type": models.User{}.MorphName(), "tokenable_id": 1, "name": "Fixture", "token": fmt.Sprintf("%x", sha256.Sum256([]byte("fixture-mcp-token"))), "abilities": "[\"*\"]"}); err != nil {
		t.Fatal(err)
	}
	return client.WithToken("1|fixture-mcp-token").WithHeader("Accept", "application/json, text/event-stream")
}

func mcpCall(t *testing.T, client *laraveltest.Client, tool string, input map[string]any, failed bool) map[string]any {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": input}})
	if err != nil {
		t.Fatal(err)
	}
	response := client.PostBody("/mcp/posts", "application/json", body).AssertOK().AssertHeader("Cache-Control", "private, no-store")
	var payload struct {
		Result struct {
			IsError    bool           `json:"isError"`
			Structured map[string]any `json:"structuredContent"`
			Content    []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error any `json:"error"`
	}
	if err := json.Unmarshal([]byte(response.Body), &payload); err != nil {
		t.Fatal(err)
	}
	if (payload.Result.IsError || payload.Error != nil) != failed {
		t.Fatalf("tool %s failed=%t: %s", tool, failed, response.Body)
	}
	if failed {
		return nil
	}
	if payload.Result.Structured != nil {
		return payload.Result.Structured
	}
	if len(payload.Result.Content) != 1 {
		t.Fatalf("missing tool output: %s", response.Body)
	}
	var output map[string]any
	if err := json.Unmarshal([]byte(payload.Result.Content[0].Text), &output); err != nil {
		t.Fatal(err)
	}
	return output
}

func TestMCPAuthenticationDiscoveryAndRevocation(t *testing.T) {
	client := mcpClient(t, laraveltest.Env(map[string]string{"BLOG_EXPERIMENTAL": "true"}))
	client.Get("/mcp/posts").AssertStatus(405).AssertHeader("Allow", "POST")
	client.WithToken("").PostJSON("/mcp/posts", map[string]any{}).AssertUnauthorized()
	client.WithToken("1|wrong").PostJSON("/mcp/posts", map[string]any{}).AssertUnauthorized()
	client.WithHeader("Origin", "https://attacker.test").PostJSON("/mcp/posts", map[string]any{}).AssertForbidden()
	client.WithHeader("Origin", "https://preview.example.test").PostBody("/mcp/posts", "application/json", []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"Fixture","version":"1"}}}`)).AssertOK().AssertSee("freek.dev posts").AssertSee("protocolVersion")
	client.PostBody("/mcp/posts", "application/json", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)).AssertOK().AssertSee("create-post").AssertSee("record-feed-check")
	ctx := client.Context()
	if _, err := db.Table("users").Where("id", "=", 1).Update(ctx, db.Values{"email": "other@example.test"}); err != nil {
		t.Fatal(err)
	}
	client.PostJSON("/mcp/posts", map[string]any{}).AssertForbidden()
	if _, err := db.Table("users").Where("id", "=", 1).Update(ctx, db.Values{"email": "freek@spatie.be", "admin": false}); err != nil {
		t.Fatal(err)
	}
	client.PostJSON("/mcp/posts", map[string]any{}).AssertForbidden()
	if _, err := db.Table("users").Where("id", "=", 1).Update(ctx, db.Values{"admin": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("personal_access_tokens").Update(ctx, db.Values{"expires_at": "2001-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	client.PostJSON("/mcp/posts", map[string]any{}).AssertUnauthorized()
	if _, err := db.Table("personal_access_tokens").Delete(ctx); err != nil {
		t.Fatal(err)
	}
	client.PostJSON("/mcp/posts", map[string]any{}).AssertUnauthorized()
}

func TestMCPPostLifecyclePatchNullTagsAndValidation(t *testing.T) {
	client := mcpClient(t)
	mcpCall(t, client, "create-post", map[string]any{"title": "No body"}, true)
	created := mcpCall(t, client, "create-post", map[string]any{"id": 999, "title": "MCP draft", "text": "A **body**", "tags": []string{"Go", "Laravel"}, "external_url": "https://example.test/source", "publish_date": "2026-07-08T09:00:00+00:00"}, false)["post"].(map[string]any)
	id := created["id"]
	if created["published"] != false || created["original_content"] != false || id == float64(999) || !strings.Contains(created["html"].(string), "<strong>body</strong>") || created["publish_date"] != "2026-07-08T11:00:00+02:00" {
		t.Fatalf("wrong created post: %+v", created)
	}
	client.Get(fmt.Sprintf("/%v-mcp-draft", id)).AssertNotFound()
	post, err := model.Find[models.Post](client.Context(), int64(id.(float64)))
	if err != nil {
		t.Fatal(err)
	}
	client.Get(post.Path() + "?preview_secret=" + post.PreviewSecret).AssertOK().AssertSee("body")
	updated := mcpCall(t, client, "update-post", map[string]any{"id": id, "title": "Renamed", "external_url": nil, "publish_date": nil}, false)["post"].(map[string]any)
	if updated["text"] != "A **body**" || updated["external_url"] != nil || updated["publish_date"] != nil || len(updated["tags"].([]any)) != 2 {
		t.Fatalf("patch semantics: %+v", updated)
	}
	listed := mcpCall(t, client, "list-posts", map[string]any{"tag": "Go", "published": false}, false)
	if listed["total"] != float64(1) {
		t.Fatalf("filtered listing: %+v", listed)
	}
	mcpCall(t, client, "update-post", map[string]any{"id": id, "tags": []string{}}, false)
	listed = mcpCall(t, client, "list-posts", map[string]any{"tag": "Go"}, false)
	if listed["total"] != float64(0) {
		t.Fatalf("tags were not cleared: %+v", listed)
	}
	for _, input := range []map[string]any{{"id": id, "text": nil}, {"id": id, "published": "true"}, {"id": id, "publish_date": "2026-01-01"}, {"id": id, "external_url": "file:///etc/passwd"}, {"id": id, "title": " "}} {
		mcpCall(t, client, "update-post", input, true)
	}
	mcpCall(t, client, "get-post", map[string]any{"id": 1.5}, true)
	mcpCall(t, client, "get-post", map[string]any{"id": 1e100}, true)
	mcpCall(t, client, "delete-post", map[string]any{"id": id, "confirm": false}, true)
	mcpCall(t, client, "get-post", map[string]any{"id": id}, false)
	mcpCall(t, client, "delete-post", map[string]any{"id": id, "confirm": true}, false)
	mcpCall(t, client, "get-post", map[string]any{"id": id}, true)
}

func TestMCPFeedBaselinesDeduplicationAndAtomicValidation(t *testing.T) {
	client := mcpClient(t)
	created := mcpCall(t, client, "save-monitored-feed", map[string]any{"name": "Private feed", "url": "https://example.test/feed", "type": "blog", "baseline_before": "2025-01-01T12:00:00+00:00"}, false)["feed"].(map[string]any)
	id := created["id"]
	if created["baseline_before"] != "2025-01-01T12:00:00.000000Z" || created["enabled"] != true {
		t.Fatalf("wrong feed: %+v", created)
	}
	item := func(identifier, url, published string) map[string]any {
		return map[string]any{"identifier": identifier, "url": url, "published_at": published}
	}
	items := []any{item("old", "https://example.test/old", "2025-01-01T12:00:00+00:00"), item("new", "https://example.test/new", "2025-01-01T12:00:01+00:00"), item("new", "https://example.test/changed", "2025-02-01T00:00:00+00:00"), item("changed", "https://example.test/new", "2025-02-01T00:00:00+00:00")}
	checked := mcpCall(t, client, "record-feed-check", map[string]any{"feed_id": id, "items": items}, false)
	if len(checked["new_items"].([]any)) != 1 {
		t.Fatalf("baseline or dedup: %+v", checked)
	}
	checked = mcpCall(t, client, "record-feed-check", map[string]any{"feed_id": id, "items": items}, false)
	if len(checked["new_items"].([]any)) != 0 {
		t.Fatalf("replay: %+v", checked)
	}
	bad := []any{item("valid", "https://example.test/valid", "2025-02-01T00:00:00+00:00"), item("bad", "file:///etc/passwd", "2025-02-01T00:00:00+00:00")}
	mcpCall(t, client, "record-feed-check", map[string]any{"feed_id": id, "items": bad}, true)
	history := mcpCall(t, client, "list-seen-feed-items", map[string]any{"feed_id": id}, false)
	if history["total"] != float64(2) {
		t.Fatalf("batch not atomic: %+v", history)
	}
	mcpCall(t, client, "record-feed-check", map[string]any{"feed_id": id, "error": "Fetch failed"}, false)
	upsert := mcpCall(t, client, "save-monitored-feed", map[string]any{"url": "https://example.test/feed", "enabled": false}, false)["feed"].(map[string]any)
	if upsert["id"] != id || upsert["enabled"] != false || upsert["baseline_before"] != created["baseline_before"] || upsert["last_error"] != "Fetch failed" {
		t.Fatalf("upsert lost history: %+v", upsert)
	}
	mcpCall(t, client, "save-monitored-feed", map[string]any{"id": id, "baseline_before": "2024-01-01T00:00:00+00:00"}, true)
	second := mcpCall(t, client, "save-monitored-feed", map[string]any{"name": "Fresh", "url": "https://example.test/fresh", "type": "podcast"}, false)["feed"].(map[string]any)["id"]
	empty := mcpCall(t, client, "record-feed-check", map[string]any{"feed_id": second, "items": []any{}}, false)
	if empty["initialized"] != false || empty["feed"].(map[string]any)["baseline_before"] != nil {
		t.Fatal("empty fetch initialized")
	}
	seed := mcpCall(t, client, "record-feed-check", map[string]any{"feed_id": second, "items": items}, false)
	if seed["initialized"] != true || len(seed["new_items"].([]any)) != 0 {
		t.Fatalf("first fetch announced backlog: %+v", seed)
	}
}

func TestMCPReadOnlyBlocksAllMutationTools(t *testing.T) {
	client := mcpClient(t)
	services.From(client.Context()).ReadOnly = true
	for tool, input := range map[string]map[string]any{"create-post": {"title": "No write", "text": "Body"}, "update-post": {"id": 1}, "delete-post": {"id": 1, "confirm": true}, "save-monitored-feed": {"name": "Feed", "url": "https://example.test/feed", "type": "blog"}, "record-feed-check": {"feed_id": 1, "items": []any{}}} {
		mcpCall(t, client, tool, input, true)
	}
	mcpCall(t, client, "list-posts", map[string]any{}, false)
	mcpCall(t, client, "list-monitored-feeds", map[string]any{}, false)
}

func TestMCPTweetImportAndCommentaryClearing(t *testing.T) {
	client := mcpClient(t)
	httpclienttest.New(client).PreventStrayRequests().Respond("publish.x.com/oembed*", httpclienttest.JSON(map[string]string{"author_name": "Tweet author", "html": "<blockquote><p>Imported &amp; preserved<br>Second line</p></blockquote>"}))
	created := mcpCall(t, client, "create-post", map[string]any{"title": "A tweet", "shared_tweet_url": "https://x.com/freekmurze/status/123", "text": "Commentary", "original_content": true, "send_automated_tweet": true}, false)["post"].(map[string]any)
	if created["type"] != "tweet" || created["original_content"] != false || created["send_automated_tweet"] != false || created["shared_tweet_text"] != "Imported & preserved\nSecond line" {
		t.Fatalf("wrong snapshot: %+v", created)
	}
	updated := mcpCall(t, client, "update-post", map[string]any{"id": created["id"], "text": nil}, false)["post"].(map[string]any)
	if updated["text"] != "" || updated["html"] != "" || updated["shared_tweet_author"] != "Tweet author" {
		t.Fatalf("commentary clearing: %+v", updated)
	}
	mcpCall(t, client, "update-post", map[string]any{"id": created["id"], "shared_tweet_url": nil}, true)
	updated = mcpCall(t, client, "update-post", map[string]any{"id": created["id"], "shared_tweet_url": nil, "text": "A regular post"}, false)["post"].(map[string]any)
	if updated["type"] != "link" || updated["text"] != "A regular post" {
		t.Fatalf("tweet conversion: %+v", updated)
	}
}
