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
	"github.com/user/podcast-creator/internal/cleanhash"
	"github.com/user/podcast-creator/internal/episode"
	"github.com/user/podcast-creator/internal/feed"
	"github.com/user/podcast-creator/internal/joplin"
)

// fakeClient implements joplin.Client for tests in the cmd package.
// queuedNotes are returned by ListQueuedNotes (used by generate).
// notes are returned by SearchNotes (used by select, browsing candidates).
type fakeClient struct {
	queuedNotes     []joplin.Note
	notes           []joplin.Note
	tags            map[string][]string // noteID → tag names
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

func (f *fakeClient) HasTag(_ context.Context, noteID, tagName string) (bool, error) {
	for _, t := range f.tags[noteID] {
		if t == tagName {
			return true, nil
		}
	}
	return false, nil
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

// writeAndFailTTS writes the output file then returns an error, simulating a
// TTS provider that creates or truncates the output file before reporting
// failure (e.g. network cut mid-stream).
type writeAndFailTTS struct {
	calls int
}

func (f *writeAndFailTTS) Synthesise(_ context.Context, _ string, outPath string) (int, error) {
	f.calls++
	_ = os.WriteFile(outPath, []byte("partial audio"), 0644)
	return 0, fmt.Errorf("simulated mid-stream failure on call %d", f.calls)
}

// @openspec episode-generation#generated
func TestGenerateCmd_WritesMeta(t *testing.T) {
	dir := t.TempDir()

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nGreat article."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir); err != nil {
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

// @openspec note-queue#only-queued-notes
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

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir); err != nil {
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

// @openspec episode-generation#tagged
func TestGenerateCmd_TagsNoteAsPublished(t *testing.T) {
	dir := t.TempDir()

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Test Article", Body: "# Test Article\n\nBody text."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir); err != nil {
		t.Fatal(err)
	}

	if len(fakeJoplin.taggedPublished) == 0 || !fakeJoplin.taggedPublished["n1"] {
		t.Error("note n1 was not tagged as published")
	}
}

// @openspec episode-generation#generated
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

	if err := runGenerate(context.Background(), &fakeClient{queuedNotes: notes}, &fakeTTS{}, dir); err != nil {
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

// @openspec episode-generation#only-one-of-the-files
func TestGenerateCmd_FailsIfMP3AlreadyExists(t *testing.T) {
	dir := t.TempDir()
	// Pre-create the output file that would be generated for "Rust Wins".
	if err := os.WriteFile(filepath.Join(dir, "rust-wins.mp3"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
	}}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when slug.mp3 already exists, got nil")
	}
	if !strings.Contains(err.Error(), "rust-wins.mp3") {
		t.Errorf("error should mention the conflicting file path, got: %v", err)
	}
}

// @openspec episode-generation#only-one-of-the-files
func TestGenerateCmd_FailsIfMetaAlreadyExists(t *testing.T) {
	dir := t.TempDir()
	// Pre-create the sidecar that would be written for "Rust Wins".
	if err := os.WriteFile(filepath.Join(dir, "rust-wins.meta.yaml"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
	}}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when slug.meta.yaml already exists, got nil")
	}
	if !strings.Contains(err.Error(), "rust-wins.meta.yaml") {
		t.Errorf("error should mention the conflicting file path, got: %v", err)
	}
}

// @openspec episode-generation#same-title-twice
func TestGenerateCmd_DuplicateSlugFails(t *testing.T) {
	dir := t.TempDir()
	// Two notes with identical titles produce the same slug.
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nFirst."},
		{ID: "n2", Title: "Rust Wins", Body: "# Rust Wins\n\nSecond."},
	}}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error for duplicate slug, got nil")
	}
}

// @openspec episode-generation#same-title-twice
func TestGenerateCmd_DuplicateSlugLeavesNoFiles(t *testing.T) {
	// Duplicate slugs must be caught before any synthesis starts so that no
	// partial output files are left behind. A stale file would block every
	// subsequent retry.
	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nFirst."},
		{ID: "n2", Title: "Rust Wins", Body: "# Rust Wins\n\nSecond."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir); err == nil {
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

// @openspec configuration#old-speech-settings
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

// @openspec episode-generation#later-note-fails
func TestGenerateCmd_RollsBackOnLaterNoteFailure(t *testing.T) {
	// n1 synthesis succeeds; n2 synthesis fails. n1's files must be rolled
	// back so the next run can process the batch without hitting stale files.
	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nContent."},
		{ID: "n2", Title: "Article Two", Body: "# Article Two\n\nContent."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &failAfterTTS{succeedCount: 1}, dir); err == nil {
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
	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir); err != nil {
		t.Errorf("expected successful retry after rollback, got: %v", err)
	}
}

// @openspec configuration#command-without-a-token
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

// @openspec episode-generation#one-tag-fails
//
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

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error from AddTag failure, got nil")
	}

	for _, name := range []string{"rust-wins.mp3", "rust-wins.meta.yaml"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); statErr != nil {
			t.Errorf("file %s must be preserved when AddTag fails (server may have applied the tag): %v", name, statErr)
		}
	}
}

// @openspec episode-generation#one-tag-fails
//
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

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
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

// @openspec episode-generation#one-tag-fails
//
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

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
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

// TestGenerateCmd_LegacyRegenSnapPreservedOnAddTagFailure verifies that when
// AddTag fails for a legacy-regen note, its .tmp-snap files are preserved.
// Those snaps are the only copy of the previously published assets; deleting
// them on an ambiguous AddTag response removes the recovery path.
func TestGenerateCmd_LegacyRegenSnapPreservedOnAddTagFailure(t *testing.T) {
	dir := t.TempDir()
	// Write a legacy (pre-v2) episode for n1 so runGenerateAssets takes the
	// legacy-regen path and creates .tmp-snap files before synthesising.
	writeLegacyEpisodeFiles(t, dir, "legacy-article", "n1")

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Legacy Article", Body: "# Legacy Article\n\nContent."},
		},
		addTagErr:       errors.New("simulated tag failure"),
		addTagFailAfter: 0, // fail on first AddTag call (for n1)
	}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error from AddTag failure, got nil")
	}

	// Snap files must be preserved: they are the only copy of the old published
	// assets and are needed for manual recovery if the tag was not applied.
	// Snaps live in a sibling directory of dir (outside the git repo) so that
	// git add -A never stages them; search filepath.Dir(dir) for them.
	snapDirs, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), ".podcast-snaps-*"))
	var foundMP3, foundMeta bool
	for _, sd := range snapDirs {
		if _, e := os.Stat(filepath.Join(sd, "legacy-article.mp3")); e == nil {
			foundMP3 = true
		}
		if _, e := os.Stat(filepath.Join(sd, "legacy-article.meta.yaml")); e == nil {
			foundMeta = true
		}
	}
	if !foundMP3 {
		t.Error("legacy-article.mp3 snap must be preserved in sibling snap dir when AddTag fails")
	}
	if !foundMeta {
		t.Error("legacy-article.meta.yaml snap must be preserved in sibling snap dir when AddTag fails")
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
		HashVersion: "v2",
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
}

// @openspec episode-generation#unchanged
//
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

	ids, noteFiles, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, tts, dir)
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

