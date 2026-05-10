package cmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/user/podcast-creator/internal/fetcher"
	"github.com/user/podcast-creator/internal/joplin"
)

const articleHTML = `<!DOCTYPE html>
<html>
<head><title>Fetched Article</title></head>
<body>
<nav>Nav | Menu</nav>
<article>
<h1>Fetched Article</h1>
<p>This is the fetched article body with enough content to pass readability extraction and be useful for synthesis.</p>
<p>Second paragraph of the fetched article provides additional context about the topic.</p>
</article>
<footer>Footer noise.</footer>
</body>
</html>`

// fakeFetcher records which URLs were fetched and returns configured text.
type fakeFetcher struct {
	text    string
	err     error
	fetched []string
}

func (f *fakeFetcher) Fetch(_ context.Context, url string) (string, error) {
	f.fetched = append(f.fetched, url)
	return f.text, f.err
}

func TestGenerateCmd_UsesFetcherWhenSourceURLPresent(t *testing.T) {
	dir := t.TempDir()

	const fetchedBody = "Fetched article body content that is clean and ready for synthesis."
	ff := &fakeFetcher{text: fetchedBody}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "My Article", Body: "# My Article\n\nJoplin body.", SourceURL: "http://example.com/article"},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, ff); err != nil {
		t.Fatal(err)
	}

	if len(ff.fetched) != 1 || ff.fetched[0] != "http://example.com/article" {
		t.Errorf("fetcher called with wrong URLs: %v", ff.fetched)
	}
}

func TestGenerateCmd_FallsBackToJoplinBodyOnFetchError(t *testing.T) {
	dir := t.TempDir()

	ff := &fakeFetcher{err: context.DeadlineExceeded}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "My Article", Body: "# My Article\n\nJoplin body.", SourceURL: "http://example.com/article"},
	}}

	// Should succeed using Joplin body as fallback.
	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, ff); err != nil {
		t.Fatal(err)
	}

	mp3 := filepath.Join(dir, "my-article.mp3")
	if _, err := os.Stat(mp3); err != nil {
		t.Errorf("expected mp3 to be created on fallback: %v", err)
	}
}

func TestGenerateCmd_SkipsFetcherWhenNoSourceURL(t *testing.T) {
	dir := t.TempDir()

	ff := &fakeFetcher{text: "fetched content"}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "My Article", Body: "# My Article\n\nJoplin body."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, ff); err != nil {
		t.Fatal(err)
	}

	if len(ff.fetched) != 0 {
		t.Errorf("fetcher should not be called without SourceURL, got: %v", ff.fetched)
	}
}

func TestGenerateCmd_FetcherIntegration_RealHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(articleHTML))
	}))
	defer srv.Close()

	dir := t.TempDir()
	f := fetcher.New(fetcher.Config{TimeoutSecs: 5})

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Fetched Article", Body: "# Fetched Article\n\nJoplin noise.\n\nNav | Footer | Share.", SourceURL: srv.URL},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, f); err != nil {
		t.Fatal(err)
	}

	// Synthesised text should come from the fetched HTML, not the Joplin body.
	// We can't inspect what was sent to TTS directly, but the episode file should exist.
	mp3 := filepath.Join(dir, "fetched-article.mp3")
	if _, err := os.Stat(mp3); err != nil {
		t.Errorf("expected mp3: %v", err)
	}
	_ = strings.Contains // keep import happy
}
