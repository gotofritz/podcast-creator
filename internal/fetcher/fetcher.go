package fetcher

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	readability "codeberg.org/readeck/go-readability/v2"
)

// Fetcher fetches article content from a URL.
type Fetcher interface {
	// Fetch extracts article plain text via Readability.
	Fetch(ctx context.Context, rawURL string) (string, error)
	// FetchHTML returns the raw HTML body without Readability extraction.
	FetchHTML(ctx context.Context, rawURL string) (string, error)
}

// Config holds parameters for HTTPFetcher.
type Config struct {
	TimeoutSecs          int    // 0 = 30
	UserAgent            string // "" = "podcast-creator/1.0"
	TimeoutMillisForTest int    // non-zero overrides TimeoutSecs for tests only
}

// HTTPFetcher fetches a URL and extracts article body via Readability.
type HTTPFetcher struct {
	cfg    Config
	client *http.Client
}

// New returns an HTTPFetcher configured with cfg.
func New(cfg Config) Fetcher {
	var timeout time.Duration
	if cfg.TimeoutMillisForTest > 0 {
		timeout = time.Duration(cfg.TimeoutMillisForTest) * time.Millisecond
	} else {
		secs := cfg.TimeoutSecs
		if secs == 0 {
			secs = 30
		}
		timeout = time.Duration(secs) * time.Second
	}
	return &HTTPFetcher{
		cfg:    cfg,
		client: &http.Client{Timeout: timeout},
	}
}

// FetchHTML fetches rawURL and returns the raw HTML body without any
// Readability extraction. Unlike Fetch, the full HTML is returned as-is.
func (f *HTTPFetcher) FetchHTML(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	ua := f.cfg.UserAgent
	if ua == "" {
		ua = "podcast-creator/1.0"
	}
	req.Header.Set("User-Agent", ua)

	resp, err := f.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch %s: HTTP %d", rawURL, resp.StatusCode)
	}

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		return "", fmt.Errorf("read body %s: %w", rawURL, err)
	}
	return buf.String(), nil
}

func (f *HTTPFetcher) Fetch(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	ua := f.cfg.UserAgent
	if ua == "" {
		ua = "podcast-creator/1.0"
	}
	req.Header.Set("User-Agent", ua)

	resp, err := f.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch %s: HTTP %d", rawURL, resp.StatusCode)
	}

	parsedURL, _ := url.Parse(rawURL)
	article, err := readability.FromReader(resp.Body, parsedURL)
	if err != nil {
		return "", fmt.Errorf("extract article from %s: %w", rawURL, err)
	}

	var buf bytes.Buffer
	if err := article.RenderText(&buf); err != nil {
		return "", fmt.Errorf("render text from %s: %w", rawURL, err)
	}
	text := strings.TrimSpace(buf.String())
	if text == "" {
		return "", fmt.Errorf("no article content extracted from %s", rawURL)
	}
	return text, nil
}

// NoOpFetcher always returns empty string. Used when fetching is disabled.
type NoOpFetcher struct{}

func (NoOpFetcher) Fetch(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (NoOpFetcher) FetchHTML(_ context.Context, _ string) (string, error) {
	return "", nil
}