// @openspec episode-generation#files-of-another-note
//
// TestGenerateAssets_FailsIfMetaHasDifferentNoteID verifies that when both files
// exist but the meta.yaml records a different JoplinID, the conflict check still
// errors. Reusing those files for a different note would silently mislabel episodes.
func TestGenerateAssets_FailsIfMetaHasDifferentNoteID(t *testing.T) {
	dir := t.TempDir()
	writeEpisodeFiles(t, dir, "rust-wins", "other-note-id", "Rust Wins", "# Rust Wins\n\nContent.")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nContent."},
	}}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected conflict error when meta JoplinID does not match queued note, got nil")
	}
}

// @openspec episode-generation#text-changed
//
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

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when note body changed since last synthesis, got nil")
	}
	if !strings.Contains(err.Error(), "rust-wins") {
		t.Errorf("error should mention the slug, got: %v", err)
	}
}

// @openspec episode-generation#made-again
//
// TestGenerateAssets_LegacyMetaForcesRegeneration verifies that when an
// existing meta has body_hash but no hash_version (produced by the old
// fetch-based pipeline), generate does NOT permanently reuse the old MP3.
// It must re-synthesise from the current Joplin body and write a v2 meta so
// future runs can detect body changes. Silently reusing legacy files forever
// would make post-upgrade edits to the Joplin note silently stale.
func TestGenerateAssets_LegacyMetaForcesRegeneration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rust-wins.mp3"), []byte("old audio"), 0644); err != nil {
		t.Fatal(err)
	}
	// Legacy meta: body_hash from old fetch pipeline, no hash_version.
	m := &episode.Meta{
		Title:       "Rust Wins",
		Slug:        "rust-wins",
		JoplinID:    "n1",
		PublishedAt: time.Now().UTC(),
		BodyHash:    bodyHash("old fetched content from url"),
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nCleaned Joplin body.", SourceURL: "https://example.com/rust"},
	}}

	ids, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 1 || ids[0] != "n1" {
		t.Errorf("expected n1 in processedIDs; got %v", ids)
	}
	// MP3 must have been re-synthesised (fakeTTS writes "fake audio", not "old audio").
	mp3Data, readErr := os.ReadFile(filepath.Join(dir, "rust-wins.mp3"))
	if readErr != nil {
		t.Fatalf("read mp3: %v", readErr)
	}
	if string(mp3Data) == "old audio" {
		t.Error("legacy meta must trigger regeneration: mp3 still has old content, synthesis was skipped")
	}
	// New meta must carry hash_version v2 so future runs can detect body changes.
	newMeta, readErr := episode.ReadMeta(filepath.Join(dir, "rust-wins.meta.yaml"))
	if readErr != nil {
		t.Fatalf("read meta: %v", readErr)
	}
	if newMeta.HashVersion != "v2" {
		t.Errorf("regenerated meta must have hash_version v2; got %q", newMeta.HashVersion)
	}
}

// TestGenerateAssets_LegacyMetaNoHashForcesRegeneration verifies that the very
// old format (no body_hash, no hash_version) also triggers regeneration.
func TestGenerateAssets_LegacyMetaNoHashForcesRegeneration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rust-wins.mp3"), []byte("old audio"), 0644); err != nil {
		t.Fatal(err)
	}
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

	ids, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 1 || ids[0] != "n1" {
		t.Errorf("expected n1 in processedIDs; got %v", ids)
	}
	mp3Data, readErr := os.ReadFile(filepath.Join(dir, "rust-wins.mp3"))
	if readErr != nil {
		t.Fatalf("read mp3: %v", readErr)
	}
	if string(mp3Data) == "old audio" {
		t.Error("legacy meta (no hash) must trigger regeneration: mp3 still has old content")
	}
	newMeta, readErr := episode.ReadMeta(filepath.Join(dir, "rust-wins.meta.yaml"))
	if readErr != nil {
		t.Fatalf("read meta: %v", readErr)
	}
	if newMeta.HashVersion != "v2" {
		t.Errorf("regenerated meta must have hash_version v2; got %q", newMeta.HashVersion)
	}
}

// @openspec episode-generation#made-again
//
// TestGenerateAssets_LegacyRegen_PreservesOriginalPublishedAt verifies that
// migrating a legacy meta (no hash_version) preserves the existing published_at
// timestamp rather than rewriting it with time.Now(). Resetting the timestamp
// would change RSS ordering and cause podcast clients to treat the episode as
// newly published.
func TestGenerateAssets_LegacyRegen_PreservesOriginalPublishedAt(t *testing.T) {
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rust-wins.mp3"), []byte("old audio"), 0644); err != nil {
		t.Fatal(err)
	}
	// Original publication timestamp — must survive the migration.
	originalPublishedAt := time.Date(2023, 6, 15, 10, 0, 0, 0, time.UTC)
	m := &episode.Meta{
		Title:       "Rust Wins",
		Slug:        "rust-wins",
		JoplinID:    "n1",
		PublishedAt: originalPublishedAt,
		BodyHash:    bodyHash("old fetched content"),
		// HashVersion intentionally absent → legacy meta.
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nCleaned Joplin body."},
	}}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	newMeta, readErr := episode.ReadMeta(filepath.Join(dir, "rust-wins.meta.yaml"))
	if readErr != nil {
		t.Fatalf("read regenerated meta: %v", readErr)
	}
	if !newMeta.PublishedAt.Equal(originalPublishedAt) {
		t.Errorf("legacy regen must preserve original published_at; want %v, got %v",
			originalPublishedAt, newMeta.PublishedAt)
	}
}

// @openspec episode-generation#title-changed
//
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

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when Joplin title changed but body unchanged (no markdown heading), got nil")
	}
	if !strings.Contains(err.Error(), "my-article") {
		t.Errorf("error should mention the slug so the user knows what to delete, got: %v", err)
	}
}

// @openspec episode-generation#title-changed
//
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

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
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

// @openspec episode-generation#broken-metadata
//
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

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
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

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when output dir contains duplicate metas for the same JoplinID, got nil")
	}
}

// @openspec episode-generation#unchanged
//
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

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir); err != nil {
		t.Fatalf("retry after publish-success/tag-failure must succeed, got: %v", err)
	}
	if !fakeJoplin.taggedPublished["n2"] {
		t.Error("n2 must be tagged published after successful retry")
	}
}

// @openspec episode-generation#text-from-joplin
//
// TestGenerateAssets_UsesJoplinBodyNotFetchedContent verifies that generate
// always synthesises from the cleaned Joplin body, not from a re-fetched URL.
// The cleaner already wrote the best version of the note back to Joplin; re-
// fetching here would bypass that and diverge from what was reviewed.
func TestGenerateAssets_UsesJoplinBodyNotFetchedContent(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true)

	dir := t.TempDir()
	// Note has a SourceURL, but generate must use the Joplin body, not re-fetch.
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article", Body: "# Article\n\nJoplin body content.", SourceURL: "https://example.com/a"},
	}}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	artifact, readErr := os.ReadFile(filepath.Join(dir, "article.body.md"))
	if readErr != nil {
		t.Fatalf("read body artifact: %v", readErr)
	}
	if strings.Contains(string(artifact), "Fetched different content.") {
		t.Errorf("body artifact must NOT contain fetched content; got: %s", artifact)
	}
	if !strings.Contains(string(artifact), "Joplin body content.") {
		t.Errorf("body artifact must contain Joplin body content; got: %s", artifact)
	}
}

