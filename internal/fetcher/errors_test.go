package fetcher_test

import (
	"context"
	"testing"

	"github.com/user/podcast-creator/internal/fetcher"
)

func TestHTTPFetcher_InvalidURL(t *testing.T) {
	f := fetcher.New(fetcher.Config{TimeoutSecs: 1})
	if _, err := f.Fetch(context.Background(), "://no-scheme"); err == nil {
		t.Error("Fetch: expected an error, got nil")
	}
	html, ok := f.(HTMLFetcher)
	if !ok {
		t.Fatal("HTTPFetcher must implement FetchHTML")
	}
	if _, err := html.FetchHTML(context.Background(), "://no-scheme"); err == nil {
		t.Error("FetchHTML: expected an error, got nil")
	}
}
