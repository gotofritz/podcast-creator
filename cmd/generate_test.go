package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/episode"
	"github.com/user/podcast-creator/internal/feed"
	"github.com/user/podcast-creator/internal/fetcher"
	"github.com/user/podcast-creator/internal/joplin"
)

// fakeClient implements joplin.Client for tests in the cmd package.
// queuedNotes are returned by ListQueuedNotes (used by generate).
// notes are returned by SearchNotes (used by select, browsing candidates).
type fakeClient struct {
	queuedNotes     []joplin.Note
	notes           []joplin.Note
	taggedQueued    map[string]bool
	taggedPublished map[string]bool
	addTagErr       error // if non-nil, AddTag returns this error after addTagFailAfter successes
	addTagFailAfter int   // succeed this many calls then fail; 0 means fail immediately
	addTagCallCount int
}

func (f *fakeClient) ListQueuedNotes(_ context.Context) ([]joplin.Note, error) {
	return f.queuedNotes, nil
}

func (f *fakeClient) SearchNotes(_ context.Context, _ int) ([]joplin.Note, error) {
	return f.notes, nil
}

func (f *fakeClient) GetNoteBody(_ context.Context, noteID string) (string, error) {
	for _, n := range append(f.queuedNotes, f.notes...) {
		if n.ID == noteID {
			return n.Body, nil
		}
	}
	return "", nil
}

func (f *fakeClient) AddTag(_ context.Context, noteID, tagName string) error {
	if f.addTagErr != nil {
		if f.addTagCallCount >= f.addTagFailAfter {
			return f.addTagErr
		}
		f.addTagCallCount++
	}
	switch tagName {
	case "podcast:queued":
		if f.taggedQueued == nil {
			f.taggedQueued = make(map[string]bool)
		}
		f.taggedQueued[noteID] = true
	default:
		if f.taggedPublished == nil {
			f.taggedPublished = make(map[string]bool)
		}
		f.taggedPublished[noteID] = true
	}
	return nil
}

// fakeTTS implements tts.Provider for tests.
type fakeTTS struct{}

func (f *fakeTTS) Synthesise(_ context.Context, _ string, outPath string) (int, error) {
	if err := os.WriteFile(outPath, []byte("fake audio"), 0644); err != nil {
		return 0, err
	}
	return 42, nil
}

// failAfterTTS succeeds for the first succeedCount calls, then returns an error.
type failAfterTTS struct {
	succeedCount int
	calls        int
}

func (f *failAfterTTS) Synthesise(_ context.Context, _ string, outPath string) (int, error) {
	f.calls++
	if f.calls > f.succeedCount {
		return 0, fmt.Errorf("simulated synthesis failure on call %d", f.calls)
	}
	if err := os.WriteFile(outPath, []byte("fake audio"), 0644); err != nil {
		return 0, err
	}
	return 42, nil
}

func TestGenerateCmd_WritesMeta(t *testing.T) {
	dir := t.TempDir()

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nGreat article."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{}); err != nil {
		t.Fatal(err)
	}

	metas, _ := feed.ScanMetas(dir)
	if len(metas) != 1 {
		t.Fatalf("expected 1 meta, got %d", len(metas))
	}
	if metas[0].Title != "Rust Wins" {
		t.Errorf("title: %q", metas[0].Title)
	}
	if metas[0].DurationSeconds != 42 {
		t.Errorf("duration: got %d, want 42", metas[0].DurationSeconds)
	}
}

func TestGenerateCmd_OnlyProcessesQueuedNotes(t *testing.T) {
	// n1 is queued; n2 is browsable but not queued.
	// runGenerate must produce exactly one meta (for n1), never for n2.
	dir := t.TempDir()

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Queued Article", Body: "# Queued Article\n\nQueued content."},
		},
		notes: []joplin.Note{
			{ID: "n2", Title: "Unqueued Article", Body: "# Unqueued Article\n\nUnqueued content."},
		},
	}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{}); err != nil {
		t.Fatal(err)
	}

	metas, _ := feed.ScanMetas(dir)
	if len(metas) != 1 {
		t.Fatalf("expected 1 meta (queued only), got %d", len(metas))
	}
	if metas[0].Title != "Queued Article" {
		t.Errorf("wrong note processed: %q", metas[0].Title)
	}
}

