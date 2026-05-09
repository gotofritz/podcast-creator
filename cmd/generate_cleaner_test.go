package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/viper"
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

func TestGenerateAssets_CleanerIsInvokedPerNote(t *testing.T) {
	dir := t.TempDir()
	spy := &spyCleaner{}
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nBody text."},
		{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nBody text."},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, spy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if spy.calls != 2 {
		t.Errorf("cleaner called %d times, want 2 (once per note)", spy.calls)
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
