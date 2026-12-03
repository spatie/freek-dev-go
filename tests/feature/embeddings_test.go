package feature_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spatie/freek-dev-go/services"
	"github.com/spatie/freek-dev-go/tests"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
)

func TestEmbeddingCommandsRespectGatesSelectionAndUnicodeInput(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	for _, row := range []db.Values{
		{"id": 1, "title": "Résumé", "slug": "one", "text": `<b title="a > b">élan</b><!--hidden--> &amp; ` + strings.Repeat("界", 32000), "published": true},
		{"id": 2, "title": "Existing", "slug": "two", "published": true, "embedding": "[1,0]"},
		{"id": 3, "title": "Draft", "slug": "three"},
		{"id": 4, "title": "Archived", "slug": "four", "published": true, "archived": true},
	} {
		if err := db.Table("posts").Insert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	http := httpclienttest.New(client).PreventStrayRequests()
	client.Command("app:generate-embeddings").AssertFailed()
	client.Command("app:compute-related-posts").AssertFailed()
	client.Command("app:generate-embeddings --dry-run").AssertSuccessful().AssertErrorOutputContains("Selected 1 posts")
	client.Command("app:generate-embeddings --dry-run --force --limit=1").AssertSuccessful().AssertErrorOutputContains("Selected 1 posts")
	http.AssertNothingSent()
	settings := services.From(ctx)
	settings.Embeddings, settings.OpenAIKey = true, "fake-openai-key"
	vector := make([]float64, 1536)
	vector[0], vector[1535] = 0.25, -0.75
	invalidOutput := false
	http.Respond("api.openai.com/v1/embeddings", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		if invalidOutput {
			return httpclienttest.JSON(map[string]any{"data": []map[string]any{{"embedding": []float64{9, 1}}}})
		}
		payload := req.Data()
		input := payload["input"].([]any)[0].(string)
		if utf8.RuneCountInString(input) != 32000 || !strings.HasPrefix(input, "Résumé\n\nélan &amp; 界") || strings.Contains(input, "hidden") || payload["dimensions"] != float64(1536) || payload["model"] != "text-embedding-3-small" {
			t.Errorf("invalid embedding input or model: prefix %q, dimensions %v", input[:40], payload["dimensions"])
		}
		return httpclienttest.JSON(map[string]any{"data": []map[string]any{{"embedding": vector}}})
	}))
	client.Command("app:generate-embeddings --limit=1").AssertSuccessful().AssertErrorOutputContains("Generated embeddings for 1 posts")
	stored, err := db.Table("posts").Where("id", "=", 1).Value[db.JSON[[]float64]](ctx, "embedding")
	if err != nil || len(stored.V) != 1536 || stored.V[1535] != -0.75 {
		t.Fatalf("embedding was not persisted: %v", err)
	}
	client.AssertDatabaseHas("posts", db.Values{"id": 2, "embedding": "[1,0]"})
	client.AssertDatabaseHas("posts", db.Values{"id": 3, "embedding": nil})
	client.AssertDatabaseHas("posts", db.Values{"id": 4, "embedding": nil})
	invalidOutput = true
	client.Command("app:generate-embeddings --force --limit=1").AssertFailed()
	again, err := db.Table("posts").Where("id", "=", 1).Value[db.JSON[[]float64]](ctx, "embedding")
	if err != nil || len(again.V) != 1536 || again.V[0] != 0.25 {
		t.Fatal("invalid provider output replaced an existing embedding")
	}
	settings.ReadOnly = true
	client.Command("app:generate-embeddings --force").AssertFailed()
}

func TestRelatedPostsUseCosineSimilarityAndRejectMixedDimensionsBeforeWriting(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	for i, vector := range []string{"[3,4]", "[6,8]", "[0,5]", "[2,0]", "[0,0]", "[-3,-4]", "[]", "[-4,3]", "[3,4]", "[3,4]"} {
		if err := db.Table("posts").Insert(ctx, db.Values{"id": i + 1, "title": "Candidate", "slug": "candidate", "embedding": vector, "published": i != 8, "archived": i == 9, "related_post_ids": "[999]", "publish_date": "2026-12-01 12:00:00"}); err != nil {
			t.Fatal(err)
		}
	}
	services.From(ctx).RelatedPosts = true
	client.Command("app:compute-related-posts").AssertSuccessful().AssertErrorOutputContains("Updated related posts for 8 posts")
	client.AssertDatabaseHas("posts", db.Values{"id": 1, "related_post_ids": "[2,3,4,8,5]"})
	client.AssertDatabaseHas("posts", db.Values{"id": 7, "related_post_ids": "[]"})
	client.AssertDatabaseHas("posts", db.Values{"id": 9, "related_post_ids": "[999]"})
	client.AssertDatabaseHas("posts", db.Values{"id": 10, "related_post_ids": "[999]"})
	if _, err := db.Table("posts").Where("id", "=", 8).Update(ctx, db.Values{"embedding": "[1,2,3]"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("posts").Update(ctx, db.Values{"related_post_ids": "[777]"}); err != nil {
		t.Fatal(err)
	}
	client.Command("app:compute-related-posts").AssertFailed()
	unchanged, err := db.Table("posts").Where("related_post_ids", "=", "[777]").Count(ctx)
	if err != nil || unchanged != 10 {
		t.Fatalf("validation failure partially updated related posts: %d rows unchanged, %v", unchanged, err)
	}
	httpclienttest.New(client).PreventStrayRequests().AssertNothingSent()
}