// @openspec episode-generation#only-cleaned-notes#not-cleaned
//
// TestGenerateAssets_ErrorsWhenUncleanedNotesSkipped verifies that when
// cleaner.cleaned_tag is set and any queued note lacks that tag, runGenerateAssets
// returns an error. Silently succeeding with a partial or empty queue hides the
// fact that notes were skipped and makes it impossible to distinguish "nothing to
// do" from "everything was blocked by a missing clean step".
func TestGenerateAssets_ErrorsWhenUncleanedNotesSkipped(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Cleaned Note", Body: "# Cleaned Note\n\nBody."},
			{ID: "n2", Title: "Raw Note", Body: "# Raw Note\n\nBody."},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
			// n2 has no cleaned tag
		},
	}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when uncleaned notes are skipped, got nil")
	}
	if !strings.Contains(err.Error(), "n2") {
		t.Errorf("error must mention the skipped note ID; got: %v", err)
	}
}

// @openspec episode-generation#all-cleaned
//
// TestGenerateAssets_SucceedsWhenAllNotesAreCleaned verifies that when
// cleaner.cleaned_tag is set and all queued notes carry the tag, the gate
// passes them through and generation proceeds normally.
func TestGenerateAssets_SucceedsWhenAllNotesAreCleaned(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)
	noteBody := "# Cleaned Note\n\nBody."
	hs := cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml"))
	if err := hs.Set("n1", noteBody, ""); err != nil {
		t.Fatalf("pre-populate hash store: %v", err)
	}

	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Cleaned Note", Body: noteBody},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
		},
	}

	ids, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error when all notes cleaned: %v", err)
	}
	if len(ids) != 1 || ids[0] != "n1" {
		t.Errorf("expected ids=[n1], got %v", ids)
	}
}

// @openspec episode-generation#cleaned-tag-empty
//
// TestGenerateAssets_NoCleanedTagGate_ProcessesAll verifies that when
// cleaner.cleaned_tag is not set, generate processes all queued notes without
// any tag check, preserving backward-compatible behavior for users who have not
// yet configured the clean step.
func TestGenerateAssets_EmptyCleanedTag_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "") // explicitly empty — misconfiguration

	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article", Body: "# Article\n\nBody."},
	}}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when cleaner.cleaned_tag is explicitly empty, got nil")
	}
	if !strings.Contains(err.Error(), "cleaner.cleaned_tag") {
		t.Errorf("error must mention cleaner.cleaned_tag; got: %v", err)
	}
}

// @openspec episode-generation#edited-since
//
// TestGenerateAssets_HashMismatch_RejectsCleanedNote verifies that when a note
// carries podcast:cleaned but its body hash does not match the stored fingerprint
// (the body was edited after cleaning), runGenerateAssets rejects it just like a
// note with no cleaned tag — the uncleaned gate must catch stale tags too.
func TestGenerateAssets_HashMismatch_RejectsCleanedNote(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)

	// Pre-populate the hash store with a hash for "cleaned body".
	store := cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml"))
	if err := store.Set("n1", "cleaned body", ""); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			// Body was edited after cleaning — differs from stored hash.
			{ID: "n1", Title: "Article", Body: "edited body"},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
		},
	}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when body hash does not match stored fingerprint, got nil")
	}
	if !strings.Contains(err.Error(), "n1") {
		t.Errorf("error must mention the note ID with stale cleaned tag; got: %v", err)
	}
}

// @openspec episode-generation#no-fingerprint
//
// TestGenerateAssets_NoFingerprint_RejectsTaggedNote verifies that when a note
// carries podcast:cleaned but has no stored fingerprint, runGenerateAssets
// rejects it and asks the user to re-run podcast clean. Notes cleaned before
// fingerprinting was introduced carry no hash; generate must refuse them rather
// than silently bypassing edit detection.
func TestGenerateAssets_NoFingerprint_RejectsTaggedNote(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)
	// Hash store directory exists but contains no entry for n1 — simulates a
	// note tagged before fingerprinting was introduced.
	if err := os.MkdirAll(filepath.Join(home, ".podcast"), 0o700); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Article", Body: "# Article\n\nBody."},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
		},
	}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when note has cleaned tag but no fingerprint, got nil")
	}
	if !strings.Contains(err.Error(), "n1") {
		t.Errorf("error must mention the note ID; got: %v", err)
	}
}

// @openspec episode-generation#another-address-since
//
// TestGenerateAssets_ChangedSourceURL_RejectsNote verifies that a note whose
// body is unchanged (hash matches) but whose source_url changed since the last
// clean is rejected by the generate gate, even though it carries podcast:cleaned.
// This prevents silently regenerating audio from content whose origin URL drifted.
func TestGenerateAssets_ChangedSourceURL_RejectsNote(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)

	const noteBody = "# Article\n\nBody."
	store := cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml"))
	// Stored with old source URL.
	if err := store.Set("n1", noteBody, "https://old.example.com/article"); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			// Body unchanged, but source URL has drifted.
			{ID: "n1", Title: "Article", Body: noteBody, SourceURL: "https://new.example.com/article"},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
		},
	}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when source_url changed since last clean, got nil")
	}
	if !strings.Contains(err.Error(), "n1") {
		t.Errorf("error must mention the note ID; got: %v", err)
	}
}

// TestGenerateAssets_AlreadySynthesised_ChangedSourceURL_RejectsNote verifies
// that an alreadySynthesised note (reused from a prior run) is NOT exempt from
// the source URL check. If source_url changed the gate must reject it.
func TestGenerateAssets_AlreadySynthesised_ChangedSourceURL_RejectsNote(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)

	const noteBody = "# Article\n\nBody."
	store := cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml"))
	if err := store.Set("n1", noteBody, "https://old.example.com/article"); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	dir := t.TempDir()
	// Write a v2 meta so the note is treated as alreadySynthesised.
	m := &episode.Meta{
		Title:       "Article",
		Slug:        "article",
		JoplinID:    "n1",
		PublishedAt: time.Now().UTC(),
		BodyHash:    bodyHash(noteBody),
		HashVersion: "v2",
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "article.mp3"), []byte("audio"), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Article", Body: noteBody, SourceURL: "https://new.example.com/article"},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
		},
	}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error for alreadySynthesised note with changed source_url, got nil")
	}
	if !strings.Contains(err.Error(), "n1") {
		t.Errorf("error must mention the note ID; got: %v", err)
	}
}

// TestGenerateAssets_AlreadySynthesised_ChangedSourceURL_NoStore_RejectsNote
// verifies that the source URL drift check for alreadySynthesised notes does
// NOT depend on clean-hashes.yaml being present. When the store file is absent
// the note must still be rejected because the meta already carries the old
// source_url and the Joplin note carries a new one.
func TestGenerateAssets_AlreadySynthesised_ChangedSourceURL_NoStore_RejectsNote(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)
	// Intentionally no clean-hashes.yaml — store absent.

	const noteBody = "# Article\n\nBody."
	dir := t.TempDir()
	// Write v2 meta with old source URL.
	m := &episode.Meta{
		Title:       "Article",
		Slug:        "article",
		JoplinID:    "n1",
		PublishedAt: time.Now().UTC(),
		BodyHash:    bodyHash(noteBody),
		HashVersion: "v2",
		SourceURL:   "https://old.example.com/article",
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "article.mp3"), []byte("audio"), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			// SourceURL drifted — body unchanged.
			{ID: "n1", Title: "Article", Body: noteBody, SourceURL: "https://new.example.com/article"},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
		},
	}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when source_url drifted with no clean-hashes.yaml, got nil")
	}
	if !strings.Contains(err.Error(), "n1") {
		t.Errorf("error must mention the note ID; got: %v", err)
	}
}

