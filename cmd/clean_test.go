package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/articlecleaner"
	articlecleaner_rules "github.com/user/podcast-creator/internal/articlecleaner/rules"
	"github.com/user/podcast-creator/internal/cleanhash"
	"github.com/user/podcast-creator/internal/joplin"
)

// cleanFakeClient extends fakeClient with UpdateNoteBody and CreateBackupNote.
type cleanFakeClient struct {
	fakeClient
	tags               map[string][]string // noteID → tags list
	bodies             map[string]string   // current body per noteID
	backupNotes        map[string]string   // backupID → body
	backupOpts         []joplin.BackupOpts // opts passed to each CreateBackupNote call
	lastPutID          string
	lastPutBody        string
	backupErr          error    // non-nil causes CreateBackupNote to return this error
	updateErr          error    // non-nil causes UpdateNoteBody to return this error
	addTagErrFor       string   // when non-empty, AddTag returns an error for this tag name
	deletedIDs         []string // note IDs passed to DeleteNote
	rawBackupBodies    []string // FindRawBackupBodies return value
	rawBackupBodiesErr error    // non-nil causes FindRawBackupBodies to return this error
}

func (c *cleanFakeClient) GetNote(_ context.Context, noteID string) (joplin.Note, error) {
	for _, n := range c.queuedNotes {
		if n.ID == noteID {
			if body, ok := c.bodies[noteID]; ok {
				n.Body = body
			}
			return n, nil
		}
	}
	return joplin.Note{}, fmt.Errorf("note %s not found", noteID)
}

func (c *cleanFakeClient) HasTag(_ context.Context, noteID, tag string) (bool, error) {
	for _, t := range c.tags[noteID] {
		if t == tag {
			return true, nil
		}
	}
	return false, nil
}

func (c *cleanFakeClient) DeleteNote(_ context.Context, noteID string) error {
	c.deletedIDs = append(c.deletedIDs, noteID)
	return nil
}

func (c *cleanFakeClient) FindRawBackupBodies(_ context.Context, _, _ string) ([]string, error) {
	return c.rawBackupBodies, c.rawBackupBodiesErr
}

func (c *cleanFakeClient) UpdateNoteBody(_ context.Context, noteID, body string) error {
	if c.updateErr != nil {
		return c.updateErr
	}
	c.lastPutID = noteID
	c.lastPutBody = body
	if c.bodies == nil {
		c.bodies = make(map[string]string)
	}
	c.bodies[noteID] = body
	return nil
}

func (c *cleanFakeClient) CreateBackupNote(_ context.Context, _ string, body string, opts joplin.BackupOpts) (string, error) {
	if c.backupErr != nil {
		return "", c.backupErr
	}
	id := "backup-1"
	if c.backupNotes == nil {
		c.backupNotes = make(map[string]string)
	}
	c.backupNotes[id] = body
	c.backupOpts = append(c.backupOpts, opts)
	return id, nil
}

func (c *cleanFakeClient) AddTag(_ context.Context, noteID, tagName string) error {
	if c.addTagErrFor != "" && tagName == c.addTagErrFor {
		return fmt.Errorf("add tag %q: simulated failure", tagName)
	}
	if c.tags == nil {
		c.tags = make(map[string][]string)
	}
	c.tags[noteID] = append(c.tags[noteID], tagName)
	return nil
}

// fakeHTMLFetcher returns configurable HTML per URL.
type fakeHTMLFetcher struct {
	html string
	err  error
}

func (f *fakeHTMLFetcher) FetchHTML(_ context.Context, _ string) (string, error) {
	return f.html, f.err
}

func newCleanFakeClient(notes ...joplin.Note) *cleanFakeClient {
	c := &cleanFakeClient{
		bodies: make(map[string]string),
		tags:   make(map[string][]string),
	}
	c.queuedNotes = notes
	for _, n := range notes {
		c.bodies[n.ID] = n.Body
	}
	return c
}

const simpleArticleHTML = `<html><body>
<article class="post">
<h1>Clean Article</h1>
<p>This is a well-formed article body with useful content for testing.</p>
</article>
</body></html>`

// TestCleanCmd_FlagsDefined verifies required flags exist.
func TestCleanCmd_FlagsDefined(t *testing.T) {
	for _, flag := range []string{"force", "backup", "dry-run", "rules-dir"} {
		if f := cleanCmd.Flags().Lookup(flag); f == nil {
			t.Errorf("--%s flag not registered on clean command", flag)
		}
	}
}

// TestCleanCmd_QueuedFlagDefined verifies --queued flag exists.
func TestCleanCmd_QueuedFlagDefined(t *testing.T) {
	if f := cleanCmd.Flags().Lookup("queued"); f == nil {
		t.Error("--queued flag not registered on clean command")
	}
}

// @openspec article-cleaning#written-by-hand
//
// TestCleanCmd_EmptyRuleSet_ManualNote_IsTagged verifies that cleanCmd.RunE
// tags a manual note (no source_url) as cleaned even when no rule files are
// loaded. An upfront validateRules call was previously blocking this valid
// flow: manual notes do not need rules and should always pass through.
// The test spins up a minimal fake Joplin server so cleanCmd.RunE can
// complete the full cleanNote path. HOME is redirected to a fresh temp dir
// so loadRuleSet finds no rules.
func TestCleanCmd_EmptyRuleSet_ManualNote_IsTagged(t *testing.T) {
	t.Cleanup(viper.Reset)
	t.Setenv("HOME", t.TempDir()) // no ~/.podcast/rules

	var tagged bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tags"):
			// HasTag: note has no tags yet.
			enc(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/notes/"):
			// GetNote: manual note (no source_url).
			enc(map[string]any{"id": "n1", "title": "Manual", "body": "content", "source_url": ""})
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			// AddTag → findTagIDs: tag does not exist yet.
			enc(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/tags":
			// AddTag → create tag.
			enc(map[string]any{"id": "tag-1", "title": "podcast:cleaned"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tags/") && strings.HasSuffix(r.URL.Path, "/notes"):
			// AddTag → link note.
			tagged = true
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	viper.Set("joplin.api_token", "fake-token")
	viper.Set("joplin.api_url", srv.URL)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	cleanCmd.SetContext(context.Background())
	t.Cleanup(func() { cleanCmd.SetContext(context.TODO()) })

	if err := cleanCmd.RunE(cleanCmd, []string{"n1"}); err != nil {
		t.Fatalf("manual note must be tagged even with no rules loaded; got: %v", err)
	}
	if !tagged {
		t.Error("AddTag must be called to mark the manual note as cleaned")
	}
}

// @openspec article-cleaning#named-twice
//
// TestRunClean_DeduplicatesNoteIDs verifies that duplicate note IDs in noteIDs
// are processed exactly once. With --force and --backup, processing a note
// twice creates a duplicate raw-backup of the already-cleaned body.
func TestRunClean_DeduplicatesNoteIDs(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs:     []string{"n1", "n1", "n1"}, // duplicates simulate positional + --queued overlap
		force:       true,
		backup:      true,
		rulesLoaded: ruleSet.Len(),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// With dedup, backup must be created exactly once.
	if len(client.backupOpts) != 1 {
		t.Errorf("CreateBackupNote called %d times; want exactly 1 (dedup missing)", len(client.backupOpts))
	}
}

// @openspec article-cleaning#no-notes
//
// TestRunClean_NoTargets_ReturnsError verifies that runClean returns an error
// when called with an empty noteIDs slice. In automation a targeting mistake
// (wrong flag, empty queue) must not look like a successful clean run.
func TestRunClean_NoTargets_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	client := newCleanFakeClient()
	err := runClean(context.Background(), client, articlecleaner.NoOpCleaner{}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: nil,
	})
	if err == nil {
		t.Fatal("runClean must return error when noteIDs is empty")
	}
}

// @openspec article-cleaning#unchanged
//
// TestRunClean_SkipsAlreadyCleanedNotes verifies no-op when podcast:cleaned present.
func TestRunClean_SkipsAlreadyCleanedNotes(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Already Cleaned", Body: "clean body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.tags["n1"] = []string{"podcast:cleaned"}

	c := articlecleaner.NoOpCleaner{}
	ff := &fakeHTMLFetcher{}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// No PUT should have been issued.
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody called on already-cleaned note; got noteID=%q", client.lastPutID)
	}
}

// @openspec article-cleaning#cleaned
//
// TestRunClean_WritesCleanedBodyAndTag verifies a successful clean writes back.
func TestRunClean_WritesCleanedBodyAndTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	// Use a real rule set so the cleaner processes the HTML.
	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.lastPutID != "n1" {
		t.Errorf("UpdateNoteBody not called for n1; lastPutID=%q", client.lastPutID)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Errorf("podcast:cleaned tag not added; tags=%v", client.tags["n1"])
	}
	if strings.Contains(client.lastPutBody, "<html>") {
		t.Errorf("written body should be markdown, not HTML; got: %q", client.lastPutBody)
	}
}

// @openspec article-cleaning#no-rule-for-the-site
//
// TestRunClean_NoRule_DoesNotWrite verifies no body write when no rule matches,
// but podcast:cleaned IS added so the generate gate can pass the note through.
func TestRunClean_NoRule_DoesNotWrite(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://unknown-host.io/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: "<html><body><p>content</p></body></html>"}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: ruleSet.Len(),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody must not be called when no rule matches; lastPutID=%q", client.lastPutID)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("podcast:cleaned must be added even when no rule matches so generate can process the note")
	}
}

// TestRunClean_NoContent_ReturnsError verifies that when a rule matches the
// source URL but both HTML and Markdown are empty (FailureReason "no_content"),
// runClean surfaces an error and does NOT tag the note as cleaned. Silently
// tagging it would let the note bypass the cleaning gate and fail during
// generation with no useful content.
func TestRunClean_NoContent_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_content"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("expected error for no_content failure reason, got nil")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Error("podcast:cleaned must NOT be added when cleaner reports no_content")
	}
}

// @openspec article-cleaning#dry-run
//
// TestRunClean_DryRun_DoesNotWrite verifies --dry-run produces no Joplin writes.
func TestRunClean_DryRun_DoesNotWrite(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
		dryRun:  true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.lastPutID != "" {
		t.Errorf("--dry-run must not call UpdateNoteBody; lastPutID=%q", client.lastPutID)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Error("--dry-run must not add podcast:cleaned tag")
	}
}

// @openspec article-cleaning#dry-run-finds-a-problem
//
// TestRunClean_DryRun_MarkdownOnly_ReportsBackupTagError verifies that a dry
// run on a markdown-only path fails with the same preflight error as a real
// run when cleaner.raw_backup_tag is unset. The dry run must not silently
// succeed while the real run would immediately fail.
func TestRunClean_DryRun_MarkdownOnly_ReportsBackupTagError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	// raw_backup_tag deliberately unset

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
		dryRun:  true,
	})
	if err == nil {
		t.Fatal("--dry-run on markdown-only path must fail when raw_backup_tag is unset")
	}
	if !strings.Contains(err.Error(), "raw_backup_tag") {
		t.Errorf("error must mention raw_backup_tag; got: %v", err)
	}
}

// @openspec article-cleaning#dry-run-finds-a-problem
//
// TestRunClean_DryRun_OutputEqualsBody_NoBackup_ReturnsError verifies that
// --dry-run performs the same safety checks as a real run when output==body.
// On a markdown-only path with no existing backup, the real run errors with
// "no raw backup found"; dry-run must surface the same error rather than
// returning nil and falsely reporting success.
func TestRunClean_DryRun_OutputEqualsBody_NoBackup_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "some body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// No backups exist.

	// Cleaner echoes the body — output == note.Body, triggering the output-equals-body branch.
	c := markdownMapCleaner{"some body": "some body"}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs:     []string{"n1"},
		backup:      true,
		dryRun:      true,
		rulesLoaded: 1,
	})
	if err == nil {
		t.Fatal("--dry-run must return error when output==body and no raw backup found (same as real run)")
	}
}

