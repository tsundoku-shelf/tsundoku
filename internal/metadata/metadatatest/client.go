package metadatatest

import (
	"context"
	"net/http"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Client returns a client for provider tests: no rate limit, no cache, no real sleeping between
// retries. Point the provider's base URL at an httptest server.
func Client(provider string) *metadata.Client {
	return &metadata.Client{
		Provider: provider, HTTP: http.DefaultClient, MaxRetries: 1,
		Sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
}
