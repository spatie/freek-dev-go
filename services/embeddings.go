package services

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"time"

	"github.com/spatie/freek-dev-go/models"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
)

type EmbeddingOptions struct {
	Force  bool
	DryRun bool
	Limit  int
}

func GenerateEmbeddings(ctx context.Context, options EmbeddingOptions) (int, error) {
	if options.Limit < 0 {
		return 0, fmt.Errorf("embedding limit cannot be negative")
	}
	if !options.DryRun && (!From(ctx).Embeddings || From(ctx).ReadOnly || From(ctx).OpenAIKey == "") {
		return 0, fmt.Errorf("embedding generation is disabled, requires writable access and an OpenAI key")
	}
	query := db.Table("posts").Select("id", "title", "text").Where("published", "=", true).Where("archived", "=", false)
	if !options.Force {
		query = query.WhereNull("embedding")
	}
	count := 0
	for posts, err := range query.ChunkByID[models.Post](ctx, 100, "id") {
		if err != nil {
			return count, err
		}
		for _, post := range posts {
			if options.Limit > 0 && count >= options.Limit {
				return count, nil
			}
			if !options.DryRun {
				vector, err := generateEmbedding(ctx, post)
				if err != nil {
					return count, err
				}
				if _, err := db.Table("posts").Where("id", "=", post.ID).Update(ctx, db.Values{"embedding": db.NewJSON(vector)}); err != nil {
					return count, err
				}
			}
			count++
		}
	}
	return count, nil
}

var embeddingTags = regexp.MustCompile(`(?s)<!--.*?-->|<(?:"[^"]*"|'[^']*'|[^'">])*>`)

func generateEmbedding(ctx context.Context, post models.Post) ([]float64, error) {
	input := []rune(post.Title + "\n\n" + embeddingTags.ReplaceAllString(Value(post.Text), ""))
	input = input[:min(len(input), 32000)]
	output, err := httpclient.Token(From(ctx).OpenAIKey).Retry(0).Timeout(time.Minute).TotalTimeout(time.Minute).
		JSON(map[string]any{"model": "text-embedding-3-small", "dimensions": 1536, "encoding_format": "float", "input": []string{string(input)}}).
		PostJSON[struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}](ctx, "https://api.openai.com/v1/embeddings")
	if err != nil {
		return nil, err
	}
	if len(output.Data) != 1 || len(output.Data[0].Embedding) != 1536 {
		return nil, fmt.Errorf("OpenAI returned no unique 1536-dimensional embedding")
	}
	for _, value := range output.Data[0].Embedding {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, fmt.Errorf("OpenAI returned an invalid embedding")
		}
	}
	return output.Data[0].Embedding, nil
}

func ComputeRelatedPosts(ctx context.Context) (int, error) {
	if !From(ctx).RelatedPosts || From(ctx).ReadOnly {
		return 0, fmt.Errorf("related-post computation is disabled or the preview is read-only")
	}
	posts, err := models.Published().Select("id", "embedding").WhereNotNull("embedding").Get[models.Post](ctx)
	if err != nil {
		return 0, err
	}
	dimensions := 0
	for _, post := range posts {
		vector := post.Embedding.V
		if len(vector) == 0 {
			continue
		}
		if dimensions == 0 {
			dimensions = len(vector)
		}
		if len(vector) != dimensions {
			return 0, fmt.Errorf("post %d has incompatible embedding dimensions", post.ID)
		}
		magnitude := 0.0
		for _, value := range vector {
			magnitude = math.Hypot(magnitude, value)
		}
		if math.IsNaN(magnitude) || math.IsInf(magnitude, 0) {
			return 0, fmt.Errorf("post %d has an invalid embedding", post.ID)
		}
		if magnitude > 0 {
			for i := range vector {
				vector[i] /= magnitude
			}
		}
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		for _, post := range posts {
			type candidate struct {
				ID    int64
				Score float64
			}
			candidates := []candidate{}
			for _, other := range posts {
				if other.ID == post.ID || len(post.Embedding.V) == 0 || len(other.Embedding.V) == 0 {
					continue
				}
				score := 0.0
				for i, value := range post.Embedding.V {
					score += value * other.Embedding.V[i]
				}
				candidates = append(candidates, candidate{other.ID, score})
			}
			sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Score > candidates[j].Score })
			ids := make([]int64, min(len(candidates), 5))
			for i := range ids {
				ids[i] = candidates[i].ID
			}
			if _, err := db.Table("posts").Where("id", "=", post.ID).Update(ctx, db.Values{"related_post_ids": db.NewJSON(ids)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if len(posts) > 0 {
		if err := Invalidate(ctx); err != nil {
			return len(posts), err
		}
	}
	return len(posts), nil
}