// @openspec article-cleaning#forced-again
//
// TestRunClean_Force_ReCleansAlreadyCleaned verifies --force re-fetches and re-cleans.
func TestRunClean_Force_ReCleansAlreadyCleaned(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "already cleaned body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.tags["n1"] = []string{"podcast:cleaned"}

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
		force:   true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.lastPutID != "n1" {
		t.Errorf("--force should re-clean and write; lastPutID=%q", client.lastPutID)
	}
}

// @openspec raw-backups#before-replacing
//
// TestRunClean_Backup_CreatesBackupNote verifies --backup creates a duplicate.
func TestRunClean_Backup_CreatesBackupNote(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupNotes) == 0 {
		t.Error("--backup should create a backup note")
	}
	// Backup body must not equal the cleaned body.
	for _, backupBody := range client.backupNotes {
		if backupBody == client.lastPutBody {
			t.Error("backup body must not equal the cleaned body (invariant: backup = raw input)")
		}
	}
}

// @openspec article-cleaning#written-by-hand
//
// TestRunClean_NoSourceURL_DoesNotWrite verifies that a note without a source
// URL is not rewritten but IS tagged cleaned so the generate gate can pass it.
func TestRunClean_NoSourceURL_DoesNotWrite(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Sourceless", Body: "body without url"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.lastPutID != "" {
		t.Errorf("sourceless note must not trigger a write; lastPutID=%q", client.lastPutID)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("sourceless note must get podcast:cleaned so generate can process it")
	}
}

// loadTestRuleSet loads the rules from internal/articlecleaner/testdata/rules.
// Note: this path is relative to the cmd package; we need to navigate up.
func loadTestRuleSet(t *testing.T) *articlecleaner_rules.Set {
	t.Helper()
	set, err := articlecleaner_rules.Load([]string{"../internal/articlecleaner/testdata/rules"})
	if err != nil {
		t.Fatalf("load test rules: %v", err)
	}
	return set
}

// errorCleanClient wraps cleanFakeClient and injects GetNote errors for specific IDs.
type errorCleanClient struct {
	*cleanFakeClient
	failIDs map[string]bool
}

func (c *errorCleanClient) GetNote(ctx context.Context, noteID string) (joplin.Note, error) {
	if c.failIDs[noteID] {
		return joplin.Note{}, fmt.Errorf("injected GetNote failure for %s", noteID)
	}
	return c.cleanFakeClient.GetNote(ctx, noteID)
}

// @openspec article-cleaning#some-fail
//
// TestRunClean_ReturnsErrorWhenAnyNoteFails verifies that per-note failures
// are surfaced as a non-nil return value so automation can detect them.
func TestRunClean_ReturnsErrorWhenAnyNoteFails(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	n1 := joplin.Note{ID: "n1", Title: "OK Note", Body: "body", SourceURL: "https://example.com/article"}
	n2 := joplin.Note{ID: "n2", Title: "Bad Note", Body: "body", SourceURL: "https://example.com/article"}
	base := newCleanFakeClient(n1, n2)
	client := &errorCleanClient{
		cleanFakeClient: base,
		failIDs:         map[string]bool{"n2": true},
	}

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1", "n2"},
	})
	if err == nil {
		t.Fatal("runClean must return non-nil error when a note fails")
	}
}

// @openspec article-cleaning#some-fail
//
// TestRunClean_ProcessesAllNotesEvenOnPartialFailure verifies that a per-note
// failure does not abort processing of the remaining notes.
func TestRunClean_ProcessesAllNotesEvenOnPartialFailure(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	n1 := joplin.Note{ID: "n1", Title: "OK Note", Body: "body", SourceURL: "https://example.com/article"}
	n2 := joplin.Note{ID: "n2", Title: "Bad Note", Body: "body", SourceURL: "https://example.com/article"}
	base := newCleanFakeClient(n1, n2)
	client := &errorCleanClient{
		cleanFakeClient: base,
		failIDs:         map[string]bool{"n2": true},
	}

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	_ = runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n2", "n1"},
	})
	// n1 must still have been cleaned despite n2 failing first.
	if client.lastPutID != "n1" {
		t.Errorf("n1 must be cleaned even when n2 fails; lastPutID=%q", client.lastPutID)
	}
}

// @openspec raw-backups#tags
//
// TestRunClean_Backup_StripsAllWorkflowTags verifies that when --backup is used
// all workflow tags (queued, published, cleaned, raw-backup) are stripped from
// the backup note so it is never re-processed by clean or generate.
func TestRunClean_Backup_StripsAllWorkflowTags(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")
	viper.Set("joplin.tag_queued", "podcast:queued")
	viper.Set("joplin.tag_published", "podcast:published")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupOpts) == 0 {
		t.Fatal("CreateBackupNote was not called")
	}

	opts := client.backupOpts[0]
	wantStripped := []string{"podcast:queued", "podcast:published", "podcast:cleaned", "podcast:raw-backup"}
	stripped := make(map[string]bool, len(opts.StripTags))
	for _, tag := range opts.StripTags {
		stripped[tag] = true
	}
	for _, want := range wantStripped {
		if !stripped[want] {
			t.Errorf("StripTags must include %q; got %v", want, opts.StripTags)
		}
	}
}

// @openspec cleaning-rules#beside-the-config
//
// TestLoadRuleSet_LoadsRulesNextToConfigFile verifies that a rules/ dir
// adjacent to the loaded config file is included at layer 2.
func TestLoadRuleSet_LoadsRulesNextToConfigFile(t *testing.T) {
	t.Cleanup(viper.Reset)

	// Create a temp config dir with a rules/ subdirectory containing a rule.
	cfgDir := t.TempDir()
	rulesDir := filepath.Join(cfgDir, "rules")
	if err := os.MkdirAll(rulesDir, 0755); err != nil {
		t.Fatal(err)
	}
	rule := "domain: cfg-site.com\nmatch:\n  hosts:\n    - cfg-site.com\n"
	if err := os.WriteFile(filepath.Join(rulesDir, "cfg-site.com.yaml"), []byte(rule), 0644); err != nil {
		t.Fatal(err)
	}

	cfgFile := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(cfgFile, []byte("output:\n  dir: .\n"), 0644); err != nil {
		t.Fatal(err)
	}
	viper.SetConfigFile(cfgFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}

	set, err := loadRuleSet("")
	if err != nil {
		t.Fatalf("loadRuleSet: %v", err)
	}
	if set.Match("https://cfg-site.com/article") == nil {
		t.Error("rule from config-adjacent rules/ dir must be loaded")
	}
}

// @openspec cleaning-rules#from-a-setting
//
// TestLoadRuleSet_HonorsCleanerRulesDirKey verifies that cleaner.rules_dir
// config key is included at layer 3 (above config-dir rules).
func TestLoadRuleSet_HonorsCleanerRulesDirKey(t *testing.T) {
	t.Cleanup(viper.Reset)

	rulesDir := t.TempDir()
	rule := "domain: custom-site.com\nmatch:\n  hosts:\n    - custom-site.com\n"
	if err := os.WriteFile(filepath.Join(rulesDir, "custom-site.com.yaml"), []byte(rule), 0644); err != nil {
		t.Fatal(err)
	}
	viper.Set("cleaner.rules_dir", rulesDir)

	set, err := loadRuleSet("")
	if err != nil {
		t.Fatalf("loadRuleSet: %v", err)
	}
	if set.Match("https://custom-site.com/article") == nil {
		t.Error("rule from cleaner.rules_dir must be loaded")
	}
}

// @openspec cleaning-rules#same-site-twice
//
// TestLoadRuleSet_CLIFlagTakesHighestPrecedence verifies --rules-dir (extraDir)
// overrides same-domain rules from lower layers via tombstone or re-definition.
func TestLoadRuleSet_CLIFlagTakesHighestPrecedence(t *testing.T) {
	t.Cleanup(viper.Reset)

	rulesDir := t.TempDir()
	rule := "domain: override-site.com\nmatch:\n  hosts:\n    - override-site.com\n"
	if err := os.WriteFile(filepath.Join(rulesDir, "override-site.com.yaml"), []byte(rule), 0644); err != nil {
		t.Fatal(err)
	}

	set, err := loadRuleSet(rulesDir)
	if err != nil {
		t.Fatalf("loadRuleSet: %v", err)
	}
	if set.Match("https://override-site.com/article") == nil {
		t.Error("rule from --rules-dir (extraDir) must be loaded")
	}
}

// @openspec cleaning-rules#named-folder-not-there
//
// TestLoadRuleSet_CLIFlag_MissingDir_ReturnsError verifies that loadRuleSet
// returns an error when --rules-dir points to a nonexistent path, instead of
// silently skipping it and applying the wrong (or empty) rule set.
func TestLoadRuleSet_CLIFlag_MissingDir_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	_, err := loadRuleSet("/does/not/exist/rules")
	if err == nil {
		t.Fatal("loadRuleSet must return error for nonexistent --rules-dir")
	}
}

// @openspec cleaning-rules#named-folder
//
// TestLoadRuleSet_CLIFlag_MalformedYAML_ReturnsError verifies that loadRuleSet
// surfaces YAML parse errors from the --rules-dir instead of logging and
// skipping them. Applying the wrong rule set to notes is a correctness bug.
func TestLoadRuleSet_CLIFlag_MalformedYAML_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.yaml"), []byte("domain: [not: valid"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := loadRuleSet(dir)
	if err == nil {
		t.Fatal("loadRuleSet must return error for malformed YAML in --rules-dir")
	}
}

// @openspec article-cleaning#falls-back
//
// TestRunClean_FetchFailure_FallsBackToMarkdownOnly verifies that on a non-forced
// clean, a fetch error is treated as "no HTML" and the cleaner is given the
// note body as Markdown. When the markdown-only path produces no_change and no
// confirmed recovery backup exists, cleanNote returns an error so the note is
// not silently left untagged and generate-unready.
func TestRunClean_FetchFailure_FallsBackToMarkdownOnly(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	// Fetcher always errors — triggers markdown-only fallback.
	ff := &fakeHTMLFetcher{err: fmt.Errorf("connection refused")}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	// Markdown-only no_change with no backup = note not generate-ready → error.
	if err == nil {
		t.Fatal("fetch failure + no_change + no recovery backup must return error (note not generate-ready)")
	}
}

// @openspec article-cleaning#forced
//
// TestRunClean_ForcedFetchFailure_ReturnsError verifies that on a forced clean,
// a fetch error is hard and stops the note from being processed.
func TestRunClean_ForcedFetchFailure_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{err: fmt.Errorf("connection refused")}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
		force:   true,
	})
	if err == nil {
		t.Fatal("forced fetch failure must be returned as error")
	}
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody must not be called on forced fetch failure; lastPutID=%q", client.lastPutID)
	}
}

// markdownOnlyCleaner returns PathMarkdownOnly with the configured output,
// simulating a successful markdown-only clean (HTML unavailable, transforms applied).
type markdownOnlyCleaner struct{ output string }

func (c markdownOnlyCleaner) Clean(_ context.Context, _ articlecleaner.Input) (articlecleaner.Result, error) {
	return articlecleaner.Result{
		Output:      c.output,
		Path:        articlecleaner.PathMarkdownOnly,
		RuleApplied: "example.com",
	}, nil
}