func TestGenerateCmd_TagsNoteAsPublished(t *testing.T) {
	dir := t.TempDir()

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Test Article", Body: "# Test Article\n\nBody text."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{}); err != nil {
		t.Fatal(err)
	}

	if len(fakeJoplin.taggedPublished) == 0 || !fakeJoplin.taggedPublished["n1"] {
		t.Error("note n1 was not tagged as published")
	}
}

func TestGenerateCmd_ProcessesAllQueuedNotes(t *testing.T) {
	// Regression test: runGenerate must process every queued note, not just
	// the first N. 12 notes exceeds any plausible hidden page-size cap.
	const total = 12
	dir := t.TempDir()

	notes := make([]joplin.Note, total)
	for i := range notes {
		id := fmt.Sprintf("note-%02d", i)
		title := fmt.Sprintf("Article %02d", i)
		notes[i] = joplin.Note{
			ID:    id,
			Title: title,
			Body:  "# " + title + "\n\nContent for " + title + ".",
		}
	}

	if err := runGenerate(context.Background(), &fakeClient{queuedNotes: notes}, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{}); err != nil {
		t.Fatal(err)
	}

	metas, err := feed.ScanMetas(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != total {
		t.Errorf("expected %d metas (all queued notes), got %d", total, len(metas))
	}
}

func TestGenerateCmd_FailsIfMP3AlreadyExists(t *testing.T) {
	dir := t.TempDir()
	// Pre-create the output file that would be generated for "Rust Wins".
	if err := os.WriteFile(filepath.Join(dir, "rust-wins.mp3"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
	}}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error when slug.mp3 already exists, got nil")
	}
	if !strings.Contains(err.Error(), "rust-wins.mp3") {
		t.Errorf("error should mention the conflicting file path, got: %v", err)
	}
}

func TestGenerateCmd_FailsIfMetaAlreadyExists(t *testing.T) {
	dir := t.TempDir()
	// Pre-create the sidecar that would be written for "Rust Wins".
	if err := os.WriteFile(filepath.Join(dir, "rust-wins.meta.yaml"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
	}}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error when slug.meta.yaml already exists, got nil")
	}
	if !strings.Contains(err.Error(), "rust-wins.meta.yaml") {
		t.Errorf("error should mention the conflicting file path, got: %v", err)
	}
}

func TestGenerateCmd_DuplicateSlugFails(t *testing.T) {
	dir := t.TempDir()
	// Two notes with identical titles produce the same slug.
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nFirst."},
		{ID: "n2", Title: "Rust Wins", Body: "# Rust Wins\n\nSecond."},
	}}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error for duplicate slug, got nil")
	}
}

func TestGenerateCmd_DuplicateSlugLeavesNoFiles(t *testing.T) {
	// Duplicate slugs must be caught before any synthesis starts so that no
	// partial output files are left behind. A stale file would block every
	// subsequent retry.
	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nFirst."},
		{ID: "n2", Title: "Rust Wins", Body: "# Rust Wins\n\nSecond."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{}); err == nil {
		t.Fatal("expected error for duplicate slug, got nil")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Errorf("expected no output files after duplicate-slug failure, found: %v", names)
	}
}

func TestGenerateCmd_ViperKeyNames(t *testing.T) {
	// Verifies the cobra command reads joplin.api_url and joplin.api_token
	// (matching config.yaml), not joplin.url / joplin.token.
	// If the wrong keys are used the server is never contacted and RunE
	// returns an error for the empty URL.
	var serverHit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverHit = true
		json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
	}))
	defer srv.Close()

	viper.Set("tts.url", "http://localhost:8000") // required by newTTSProvider
	viper.Set("joplin.api_url", srv.URL)
	viper.Set("joplin.api_token", "test-token")
	viper.Set("joplin.tag_queued", "podcast:queued")
	viper.Set("joplin.tag_published", "podcast:published")
	viper.Set("output.dir", t.TempDir())
	t.Cleanup(viper.Reset)

	generateCmd.SetContext(context.Background())
	t.Cleanup(func() { generateCmd.SetContext(context.TODO()) })

	if err := generateCmd.RunE(generateCmd, nil); err != nil {
		t.Fatalf("RunE returned error (wrong viper keys?): %v", err)
	}
	if !serverHit {
		t.Error("generate command did not contact the server at joplin.api_url; wrong viper key names")
	}
}

func TestGenerateCmd_IsRegisteredWithRoot(t *testing.T) {
	for _, c := range rootCmd.Commands() {
		if c.Use == "generate" {
			return
		}
	}
	t.Error("generateCmd is not registered with rootCmd")
}