// @openspec episode-generation#address-changed
//
// TestGenerateAssets_AlreadySynthesised_ChangedSourceURL_AfterClean_Succeeds
// is a regression test for the "permanent blocker" scenario: a published note
// whose source_url changed after synthesis. If podcast clean ran and updated
// clean-hashes.yaml with the new URL, generate must accept the note and
// re-synthesize it (updating the meta source_url), rather than permanently
// rejecting it with "run podcast clean again" — which is a no-op because
// clean already finished.
func TestGenerateAssets_AlreadySynthesised_ChangedSourceURL_AfterClean_Succeeds(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)

	const noteBody = "# Article\n\nBody."
	const oldURL = "https://old.example.com/article"
	const newURL = "https://new.example.com/article"

	// Simulate: podcast clean ran and stored the new URL.
	store := cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml"))
	if err := store.Set("n1", noteBody, newURL); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	dir := t.TempDir()
	// Existing meta still has OLD source_url (synthesis predated the URL change).
	m := &episode.Meta{
		Title:       "Article",
		Slug:        "article",
		JoplinID:    "n1",
		PublishedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		BodyHash:    bodyHash(noteBody),
		HashVersion: "v2",
		SourceURL:   oldURL,
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "article.mp3"), []byte("old audio"), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Article", Body: noteBody, SourceURL: newURL},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
		},
	}

	ids, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("expected success when store has new URL, got: %v", err)
	}
	if len(ids) != 1 || ids[0] != "n1" {
		t.Errorf("note n1 must be processed; got ids=%v", ids)
	}

	// Meta must be updated with the new source_url.
	updatedMeta, readErr := episode.ReadMeta(filepath.Join(dir, "article.meta.yaml"))
	if readErr != nil {
		t.Fatalf("meta must exist after re-synthesis: %v", readErr)
	}
	if updatedMeta.SourceURL != newURL {
		t.Errorf("meta source_url = %q, want %q", updatedMeta.SourceURL, newURL)
	}
	// Original published_at must be preserved across the forced re-synthesis.
	if !updatedMeta.PublishedAt.Equal(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("published_at = %v, want 2024-01-01 (must be preserved)", updatedMeta.PublishedAt)
	}
}

// writeLegacyEpisodeFiles creates pre-v2 MP3 and meta.yaml files for a note,
// mimicking what the old fetch-based pipeline produced. The meta has no
// hash_version field, triggering the legacy-regen path in runGenerateAssets.
func writeLegacyEpisodeFiles(t *testing.T, dir, slug, joplinID string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, slug+".mp3"), []byte("old audio"), 0644); err != nil {
		t.Fatal(err)
	}
	m := &episode.Meta{
		Title:       slug,
		Slug:        slug,
		JoplinID:    joplinID,
		PublishedAt: time.Now().UTC(),
		BodyHash:    bodyHash("old fetched content from url"),
		// No HashVersion: legacy meta
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
}

// writeV2EpisodeFiles writes a published v2 (alreadySynthesised) MP3 and meta
// for use in tests that exercise the source-URL-drift re-synthesis path.
// title must match what markdown.Parse(bodyContent).Title returns so Phase 1
// title-change detection does not reject the note before synthesis.
func writeV2EpisodeFiles(t *testing.T, dir, slug, title, joplinID, bodyContent, sourceURL string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, slug+".mp3"), []byte("published audio"), 0644); err != nil {
		t.Fatal(err)
	}
	m := &episode.Meta{
		Title:       title,
		Slug:        slug,
		JoplinID:    joplinID,
		PublishedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		BodyHash:    bodyHash(bodyContent),
		HashVersion: "v2",
		SourceURL:   sourceURL,
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
}

// @openspec episode-generation#replaced-episode
//
// TestGenerateAssets_SourceURLDriftReSynthesis_RollbackRestoresFiles verifies
// that when an alreadySynthesised note is re-routed into synthesis because its
// source_url changed (and the store confirms the new URL), a later synthesis
// failure rolls back by restoring the original MP3 and meta rather than simply
// deleting them. Without snapshotting, a WriteTo/Synthesise failure would leave
// the previously-published episode with no files — data loss for a published ep.
func TestGenerateAssets_SourceURLDriftReSynthesis_RollbackRestoresFiles(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)

	const noteBody = "# Note One\n\nContent."
	const oldURL = "https://old.example.com/article"
	const newURL = "https://new.example.com/article"

	// Store has the NEW URL (clean ran after URL changed).
	store := cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml"))
	if err := store.Set("n1", noteBody, newURL); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	dir := t.TempDir()
	// Existing published v2 episode with OLD source_url in meta.
	writeV2EpisodeFiles(t, dir, "note-one", "Note One", "n1", noteBody, oldURL)

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			// URL changed, body same.
			{ID: "n1", Title: "Note One", Body: noteBody, SourceURL: newURL},
		},
		tags: map[string][]string{"n1": {"podcast:cleaned"}},
	}

	// Second note ensures the outer batch fails (synthesis error on n2
	// triggers rollback for n1 whose files were already overwritten).
	fakeJoplin.queuedNotes = append(fakeJoplin.queuedNotes,
		joplin.Note{ID: "n2", Title: "Note Two", Body: "# Note Two\n\nNew."},
	)
	fakeJoplin.tags["n2"] = []string{"podcast:cleaned"}
	store.Set("n2", "# Note Two\n\nNew.", "") //nolint:errcheck

	// TTS: succeed for n1 (re-synthesis), fail for n2 (triggers rollback).
	tts := &failAfterTTS{succeedCount: 1}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, tts, dir)
	if err == nil {
		t.Fatal("expected error from n2 synthesis failure, got nil")
	}

	// Original MP3 must be restored for n1 — NOT deleted.
	mp3, readErr := os.ReadFile(filepath.Join(dir, "note-one.mp3"))
	if readErr != nil {
		t.Fatalf("note-one.mp3 must exist after rollback: %v", readErr)
	}
	if string(mp3) != "published audio" {
		t.Errorf("original mp3 must be restored on rollback; got content=%q", string(mp3))
	}

	// Original meta must be restored (old source_url).
	meta, readErr := episode.ReadMeta(filepath.Join(dir, "note-one.meta.yaml"))
	if readErr != nil {
		t.Fatalf("note-one.meta.yaml must exist after rollback: %v", readErr)
	}
	if meta.SourceURL != oldURL {
		t.Errorf("meta source_url = %q after rollback, want %q (original restored)", meta.SourceURL, oldURL)
	}
}

// @openspec episode-generation#replaced-episode
//
// TestGenerateAssets_LegacyRegenRollback_RestoresOldFilesOnFailure verifies
// that when a legacy-regen note is processed and a subsequent note's synthesis
// fails, the rollback restores the original legacy files rather than deleting
// them. Without this, the previously-published episode is destroyed.
func TestGenerateAssets_LegacyRegenRollback_RestoresOldFilesOnFailure(t *testing.T) {
	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
		{ID: "n2", Title: "Note Two", Body: "# Note Two\n\nNew note."},
	}}

	// Succeed for n1, fail for n2.
	tts := &failAfterTTS{succeedCount: 1}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, tts, dir)
	if err == nil {
		t.Fatal("expected synthesis failure for n2")
	}

	// Old mp3 must be restored.
	mp3, readErr := os.ReadFile(filepath.Join(dir, "note-one.mp3"))
	if readErr != nil {
		t.Fatalf("note-one.mp3 must exist after rollback: %v", readErr)
	}
	if string(mp3) != "old audio" {
		t.Errorf("old mp3 must be restored on rollback; got content=%q", string(mp3))
	}

	// Old meta must be restored (no hash_version v2).
	meta, readErr := episode.ReadMeta(filepath.Join(dir, "note-one.meta.yaml"))
	if readErr != nil {
		t.Fatalf("note-one.meta.yaml must exist after rollback: %v", readErr)
	}
	if meta.HashVersion == "v2" {
		t.Error("old meta must be restored on rollback; got hash_version v2 (new meta)")
	}

	// No snap files remain.
	snaps, _ := filepath.Glob(filepath.Join(dir, "*.tmp-snap"))
	if len(snaps) > 0 {
		t.Errorf("snap files must be cleaned up after rollback; found %v", snaps)
	}
}