// markdownMapCleaner returns PathMarkdownOnly whose output is looked up from the
// map keyed by input.Markdown. If the key is absent the input is returned
// unchanged. This lets tests set up distinct cleaner behaviour per call site
// (first call uses note.Body as key; partial-success re-clean uses backup body).
type markdownMapCleaner map[string]string

func (c markdownMapCleaner) Clean(_ context.Context, in articlecleaner.Input) (articlecleaner.Result, error) {
	out, ok := c[in.Markdown]
	if !ok {
		out = in.Markdown
	}
	return articlecleaner.Result{Output: out, Path: articlecleaner.PathMarkdownOnly, RuleApplied: "example.com"}, nil
}

// htmlMapCleaner is like markdownMapCleaner but returns PathHTML. Used to test
// HTML-path partial-success recovery where the cleaner uses the Markdown field
// as a key so different call sites (note.Body vs backup body) can return
// distinct outputs.
type htmlMapCleaner map[string]string

func (c htmlMapCleaner) Clean(_ context.Context, in articlecleaner.Input) (articlecleaner.Result, error) {
	out, ok := c[in.Markdown]
	if !ok {
		out = in.Markdown
	}
	return articlecleaner.Result{Output: out, Path: articlecleaner.PathHTML, RuleApplied: "example.com"}, nil
}

// emptyOutputCleaner returns a non-passthrough result with an empty body,
// simulating a cleaner bug where the empty_output guard in the cleaner itself
// fails to fire.
type emptyOutputCleaner struct{}

func (emptyOutputCleaner) Clean(_ context.Context, _ articlecleaner.Input) (articlecleaner.Result, error) {
	return articlecleaner.Result{Output: "", Path: articlecleaner.PathHTML}, nil
}

// @openspec article-cleaning#forced
//
// TestRunClean_ForceWithNoOpFetcher_ReturnsError verifies that --force fails when
// FetchHTML returns empty HTML with no error (e.g. NoOpFetcher or fetcher.enabled=false).
// --force promises fresh HTML; silently falling back to markdown-only contradicts that.
func TestRunClean_ForceWithNoOpFetcher_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	// Fetcher returns ("", nil) — success but no HTML.
	ff := &fakeHTMLFetcher{html: ""}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
		force:   true,
	})
	if err == nil {
		t.Fatal("--force must return error when FetchHTML returns empty HTML")
	}
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody must not be called when --force has no HTML; lastPutID=%q", client.lastPutID)
	}
}

// TestRunClean_NonForceWithNoHTML_ReturnsError verifies that without --force,
// a fetcher returning ("", nil) is treated as "no HTML" and falls back to the
// markdown-only path. When that path produces no_change with no confirmed
// recovery backup, an error is returned so the note's untagged state is visible.
func TestRunClean_NonForceWithNoHTML_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: ""}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("empty HTML + no_change + no recovery backup must return error (note not generate-ready)")
	}
}

// @openspec article-cleaning#nothing-left
//
// cleanNote: even if the cleaner returns empty output on a non-passthrough path,
// cleanNote must return an error and must not call UpdateNoteBody.
func TestRunClean_EmptyOutput_RefusesToWrite(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	ff := &fakeHTMLFetcher{}

	err := runClean(context.Background(), client, emptyOutputCleaner{}, ff, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("runClean must return error when cleaner returns empty output on non-passthrough path")
	}
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody must not be called on empty output; lastPutID=%q", client.lastPutID)
	}
}

// passthroughWithReasonCleaner returns PathPassthrough with a configurable FailureReason.
type passthroughWithReasonCleaner struct{ reason string }

func (c passthroughWithReasonCleaner) Clean(_ context.Context, in articlecleaner.Input) (articlecleaner.Result, error) {
	return articlecleaner.Result{
		Output:        in.LiveBody,
		Path:          articlecleaner.PathPassthrough,
		UsedFallback:  true,
		FailureReason: c.reason,
		RuleApplied:   "example.com",
	}, nil
}

// bodyMappedCleaner returns a pre-configured Result based on the input Markdown
// body, with a fallback result when no match is found.
type bodyMappedCleaner struct {
	byMarkdown map[string]articlecleaner.Result
	fallback   articlecleaner.Result
}

func (c bodyMappedCleaner) Clean(_ context.Context, in articlecleaner.Input) (articlecleaner.Result, error) {
	if r, ok := c.byMarkdown[in.Markdown]; ok {
		return r, nil
	}
	return c.fallback, nil
}

// @openspec article-cleaning#article-not-found
//
// TestRunClean_KeepNoMatch_ReturnsError verifies that a keep_no_match passthrough
// surfaces as an error. A broken CSS selector or site layout change must not
// leave the note silently uncleaned while reporting success.
func TestRunClean_KeepNoMatch_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"keep_no_match"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("keep_no_match must surface as an error, not silent skip")
	}
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody must not be called on keep_no_match; lastPutID=%q", client.lastPutID)
	}
}

// @openspec article-cleaning#nothing-left
//
// TestRunClean_EmptyOutputReason_ReturnsError verifies that an empty_output
// passthrough from the cleaner surfaces as an error.
func TestRunClean_EmptyOutputReason_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"empty_output"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("empty_output must surface as an error, not silent skip")
	}
}

// TestRunClean_NoRule_IsSilent verifies that no_rule passthrough is a benign skip.
func TestRunClean_NoRule_IsSilent(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("no_rule must be silent skip, got error: %v", err)
	}
}

// @openspec article-cleaning#fingerprint-stored
//
// TestRunClean_NoRule_RefreshesHashStore verifies that when a note falls through
// to the no_rule passthrough path, the hash store is updated with the current
// body. Without this, a note that previously had a stored hash from a URL-based
// clean (when a rule existed) would still fail the generate fingerprint gate
// after the rule is removed and the note is re-cleaned via the no_rule path.
func TestRunClean_NoRule_RefreshesHashStore(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "current body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	store := cleanhash.NewStore(t.TempDir() + "/hashes.yaml")
	// Simulate prior URL-based clean: stored hash is for a different body.
	if err := store.Set("n1", "old cleaned body from prior rule", ""); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		hashStore:   store,
	})
	if err != nil {
		t.Fatalf("no_rule passthrough must not error: %v", err)
	}
	ok, err := store.Verify("n1", "current body")
	if err != nil {
		t.Fatalf("store.Verify: %v", err)
	}
	if !ok {
		t.Error("hash store must be updated to current body after no_rule passthrough so generate gate accepts the note")
	}
}

// TestRunClean_MissingRawBackupTag_NoBackupFlag_DoesNotError verifies that
// cleaner.raw_backup_tag is not required when --backup is not set. Configs
// that intentionally omit the tag must not be blocked by the validation.
func TestRunClean_MissingRawBackupTag_NoBackupFlag_DoesNotError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	// raw_backup_tag deliberately unset

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		backup:      false,
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("missing raw_backup_tag must not error when --backup is false, got: %v", err)
	}
}

// @openspec raw-backups#tag-not-set
//
// TestRunClean_MissingRawBackupTag_BackupFlagSet_ReturnsError verifies that
// cleaner.raw_backup_tag IS required when --backup is enabled.
func TestRunClean_MissingRawBackupTag_BackupFlagSet_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	// raw_backup_tag deliberately unset

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  true,
	})
	if err == nil {
		t.Fatal("missing raw_backup_tag must error when --backup is true")
	}
}

// TestRunClean_MissingCleanedTag_UsesDefault verifies that when
// cleaner.cleaned_tag is absent from the config file, runClean still uses
// the default ("podcast:cleaned") registered by initConfig. Legacy installs
// that upgrade without adding the key must work without manual edits.
func TestRunClean_MissingCleanedTag_UsesDefault(t *testing.T) {
	t.Cleanup(viper.Reset)
	// Simulate initConfig: set the default without explicitly setting the key.
	viper.SetDefault("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("missing cleaner.cleaned_tag must not error (should use default), got: %v", err)
	}
	// Must have tagged with the built-in default tag.
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Errorf("default cleaned tag 'podcast:cleaned' must be added when cleaner.cleaned_tag is unset; tags=%v", client.tags["n1"])
	}
}

// @openspec article-cleaning#empty
//
// TestRunClean_EmptyCleanedTag_ReturnsError verifies that runClean returns a
// clear config error when cleaner.cleaned_tag is explicitly set to an empty
// string. Without this guard, HasTag/AddTag would be called with an empty tag
// name: the note body can be mutated and then AddTag("") fails, leaving the
// note in a partially-updated but untagged state.
func TestRunClean_EmptyCleanedTag_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "") // explicit empty — disables the tag
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	// Use no_rule passthrough — does not touch the body, so any error must
	// come from the empty cleaned_tag guard, not from missing rawBackupTag.
	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("runClean must return error when cleaner.cleaned_tag is empty")
	}
	if client.lastPutID != "" {
		t.Error("UpdateNoteBody must not be called when cleaned_tag validation fails")
	}
}

// TestRunClean_NoChange_IsSilent verifies that no_change with HTML unavailable
// and a matched rule returns an error so the caller knows the note is still
// not generate-ready. Previously this returned nil, masking the stall.
func TestRunClean_NoChange_IsSilent(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_change"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("no_change with HTML unavailable and no recovery must return an error")
	}
}

// TestRunClean_NoHTMLAndNoChange_LogsWarning verifies that when a rule was
// matched but HTML fetching returned nothing and the markdown-only path was a
// no-op (no_change), a warning is logged AND an error is returned so the
// caller knows the note is not generate-ready.
func TestRunClean_NoHTMLAndNoChange_LogsWarning(t *testing.T) {
	var logBuf strings.Builder
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	// Fetcher returns empty HTML (simulates NoOpFetcher / fetcher.enabled=false).
	// Cleaner returns no_change with a rule applied (rule matched, markdown-only no-op).
	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_change"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("no_change with HTML unavailable must return an error")
	}
	if !strings.Contains(logBuf.String(), "fetcher") {
		t.Errorf("expected warning mentioning fetcher; log = %q", logBuf.String())
	}
}

// TestRunClean_NoChange_WithHTMLAndRule_AddsCleanedTag verifies the partial-
// retry recovery path: a previous run wrote the cleaned body but failed to add
// cleaned_tag. On retry the fetcher returns HTML and the cleaner returns
// no_change (body already matches rule output). cleanNote must add cleaned_tag
// so the note is not permanently stuck without it.
func TestRunClean_NoChange_WithHTMLAndRule_AddsCleanedTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "already-cleaned body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_change"}, &fakeHTMLFetcher{html: "<html>body</html>"}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("recovery path must not error, got: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Errorf("no_change with HTML and rule applied must add cleaned tag; tags=%v", client.tags["n1"])
	}
}

// @openspec article-cleaning#fetching-turned-off
//
// TestRunClean_FetcherDisabledWithRules_LogsWarning verifies that when
// cleaning rules are loaded but fetcher.enabled is false, runClean logs a
// clear warning before processing notes. Without this warning a user with a
// freshly scaffolded config (fetcher disabled) would get silent no-ops for
// URL-backed notes and a confusing generate-gate failure later.
func TestRunClean_FetcherDisabledWithRules_LogsWarning(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	// fetcher.enabled intentionally left false (the default)

	var logBuf strings.Builder
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	note := joplin.Note{ID: "n1", Body: "# T\n\nBody.", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	_ = runClean(context.Background(), client, passthroughWithReasonCleaner{"no_source_url"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 3,
	})

	if !strings.Contains(logBuf.String(), "fetcher.enabled") {
		t.Errorf("expected warning mentioning fetcher.enabled when fetcher disabled with rules; log = %q", logBuf.String())
	}
}

// @openspec article-cleaning#falls-back-in-vain
//
// TestRunClean_NoChange_FetcherDisabled_ReturnsErrorAndDoesNotTag verifies
// that when HTML fetching is disabled (empty HTML) and the cleaner returns
// no_change with a matched rule, cleanNote returns an error AND does not tag
// the note. The note is not generate-ready; the error surfaces that fact.
func TestRunClean_NoChange_FetcherDisabled_ReturnsErrorAndDoesNotTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_change"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("no_change with disabled fetcher must return an error (note not generate-ready)")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Errorf("no_change without HTML must not add cleaned tag; tags=%v", client.tags["n1"])
	}
}