func TestGenerateCmd_LegacyTTSConfigReturnsHelpfulError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("joplin.api_token", "tok")
	viper.Set("joplin.api_url", "http://localhost:41184")
	viper.Set("joplin.tag_queued", "podcast:queued")
	viper.Set("joplin.tag_published", "podcast:published")
	viper.Set("output.dir", t.TempDir())
	viper.Set("tts.url", "")      // no url — legacy config
	viper.Set("tts.voice", "Ava") // old shape

	generateCmd.SetContext(context.Background())
	t.Cleanup(func() { generateCmd.SetContext(context.TODO()) })

	err := generateCmd.RunE(generateCmd, nil)
	if err == nil {
		t.Fatal("expected error for legacy tts config, got nil")
	}
	if !strings.Contains(err.Error(), "tts.url") {
		t.Errorf("error should mention tts.url, got: %v", err)
	}
}

func TestGenerateCmd_RollsBackOnLaterNoteFailure(t *testing.T) {
	// n1 synthesis succeeds; n2 synthesis fails. n1's files must be rolled
	// back so the next run can process the batch without hitting stale files.
	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nContent."},
		{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nContent."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &failAfterTTS{succeedCount: 1}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{}); err == nil {
		t.Fatal("expected error from synthesis failure, got nil")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Errorf("expected no output files after mid-batch failure (rollback), found: %v", names)
	}

	// Retry with only n1 must succeed cleanly — no stale files to block it.
	fakeJoplin.queuedNotes = fakeJoplin.queuedNotes[:1]
	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{}); err != nil {
		t.Errorf("expected successful retry after rollback, got: %v", err)
	}
}

func TestGenerateCmd_EmptyTokenReturnsHelpfulError(t *testing.T) {
	// Simulate the 403 Joplin returns when the token is missing.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":"Missing token parameter"}`)) //nolint:errcheck
	}))
	defer srv.Close()

	t.Cleanup(viper.Reset)
	viper.Set("tts.url", "http://localhost:8000") // required by newTTSProvider
	viper.Set("joplin.api_url", srv.URL)
	viper.Set("joplin.api_token", "") // intentionally empty
	viper.Set("joplin.tag_queued", "podcast:queued")
	viper.Set("joplin.tag_published", "podcast:published")
	viper.Set("output.dir", t.TempDir())

	generateCmd.SetContext(context.Background())
	t.Cleanup(func() { generateCmd.SetContext(context.TODO()) })

	err := generateCmd.RunE(generateCmd, nil)
	if err == nil {
		t.Fatal("expected error for empty token, got nil")
	}
	if !strings.Contains(err.Error(), "JOPLIN_API_TOKEN") {
		t.Errorf("error should mention JOPLIN_API_TOKEN, got: %v", err)
	}
}

// TestGenerateCmd_PreservesCurrentNoteFilesWhenAddTagFails verifies that when
// AddTag returns an error for note i, the files for note i are preserved rather
// than deleted. AddTag is an HTTP POST: the server may apply the tag and then
// the response may fail to arrive (network drop, timeout). In that case the
// note leaves the queue, and deleting its local files would permanently lose
// the episode. The alreadySynthesised path handles retries when files exist.
func TestGenerateCmd_PreservesCurrentNoteFilesWhenAddTagFails(t *testing.T) {
	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
		},
		addTagErr:       errors.New("simulated tag failure"),
		addTagFailAfter: 0, // fail immediately — server may still have applied the tag
	}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error from AddTag failure, got nil")
	}

	for _, name := range []string{"rust-wins.mp3", "rust-wins.meta.yaml"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); statErr != nil {
			t.Errorf("file %s must be preserved when AddTag fails (server may have applied the tag): %v", name, statErr)
		}
	}
}

