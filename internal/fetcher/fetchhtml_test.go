package fetcher_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/user/podcast-creator/internal/fetcher"
)

// HTMLFetcher is the interface for fetching raw HTML (no Readability).
// The concrete type satisfies this when the FetchHTML method is added.
type HTMLFetcher interface {
	FetchHTML(ctx context.Context, rawURL string) (string, error)
}

func TestFetchHTML_ReturnsRawHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(minimalHTML))
	}))
	defer srv.Close()

	f, ok := fetcher.New(fetcher.Config{TimeoutSecs: 5}).(HTMLFetcher)
	if !ok {
		t.Skip("FetchHTML not yet implemented on HTTPFetcher")
	}
	html, err := f.FetchHTML(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("FetchHTML returned error: %v", err)
	}
	if html == "" {
		t.Fatal("FetchHTML returned empty string")
	}
	// Raw HTML should contain nav and footer (not stripped by Readability).
	if !strings.Contains(html, "Nav link") {
		t.Error("raw HTML should retain nav content")
	}
	if !strings.Contains(html, "Footer content") {
		t.Error("raw HTML should retain footer content")
	}
	if !strings.Contains(html, "<article>") {
		t.Error("raw HTML should contain article tag")
	}
}

// @openspec article-cleaning#not-a-success
func TestFetchHTML_ReturnsErrorOnHTTPFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	f, ok := fetcher.New(fetcher.Config{TimeoutSecs: 5}).(HTMLFetcher)
	if !ok {
		t.Skip("FetchHTML not yet implemented")
	}
	_, err := f.FetchHTML(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected error for 500 response, got nil")
	}
}

// @openspec article-cleaning#not-a-success
func TestFetchHTML_RespectsContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(minimalHTML))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	f, ok := fetcher.New(fetcher.Config{TimeoutSecs: 5}).(HTMLFetcher)
	if !ok {
		t.Skip("FetchHTML not yet implemented")
	}
	_, err := f.FetchHTML(ctx, srv.URL)
	if err == nil {
		t.Fatal("expected error for cancelled context, got nil")
	}
}
