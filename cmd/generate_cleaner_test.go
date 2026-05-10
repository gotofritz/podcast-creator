package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/fetcher"
	"github.com/user/podcast-creator/internal/joplin"
)

// passThroughCleaner satisfies markdown.Cleaner and returns input unchanged.
// Used in existing tests that don't care about cleaning behaviour.
type passThroughCleaner struct{}

func (passThroughCleaner) Clean(_ context.Context, md string) (string, error) {
	return md, nil
}

// spyCleaner records how many times Clean was called.
type spyCleaner struct{ calls int }

func (s *spyCleaner) Clean(_ context.Context, md string) (string, error) {
	s.calls++
	return md, nil
}

// prefixCleaner prepends a fixed string so tests can distinguish raw from cleaned.
type prefixCleaner struct{ prefix string }

func (p prefixCleaner) Clean(_ context.Context, md string) (string, error) {
	return p.prefix + md, nil
}

func TestGenerateCmd_NoCleanFlagRegistered(t *testing.T) {
	if f := generateCmd.Flags().Lookup("noclean"); f == nil {
		t.Error("--noclean flag not registered on generate command")
	}
}

func TestAllCmd_NoCleanFlagRegistered(t *testing.T) {
	if f := allCmd.Flags().Lookup("noclean"); f == nil {
		t.Error("--noclean flag not registered on all command")
	}
}

func TestGenerateCmd_SaveArtifactsFlagRegistered(t *testing.T) {
	if f := generateCmd.Flags().Lookup("save-artifacts"); f == nil {
		t.Error("--save-artifacts flag not registered on generate command")
	}
}

func TestAllCmd_SaveArtifactsFlagRegistered(t *testing.T) {
	if f := allCmd.Flags().Lookup("save-artifacts"); f == nil {
		t.Error("--save-artifacts flag not registered on all command")
	}
}

func TestGenerateAssets_CleanerIsInvokedPerNote(t *testing.T) {
	dir := t.TempDir()
	spy := &spyCleaner{}
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nBody text."},
		{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nBody text."},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, spy, fetcher.NoOpFetcher{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if spy.calls != 2 {
		t.Errorf("cleaner called %d times, want 2 (once per note)", spy.calls)
	}
}

func TestGenerateAssets_SaveArtifacts_WritesRawAndCleanedFiles(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true)

	dir := t.TempDir()
	rawBody := "# Article One\n\nOriginal body."
	c := prefixCleaner{prefix: "CLEANED: "}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: rawBody},
	}}
	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, c, fetcher.NoOpFetcher{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	rawFile := filepath.Join(dir, "article-one.raw.md")
	cleanedFile := filepath.Join(dir, "article-one.cleaned.md")

	rawData, err := os.ReadFile(rawFile)
	if err != nil {
		t.Fatalf("raw artifact not written: %v", err)
	}
	if string(rawData) != rawBody {
		t.Errorf("raw artifact content = %q, want %q", string(rawData), rawBody)
	}

	cleanedData, err := os.ReadFile(cleanedFile)
	if err != nil {
		t.Fatalf("cleaned artifact not written: %v", err)
	}
	want := "CLEANED: " + rawBody
	if string(cleanedData) != want {
		t.Errorf("cleaned artifact content = %q, want %q", string(cleanedData), want)
	}
}

func TestGenerateAssets_NoSaveArtifacts_NoArtifactFiles(t *testing.T) {
	t.Cleanup(viper.Reset)
	// cleaner.save_artifacts not set — defaults to false.

	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nBody text."},
	}}
	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "article-one.raw.md")); err == nil {
		t.Error("raw artifact should not be written when save_artifacts is false")
	}
	if _, err := os.Stat(filepath.Join(dir, "article-one.cleaned.md")); err == nil {
		t.Error("cleaned artifact should not be written when save_artifacts is false")
	}
}

func TestGenerateAssets_SaveArtifacts_RolledBackOnFailure(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true)

	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nBody one."},
		{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nBody two."},
	}}
	// Fails on second synthesis — first note's files (including artifacts) must be removed.
	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &failAfterTTS{succeedCount: 1}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error from failing TTS, got nil")
	}

	if _, statErr := os.Stat(filepath.Join(dir, "article-one.raw.md")); statErr == nil {
		t.Error("raw artifact for first note should be rolled back on failure")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "article-one.cleaned.md")); statErr == nil {
		t.Error("cleaned artifact for first note should be rolled back on failure")
	}
}

func TestGenerateCmd_NoClean_LLMNotCalled(t *testing.T) {
	var llmHit bool
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer llmSrv.Close()

	// Joplin returns no queued notes — generate loop runs but synthesises nothing.
	joplinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
	}))
	defer joplinSrv.Close()

	t.Cleanup(viper.Reset)
	viper.Set("tts.url", "http://localhost:8000")
	viper.Set("joplin.api_url", joplinSrv.URL)
	viper.Set("joplin.api_token", "test-token")
	viper.Set("joplin.tag_queued", "podcast:queued")
	viper.Set("joplin.tag_published", "podcast:published")
	viper.Set("output.dir", t.TempDir())
	viper.Set("cleaner.endpoint", llmSrv.URL)

	if err := generateCmd.Flags().Set("noclean", "true"); err != nil {
		t.Fatalf("set noclean flag: %v", err)
	}
	t.Cleanup(func() {
		_ = generateCmd.Flags().Set("noclean", "false")
	})

	generateCmd.SetContext(context.Background())
	t.Cleanup(func() { generateCmd.SetContext(context.TODO()) })

	if err := generateCmd.RunE(generateCmd, nil); err != nil {
		t.Fatalf("RunE returned error: %v", err)
	}
	if llmHit {
		t.Error("LLM server must not be contacted when --noclean is set")
	}
}