// TestGenerateCmd_PreservesTaggedFilesOnPartialAddTagFailure verifies that when
// AddTag succeeds for note N and fails for note N+1, both notes' files are
// preserved. Note N is definitively tagged; note N+1 may also have been tagged
// on the server (AddTag is a POST that can succeed server-side before the
// response fails). The alreadySynthesised path handles the retry for note N+1.
func TestGenerateCmd_PreservesTaggedFilesOnPartialAddTagFailure(t *testing.T) {
	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Article One", Body: "# Article One\n\nContent."},
			{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nContent."},
		},
		addTagErr:       errors.New("simulated tag failure"),
		addTagFailAfter: 1, // succeed for n1, fail for n2
	}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error from partial AddTag failure, got nil")
	}

	// n1: definitively tagged — must be preserved.
	for _, name := range []string{"article-one.mp3", "article-one.meta.yaml"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); statErr != nil {
			t.Errorf("n1 file %s must be preserved (note tagged in Joplin), got: %v", name, statErr)
		}
	}
	// n2: AddTag error — server may have applied the tag; must also be preserved.
	for _, name := range []string{"article-two.mp3", "article-two.meta.yaml"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); statErr != nil {
			t.Errorf("n2 file %s must be preserved (AddTag may have succeeded on server), got: %v", name, statErr)
		}
	}
}

// TestGenerateCmd_RollsBackSubsequentNotesOnAddTagError verifies that only
// notes whose AddTag was never called have their files removed. When AddTag
// fails for note i, notes i+1..N-1 are definitively untagged and their files
// are rolled back so the batch can be retried cleanly.
func TestGenerateCmd_RollsBackSubsequentNotesOnAddTagError(t *testing.T) {
	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Article One", Body: "# Article One\n\nContent."},
			{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nContent."},
			{ID: "n3", Title: "Article Three", Body: "# Article Three\n\nContent."},
		},
		addTagErr:       errors.New("simulated tag failure"),
		addTagFailAfter: 1, // n1 succeeds, n2 fails
	}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error from AddTag failure, got nil")
	}

	// n1: definitively tagged — must be preserved.
	for _, name := range []string{"article-one.mp3", "article-one.meta.yaml"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); statErr != nil {
			t.Errorf("n1 file %s must be preserved (note tagged), got: %v", name, statErr)
		}
	}
	// n2: AddTag error — may have been tagged server-side; must be preserved.
	for _, name := range []string{"article-two.mp3", "article-two.meta.yaml"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); statErr != nil {
			t.Errorf("n2 file %s must be preserved (AddTag may have succeeded on server), got: %v", name, statErr)
		}
	}
	// n3: AddTag never called — definitively untagged; must be rolled back.
	for _, name := range []string{"article-three.mp3", "article-three.meta.yaml"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); statErr == nil {
			t.Errorf("n3 file %s must be removed (AddTag never called for this note)", name)
		}
	}
}

// writeEpisodeFiles creates the MP3 and meta.yaml for a note in dir, mimicking
// what runGenerateAssets produces. body is hashed and stored in the meta so
// resume detection can verify the note has not been edited.
func writeEpisodeFiles(t *testing.T, dir, slug, joplinID, title, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, slug+".mp3"), []byte("fake audio"), 0644); err != nil {
		t.Fatal(err)
	}
	m := &episode.Meta{
		Title:       title,
		Slug:        slug,
		JoplinID:    joplinID,
		PublishedAt: time.Now().UTC(),
		BodyHash:    bodyHash(body),
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
}

// TestGenerateAssets_SkipsSynthesisWhenFilesMatchQueuedNote verifies that when
// both slug.mp3 and slug.meta.yaml already exist and the meta's JoplinID matches
// the queued note, runGenerateAssets skips synthesis and returns the note in
// processedIDs. This is the recovery path after 'podcast all' publishes but the
// tag step fails: the files are committed to git but the note remains in the queue.
func TestGenerateAssets_SkipsSynthesisWhenFilesMatchQueuedNote(t *testing.T) {
	dir := t.TempDir()
	writeEpisodeFiles(t, dir, "rust-wins", "n1", "Rust Wins", "# Rust Wins\n\nContent.")

	// failAfterTTS fails on the first synthesis call. If synthesis is correctly
	// skipped, no error is returned.
	tts := &failAfterTTS{succeedCount: 0}
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
	}}

	ids, noteFiles, err := runGenerateAssets(context.Background(), fakeJoplin, tts, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err != nil {
		t.Fatalf("expected no error for resumed note, got: %v", err)
	}
	if len(ids) != 1 || ids[0] != "n1" {
		t.Errorf("expected ids=[n1], got %v", ids)
	}
	if tts.calls != 0 {
		t.Errorf("synthesis must not be called for resumed notes, got %d call(s)", tts.calls)
	}
	// noteFiles entry for a resumed note must be nil so rollback never removes it.
	if len(noteFiles) != 1 || noteFiles[0] != nil {
		t.Errorf("noteFiles[0] must be nil for resumed note, got %v", noteFiles)
	}
}