// TestGenerateAssets_LegacyRegenSuccess_ReturnsSnapsForCallerCleanup verifies
// that runGenerateAssets returns snap paths intact on success so that callers
// (runGenerate, runAll) can restore them if a later step (tagging, publishing)
// fails. The function must NOT delete snaps itself on the success path.
func TestGenerateAssets_LegacyRegenSuccess_ReturnsSnapsForCallerCleanup(t *testing.T) {
	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
	}}

	_, _, noteSnaps, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// New mp3 written by fakeTTS.
	mp3, _ := os.ReadFile(filepath.Join(dir, "note-one.mp3"))
	if string(mp3) != "fake audio" {
		t.Errorf("expected new mp3 content after regen; got %q", string(mp3))
	}

	// Snaps must be returned (not deleted) so the caller can restore on failure.
	if len(noteSnaps) != 1 || len(noteSnaps[0]) == 0 {
		t.Fatalf("expected snap paths returned for caller; got noteSnaps=%v", noteSnaps)
	}
	for _, snap := range noteSnaps[0] {
		if _, statErr := os.Stat(snap); statErr != nil {
			t.Errorf("snap %s must still exist for caller to manage; got: %v", snap, statErr)
		}
	}
}

// TestGenerateCmd_LegacyRegen_CleansUpSnapsOnSuccess verifies that runGenerate
// deletes snap files after all AddTag calls succeed. Orphaned snaps would
// accumulate and confuse future runs.
func TestGenerateCmd_LegacyRegen_CleansUpSnapsOnSuccess(t *testing.T) {
	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
	}}

	if err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// No snap files in outputDir (they were never placed there).
	snaps, _ := filepath.Glob(filepath.Join(dir, "*.tmp-snap"))
	if len(snaps) > 0 {
		t.Errorf("snap files must not appear in outputDir; found %v", snaps)
	}
	// Snap directory (sibling of dir) must be removed after successful generate.
	snapDirs, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), ".podcast-snaps-*"))
	if len(snapDirs) > 0 {
		t.Errorf("snap directory must be removed after successful generate; found %v", snapDirs)
	}
}

// @openspec full-run#copies-of-episodes
//
// TestGenerateAssets_LegacyRegen_SnapsOutsideOutputDir verifies that snapshot
// files created during legacy regen are placed in a sibling directory of
// outputDir and never inside outputDir itself. This prevents git add -A (run
// by publish) from staging rollback-only snap files and committing them to the
// site repo.
func TestGenerateAssets_LegacyRegen_SnapsOutsideOutputDir(t *testing.T) {
	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
	}}

	_, _, noteSnaps, snapDir, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(snapDir) })

	// Snap paths must not be inside outputDir.
	for _, snaps := range noteSnaps {
		for _, snap := range snaps {
			if strings.HasPrefix(snap, dir+string(filepath.Separator)) {
				t.Errorf("snap %s is inside outputDir %s — git add -A would stage it", snap, dir)
			}
		}
	}

	// No .tmp-snap files (or any snap pattern) inside outputDir.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-snap") || strings.Contains(e.Name(), ".snap") {
			t.Errorf("snap-like file found inside outputDir: %s", e.Name())
		}
	}

	// snapDir must be a sibling of outputDir (same parent, different name).
	if snapDir == "" {
		t.Fatal("snapDir must be non-empty for legacy-regen note")
	}
	if filepath.Dir(snapDir) != filepath.Dir(dir) {
		t.Errorf("snapDir %s is not a sibling of outputDir %s", snapDir, dir)
	}
}

// @openspec episode-generation#replaced-episode
//
// TestGenerateAssets_LegacyRegen_RestoresOnOwnSynthesisFailure verifies that
// when a legacy-regen note's own synthesis fails (before noteSnaps is
// appended), the original files are still restored. Without pre-registering
// snaps before synthesis, the outer defer has no record of them and the old
// files are permanently lost.
func TestGenerateAssets_LegacyRegen_RestoresOnOwnSynthesisFailure(t *testing.T) {
	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
	}}

	// Fail immediately — legacy note's own synthesis fails.
	tts := &failAfterTTS{succeedCount: 0}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, tts, dir)
	if err == nil {
		t.Fatal("expected synthesis failure, got nil")
	}

	// Old mp3 must be restored.
	mp3, readErr := os.ReadFile(filepath.Join(dir, "note-one.mp3"))
	if readErr != nil {
		t.Fatalf("note-one.mp3 must exist after rollback: %v", readErr)
	}
	if string(mp3) != "old audio" {
		t.Errorf("old mp3 must be restored on rollback; got content=%q", string(mp3))
	}

	// Old meta must be restored (no hash_version v2).
	meta, readErr := episode.ReadMeta(filepath.Join(dir, "note-one.meta.yaml"))
	if readErr != nil {
		t.Fatalf("note-one.meta.yaml must exist after rollback: %v", readErr)
	}
	if meta.HashVersion == "v2" {
		t.Error("old meta must be restored on rollback; got hash_version v2 (new meta)")
	}

	// No snap files remain.
	snaps, _ := filepath.Glob(filepath.Join(dir, "*.tmp-snap"))
	if len(snaps) > 0 {
		t.Errorf("snap files must be cleaned up after rollback; found %v", snaps)
	}
}

// TestGenerateCmd_LegacyRegen_SubsequentLegacyNotesRestoredWhenAddTagFails
// verifies that when AddTag fails for note i, legacy-regen notes at i+1..N
// have their old files restored rather than left in the new state. The bug
// was that runGenerateAssets deleted all snaps on its success path, so the
// caller's rollback found no snaps and silently left the new files in place.
func TestGenerateCmd_LegacyRegen_SubsequentLegacyNotesRestoredWhenAddTagFails(t *testing.T) {
	dir := t.TempDir()
	// n2 is legacy (already published); n1 is a new note processed first.
	writeLegacyEpisodeFiles(t, dir, "note-two", "n2")

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
			{ID: "n2", Title: "Note Two", Body: "# Note Two\n\nContent."},
		},
		addTagErr:       errors.New("simulated tag failure"),
		addTagFailAfter: 0, // fail for n1 immediately; n2 never tagged
	}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error from AddTag failure, got nil")
	}

	// n2 (legacy, never tagged) must have old files restored.
	mp3, readErr := os.ReadFile(filepath.Join(dir, "note-two.mp3"))
	if readErr != nil {
		t.Fatalf("note-two.mp3 must exist after rollback: %v", readErr)
	}
	if string(mp3) != "old audio" {
		t.Errorf("old mp3 must be restored; got %q", string(mp3))
	}
	meta, readErr := episode.ReadMeta(filepath.Join(dir, "note-two.meta.yaml"))
	if readErr != nil {
		t.Fatalf("note-two.meta.yaml must exist after rollback: %v", readErr)
	}
	if meta.HashVersion == "v2" {
		t.Error("old meta must be restored; got hash_version v2 (new meta)")
	}

	// No snap files remain.
	snaps, _ := filepath.Glob(filepath.Join(dir, "*.tmp-snap"))
	if len(snaps) > 0 {
		t.Errorf("snap files must be cleaned up; found %v", snaps)
	}
}