// @openspec article-cleaning#falls-back-in-vain
//
// TestRunClean_NoChange_HTMLUnavailable_NoRecovery_ReturnsError verifies that
// when HTML fetching was unavailable and the markdown-only no_change path is
// taken without a confirmed backup recovery, cleanNote returns an error.
// Returning nil left the note untagged but reported success, causing a silent
// stall: podcast generate would fail immediately afterward because the note
// still lacks the cleaned_tag.
func TestRunClean_NoChange_HTMLUnavailable_NoRecovery_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{} // no prior backup

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_change"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("expected error: HTML unavailable + no recovery backup → note not generate-ready")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Errorf("cleaned tag must not be added when cleaning was not confirmed; tags=%v", client.tags["n1"])
	}
}

// TestRunClean_NoChange_BackupLookupError_PropagatesError verifies that when
// FindRawBackupBodies fails during the no_change recovery path, the error is
// propagated rather than swallowed. Swallowing it returns success while leaving
// the note untagged, which silently breaks scripts and later generate runs.
func TestRunClean_NoChange_BackupLookupError_PropagatesError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodiesErr = errors.New("simulated backup lookup failure")

	// no_change with a rule applied and no HTML — triggers the backup recovery path.
	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_change"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("expected error when FindRawBackupBodies fails in no_change recovery path, got nil")
	}
	if !strings.Contains(err.Error(), "simulated backup lookup failure") {
		t.Errorf("error must include the underlying failure; got: %v", err)
	}
}

// TestRunClean_NoChange_NoRuleApplied_DoesNotTag verifies that no_change with
// no matched rule (no_rule path producing no_change-like result) is not
// affected by the recovery logic.
func TestRunClean_NoChange_NoRuleApplied_DoesNotTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	type noRuleCleaner struct{}
	// Returns no_change but with empty RuleApplied — no rule matched.
	// This is different from passthroughWithReasonCleaner which always sets
	// RuleApplied to "example.com".
	_ = noRuleCleaner{}

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	// Use a custom cleaner that returns no_change with empty RuleApplied.
	var noRuleNoChangeCleaner articlecleaner.ArticleCleaner = noRuleNoChangeCleanerType{}

	err := runClean(context.Background(), client, noRuleNoChangeCleaner, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("no_change without rule must not error, got: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Errorf("no_change without matched rule must not add cleaned tag; tags=%v", client.tags["n1"])
	}
}

// noRuleNoChangeCleanerType returns no_change passthrough with empty RuleApplied,
// simulating no matched rule scenario.
type noRuleNoChangeCleanerType struct{}

func (noRuleNoChangeCleanerType) Clean(_ context.Context, in articlecleaner.Input) (articlecleaner.Result, error) {
	return articlecleaner.Result{
		Output:        in.LiveBody,
		Path:          articlecleaner.PathPassthrough,
		UsedFallback:  true,
		FailureReason: "no_change",
		RuleApplied:   "", // no rule matched
	}, nil
}

// @openspec raw-backups#text-in-joplin-was-cleaned
//
// TestRunClean_MarkdownOnly_AutoCreatesBackup verifies that a successful
// markdown-only clean creates a backup note even when --backup was not set.
// HTML was unavailable, so the raw body must be preserved before overwrite.
func TestRunClean_MarkdownOnly_AutoCreatesBackup(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  false, // not explicitly requested
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupNotes) == 0 {
		t.Error("markdown-only clean must create a backup note even without --backup")
	}
	if client.lastPutBody != "cleaned body" {
		t.Errorf("overwrite did not happen; lastPutBody = %q", client.lastPutBody)
	}
}

// @openspec raw-backups#tag-not-set
//
// TestRunClean_MarkdownOnly_NoBackupTag_ReturnsError verifies that when
// cleaner.raw_backup_tag is unset a markdown-only clean returns an error
// rather than overwriting without a backup.
func TestRunClean_MarkdownOnly_NoBackupTag_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	// raw_backup_tag deliberately unset

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("expected error when raw_backup_tag unset and markdown-only path taken")
	}
	if client.lastPutID != "" {
		t.Error("UpdateNoteBody must not be called when backup is required but tag is unset")
	}
}

// @openspec raw-backups#backup-fails
//
// TestRunClean_MarkdownOnly_BackupFailure_AbortsOverwrite verifies that when
// the automatic backup fails the note body is NOT overwritten so no data is lost.
func TestRunClean_MarkdownOnly_BackupFailure_AbortsOverwrite(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.backupErr = fmt.Errorf("joplin unavailable")

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("expected error when backup creation fails")
	}
	if client.lastPutID != "" {
		t.Error("UpdateNoteBody must not be called when backup creation fails")
	}
}

// @openspec raw-backups#original-is-not-tagged
//
// TestRunClean_Backup_DoesNotTagSourceWithRawBackupTag verifies that the
// source note does not receive raw_backup_tag after backup creation. Only the
// backup note itself carries that tag; tagging the source would cause
// SearchNotes to exclude the source from the select candidate list.
func TestRunClean_Backup_DoesNotTagSourceWithRawBackupTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, tag := range client.tags["n1"] {
		if tag == "podcast:raw-backup" {
			t.Errorf("source note must NOT be tagged with raw_backup_tag; tags=%v", client.tags["n1"])
		}
	}
}

// @openspec raw-backups#already-there
//
// TestRunClean_Backup_SkipsWhenBackupExists verifies that when a backup note
// already exists (detected via FindRawBackupBody), CreateBackupNote is not
// called again so retries do not accumulate duplicate backup notes.
func TestRunClean_Backup_SkipsWhenBackupExists(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{"raw body"} // backup matches current body → still skip, clean runs

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupNotes) != 0 {
		t.Errorf("CreateBackupNote must not be called when backup already exists; backupNotes=%v", client.backupNotes)
	}
	// Clean should still complete: body updated, cleaned tag added.
	if client.lastPutBody != "cleaned body" {
		t.Errorf("body must still be updated; lastPutBody=%q", client.lastPutBody)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Errorf("cleaned tag must still be added; tags=%v", client.tags["n1"])
	}
}

// @openspec raw-backups#already-there
//
// TestRunClean_Backup_SkipsWhenOneOfMultipleBackupsMatchesBody verifies that
// when multiple backup notes exist and one of them matches the current note body,
// CreateBackupNote is not called again. The dedup check must scan all bodies,
// not stop at the first (possibly stale) one.
func TestRunClean_Backup_SkipsWhenOneOfMultipleBackupsMatchesBody(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// First backup is stale; second matches current note body.
	client.rawBackupBodies = []string{"old raw body", "raw body"}

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupNotes) != 0 {
		t.Errorf("CreateBackupNote must not be called when any backup body matches note.Body; backupNotes=%v", client.backupNotes)
	}
}

// @openspec raw-backups#cannot-tell
//
// TestRunClean_Backup_RefusesWhenStaleBackupExistsAndBodyUnconfirmed verifies
// that when a raw backup exists whose body differs from the current note body,
// and no backup matches the current note body (i.e. we cannot prove the note is
// still in its pre-clean state), the markdown-only path refuses to overwrite.
// The stale backup may indicate a prior HTML-based clean succeeded but AddTag
// failed; overwriting with a weaker markdown-only output would discard that
// better version. The caller must re-run with HTML fetching enabled or --force.
func TestRunClean_Backup_RefusesWhenStaleBackupExistsAndBodyUnconfirmed(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	// Note body differs from the backup — cannot confirm this is pre-clean state.
	note := joplin.Note{ID: "n1", Body: "user-edited body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Stale backup — body does not match current note body.
	client.rawBackupBodies = []string{"old raw body"}

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("expected error when stale backup exists and current body unconfirmed, got nil")
	}
	if len(client.backupNotes) != 0 {
		t.Error("CreateBackupNote must not be called when overwrite is refused")
	}
	if client.lastPutID != "" {
		t.Error("UpdateNoteBody must not be called when overwrite is refused")
	}
}

// @openspec raw-backups#was-cleaned-already
//
// TestRunClean_NoChange_MarkdownOnlyRecovery_AddsCleanedTag verifies the
// partial-retry recovery path for markdown-only cleans with a disabled fetcher.
// A previous run: created backup (raw body), wrote cleaned body, then failed
// to add cleaned_tag. On retry: fetcher still disabled (html=""), cleaner
// returns no_change for the current (cleaned) body, but re-running the cleaner
// on the backup body produces the current note body — proving this backup was
// created just before the body was overwritten. cleanNote must add cleaned_tag.
func TestRunClean_NoChange_MarkdownOnlyRecovery_AddsCleanedTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	// Note body is the already-cleaned version (overwritten by prior run).
	note := joplin.Note{ID: "n1", Body: "cleaned body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Backup exists with the original raw body — different from current note body.
	client.rawBackupBodies = []string{"raw body"}

	// Cleaner: "cleaned body" → no_change; "raw body" → PathMarkdownOnly output "cleaned body".
	c := bodyMappedCleaner{
		byMarkdown: map[string]articlecleaner.Result{
			"raw body": {
				Path:        articlecleaner.PathMarkdownOnly,
				Output:      "cleaned body",
				RuleApplied: "example.com",
			},
		},
		fallback: articlecleaner.Result{
			Path:          articlecleaner.PathPassthrough,
			FailureReason: "no_change",
			RuleApplied:   "example.com",
			Output:        "cleaned body",
		},
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: ""}, runCleanOpts{noteIDs: []string{"n1"}})
	if err != nil {
		t.Fatalf("recovery path must not error, got: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Errorf("no_change with backup→note body match must add cleaned_tag; tags=%v", client.tags["n1"])
	}
}

// TestRunClean_NoChange_StaleBackupDoesNotTriggerRecovery verifies that a stale
// backup from an older run does not cause a false-positive recovery. A backup
// body that differs from the current note body is only sufficient for recovery
// when cleaning the backup body actually produces the current note body. A stale
// backup where clean(backupBody) != note.Body must not add cleaned_tag.
func TestRunClean_NoChange_StaleBackupDoesNotTriggerRecovery(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	// User edited the note after a prior successful clean; note body is now "raw v2".
	note := joplin.Note{ID: "n1", Body: "raw v2", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Stale backup from prior run — cleaning "raw v1" would produce "clean v1", not "raw v2".
	client.rawBackupBodies = []string{"raw v1"}

	// Cleaner: "raw v2" → no_change; "raw v1" → PathMarkdownOnly output "clean v1".
	c := bodyMappedCleaner{
		byMarkdown: map[string]articlecleaner.Result{
			"raw v1": {
				Path:        articlecleaner.PathMarkdownOnly,
				Output:      "clean v1",
				RuleApplied: "example.com",
			},
		},
		fallback: articlecleaner.Result{
			Path:          articlecleaner.PathPassthrough,
			FailureReason: "no_change",
			RuleApplied:   "example.com",
			Output:        "raw v2",
		},
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: ""}, runCleanOpts{noteIDs: []string{"n1"}})
	if err == nil {
		t.Fatal("stale backup that does not confirm recovery must return an error (note not generate-ready)")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Errorf("stale backup must not trigger recovery: clean(backupBody) != note.Body, got tagged")
	}
}

