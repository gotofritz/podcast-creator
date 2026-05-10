package fetcher_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/fetcher"
)

const minimalHTML = `<!DOCTYPE html>
<html>
<head><title>Test Article</title></head>
<body>
<nav>Nav link 1 | Nav link 2</nav>
<article>
<h1>Test Article</h1>
<p>This is the first paragraph of the article body. It has enough text to be considered real content by the extractor.</p>
<p>This is the second paragraph. It also contains useful information about the topic at hand.</p>
</article>
<footer>Footer content that should be removed.</footer>
</body>
</html>`

func TestHTTPFetcher_ExtractsArticleText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(minimalHTML))
	}))
	defer srv.Close()

	f := fetcher.New(fetcher.Config{TimeoutSecs: 5})
	text, err := f.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if text == "" {
		t.Fatal("Fetch returned empty string")
	}
	if !strings.Contains(text, "first paragraph") {
		t.Errorf("article body missing from output; got: %q", text)
	}
	if strings.Contains(text, "Nav link") {
		t.Errorf("navigation content should be stripped; got: %q", text)
	}
	if strings.Contains(text, "Footer content") {
		t.Errorf("footer content should be stripped; got: %q", text)
	}
}

func TestHTTPFetcher_ReturnsErrorOnHTTPFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	f := fetcher.New(fetcher.Config{TimeoutSecs: 5})
	_, err := f.Fetch(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected error for 404 response, got nil")
	}
}

func TestHTTPFetcher_ReturnsErrorOnTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(minimalHTML))
	}))
	defer srv.Close()

	f := fetcher.New(fetcher.Config{TimeoutSecs: 0, TimeoutMillisForTest: 50})
	_, err := f.Fetch(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
}

func TestHTTPFetcher_RespectsContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(minimalHTML))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	f := fetcher.New(fetcher.Config{TimeoutSecs: 5})
	_, err := f.Fetch(ctx, srv.URL)
	if err == nil {
		t.Fatal("expected error for cancelled context, got nil")
	}
}

func TestHTTPFetcher_SetsUserAgent(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(minimalHTML))
	}))
	defer srv.Close()

	f := fetcher.New(fetcher.Config{TimeoutSecs: 5, UserAgent: "test-agent/1.0"})
	_, _ = f.Fetch(context.Background(), srv.URL)
	if gotUA != "test-agent/1.0" {
		t.Errorf("User-Agent = %q, want %q", gotUA, "test-agent/1.0")
	}
}

func TestNoOpFetcher_ReturnsEmpty(t *testing.T) {
	f := fetcher.NoOpFetcher{}
	text, err := f.Fetch(context.Background(), "http://example.com")
	if err != nil {
		t.Fatalf("NoOpFetcher returned error: %v", err)
	}
	if text != "" {
		t.Errorf("NoOpFetcher should return empty string, got %q", text)
	}
}