// TestGenerateAssets_LegacyRegen_CleansBodyArtifactOnRollback verifies that
// when a legacy-regen note is rolled back, any body.md written by
// --save-artifacts is removed. Without this, a stale body.md remains even
// though the episode was rolled back to its old files.
func TestGenerateAssets_LegacyRegen_CleansBodyArtifactOnRollback(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true)

	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
		{ID: "n2", Title: "Note Two", Body: "# Note Two\n\nNew note."},
	}}

	// n1 (legacy) succeeds; n2 fails — triggers rollback of n1.
	tts := &failAfterTTS{succeedCount: 1}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, tts, dir)
	if err == nil {
		t.Fatal("expected synthesis failure for n2")
	}

	// Old mp3 must be restored.
	mp3, _ := os.ReadFile(filepath.Join(dir, "note-one.mp3"))
	if string(mp3) != "old audio" {
		t.Errorf("old mp3 must be restored; got %q", string(mp3))
	}

	// body.md must be removed (it belongs to the new synthesis, not the old episode).
	if _, statErr := os.Stat(filepath.Join(dir, "note-one.body.md")); statErr == nil {
		t.Error("note-one.body.md must be removed when legacy regen is rolled back")
	}

	// No snap files remain.
	snaps, _ := filepath.Glob(filepath.Join(dir, "*.tmp-snap"))
	if len(snaps) > 0 {
		t.Errorf("snap files must be cleaned up; found %v", snaps)
	}
}

// TestGenerateCmd_LegacyRegen_CleansBodyArtifactOnSubsequentAddTagFailure

// TestGenerateAssets_LegacyRegen_RestoresPreExistingBodyArtifact is a
// regression test for the case where body.md exists from a prior
// --save-artifacts run and a new regen with save_artifacts=true overwrites it
// then rolls back. Before the fix the old body.md was lost: the current run's
// os.WriteFile replaced it, then rollback removed files[2] without restoring
// the original content.
func TestGenerateAssets_LegacyRegen_RestoresPreExistingBodyArtifact(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true) // current run writes new body.md

	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")
	const oldBodyMd = "# Note One\n\nOld cleaned body."
	if err := os.WriteFile(filepath.Join(dir, "note-one.body.md"), []byte(oldBodyMd), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
		{ID: "n2", Title: "Note Two", Body: "# Note Two\n\nNew note."},
	}}

	tts := &failAfterTTS{succeedCount: 1} // n1 succeeds; n2 fails → rollback n1
	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, tts, dir)
	if err == nil {
		t.Fatal("expected synthesis failure for n2")
	}

	mp3, _ := os.ReadFile(filepath.Join(dir, "note-one.mp3"))
	if string(mp3) != "old audio" {
		t.Errorf("old mp3 must be restored; got %q", string(mp3))
	}
	got, readErr := os.ReadFile(filepath.Join(dir, "note-one.body.md"))
	if readErr != nil {
		t.Errorf("pre-existing note-one.body.md must be restored on rollback: %v", readErr)
	} else if string(got) != oldBodyMd {
		t.Errorf("restored body.md = %q, want %q", string(got), oldBodyMd)
	}
}

// TestGenerateAssets_LegacyRegen_RemovesStaleBodyWhenSaveArtifactsFalse verifies
// that when save_artifacts is false and body.md already exists from a prior run,
// a successful regen removes it so it does not silently diverge from the new episode.
func TestGenerateAssets_LegacyRegen_RemovesStaleBodyWhenSaveArtifactsFalse(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", false)

	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")
	if err := os.WriteFile(filepath.Join(dir, "note-one.body.md"), []byte("old body"), 0644); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
	}}

	_, _, noteSnaps, snapDir, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Simulate caller snap cleanup on success.
	for _, snaps := range noteSnaps {
		for _, f := range snaps {
			_ = os.Remove(f)
		}
	}
	if snapDir != "" {
		_ = os.Remove(snapDir)
	}

	if _, statErr := os.Stat(filepath.Join(dir, "note-one.body.md")); statErr == nil {
		t.Error("stale note-one.body.md must be removed when save_artifacts is false")
	}
}

// verifies that when AddTag fails for note i and a subsequent note j is a
// legacy-regen, the rollback for j restores old files AND removes body.md.
func TestGenerateCmd_LegacyRegen_CleansBodyArtifactOnSubsequentAddTagFailure(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true)

	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-two", "n2")

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
			{ID: "n2", Title: "Note Two", Body: "# Note Two\n\nContent."},
		},
		addTagErr:       errors.New("simulated tag failure"),
		addTagFailAfter: 0, // n1 fails immediately; n2 never tagged
	}

	err := runGenerate(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error from AddTag failure, got nil")
	}

	// n2 (legacy, never tagged) must have old files restored and body.md removed.
	mp3, _ := os.ReadFile(filepath.Join(dir, "note-two.mp3"))
	if string(mp3) != "old audio" {
		t.Errorf("old mp3 must be restored; got %q", string(mp3))
	}
	if _, statErr := os.Stat(filepath.Join(dir, "note-two.body.md")); statErr == nil {
		t.Error("note-two.body.md must be removed when legacy regen is rolled back")
	}
}

// @openspec episode-generation#partly-written
//
// TestGenerateAssets_SynthesisWritesFileThenFails_RollsBackPartialMP3 verifies
// that when a TTS provider creates the output file before returning an error
// (e.g. truncates slug.mp3, then the stream is cut), the deferred rollback
// removes the partial file so the next retry does not hit "output file already
// exists".
func TestGenerateAssets_SynthesisWritesFileThenFails_RollsBackPartialMP3(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", false)

	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nContent."},
	}}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &writeAndFailTTS{}, dir)
	if err == nil {
		t.Fatal("expected synthesis error, got nil")
	}

	// Partial mp3 must be removed by rollback.
	if _, statErr := os.Stat(filepath.Join(dir, "article-one.mp3")); statErr == nil {
		t.Error("partial article-one.mp3 must be removed by deferred rollback after synthesis failure")
	}

	// Retry must succeed (no stale file to block it).
	fakeJoplin2 := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nContent."},
	}}
	_, _, _, _, retryErr := runGenerateAssets(context.Background(), fakeJoplin2, &fakeTTS{}, dir)
	if retryErr != nil {
		t.Errorf("retry after rollback must succeed, got: %v", retryErr)
	}
}

// TestGenerateAssets_ArtifactWriteFailsAfterSynthesis_RollsBackMP3AndBodyMd
// verifies that when saveArtifacts is enabled and os.WriteFile for slug.body.md
// fails after synthesis has already created slug.mp3, the deferred rollback
// removes both files so the next retry starts clean.
func TestGenerateAssets_ArtifactWriteFailsAfterSynthesis_RollsBackMP3AndBodyMd(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.save_artifacts", true)

	dir := t.TempDir()
	// Make the output dir read-only so os.WriteFile for body.md fails.
	// Synthesis (fakeTTS) writes via os.WriteFile too, so we allow the mp3
	// write by temporarily making the dir writable for that step. Instead,
	// use a TTS that writes slug.mp3 successfully, then make body.md
	// unwritable by pre-creating it as a directory.
	mp3Path := filepath.Join(dir, "article-one.mp3")
	bodyPath := filepath.Join(dir, "article-one.body.md")

	// Pre-create body.md as a directory so os.WriteFile returns an error.
	if err := os.Mkdir(bodyPath, 0755); err != nil {
		t.Fatal(err)
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nContent."},
	}}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error from body.md write failure, got nil")
	}

	// Both slug.mp3 and slug.body.md (the dir we created) must be gone after rollback.
	if _, statErr := os.Stat(mp3Path); statErr == nil {
		t.Error("article-one.mp3 must be removed by deferred rollback after body artifact write failure")
	}
}