// TestRunClean_HTMLPath_SkipsBackupWhenAlreadyCreated verifies that on an HTML-
// path retry (UpdateNoteBody succeeded, AddTag failed), FindRawBackupBody finds
// the existing backup and skips CreateBackupNote so the cleaned body is not
// erroneously backed up as if it were the original raw content.
func TestRunClean_HTMLPath_SkipsBackupWhenAlreadyCreated(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	// Note body is the already-cleaned version (overwritten by prior run).
	note := joplin.Note{ID: "n1", Body: "cleaned body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Backup exists from first run (raw body preserved).
	client.rawBackupBodies = []string{"raw body"}

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"},
		&fakeHTMLFetcher{html: ""}, runCleanOpts{
			noteIDs: []string{"n1"},
			backup:  true,
		})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupNotes) != 0 {
		t.Errorf("CreateBackupNote must not be called when backup already exists; backupNotes=%v", client.backupNotes)
	}
}

// @openspec raw-backups#backup-kept
//
// TestRunClean_UpdateBodyFailure_KeepsBackup verifies that when UpdateNoteBody
// fails after a backup is created, the backup note is NOT deleted. The source
// note may have been mutated even if the API returned an error, so deleting the
// backup could destroy the only raw copy of the original body.
func TestRunClean_UpdateBodyFailure_KeepsBackup(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.updateErr = fmt.Errorf("joplin write failed")

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("expected error when UpdateNoteBody fails")
	}
	for _, id := range client.deletedIDs {
		if id == "backup-1" {
			t.Errorf("backup note must NOT be deleted after UpdateNoteBody failure; source note may be dirty")
		}
	}
}

// @openspec raw-backups#backup-kept
//
// TestRunClean_AddCleanedTagFailure_KeepsBackup verifies that when tagging
// fails after UpdateNoteBody succeeds, the backup note is NOT deleted. The
// source note body is already overwritten; deleting the backup would destroy
// the only raw copy of the original.
func TestRunClean_AddCleanedTagFailure_KeepsBackup(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.addTagErrFor = "podcast:cleaned"

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err == nil {
		t.Fatal("expected error when AddTag(cleaned) fails")
	}
	for _, id := range client.deletedIDs {
		if id == "backup-1" {
			t.Errorf("backup note must NOT be deleted after AddTag failure; source note body is already overwritten")
		}
	}
}

// @openspec article-cleaning#written-by-hand
//
// TestRunClean_NoSourceURL_AddsCleanedTag verifies that manually authored notes
// (no SourceURL) are tagged cleaned so the generate gate can pass them through.
func TestRunClean_NoSourceURL_AddsCleanedTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Manual Note", Body: "Handwritten content."}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, articlecleaner.NoOpCleaner{}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.lastPutID != "" {
		t.Errorf("manual note must not trigger body write; lastPutID=%q", client.lastPutID)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Errorf("manual note (no SourceURL) must get podcast:cleaned tag so generate can process it; tags=%v", client.tags["n1"])
	}
}

// @openspec article-cleaning#no-rule-for-the-site
//
// TestRunClean_NoRule_AddsCleanedTag verifies that notes from unsupported domains
// (no matching cleaner rule) are tagged cleaned so generate can process them.
func TestRunClean_NoRule_AddsCleanedTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://unsupported.example/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Errorf("no_rule passthrough must add podcast:cleaned so generate can process the note; tags=%v", client.tags["n1"])
	}
}

// @openspec raw-backups#was-cleaned-already
//
// TestRunClean_MarkdownOnly_DetectsPartialSuccessViaBackup verifies that when a
// raw backup exists whose cleaned output equals the current note body, the note
// is in partial-success state (UpdateNoteBody succeeded, AddTag failed). The
// retry must re-tag only and must NOT overwrite the note body.
func TestRunClean_MarkdownOnly_DetectsPartialSuccessViaBackup(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const rawBody = "raw body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Title: "Article", Body: cleanedBody, SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{rawBody}

	// Cleaner: cleanedBody (note body) → "doubly-cleaned" (≠ cleanedBody, so short-circuit skipped);
	// rawBody (backup) → cleanedBody == note.Body → partial-success detected.
	c := bodyMappedCleaner{
		byMarkdown: map[string]articlecleaner.Result{
			cleanedBody: {Output: "doubly-cleaned", Path: articlecleaner.PathMarkdownOnly, RuleApplied: "example.com"},
			rawBody:     {Output: cleanedBody, Path: articlecleaner.PathMarkdownOnly, RuleApplied: "example.com"},
		},
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Must have added cleaned tag.
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("expected podcast:cleaned tag to be added")
	}
	// Must NOT have overwritten the note body.
	if client.lastPutBody != "" {
		t.Errorf("note body must not be overwritten; got lastPutBody=%q", client.lastPutBody)
	}
}

// @openspec raw-backups#cannot-tell
//
// TestRunClean_MarkdownOnly_RefusesOverwriteWhenBackupUnconfirmed verifies
// that when a backup exists but its markdown-only output does NOT match the
// current note body, the overwrite is refused. The current body may have been
// written by a prior HTML-based clean whose AddTag failed; a markdown-only
// overwrite would replace the better HTML-cleaned version with a weaker one.
// The caller must re-run with HTML fetching enabled or --force to proceed.
func TestRunClean_MarkdownOnly_RefusesOverwriteWhenBackupUnconfirmed(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const rawBody = "raw body"
	const currentBody = "original body"
	const cleanedOutput = "cleaned output"

	note := joplin.Note{ID: "n1", Title: "Article", Body: currentBody, SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{rawBody}

	// Cleaner: both rawBody and currentBody → cleanedOutput (≠ currentBody, so no confirmed partial success).
	c := bodyMappedCleaner{
		byMarkdown: map[string]articlecleaner.Result{
			rawBody:     {Output: cleanedOutput, Path: articlecleaner.PathMarkdownOnly, RuleApplied: "example.com"},
			currentBody: {Output: cleanedOutput, Path: articlecleaner.PathMarkdownOnly, RuleApplied: "example.com"},
		},
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  true,
	})
	if err == nil {
		t.Fatal("expected error when backup exists but cannot confirm markdown-only origin of current body, got nil")
	}
	// Note body must NOT have been overwritten.
	if client.lastPutBody != "" {
		t.Errorf("note body must not be overwritten; got lastPutBody=%q", client.lastPutBody)
	}
}

// @openspec article-cleaning#dry-run
//
// TestRunClean_NoSourceURL_DryRun_DoesNotTag verifies that dry-run mode skips
// the cleaned_tag for safe-passthrough notes just as it does for normal cleans.
func TestRunClean_NoSourceURL_DryRun_DoesNotTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Title: "Manual Note", Body: "Handwritten."}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, articlecleaner.NoOpCleaner{}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs: []string{"n1"},
		dryRun:  true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Errorf("dry-run must not add podcast:cleaned tag; tags=%v", client.tags["n1"])
	}
}

// TestRunClean_NoChange_Recovery_DryRun_DoesNotAddTag verifies that the
// no_change recovery path (HTML confirmed) honours --dry-run: when shouldRecover
// is true because fresh HTML was available, the recovered cleanedTag must NOT
// be added during a dry run.
func TestRunClean_NoChange_Recovery_DryRun_DoesNotAddTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "already-cleaned body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_change"}, &fakeHTMLFetcher{html: "<html>body</html>"}, runCleanOpts{
		noteIDs: []string{"n1"},
		dryRun:  true,
	})
	if err != nil {
		t.Fatalf("dry-run recovery must not error, got: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Errorf("--dry-run must not add podcast:cleaned tag on no_change recovery; tags=%v", client.tags["n1"])
	}
}

// TestRunClean_OutputEqualsBody_Backup_PriorBackupExists_Tags verifies that
// when result.Output == note.Body (prior run already cleaned the body) and a
// raw backup from that prior run already exists, cleanNote completes the
// partial run by adding the cleaned tag without creating a second backup.
func TestRunClean_OutputEqualsBody_Backup_PriorBackupExists_Tags(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "cleaned body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Prior run created a backup of the original raw content.
	client.rawBackupBodies = []string{"original raw body"}

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupNotes) != 0 {
		t.Errorf("CreateBackupNote must not be called when a prior backup already exists; backupNotes=%v", client.backupNotes)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("podcast:cleaned tag must be added to complete the partial run")
	}
}

// @openspec article-cleaning#dry-run
//
// TestRunClean_OutputEqualsBody_DryRun_DoesNotCreateBackupOrTag verifies that
// --dry-run skips CreateBackupNote and AddTag in the output==body shortCircuit
// path when a valid matching backup already exists (the real run would succeed).
// Dry-run must perform the same safety checks as a real run — it only skips
// the actual writes.
func TestRunClean_OutputEqualsBody_DryRun_DoesNotCreateBackupOrTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "cleaned body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Matching backup exists — real run would shortCircuit and tag. Dry-run must
	// return nil without calling CreateBackupNote or AddTag.
	client.rawBackupBodies = []string{"cleaned body"}

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  true,
		dryRun:  true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupNotes) != 0 {
		t.Errorf("--dry-run must not call CreateBackupNote; backupNotes=%v", client.backupNotes)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Errorf("--dry-run must not add podcast:cleaned tag; tags=%v", client.tags["n1"])
	}
}

// TestValidateRules_Empty_ReturnsError verifies that validateRules rejects an
// empty rule set so runClean never silently tags every note as cleaned when the
// operator has a misconfigured install and no rule files are loaded.
func TestValidateRules_Empty_ReturnsError(t *testing.T) {
	set, err := articlecleaner_rules.Load([]string{"/does/not/exist"})
	if err != nil {
		t.Fatalf("Load unexpected error: %v", err)
	}
	if got := validateRules(set); got == nil {
		t.Fatal("validateRules must return error for empty rule set")
	}
}

// TestValidateRules_NonEmpty_NoError verifies that validateRules accepts a set
// that contains at least one rule.
func TestValidateRules_NonEmpty_NoError(t *testing.T) {
	set := loadTestRuleSet(t)
	if err := validateRules(set); err != nil {
		t.Fatalf("validateRules must not error for non-empty set: %v", err)
	}
}

// TestRunClean_OutputEqualsBody_Backup_NoBackupExists_ReturnsError verifies
// that when the cleaned output already matches the note body (prior run wrote it)
// and --backup is set but no raw backup exists, cleanNote returns an error rather
// than creating a misleading backup of the already-cleaned body. The original raw
// content is permanently gone and a false raw backup would break future recovery.
func TestRunClean_OutputEqualsBody_Backup_NoBackupExists_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "cleaned body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{} // no prior backup

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs: []string{"n1"},
		backup:  true,
	})
	if err == nil {
		t.Fatal("expected error when no raw backup exists and body is already cleaned")
	}
	if len(client.backupNotes) != 0 {
		t.Errorf("CreateBackupNote must not be called; backupNotes=%v", client.backupNotes)
	}
}

// @openspec article-cleaning#no-rules-at-all
//
// TestRunClean_EmptyRuleSet_URLNote_ReturnsError verifies that when no rules
// are loaded (rulesLoaded == 0) and a note has a source URL, runClean returns
// an error rather than silently tagging the note through the no_rule passthrough
// path. Without this guard, an empty install or misconfigured rules_dir would
// mark every note as cleaned without any actual cleaning having occurred.
func TestRunClean_EmptyRuleSet_URLNote_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 0,
	})
	if err == nil {
		t.Fatal("expected error when no rules loaded and note has source URL")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Error("podcast:cleaned must not be added when no rules are loaded")
	}
}