// TestGenerateAssets_FailsIfMetaHasDifferentNoteID verifies that when both files
// exist but the meta.yaml records a different JoplinID, the conflict check still
// errors. Reusing those files for a different note would silently mislabel episodes.
func TestGenerateAssets_FailsIfMetaHasDifferentNoteID(t *testing.T) {
	dir := t.TempDir()
	writeEpisodeFiles(t, dir, "rust-wins", "other-note-id", "Rust Wins", "# Rust Wins\n\nContent.")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected conflict error when meta JoplinID does not match queued note, got nil")
	}
}

// TestGenerateAssets_FailsIfBodyHashMismatches verifies that when both slug.mp3
// and slug.meta.yaml exist with a matching JoplinID but the stored body hash
// differs from the current note body, runGenerateAssets returns an error rather
// than silently reusing the stale audio for the edited note.
func TestGenerateAssets_FailsIfBodyHashMismatches(t *testing.T) {
	dir := t.TempDir()
	// Files were generated from the old body.
	writeEpisodeFiles(t, dir, "rust-wins", "n1", "Rust Wins", "# Rust Wins\n\nOld content.")

	// The note has since been edited.
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nNew content."},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error when note body changed since last synthesis, got nil")
	}
	if !strings.Contains(err.Error(), "rust-wins") {
		t.Errorf("error should mention the slug, got: %v", err)
	}
}

// TestGenerateAssets_FailsIfBodyHashMissing verifies that when existing meta has
// no body_hash (files from before this fix), runGenerateAssets treats them as
// potentially stale and returns an error rather than reusing files of unknown age.
func TestGenerateAssets_FailsIfBodyHashMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rust-wins.mp3"), []byte("fake"), 0644); err != nil {
		t.Fatal(err)
	}
	// Write meta without BodyHash, simulating a file written before this fix.
	m := &episode.Meta{
		Slug:        "rust-wins",
		Title:       "Rust Wins",
		JoplinID:    "n1",
		PublishedAt: time.Now().UTC(),
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error when body_hash is missing from meta, got nil")
	}
}

// TestGenerateAssets_FailsIfTitleChangedWithoutMarkdownHeading verifies that
// when a note has no markdown heading (so article.Title comes from note.Title),
// changing the Joplin title without changing the body is detected as stale even
// when the slug stays the same. Without this check the old MP3 — which includes
// "The following article is titled OldTitle." in the spoken intro — would be
// reused silently for an episode advertised under the new title in the feed.
func TestGenerateAssets_FailsIfTitleChangedWithoutMarkdownHeading(t *testing.T) {
	dir := t.TempDir()
	// Synthesised under Joplin title "My Article"; body has no markdown heading
	// so the title was sourced from note.Title.
	const body = "Some content without a heading."
	writeEpisodeFiles(t, dir, "my-article", "n1", "My Article", body)

	// Joplin title has changed; "My Article!" slugifies to the same "my-article".
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "My Article!", Body: body},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error when Joplin title changed but body unchanged (no markdown heading), got nil")
	}
	if !strings.Contains(err.Error(), "my-article") {
		t.Errorf("error should mention the slug so the user knows what to delete, got: %v", err)
	}
}

// TestGenerateAssets_FailsIfNoteHasOldSlugFiles verifies the "publish
// succeeded, tag failed, note renamed before retry" scenario. The old *.mp3
// and *.meta.yaml are committed to git under slug A; the note is then renamed
// so the current slug is B. Without this check, runGenerateAssets would
// generate a second episode under slug B, and ScanMetas would advertise both
// A and B in the feed, publishing the same Joplin note twice.
func TestGenerateAssets_FailsIfNoteHasOldSlugFiles(t *testing.T) {
	dir := t.TempDir()
	// Simulate the state after 'podcast all' committed old files but tag failed.
	writeEpisodeFiles(t, dir, "old-title", "n1", "Old Title", "# Old Title\n\nContent.")

	// The note has since been renamed; new slug would be "new-title".
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "New Title", Body: "# New Title\n\nContent."},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error when queued note has existing files under a different slug, got nil")
	}
	if !strings.Contains(err.Error(), "old-title") {
		t.Errorf("error should mention the old slug so the user knows what to delete, got: %v", err)
	}
}