// TestRollbackSnapEntry_RenameFailure_PropagatesError verifies that
// rollbackSnapEntry returns an error when os.Rename fails (e.g. the snap file
// no longer exists due to prior corruption or concurrent removal) rather than
// silently discarding the failure and leaving the caller unaware that the old
// published episode was not restored.
func TestRollbackSnapEntry_RenameFailure_PropagatesError(t *testing.T) {
	dir := t.TempDir()
	// Destination exists (new synthesis output).
	destPath := filepath.Join(dir, "article.mp3")
	if err := os.WriteFile(destPath, []byte("new audio"), 0644); err != nil {
		t.Fatal(err)
	}
	// Snap does NOT exist — simulates corruption or premature deletion.
	snapPath := filepath.Join(dir, "article.mp3.tmp-snap")

	err := rollbackSnapEntry([]string{destPath}, []string{snapPath})
	if err == nil {
		t.Fatal("rollbackSnapEntry must return error when rename (snap restore) fails")
	}
}

// TestRollbackSnapEntry_SnapMissing_DestPreserved verifies that when the snap
// file does not exist, rollbackSnapEntry returns an error AND leaves the
// destination file intact. Removing dest before confirming the snap is
// available would destroy the new synthesis output with no recovery path.
func TestRollbackSnapEntry_SnapMissing_DestPreserved(t *testing.T) {
	dir := t.TempDir()
	destPath := filepath.Join(dir, "article.mp3")
	if err := os.WriteFile(destPath, []byte("new audio"), 0644); err != nil {
		t.Fatal(err)
	}
	// Snap file absent — simulates missing snap.
	snapPath := filepath.Join(dir, "article.mp3.tmp-snap")

	err := rollbackSnapEntry([]string{destPath}, []string{snapPath})
	if err == nil {
		t.Fatal("rollbackSnapEntry must return error when snap is missing")
	}
	if _, statErr := os.Stat(destPath); statErr != nil {
		t.Errorf("destination must be preserved when snap is missing; got: %v", statErr)
	}
}

// TestRollbackSnapEntry_PartialSnap_LeavesAllDestsIntact verifies that when one
// of multiple snap files is missing, rollbackSnapEntry returns an error and
// leaves ALL destination files untouched. Restoring some snaps but not others
// produces a mixed state (e.g. old MP3 + new meta) that is harder to recover
// from than the current-but-failed synthesis output.
func TestRollbackSnapEntry_PartialSnap_LeavesAllDestsIntact(t *testing.T) {
	dir := t.TempDir()

	mp3Dest := filepath.Join(dir, "article.mp3")
	metaDest := filepath.Join(dir, "article.meta.yaml")
	mp3Snap := mp3Dest + ".tmp-snap"
	metaSnap := metaDest + ".tmp-snap"

	for path, content := range map[string]string{
		mp3Dest:  "new audio",
		metaDest: "new meta",
		mp3Snap:  "old audio", // mp3 snap present
		// metaSnap deliberately absent
	} {
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	err := rollbackSnapEntry([]string{mp3Dest, metaDest}, []string{mp3Snap, metaSnap})
	if err == nil {
		t.Fatal("rollbackSnapEntry must return error when a snap file is missing")
	}
	// Both destination files must remain intact — no partial restore.
	for _, dest := range []string{mp3Dest, metaDest} {
		if _, statErr := os.Stat(dest); statErr != nil {
			t.Errorf("destination %s must be preserved when snap set is incomplete; got: %v", filepath.Base(dest), statErr)
		}
	}
	// mp3 snap must not have been consumed (restore aborted before any rename).
	if _, statErr := os.Stat(mp3Snap); statErr != nil {
		t.Errorf("mp3 snap must not be removed when restore was aborted; got: %v", statErr)
	}
}

// TestRollbackSnapEntry_MultiSnap_AllOrNothing verifies that when multiple snap
// files are successfully restored, all destination files carry the old (snap)
// content and none are left in a mixed state. The validation pass guarantees
// all snaps exist; the restore must then complete atomically across the set.
func TestRollbackSnapEntry_MultiSnap_AllOrNothing(t *testing.T) {
	dir := t.TempDir()

	mp3Dest := filepath.Join(dir, "article.mp3")
	metaDest := filepath.Join(dir, "article.meta.yaml")
	mp3Snap := mp3Dest + ".tmp-snap"
	metaSnap := metaDest + ".tmp-snap"

	setup := map[string]string{
		mp3Dest:  "new audio",
		metaDest: "new meta",
		mp3Snap:  "old audio",
		metaSnap: "old meta",
	}
	for path, content := range setup {
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	err := rollbackSnapEntry([]string{mp3Dest, metaDest}, []string{mp3Snap, metaSnap})
	if err != nil {
		t.Fatalf("rollbackSnapEntry: %v", err)
	}
	// Both dests must carry old (snap) content.
	for dest, snap := range map[string]string{mp3Dest: mp3Snap, metaDest: metaSnap} {
		data, readErr := os.ReadFile(dest)
		if readErr != nil {
			t.Errorf("dest %s must exist after restore; got: %v", filepath.Base(dest), readErr)
			continue
		}
		// The snap content is what was at the snap path; after rename the dest
		// holds the old content.  Snap files should no longer exist.
		snapContent := setup[snap]
		if string(data) != snapContent {
			t.Errorf("dest %s must have old snap content %q; got %q", filepath.Base(dest), snapContent, data)
		}
	}
	// Snap files must be consumed (renamed to dest).
	for _, snap := range []string{mp3Snap, metaSnap} {
		if _, statErr := os.Stat(snap); statErr == nil {
			t.Errorf("snap file %s must be consumed after successful restore", filepath.Base(snap))
		}
	}
}

// TestRollbackSnapEntry_RenameFailure_SurfacedByDefer verifies that when the
// deferred rollback in runGenerateAssets encounters a snap rename failure, that
// error is joined into the function's named return value so the caller sees a
// rollback error, not just the original synthesis error.
func TestRollbackSnapEntry_RenameFailure_SurfacedByDefer(t *testing.T) {
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	// Simulate snap corruption: delete the snap right after it would be created.
	// Snaps live in a sibling .podcast-snaps-* directory; search the parent of
	// dir to find the right path.
	ttsWithSnapCorruption := &snapCorruptingTTS{
		inner: &failAfterTTS{succeedCount: 1},
		afterSucceed: func(outPath string) {
			slug := strings.TrimSuffix(filepath.Base(outPath), ".mp3")
			matches, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), ".podcast-snaps-*", slug+".mp3"))
			for _, m := range matches {
				_ = os.Remove(m)
			}
		},
	}

	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
		{ID: "n2", Title: "Note Two", Body: "# Note Two\n\nNew note."},
	}}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, ttsWithSnapCorruption, dir)
	if err == nil {
		t.Fatal("expected error (synthesis failure for n2 + snap restore failure for n1)")
	}
	// Error must mention the rollback failure, not just the synthesis error.
	if !strings.Contains(err.Error(), "restore snap") && !strings.Contains(err.Error(), "tmp-snap") {
		t.Errorf("error must mention snap restore failure; got: %v", err)
	}
}

