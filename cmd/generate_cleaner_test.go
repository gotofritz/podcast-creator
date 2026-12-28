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
	"github.com/user/podcast-creator/internal/joplin"
)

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

// @openspec episode-generation#asked-for
func TestGenerateAssets_SaveArtifacts_WritesBodyFile(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true)

	dir := t.TempDir()
	rawBody := "# Article One\n\nOriginal body."

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: rawBody},
	}}
	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bodyFile := filepath.Join(dir, "article-one.body.md")
	data, err := os.ReadFile(bodyFile)
	if err != nil {
		t.Fatalf("body artifact not written: %v", err)
	}
	if string(data) != rawBody {
		t.Errorf("body artifact content = %q, want %q", string(data), rawBody)
	}
}

// @openspec episode-generation#not-asked-for
func TestGenerateAssets_NoSaveArtifacts_NoArtifactFiles(t *testing.T) {
	t.Cleanup(viper.Reset)
	// cleaner.save_artifacts not set — defaults to false.

	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nBody text."},
	}}
	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "article-one.body.md")); err == nil {
		t.Error("body artifact should not be written when save_artifacts is false")
	}
}

// @openspec episode-generation#run-fails
func TestGenerateAssets_SaveArtifacts_RolledBackOnFailure(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true)

	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nBody one."},
		{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nBody two."},
	}}
	// Fails on second synthesis — first note's files (including artifacts) must be removed.
	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &failAfterTTS{succeedCount: 1}, dir)
	if err == nil {
		t.Fatal("expected error from failing TTS, got nil")
	}

	if _, statErr := os.Stat(filepath.Join(dir, "article-one.body.md")); statErr == nil {
		t.Error("body artifact for first note should be rolled back on failure")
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

	generateCmd.SetContext(context.Background())
	t.Cleanup(func() { generateCmd.SetContext(context.TODO()) })

	if err := generateCmd.RunE(generateCmd, nil); err != nil {
		t.Fatalf("RunE returned error: %v", err)
	}
	if llmHit {
		t.Error("LLM server must not be contacted by generate")
	}
}