// TestRunClean_EmptyRuleSet_ManualNote_Tags verifies that a manual note
// (no source URL) is tagged as cleaned even when no rules are loaded.
// Manual notes need no rule-based cleaning and must not be blocked.
func TestRunClean_EmptyRuleSet_ManualNote_Tags(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: ""}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 0,
	})
	if err != nil {
		t.Fatalf("manual note must be tagged even when no rules loaded: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("podcast:cleaned must be added for manual note regardless of rule set size")
	}
}

// htmlPathCleaner returns PathHTML with the configured output, simulating a
// successful HTML-based clean (HTML fetched and processed).
// recordingCleaner calls onClean and returns PathPassthrough so it does not
// modify the note body. Used to verify whether the cleaner was invoked.
type recordingCleaner struct{ onClean func() }

func (c *recordingCleaner) Clean(_ context.Context, in articlecleaner.Input) (articlecleaner.Result, error) {
	if c.onClean != nil {
		c.onClean()
	}
	return articlecleaner.Result{
		Output: in.Markdown,
		Path:   articlecleaner.PathPassthrough,
	}, nil
}

type htmlPathCleaner struct{ output string }

func (c htmlPathCleaner) Clean(_ context.Context, _ articlecleaner.Input) (articlecleaner.Result, error) {
	return articlecleaner.Result{
		Output:      c.output,
		Path:        articlecleaner.PathHTML,
		RuleApplied: "example.com",
	}, nil
}

// TestRunClean_OutputEqualsBody_HTMLPath_NoBackupExists_CreatesBackupAndTags
// verifies that when an HTML clean produces output identical to the current note
// body and no prior raw backup exists, cleanNote creates the backup from the
// current body (which is the raw body — HTML cleaning was a no-op for this
// content) and adds the cleaned tag. The previous error path was wrong for this
// case: it assumed the body was already cleaned by a prior partial run, but
// output == body on the HTML path simply means the cleaner left the content
// unchanged on first clean.
func TestRunClean_OutputEqualsBody_HTMLPath_NoBackupExists_CreatesBackupAndTags(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{} // no prior backup

	err := runClean(context.Background(), client, htmlPathCleaner{"raw body"}, &fakeHTMLFetcher{html: "<html>...</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		backup:      true,
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("HTML-path output==body with no prior backup must not error: %v", err)
	}
	if len(client.backupNotes) == 0 {
		t.Error("CreateBackupNote must be called to capture raw body when --backup is set")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("podcast:cleaned must be added after backup is created")
	}
}

// TestRunClean_OutputEqualsBody_HTMLPath_BackupExists_TagsWithoutNewBackup
// verifies that when a prior run already captured the raw backup and the HTML
// clean again produces output == body, cleanNote adds the tag without creating a
// second backup.
func TestRunClean_OutputEqualsBody_HTMLPath_BackupExists_TagsWithoutNewBackup(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{"raw body"} // prior backup exists

	err := runClean(context.Background(), client, htmlPathCleaner{"raw body"}, &fakeHTMLFetcher{html: "<html>...</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		backup:      true,
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.backupNotes) != 0 {
		t.Errorf("CreateBackupNote must not be called when backup already exists; backupNotes=%v", client.backupNotes)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("podcast:cleaned must be added")
	}
}

// TestRunClean_OutputEqualsBody_HTMLPath_StaleBackupExists_CannotConfirmReturnsError
// verifies that when an HTML clean produces output == body and a non-matching
// backup exists that cannot be confirmed as the source of a prior partial run
// (re-cleaning the backup does not reproduce the current body), cleanNote returns
// an error directing the user to --force. Without this check the code would
// create a new backup labelled "raw" from an already-cleaned body and silently
// tag the note, destroying the trustworthy raw backup.
func TestRunClean_OutputEqualsBody_HTMLPath_StaleBackupExists_CannotConfirmReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Stale backup from an older version of the note — body differs from current.
	client.rawBackupBodies = []string{"old version of body"}

	// htmlMapCleaner{}: passthrough (in.Markdown returned unchanged).
	// Initial call: Markdown="raw body" → "raw body" = note.Body (no-op).
	// Guard call: Markdown="old version of body" → "old version of body" ≠ note.Body.
	// Cannot confirm partial success → must return error.
	err := runClean(context.Background(), client, htmlMapCleaner{}, &fakeHTMLFetcher{html: "<html>...</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		backup:      true,
		rulesLoaded: 1,
	})
	if err == nil {
		t.Fatal("stale backup that cannot confirm prior clean must return error, got nil")
	}
	if !strings.Contains(err.Error(), "force") {
		t.Errorf("error must mention --force; got: %v", err)
	}
	if len(client.backupNotes) > 0 {
		t.Error("must not create a new backup when confirmation fails (would mislabel cleaned body as raw)")
	}
}

// TestRunClean_OutputEqualsBody_MarkdownOnly_StaleBackupNoConfirmation_ReturnsError
// verifies that when a markdown-only clean produces output == body and stale
// backups exist but none of them, when re-cleaned, produce the current body,
// cleanNote returns an error. The stale backup cannot prove the body came from
// a prior partial run, so we must not tag the note as cleaned.
func TestRunClean_OutputEqualsBody_MarkdownOnly_StaleBackupNoConfirmation_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "cleaned body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Stale backup from a different version — does not match current body.
	client.rawBackupBodies = []string{"old stale body"}

	// Cleaner: "cleaned body"→"cleaned body" (triggers output==body on first call),
	// "old stale body"→"unrelated output" (confirms stale backup is not the source).
	c := markdownMapCleaner{
		"cleaned body":   "cleaned body",
		"old stale body": "unrelated output",
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: ""}, runCleanOpts{
		noteIDs:     []string{"n1"},
		backup:      true,
		rulesLoaded: 1,
	})
	if err == nil {
		t.Fatal("expected error when stale backup cannot confirm body as markdown-only output")
	}
	if len(client.backupNotes) != 0 {
		t.Errorf("CreateBackupNote must not be called; backupNotes=%v", client.backupNotes)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Error("podcast:cleaned must not be added when stale backup cannot confirm recovery")
	}
}

// @openspec article-cleaning#fingerprint-stored
//
// TestRunClean_HashStore_StoredAfterClean verifies that after a successful clean,
// the hash store records the SHA-256 of the cleaned body for the note.
func TestRunClean_HashStore_StoredAfterClean(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	store := cleanhash.NewStore(t.TempDir() + "/hashes.yaml")
	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: ruleSet.Len(),
		hashStore:   store,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	has, err := store.Has("n1")
	if err != nil {
		t.Fatalf("Has: %v", err)
	}
	if !has {
		t.Error("hash store must contain entry for n1 after successful clean")
	}
	ok, err := store.Verify("n1", client.lastPutBody)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Error("stored hash must match the cleaned body written to Joplin")
	}
}

// @openspec article-cleaning#unchanged
//
// TestRunClean_HashStore_SkipsIfHashMatches verifies that a previously-cleaned
// note is skipped when the stored hash matches the current body (body unchanged).
func TestRunClean_HashStore_SkipsIfHashMatches(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "cleaned body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.tags["n1"] = []string{"podcast:cleaned"}

	store := cleanhash.NewStore(t.TempDir() + "/hashes.yaml")
	if err := store.Set("n1", "cleaned body", ""); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	err := runClean(context.Background(), client, articlecleaner.NoOpCleaner{}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:   []string{"n1"},
		hashStore: store,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody called on note with matching hash; note must be skipped")
	}
}

// @openspec article-cleaning#edited
//
// TestRunClean_HashStore_RecleansIfHashMismatch verifies that when a note has
// the cleaned tag but the stored hash does not match the current body (body was
// edited after cleaning), cleanNote re-cleans the note without requiring --force.
func TestRunClean_HashStore_RecleansIfHashMismatch(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "edited body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.tags["n1"] = []string{"podcast:cleaned"}

	store := cleanhash.NewStore(t.TempDir() + "/hashes.yaml")
	// Hash was stored for the previously-cleaned body; current body is different.
	if err := store.Set("n1", "original cleaned body", ""); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: ruleSet.Len(),
		hashStore:   store,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.lastPutID != "n1" {
		t.Error("UpdateNoteBody must be called when hash mismatch detected — note must be re-cleaned")
	}
}

// @openspec article-cleaning#another-address
//
// TestRunClean_TaggedNoteWithChangedSourceURL_ReCleans verifies that a note
// tagged as cleaned and with an unchanged body is NOT skipped when its
// source_url changed since the last clean. Without source URL tracking, a URL
// added or updated after the first clean would go undetected: generate would
// accept stale or manually authored content as if it were freshly HTML-cleaned.
func TestRunClean_TaggedNoteWithChangedSourceURL_ReCleans(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("fetcher.enabled", true)

	const body = "# Article\n\nBody text."
	note := joplin.Note{ID: "n1", Body: body, SourceURL: "https://example.com/new"}
	client := newCleanFakeClient(note)
	client.tags["n1"] = []string{"podcast:cleaned"}

	store := cleanhash.NewStore(filepath.Join(t.TempDir(), "hashes.yaml"))
	// Simulate note cleaned when source URL was different.
	if err := store.Set("n1", body, "https://example.com/old"); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	var cleaned bool
	fakeCleaner := &recordingCleaner{onClean: func() { cleaned = true }}

	err := runClean(context.Background(), client, fakeCleaner, &fakeHTMLFetcher{html: "<p>Body text.</p>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		hashStore:   store,
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cleaned {
		t.Error("cleanNote must re-clean when source_url changed even if body is unchanged")
	}
}

// @openspec article-cleaning#unchanged
//
// TestRunClean_TaggedNoteWithMatchingSourceURL_Skips verifies that a tagged
// note with an unchanged body AND unchanged source_url is correctly skipped
// (no unnecessary API call to the cleaner).
func TestRunClean_TaggedNoteWithMatchingSourceURL_Skips(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	const body = "# Article\n\nBody text."
	note := joplin.Note{ID: "n1", Body: body, SourceURL: "https://example.com/same"}
	client := newCleanFakeClient(note)
	client.tags["n1"] = []string{"podcast:cleaned"}

	store := cleanhash.NewStore(filepath.Join(t.TempDir(), "hashes.yaml"))
	if err := store.Set("n1", body, "https://example.com/same"); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	var cleaned bool
	fakeCleaner := &recordingCleaner{onClean: func() { cleaned = true }}

	err := runClean(context.Background(), client, fakeCleaner, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:   []string{"n1"},
		hashStore: store,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cleaned {
		t.Error("cleanNote must skip when body and source_url both match stored fingerprint")
	}
}

// @openspec article-cleaning#fingerprint-stored
//
// TestRunClean_ManualNote_RefreshesHashStore verifies that when a note has no
// source URL (manual note), the hash store is updated with the current body so
// that generate's fingerprint gate accepts the note. Without this refresh, a
// note that was previously cleaned from a source URL retains its old hash and
// generate keeps rejecting it even after the user removes the source URL.
func TestRunClean_ManualNote_RefreshesHashStore(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Body: "manual content", SourceURL: ""}
	client := newCleanFakeClient(note)

	store := cleanhash.NewStore(t.TempDir() + "/hashes.yaml")
	// Simulate prior URL-based clean: stored hash does not match current body.
	if err := store.Set("n1", "old cleaned body from source url", "https://example.com/old"); err != nil {
		t.Fatalf("store.Set: %v", err)
	}

	err := runClean(context.Background(), client, articlecleaner.NoOpCleaner{}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:   []string{"n1"},
		hashStore: store,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ok, err := store.Verify("n1", "manual content")
	if err != nil {
		t.Fatalf("store.Verify: %v", err)
	}
	if !ok {
		t.Error("hash store must be updated to current body for manual notes so generate gate accepts them")
	}
}

// brokenStore returns a *cleanhash.Store whose Set always fails.
// The store directory path is a file, making MkdirAll fail even as root.
func brokenStore(t *testing.T) *cleanhash.Store {
	t.Helper()
	// Create a regular file at the path where the directory should be.
	// os.MkdirAll cannot create a directory over an existing regular file,
	// so every save attempt returns an error.
	dir := t.TempDir()
	notADir := filepath.Join(dir, "notadir")
	if err := os.WriteFile(notADir, []byte("block"), 0o644); err != nil {
		t.Fatalf("brokenStore: create block file: %v", err)
	}
	return cleanhash.NewStore(filepath.Join(notADir, "hashes.yaml"))
}

// @openspec article-cleaning#fingerprint-not-stored
//
// TestRunClean_HashStoreFail_ReturnsError verifies that when hashStore.Set fails
// after a successful clean and AddTag, runClean returns an error rather than
// swallowing it. A note must not be left tagged as cleaned without a stored
// fingerprint — the generate gate relies on the fingerprint to detect edits.
func TestRunClean_HashStoreFail_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "original body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: ruleSet.Len(),
		hashStore:   brokenStore(t),
	})
	if err == nil {
		t.Fatal("runClean must return error when fingerprint cannot be persisted")
	}
}