// TestIndexExistingMetas_FailsOnCorruptMeta verifies that indexExistingMetas
// returns a fatal error when a .meta.yaml file cannot be parsed. Silently
// skipping corrupt files leaves the JoplinID→slug index incomplete, allowing a
// renamed note to bypass old-slug detection, be synthesised under a new slug,
// get tagged as published, and only then cause feed to fail — after the note is
// permanently out of the queue.
func TestIndexExistingMetas_FailsOnCorruptMeta(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "corrupt.meta.yaml"), []byte(": invalid: yaml: ["), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := indexExistingMetas(dir)
	if err == nil {
		t.Fatal("expected error for unreadable .meta.yaml, got nil")
	}
	if !strings.Contains(err.Error(), "corrupt.meta.yaml") {
		t.Errorf("error must mention the corrupt file, got: %v", err)
	}
}

// TestGenerateAssets_FailsOnCorruptMeta verifies that runGenerateAssets aborts
// before synthesis when the output directory contains a corrupt .meta.yaml.
// This prevents the ordering hazard where a note is published (and tagged) under
// a new slug before feed fails on the same unreadable file.
func TestGenerateAssets_FailsOnCorruptMeta(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "corrupt.meta.yaml"), []byte(": invalid: yaml: ["), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Some Article", Body: "# Some Article\n\nContent."},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error when output dir contains a corrupt .meta.yaml, got nil")
	}
}

// TestIndexExistingMetas_FailsOnDuplicateJoplinID verifies that indexExistingMetas
// returns a fatal error when two .meta.yaml files in the output directory share
// the same JoplinID. Silently overwriting the first slug with the second leaves
// the index incomplete; the stale episode pair stays on disk and ScanMetas later
// advertises the same note twice in the feed.
func TestIndexExistingMetas_FailsOnDuplicateJoplinID(t *testing.T) {
	dir := t.TempDir()
	// Two episode pairs for the same JoplinID, simulating the state left by a
	// rename/publish failure followed by an incomplete retry that generated a
	// second episode before the stale files were cleaned up.
	writeEpisodeFiles(t, dir, "old-title", "n1", "Old Title", "# Old Title\n\nContent.")
	writeEpisodeFiles(t, dir, "new-title", "n1", "New Title", "# New Title\n\nContent.")

	_, err := indexExistingMetas(dir)
	if err == nil {
		t.Fatal("expected error for two metas with the same JoplinID, got nil")
	}
	// The error must name both slugs so the user knows which files to delete.
	if !strings.Contains(err.Error(), "old-title") || !strings.Contains(err.Error(), "new-title") {
		t.Errorf("error must mention both slugs so the user knows what to clean up, got: %v", err)
	}
}

// TestGenerateAssets_FailsOnDuplicateMetasForSameNote verifies that
// runGenerateAssets aborts before synthesis when the output directory already
// contains two episode pairs for the same JoplinID. Without this check a new
// run can reuse the current-slug pair and leave the stale pair in place, causing
// ScanMetas to advertise the same episode twice in the feed.
func TestGenerateAssets_FailsOnDuplicateMetasForSameNote(t *testing.T) {
	dir := t.TempDir()
	writeEpisodeFiles(t, dir, "old-title", "n1", "Old Title", "# Old Title\n\nContent.")
	writeEpisodeFiles(t, dir, "new-title", "n1", "New Title", "# New Title\n\nContent.")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "New Title", Body: "# New Title\n\nContent."},
	}}

	_, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{})
	if err == nil {
		t.Fatal("expected error when output dir contains duplicate metas for the same JoplinID, got nil")
	}
}

// TestGenerateCmd_RetriesAfterPublishSucceedsButTagFails verifies the full
// end-to-end retry path: after 'podcast all' commits the episode files but fails
// to tag note N in Joplin, a subsequent run skips re-synthesis for note N and
// tags it successfully, clearing the backlog without a conflict error.
func TestGenerateCmd_RetriesAfterPublishSucceedsButTagFails(t *testing.T) {
	dir := t.TempDir()
	// Simulate the state left by 'podcast all' after partial tag failure:
	// n2 was generated and committed (files on disk) but never tagged in Joplin.
	writeEpisodeFiles(t, dir, "article-two", "n2", "Article Two", "# Article Two\n\nContent.")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nContent."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir, passThroughCleaner{}, fetcher.NoOpFetcher{}); err != nil {
		t.Fatalf("retry after publish-success/tag-failure must succeed, got: %v", err)
	}
	if !fakeJoplin.taggedPublished["n2"] {
		t.Error("n2 must be tagged published after successful retry")
	}
}
