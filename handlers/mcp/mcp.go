package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spatie/freek-dev-go/services"
	laravel "go.laravel.com"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

//go:embed tools.json
var catalog []byte

//go:embed instructions.txt
var instructions string

type arguments map[string]any

func (a arguments) text(key string) string { value, _ := a[key].(string); return value }
func (a arguments) has(key string) bool    { _, exists := a[key]; return exists }
func (a arguments) number(key string, fallback int64) int64 {
	if value, exists := a[key]; exists {
		return int64(value.(float64))
	}
	return fallback
}

func Handler() http.Handler {
	server := sdk.NewServer(&sdk.Implementation{Name: "freek.dev posts", Version: "1.0.0"}, &sdk.ServerOptions{
		Instructions: strings.TrimSpace(instructions),
		Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}, Resources: &sdk.ResourceCapabilities{}, Prompts: &sdk.PromptCapabilities{}},
	})
	var tools []sdk.Tool
	if err := json.Unmarshal(catalog, &tools); err != nil {
		panic(err)
	}
	for _, tool := range tools {
		sdk.AddTool(server, &tool, func(ctx context.Context, request *sdk.CallToolRequest, input arguments) (*sdk.CallToolResult, any, error) {
			for _, field := range []string{"id", "feed_id", "page"} {
				if value, numeric := input[field].(float64); numeric && value > 90071992547409 {
					return nil, nil, invalid(field, "The number exceeds the supported range.")
				}
			}
			if services.From(ctx).ReadOnly && !tool.Annotations.ReadOnlyHint {
				return nil, nil, fmt.Errorf("This preview is read-only. No production data was changed.")
			}
			output, err := call(ctx, tool.Name, input)
			if err == nil {
				return nil, output, nil
			}
			var invalid *web.InputError
			if errors.As(err, &invalid) {
				return nil, nil, invalid
			}
			laravel.Report(ctx, err)
			return nil, nil, fmt.Errorf("An internal server error occurred.")
		})
	}
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 4 << 20, PropagateRequestCancellation: true,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(privateResponse{w}, r)
	})
}

type privateResponse struct{ http.ResponseWriter }

func (w privateResponse) WriteHeader(status int) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.ResponseWriter.WriteHeader(status)
}

func (w privateResponse) Write(data []byte) (int, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	return w.ResponseWriter.Write(data)
}

func (w privateResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func call(ctx context.Context, name string, input arguments) (any, error) {
	switch name {
	case "list-posts":
		return listPosts(ctx, input)
	case "get-post":
		post, err := findPost(ctx, input.number("id", 0))
		if err != nil {
			return nil, err
		}
		resource, err := postResource(ctx, post)
		return map[string]any{"post": resource}, err
	case "create-post":
		return savePost(ctx, input, 0)
	case "update-post":
		return savePost(ctx, input, input.number("id", 0))
	case "delete-post":
		return deletePost(ctx, input)
	case "list-monitored-feeds":
		return listFeeds(ctx, input)
	case "save-monitored-feed":
		return saveFeed(ctx, input)
	case "list-seen-feed-items":
		return listItems(ctx, input)
	case "record-feed-check":
		return recordCheck(ctx, input)
	}
	return nil, invalid("tool", "Unknown tool.")
}

func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}