// @openspec article-cleaning#no-fingerprint
//
// TestRunClean_TaggedNoFingerprint_ReCleansWithoutForce verifies that when a
// note carries podcast:cleaned but has no stored fingerprint (e.g. cleaned
// before fingerprinting was introduced), runClean falls through to re-clean
// without requiring --force. The re-clean stores a fingerprint so subsequent
// generate runs can verify the body.
func TestRunClean_TaggedNoFingerprint_ReCleansWithoutForce(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "cleaned body", SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	// Note already has the cleaned tag.
	client.tags["n1"] = []string{"podcast:cleaned"}

	// Hash store has no entry for n1 — simulates notes cleaned before fingerprinting.
	store := cleanhash.NewStore(t.TempDir() + "/hashes.yaml")

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	ff := &fakeHTMLFetcher{html: simpleArticleHTML}

	err := runClean(context.Background(), client, c, ff, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: ruleSet.Len(),
		hashStore:   store,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Re-clean must have stored a fingerprint.
	has, herr := store.Has("n1")
	if herr != nil {
		t.Fatalf("store.Has: %v", herr)
	}
	if !has {
		t.Error("fingerprint must be stored after re-clean of tagged-but-unfingerprinted note")
	}
	// Body must have been written (cleaner ran).
	if client.lastPutID != "n1" {
		t.Error("UpdateNoteBody must be called when tagged note has no fingerprint")
	}
}

// @openspec raw-backups#was-cleaned-already
//
// TestRunClean_HTMLPath_PartialSuccess_SiteUnchanged_ReTagsWithoutOverwrite
// verifies the HTML-path partial-success recovery path: a prior clean run wrote
// the cleaned body (UpdateNoteBody succeeded) but failed to add cleanedTag.
// On retry the cleaner produces a different result for the already-cleaned body
// (cleaner is not idempotent w.r.t. markdown input), but re-cleaning the raw
// backup with the same live HTML produces the current note body — proving the
// prior run wrote it. cleanNote must re-tag without calling UpdateNoteBody again,
// preserving the previously-reviewed clean content.
func TestRunClean_HTMLPath_PartialSuccess_SiteUnchanged_ReTagsWithoutOverwrite(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const originalBody = "original body"
	const cleanedBody = "cleaned body"   // written by prior UpdateNoteBody
	const freshResult = "fresh re-clean" // what cleaner returns for cleaned body as input

	note := joplin.Note{ID: "n1", Title: "Article", Body: cleanedBody, SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	// Prior partial run already created a backup of the original body.
	client.rawBackupBodies = []string{originalBody}

	// Cleaner: cleaned body → fresh re-clean (not equal to cleanedBody → guard triggers)
	//          original body → cleaned body (confirms prior partial run)
	c := htmlMapCleaner{
		cleanedBody:  freshResult,
		originalBody: cleanedBody,
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		backup:      true, // opts.backup so rawBackupTag is relevant
	})
	if err != nil {
		t.Fatalf("recovery path must not error, got: %v", err)
	}
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody must NOT be called on confirmed recovery; lastPutID=%q", client.lastPutID)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("recovered note must be tagged as cleaned")
	}
}

// @openspec raw-backups#cannot-tell
//
// TestRunClean_HTMLPath_PartialSuccess_SiteChanged_ReturnsError verifies that
// when a raw backup exists with a different body but re-cleaning it with the
// current live HTML does NOT produce the current note body (site changed since
// the prior partial run), cleanNote returns an error directing the user to
// --force. Without this guard, the retry would silently overwrite the
// previously-reviewed clean content with whatever the changed site now returns.
func TestRunClean_HTMLPath_PartialSuccess_SiteChanged_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const originalBody = "original body"
	const cleanedBody = "cleaned body"      // written by prior UpdateNoteBody
	const freshResult = "fresh re-clean"    // cleaner result for note.Body (= cleanedBody)
	const backupResult = "different result" // cleaner result for backup (site changed, new output)

	note := joplin.Note{ID: "n1", Title: "Article", Body: cleanedBody, SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{originalBody}

	// Cleaner: cleaned body → fresh re-clean (guard triggers)
	//          original body → different result (not cleanedBody → cannot confirm prior run)
	c := htmlMapCleaner{
		cleanedBody:  freshResult,
		originalBody: backupResult,
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		backup:      true,
	})
	if err == nil {
		t.Fatal("ambiguous HTML-path partial success must return error, got nil")
	}
	if !strings.Contains(err.Error(), "force") {
		t.Errorf("error must mention --force; got: %v", err)
	}
	if client.lastPutID != "" {
		t.Errorf("UpdateNoteBody must NOT be called when ambiguous; lastPutID=%q", client.lastPutID)
	}
}

// @openspec raw-backups#cannot-tell-and-forced
//
// TestRunClean_HTMLPath_PartialSuccess_ForceOverridesGuard verifies that --force
// skips the HTML-path ambiguity guard and proceeds with UpdateNoteBody even when
// a raw backup exists with a body that cannot be confirmed as the output of a
// prior HTML clean. --force explicitly opts in to overwriting.
func TestRunClean_HTMLPath_PartialSuccess_ForceOverridesGuard(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const originalBody = "original body"
	const cleanedBody = "cleaned body"
	const freshResult = "fresh re-clean"

	note := joplin.Note{ID: "n1", Title: "Article", Body: cleanedBody, SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{originalBody}

	c := htmlMapCleaner{
		cleanedBody:  freshResult,
		originalBody: "something else", // would trigger error without --force
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		backup:      true,
		force:       true, // must bypass the guard
	})
	if err != nil {
		t.Fatalf("--force must bypass HTML-path guard, got: %v", err)
	}
	if client.lastPutID != "n1" {
		t.Errorf("UpdateNoteBody must be called when --force; lastPutID=%q", client.lastPutID)
	}
}

// TestRunClean_HTMLPath_NoOpClean_NonMatchingBackup_ConfirmedRecovery verifies
// that when an HTML clean returns Output == note.Body (no-op) and a non-matching
// raw backup exists, cleanNote does NOT create a new backup from the already-cleaned
// body. Instead it runs the partial-success guard: re-cleaning the backup with the
// live HTML confirms the prior run wrote the current body, so cleanNote re-tags
// without overwriting and without creating a misleadingly-labelled backup.
func TestRunClean_HTMLPath_NoOpClean_NonMatchingBackup_ConfirmedRecovery(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const rawBody = "raw body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Title: "Article", Body: cleanedBody, SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	// Non-matching backup: original raw body from before the prior HTML clean.
	client.rawBackupBodies = []string{rawBody}

	// htmlMapCleaner: note.Body (cleanedBody) → passthrough (= cleanedBody):
	// triggers result.Output == note.Body on the initial clean call.
	// rawBody → cleanedBody: confirms the prior partial-success run.
	c := htmlMapCleaner{
		rawBody: cleanedBody,
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		backup:      true,
	})
	if err != nil {
		t.Fatalf("confirmed partial-success must not error, got: %v", err)
	}
	if client.lastPutID != "" {
		t.Error("UpdateNoteBody must NOT be called on confirmed partial-success recovery")
	}
	if len(client.backupNotes) > 0 {
		t.Error("must not create a new backup when non-matching backup already exists (would overwrite raw with cleaned body)")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); !tagged {
		t.Error("recovered note must be tagged as cleaned")
	}
}

// TestRunClean_HTMLPath_NoOpClean_NonMatchingBackup_AmbiguousReturnsError
// verifies that when an HTML clean is a no-op and a non-matching backup exists
// but re-cleaning it does not reproduce the current note body (site changed),
// cleanNote returns an error. Without this guard the code would create a new
// backup labelled "raw" from an already-cleaned body and silently tag the note.
func TestRunClean_HTMLPath_NoOpClean_NonMatchingBackup_AmbiguousReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const rawBody = "raw body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Title: "Article", Body: cleanedBody, SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{rawBody}

	// rawBody → "something else": cannot confirm prior partial run.
	c := htmlMapCleaner{
		rawBody: "something else",
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		backup:      true,
	})
	if err == nil {
		t.Fatal("ambiguous non-matching backup on HTML no-op must return error, got nil")
	}
	if !strings.Contains(err.Error(), "force") {
		t.Errorf("error must mention --force; got: %v", err)
	}
	if len(client.backupNotes) > 0 {
		t.Error("must not create a new backup when ambiguous (would overwrite raw with cleaned body)")
	}
}

// TestRunClean_HTMLPath_OverwriteGuard_MatchingBackupUnblocksClean verifies
// that the HTML overwrite guard does not block a normal clean when at least one
// raw backup matches the current note body (proving the note is still pre-clean)
// even if another older backup does not match. Without tracking anyBackupMatchesNoteBody,
// the guard fires on the non-matching backup alone and returns a spurious --force error.
func TestRunClean_HTMLPath_OverwriteGuard_MatchingBackupUnblocksClean(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const rawBody = "raw body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Title: "Article", Body: rawBody, SourceURL: "https://example.com/article"}
	client := newCleanFakeClient(note)
	// Two backups: one matches current body (proves pre-clean state), one stale.
	client.rawBackupBodies = []string{rawBody, "old stale backup"}

	// htmlMapCleaner: rawBody → cleanedBody (HTML path clean succeeds).
	c := htmlMapCleaner{
		rawBody: cleanedBody,
	}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("matching backup proves pre-clean state; must not block with --force error, got: %v", err)
	}
	if client.lastPutID != "n1" {
		t.Errorf("UpdateNoteBody must be called; lastPutID=%q", client.lastPutID)
	}
	if client.lastPutBody != cleanedBody {
		t.Errorf("UpdateNoteBody body = %q, want %q", client.lastPutBody, cleanedBody)
	}
}

// trackingFetcher records whether FetchHTML was called, returning configured values.
type trackingFetcher struct {
	called bool
	html   string
	err    error
}

func (f *trackingFetcher) FetchHTML(_ context.Context, _ string) (string, error) {
	f.called = true
	return f.html, f.err
}

// @openspec article-cleaning#no-rule-for-the-site
//
// TestRunClean_NoRule_SkipsFetch verifies that when the cleaner has no rule for
// the note's source URL, FetchHTML is never called. Fetching for unsupported
// domains does unnecessary network work and, on --force, can block a passthrough
// path that should succeed without HTML.
func TestRunClean_NoRule_SkipsFetch(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "body", SourceURL: "https://no-rule.example.org/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t) // has rule for example.com but not no-rule.example.org
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	fetcher := &trackingFetcher{err: errors.New("fetch must not be called")}

	err := runClean(context.Background(), client, c, fetcher, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
	})
	if err != nil {
		t.Fatalf("no-rule note must succeed without fetch, got: %v", err)
	}
	if fetcher.called {
		t.Error("FetchHTML must not be called when cleaner has no rule for the source URL")
	}
}