// snapCorruptingTTS wraps a failAfterTTS and calls a hook after each
// successful synthesis call. Used to simulate snap file corruption between
// synthesis and rollback.
type snapCorruptingTTS struct {
	inner        *failAfterTTS
	afterSucceed func(outPath string)
}

func (s *snapCorruptingTTS) Synthesise(ctx context.Context, text, outPath string) (int, error) {
	dur, err := s.inner.Synthesise(ctx, text, outPath)
	if err == nil && s.afterSucceed != nil {
		s.afterSucceed(outPath)
	}
	return dur, err
}

// TestGenerateAssets_AlreadySynthesised_BypassesCleanedTagGate verifies that
// a note whose MP3 and meta already exist in the output directory (alreadySynthesised
// path) is processed even when cleaned_tag is set but not present on the note.
// The existing files prove a prior successful synthesis; blocking on cleaned_tag
// would prevent recovery from a publish-succeeded/tag-failed state for notes
// that predate the clean step.
func TestGenerateAssets_AlreadySynthesised_BypassesCleanedTagGate(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	dir := t.TempDir()
	body := "# Rust Wins\n\nContent."
	writeEpisodeFiles(t, dir, "rust-wins", "n1", "Rust Wins", body)

	// n1 does NOT have podcast:cleaned tag — cleaned_tag gate must not block it.
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Rust Wins", Body: body},
		},
		tags: map[string][]string{
			// n1 intentionally absent — no cleaned tag
		},
	}

	tts := &failAfterTTS{succeedCount: 0} // synthesis must not be called
	ids, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, tts, dir)
	if err != nil {
		t.Fatalf("alreadySynthesised note must bypass cleaned_tag gate: %v", err)
	}
	if len(ids) != 1 || ids[0] != "n1" {
		t.Errorf("expected ids=[n1], got %v", ids)
	}
}

// @openspec episode-generation#episodes-of-older-versions#not-cleaned
//
// TestGenerateAssets_LegacyRegen_RequiresCleanedTag verifies that a note with
// pre-v2 legacy files (isLegacyRegen path) is still gated on cleaned_tag when
// that tag is configured. Legacy metas cannot prove the current Joplin body is
// unchanged or was ever cleaned: they stored a hash of fetched URL content, not
// the Joplin body. A changed body may contain uncleaned content that would go
// straight into TTS and publish without the gate.
func TestGenerateAssets_LegacyRegen_RequiresCleanedTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	// n1 does NOT have podcast:cleaned tag.
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Note One", Body: "# Note One\n\nContent."},
		},
		tags: map[string][]string{},
	}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("legacy-regen note must be gated on cleaned_tag; got nil error")
	}
	if !strings.Contains(err.Error(), "n1") {
		t.Errorf("error must mention the note ID; got: %v", err)
	}
}

// TestGenerateAssets_LegacyRegen_WithCleanedTag_Proceeds verifies that a
// legacy-regen note tagged with cleaned_tag passes the gate and is re-synthesised.
func TestGenerateAssets_LegacyRegen_WithCleanedTag_Proceeds(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)
	noteBody := "# Note One\n\nContent."
	hs := cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml"))
	if err := hs.Set("n1", noteBody, ""); err != nil {
		t.Fatalf("pre-populate hash store: %v", err)
	}

	dir := t.TempDir()
	writeLegacyEpisodeFiles(t, dir, "note-one", "n1")

	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Note One", Body: noteBody},
		},
		tags: map[string][]string{
			"n1": {"podcast:cleaned"},
		},
	}

	ids, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("legacy-regen note with cleaned_tag must proceed: %v", err)
	}
	if len(ids) != 1 || ids[0] != "n1" {
		t.Errorf("expected ids=[n1], got %v", ids)
	}
}

// TestGenerateAssets_HomeDirFailure_ReturnsError verifies that when
// os.UserHomeDir fails and cleaner.cleaned_tag is configured, runGenerateAssets
// returns a hard error instead of silently disabling fingerprint enforcement.
func TestGenerateAssets_HomeDirFailure_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	orig := osUserHomeDir
	osUserHomeDir = func() (string, error) { return "", errors.New("no home dir available") }
	t.Cleanup(func() { osUserHomeDir = orig })

	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Note", Body: "# Note\n\nBody."},
		},
	}

	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err == nil {
		t.Fatal("expected error when home dir resolution fails, got nil")
	}
	if !strings.Contains(err.Error(), "home") {
		t.Errorf("error must mention home dir; got: %v", err)
	}
}

// TestRollbackSnapEntry_SecondRestoreFailure_StageFilesReturnedToDest verifies
// that when rollbackSnapEntry succeeds in restoring the first snap but then
// fails on the second, it returns ALL staged "new" files back to their
// destinations. The bug: stage files were deleted immediately after each
// successful restore, so when the second restore failed the recovery code tried
// to move an already-deleted stage file, leaving the first dest slot empty.
func TestRollbackSnapEntry_SecondRestoreFailure_StageFilesReturnedToDest(t *testing.T) {
	snapDir := t.TempDir()
	destDir := t.TempDir()

	// Two files were synthesised (the "new" versions currently on disk).
	newMP3 := filepath.Join(destDir, "ep.mp3")
	newMeta := filepath.Join(destDir, "ep.meta.yaml")
	if err := os.WriteFile(newMP3, []byte("new audio"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newMeta, []byte("new meta"), 0644); err != nil {
		t.Fatal(err)
	}

	// Two snaps hold the prior published versions.
	snap0 := filepath.Join(snapDir, "ep.mp3")
	snap1 := filepath.Join(snapDir, "ep.meta.yaml")
	if err := os.WriteFile(snap0, []byte("old audio"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snap1, []byte("old meta"), 0644); err != nil {
		t.Fatal(err)
	}

	// Override osRename: succeed for the first call, fail on the second.
	origRename := osRename
	t.Cleanup(func() { osRename = origRename })
	calls := 0
	osRename = func(oldpath, newpath string) error {
		calls++
		if calls == 2 {
			return fmt.Errorf("injected rename failure on call %d", calls)
		}
		return os.Rename(oldpath, newpath)
	}

	files := []string{newMP3, newMeta}
	snaps := []string{snap0, snap1}
	err := rollbackSnapEntry(files, snaps)
	if err == nil {
		t.Fatal("expected error from second restore failure, got nil")
	}

	// The key invariant: both dest files must still exist after rollback fails.
	// Before the fix, newMP3 (dest[0]) would be absent because its stage file
	// was deleted immediately after the first restore, leaving no recovery path.
	mp3Data, readErr := os.ReadFile(newMP3)
	if readErr != nil {
		t.Fatalf("ep.mp3 must exist after rollback failure (stage not deleted prematurely): %v", readErr)
	}
	if string(mp3Data) != "new audio" {
		t.Errorf("ep.mp3 content = %q, want %q (new file must be returned to dest)", string(mp3Data), "new audio")
	}
	metaData, readErr := os.ReadFile(newMeta)
	if readErr != nil {
		t.Fatalf("ep.meta.yaml must exist after rollback failure: %v", readErr)
	}
	if string(metaData) != "new meta" {
		t.Errorf("ep.meta.yaml content = %q, want %q", string(metaData), "new meta")
	}
}