// TestRunClean_Force_NoRule_SucceedsWithoutFetch verifies the regression: before
// the fix, --force on a note with no matching rule failed with a hard error when
// FetchHTML returned an error (fetch disabled / offline). After the fix, cleanNote
// skips the fetch for no-rule URLs, so --force succeeds with a no_rule passthrough.
func TestRunClean_Force_NoRule_SucceedsWithoutFetch(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Title: "Article", Body: "body", SourceURL: "https://no-rule.example.org/article"}
	client := newCleanFakeClient(note)

	ruleSet := loadTestRuleSet(t)
	c := articlecleaner.NewHeuristicCleaner(ruleSet)
	// Fetcher errors: simulates disabled fetcher or offline state.
	fetcher := &trackingFetcher{err: errors.New("fetcher disabled")}

	err := runClean(context.Background(), client, c, fetcher, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		force:       true,
	})
	if err != nil {
		t.Fatalf("--force + no rule must not fail when fetcher errors, got: %v", err)
	}
	if fetcher.called {
		t.Error("FetchHTML must not be called when cleaner has no rule for the source URL")
	}
}

// TestRunClean_PassthroughBenign_DryRun verifies that --dry-run skips tagging
// on the passthrough-benign path (no_rule with rules loaded = tag withheld).
// Dispatch table cell: C-PT × any backup state × dryRun.
func TestRunClean_PassthroughBenign_DryRun(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		dryRun:      true,
	})
	if err != nil {
		t.Fatalf("passthrough-benign dry-run must not error: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Error("--dry-run must not add podcast:cleaned on passthrough-benign path")
	}
}

// TestRunClean_NoOp_HTML_NoBackup_DryRun verifies that dry-run on the HTML
// no-op path (output == body, no prior backups) skips backup creation and
// tagging.
// Dispatch table cell: C-NO × HTML × BN × dryRun.
func TestRunClean_NoOp_HTML_NoBackup_DryRun(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	err := runClean(context.Background(), client, htmlPathCleaner{"raw body"}, &fakeHTMLFetcher{html: "<html>...</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		dryRun:      true,
	})
	if err != nil {
		t.Fatalf("HTML no-op dry-run must not error: %v", err)
	}
	if len(client.backupNotes) != 0 {
		t.Error("--dry-run must not call CreateBackupNote")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Error("--dry-run must not add podcast:cleaned")
	}
}

// TestRunClean_NoOp_MdOnly_NoBackupTag_ReturnsError verifies that a markdown-only
// no-op (output == body) with no raw_backup_tag set returns an error.
// Dispatch table cell: C-NO × MdOnly × BN × validation.
func TestRunClean_NoOp_MdOnly_NoBackupTag_ReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	// raw_backup_tag deliberately unset

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	// Markdown-only cleaner returning the same body (no-op).
	err := runClean(context.Background(), client, markdownOnlyCleaner{"body"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
	})
	if err == nil {
		t.Fatal("expected error when rawBackupTag unset on markdown-only no-op path")
	}
	if client.lastPutID != "" {
		t.Error("UpdateNoteBody must not be called")
	}
}

// TestRunClean_Apply_MatchingBackup_DryRun verifies that --dry-run skips
// writes when a matching backup already exists and the cleaner produces a
// different output.
// Dispatch table cell: C-AP × any path × BM × dryRun.
func TestRunClean_Apply_MatchingBackup_DryRun(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const rawBody = "raw body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Body: rawBody, SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Backup exists that matches the current (raw) body.
	client.rawBackupBodies = []string{rawBody}

	err := runClean(context.Background(), client, markdownOnlyCleaner{cleanedBody}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		dryRun:      true,
	})
	if err != nil {
		t.Fatalf("apply + matching backup + dry-run must not error: %v", err)
	}
	if client.lastPutID != "" {
		t.Error("--dry-run must not call UpdateNoteBody")
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Error("--dry-run must not add podcast:cleaned")
	}
}

// TestRunClean_Apply_Force_StaleBackup_MdOnly verifies that --force on the
// markdown-only apply path with stale backups creates a new backup and writes.
// Dispatch table cell: C-AP × MdOnly × BS × force.
func TestRunClean_Apply_Force_StaleBackup_MdOnly(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const staleBody = "stale backup body"
	const noteBody = "current body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Body: noteBody, SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{staleBody} // stale: doesn't match noteBody

	// Provide HTML so --force doesn't fail with "fetcher returned no HTML".
	// The markdownOnlyCleaner ignores HTML and always returns PathMarkdownOnly.
	err := runClean(context.Background(), client, markdownOnlyCleaner{cleanedBody}, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		force:       true,
	})
	if err != nil {
		t.Fatalf("--force on md-only apply with stale backup must succeed: %v", err)
	}
	if client.lastPutID != "n1" {
		t.Error("UpdateNoteBody must be called with --force")
	}
	if len(client.backupNotes) == 0 {
		t.Error("CreateBackupNote must be called (markdown-only always requires backup)")
	}
}

// TestRunClean_PartialSuccess_DryRun_Confirmed_DoesNotTag verifies that when
// confirmPriorRun confirms a stale backup and dryRun is active, the tag is not added.
// Dispatch table cell: C-NO/C-AP × BS × confirmed × dryRun (line 78 in confirmOrTag).
func TestRunClean_PartialSuccess_DryRun_Confirmed_DoesNotTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const rawBody = "raw body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Body: cleanedBody, SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// Stale backup: rawBody cleans to cleanedBody — confirms prior run.
	client.rawBackupBodies = []string{rawBody}

	// markdownMapCleaner: rawBody → cleanedBody, cleanedBody → cleanedBody (no-op).
	c := markdownMapCleaner{rawBody: cleanedBody}

	err := runClean(context.Background(), client, c, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		dryRun:      true,
	})
	if err != nil {
		t.Fatalf("confirmed partial success + dry-run must not error: %v", err)
	}
	if tagged, _ := client.HasTag(context.Background(), "n1", "podcast:cleaned"); tagged {
		t.Error("--dry-run must not add podcast:cleaned even on confirmed partial success")
	}
}

// TestRunClean_Apply_Force_StaleBackup_DryRun verifies that force + stale backup +
// dryRun returns nil without writing.
// Dispatch table cell: C-AP × BS × force × dryRun (lines 219-221 in execApply).
func TestRunClean_Apply_Force_StaleBackup_DryRun(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const staleBody = "stale backup body"
	const noteBody = "current body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Body: noteBody, SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{staleBody}

	err := runClean(context.Background(), client, markdownOnlyCleaner{cleanedBody}, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		force:       true,
		dryRun:      true,
	})
	if err != nil {
		t.Fatalf("force + stale backup + dry-run must not error: %v", err)
	}
	if client.lastPutID != "" {
		t.Error("--dry-run must not call UpdateNoteBody")
	}
}

// TestRunClean_NoOp_HTML_CreateBackupError propagates CreateBackupNote failure
// on the HTML no-op path with backup requested.
// Dispatch table cell: C-NO × HTML × BN × createBackup error.
func TestRunClean_NoOp_HTML_CreateBackupError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "raw body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.backupErr = fmt.Errorf("backup storage full")

	err := runClean(context.Background(), client, htmlPathCleaner{"raw body"}, &fakeHTMLFetcher{html: "<html>...</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		backup:      true,
	})
	if err == nil {
		t.Fatal("expected error when CreateBackupNote fails on HTML no-op path")
	}
	if client.lastPutID != "" {
		t.Error("UpdateNoteBody must not be called after backup failure")
	}
}

// TestRunClean_AddTagError_Passthrough propagates AddTag failure on the
// passthrough-benign path (covers tagAndHash error branch).
func TestRunClean_AddTagError_Passthrough(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Body: "body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.addTagErrFor = "podcast:cleaned"

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
	})
	if err == nil {
		t.Fatal("expected error when AddTag fails on passthrough-benign path")
	}
}

// TestRunClean_Apply_Force_StaleBackup_CreateBackupError propagates CreateBackupNote
// failure when --force bypasses the stale-backup guard.
// Dispatch table cell: C-AP × BS × force × createBackup error.
func TestRunClean_Apply_Force_StaleBackup_CreateBackupError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	note := joplin.Note{ID: "n1", Body: "current body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	client.rawBackupBodies = []string{"stale body"}
	client.backupErr = fmt.Errorf("disk full")

	err := runClean(context.Background(), client, markdownOnlyCleaner{"cleaned body"}, &fakeHTMLFetcher{html: "<html>article</html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		force:       true,
	})
	if err == nil {
		t.Fatal("expected error when CreateBackupNote fails on force path")
	}
	if client.lastPutID != "" {
		t.Error("UpdateNoteBody must not be called after backup failure")
	}
}

// TestRunClean_TagAndHash_HashStoreSetError propagates hashStore.Set failure on
// a clean apply path (covers tagAndHash hashStore error branch).
func TestRunClean_TagAndHash_HashStoreSetError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	note := joplin.Note{ID: "n1", Body: "original body", SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)

	store := &failingHashStore{setErr: fmt.Errorf("disk full")}

	err := runClean(context.Background(), client, passthroughWithReasonCleaner{"no_rule"}, &fakeHTMLFetcher{}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		hashStore:   store,
	})
	if err == nil {
		t.Fatal("expected error when hashStore.Set fails")
	}
}

// failingHashStore satisfies hashStorer; fails on Set.
type failingHashStore struct{ setErr error }

func (s *failingHashStore) Has(_ string) (bool, error)             { return false, nil }
func (s *failingHashStore) Verify(_, _ string) (bool, error)       { return true, nil }
func (s *failingHashStore) VerifySource(_, _ string) (bool, error) { return true, nil }
func (s *failingHashStore) Set(_, _, _ string) error               { return s.setErr }

// @openspec raw-backups#before-replacing
//
// TestRunClean_Apply_HTML_NoBackup_RawBackupTagSet_CreatesBackup is a
// regression test for the backupNone + HTML partial-success overwrite risk.
// When rawBackupTag is configured, the first HTML write must always create a
// raw backup to prove pre-clean state — even without the --backup flag.
// Dispatch table cell: C-AP × HTML × BN (rawBackupTag set, no --backup).
func TestRunClean_Apply_HTML_NoBackup_RawBackupTagSet_CreatesBackup(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")
	viper.Set("cleaner.raw_backup_tag", "podcast:raw-backup")

	const rawBody = "raw body"
	const cleanedBody = "cleaned body"

	note := joplin.Note{ID: "n1", Body: rawBody, SourceURL: "https://example.com/a"}
	client := newCleanFakeClient(note)
	// No existing backups (backupNone state).

	// htmlMapCleaner: rawBody → cleanedBody (Apply outcome, HTML path).
	err := runClean(context.Background(), client, htmlMapCleaner{rawBody: cleanedBody}, &fakeHTMLFetcher{html: "<html><body>" + rawBody + "</body></html>"}, runCleanOpts{
		noteIDs:     []string{"n1"},
		rulesLoaded: 1,
		// backup flag intentionally false — rawBackupTag alone should trigger backup.
	})
	if err != nil {
		t.Fatalf("apply + HTML + no backup + rawBackupTag must succeed: %v", err)
	}
	if len(client.backupOpts) == 0 {
		t.Error("backup must be created for first HTML write when rawBackupTag is configured, even without --backup flag")
	}
	if client.lastPutID != "n1" {
		t.Error("UpdateNoteBody must be called on apply path")
	}
}
