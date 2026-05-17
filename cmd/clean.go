package cmd

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/articlecleaner"
	"github.com/user/podcast-creator/internal/articlecleaner/rules"
	"github.com/user/podcast-creator/internal/joplin"
)

// hashStorer is the minimal interface runClean needs from a clean-hash store.
type hashStorer interface {
	Has(noteID string) (bool, error)
	Verify(noteID, body string) (bool, error)
	VerifySource(noteID, sourceURL string) (bool, error)
	Set(noteID, body, sourceURL string) error
}

// cleanClient is the minimal interface runClean needs from a Joplin client.
type cleanClient interface {
	GetNote(ctx context.Context, noteID string) (joplin.Note, error)
	AddTag(ctx context.Context, noteID, tagName string) error
	HasTag(ctx context.Context, noteID, tagName string) (bool, error)
	UpdateNoteBody(ctx context.Context, noteID, body string) error
	CreateBackupNote(ctx context.Context, sourceID, body string, opts joplin.BackupOpts) (string, error)
	DeleteNote(ctx context.Context, noteID string) error
	FindRawBackupBodies(ctx context.Context, noteID, backupTag string) ([]string, error)
}

// htmlFetcher fetches raw HTML for a URL.
type htmlFetcher interface {
	FetchHTML(ctx context.Context, rawURL string) (string, error)
}

// runCleanOpts holds parsed flags for runClean.
type runCleanOpts struct {
	noteIDs     []string
	force       bool
	backup      bool
	dryRun      bool
	rulesLoaded int        // effective rule count from Set.Len(); 0 = no rules active
	hashStore   hashStorer // nil disables fingerprint tracking
}

var cleanCmd = &cobra.Command{
	Use:   "clean [note-id...]",
	Short: "Clean article notes using per-domain heuristic rules",
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newJoplinClient()
		if err != nil {
			return err
		}

		rulesDir, _ := cmd.Flags().GetString("rules-dir")
		ruleSet, err := loadRuleSet(rulesDir)
		if err != nil {
			return fmt.Errorf("load rules: %w", err)
		}

		cleaner := articlecleaner.NewHeuristicCleaner(ruleSet)

		f := buildFetcher(nil)

		force, _ := cmd.Flags().GetBool("force")
		backup, _ := cmd.Flags().GetBool("backup")
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		useQueued, _ := cmd.Flags().GetBool("queued")

		noteIDs := args
		if useQueued {
			notes, err := client.ListQueuedNotes(cmd.Context())
			if err != nil {
				return fmt.Errorf("list queued notes: %w", err)
			}
			for _, n := range notes {
				noteIDs = append(noteIDs, n.ID)
			}
		}

		hs, err := resolveHashStore()
		if err != nil {
			return err
		}

		return runClean(cmd.Context(), client, cleaner, f, runCleanOpts{
			noteIDs:     noteIDs,
			force:       force,
			backup:      backup,
			dryRun:      dryRun,
			rulesLoaded: ruleSet.Len(),
			hashStore:   hs,
		})
	},
}

func init() {
	cleanCmd.Flags().Bool("queued", false, "clean notes with the queued tag")
	cleanCmd.Flags().Bool("force", false, "re-clean notes that already have the cleaned tag")
	cleanCmd.Flags().Bool("backup", false, "create a raw-body backup note before cleaning")
	cleanCmd.Flags().Bool("dry-run", false, "show what would change without writing to Joplin")
	cleanCmd.Flags().String("rules-dir", "", "extra rules directory (highest precedence)")
	rootCmd.AddCommand(cleanCmd)
}

// validateRules returns an error when set contains no rules. An empty set means
// no rule files were found in any configured directory, which is almost always a
// configuration mistake: without rules every note would be silently tagged as
// cleaned, defeating the cleaning gate entirely.
func validateRules(set *rules.Set) error {
	if set.Len() == 0 {
		return fmt.Errorf("no cleaning rules loaded — add rules to ~/.podcast/rules or set cleaner.rules_dir")
	}
	return nil
}

// loadRuleSet loads YAML rules from default directories plus an optional extra dir.
// Directory precedence (low → high):
//  1. ~/.podcast/rules
//  2. <dir of loaded config file>/rules
//  3. cleaner.rules_dir config key
//  4. --rules-dir CLI flag (extraDir)
func loadRuleSet(extraDir string) (*rules.Set, error) {
	var lenientDirs []string
	if home, err := os.UserHomeDir(); err == nil {
		lenientDirs = append(lenientDirs, filepath.Join(home, ".podcast", "rules"))
	}
	if cfgFile := viper.ConfigFileUsed(); cfgFile != "" {
		lenientDirs = append(lenientDirs, filepath.Join(filepath.Dir(cfgFile), "rules"))
	}
	if cfgRulesDir := viper.GetString("cleaner.rules_dir"); cfgRulesDir != "" {
		lenientDirs = append(lenientDirs, cfgRulesDir)
	}
	if extraDir != "" {
		return rules.LoadStrict(lenientDirs, extraDir)
	}
	return rules.Load(lenientDirs)
}

// runClean executes the cleaning pipeline for the given note IDs.
func runClean(ctx context.Context, client cleanClient, cleaner articlecleaner.ArticleCleaner, fetcher htmlFetcher, opts runCleanOpts) error {
	cleanedTag := viper.GetString("cleaner.cleaned_tag")
	rawBackupTag := viper.GetString("cleaner.raw_backup_tag")
	queuedTag := viper.GetString("joplin.tag_queued")
	publishedTag := viper.GetString("joplin.tag_published")

	// Deduplicate noteIDs preserving first-seen order so that a note supplied
	// both as a positional arg and via --queued is not processed twice.
	seen := make(map[string]bool, len(opts.noteIDs))
	deduped := opts.noteIDs[:0:0]
	for _, id := range opts.noteIDs {
		if !seen[id] {
			seen[id] = true
			deduped = append(deduped, id)
		}
	}
	opts.noteIDs = deduped

	if len(opts.noteIDs) == 0 {
		return fmt.Errorf("no note IDs specified — pass note IDs as arguments or use --queued")
	}

	if cleanedTag == "" {
		return fmt.Errorf("cleaner.cleaned_tag is not set — add it to config or set CLEANER_CLEANED_TAG (default: podcast:cleaned)")
	}

	if opts.backup && rawBackupTag == "" {
		return fmt.Errorf("cleaner.raw_backup_tag is not set — add it to config or set CLEANER_RAW_BACKUP_TAG")
	}

	// Warn when rules are loaded but the fetcher is disabled. Without HTML, rules
	// that match source URLs will not clean note bodies, so the generate gate
	// will block those notes. Set fetcher.enabled: true in config to fix this.
	if opts.rulesLoaded > 0 && !viper.GetBool("fetcher.enabled") {
		log.Printf("warning: fetcher.enabled is not set but %d cleaning rule(s) are loaded — HTML fetching is required for URL-based rules; set fetcher.enabled: true in config", opts.rulesLoaded)
	}

	var errs []error
	for _, noteID := range opts.noteIDs {
		if err := cleanNote(ctx, client, cleaner, fetcher, noteID, cleanedTag, rawBackupTag, queuedTag, publishedTag, opts); err != nil {
			log.Printf("clean note %s: %v", noteID, err)
			errs = append(errs, fmt.Errorf("note %s: %w", noteID, err))
		}
	}
	return errors.Join(errs...)
}

func cleanNote(ctx context.Context, client cleanClient, cleaner articlecleaner.ArticleCleaner, fetcher htmlFetcher, noteID, cleanedTag, rawBackupTag, queuedTag, publishedTag string, opts runCleanOpts) error {
	note, err := client.GetNote(ctx, noteID)
	if err != nil {
		return fmt.Errorf("get note %s: %w", noteID, err)
	}

	// Stage 0: early exits.
	if skip, err := shouldSkipNote(ctx, client, note, noteID, cleanedTag, opts); skip || err != nil {
		return err
	}
	if note.SourceURL == "" {
		return tagManualNote(ctx, client, note, noteID, cleanedTag, opts)
	}

	// Stage 1: read state.
	html, htmlErr := maybeFetchHTML(ctx, cleaner, fetcher, note.SourceURL, noteID, opts)
	if htmlErr != nil {
		return htmlErr
	}

	result, err := cleaner.Clean(ctx, articlecleaner.Input{
		SourceURL: note.SourceURL, HTML: html, Markdown: note.Body, LiveBody: note.Body,
	})
	if err != nil {
		return fmt.Errorf("clean: %w", err)
	}

	// Stage 2: classify.
	outcome := classifyCleanerResult(result, note.Body)

	var backups []string
	if rawBackupTag != "" {
		backups, err = client.FindRawBackupBodies(ctx, noteID, rawBackupTag)
		if err != nil {
			return fmt.Errorf("load backups for %s: %w", noteID, err)
		}
	}
	state := classifyBackups(note.Body, backups)

	// Stage 3: act.
	return executeDecision(ctx, client, cleaner, executionInput{
		decision:     cleanDecision{outcome: outcome, state: state, path: result.Path},
		noteID:       noteID,
		noteBody:     note.Body,
		sourceURL:    note.SourceURL,
		result:       result,
		backups:      backups,
		html:         html,
		cleanedTag:   cleanedTag,
		rawBackupTag: rawBackupTag,
		queuedTag:    queuedTag,
		publishedTag: publishedTag,
		opts:         opts,
	})
}

// shouldSkipNote returns (true, nil) when the note should be skipped without
// cleaning, or (false, err) when an error prevents the skip decision.
func shouldSkipNote(ctx context.Context, client cleanClient, note joplin.Note, noteID, cleanedTag string, opts runCleanOpts) (bool, error) {
	if opts.force {
		return false, nil
	}
	tagged, err := client.HasTag(ctx, noteID, cleanedTag)
	if err != nil {
		return false, fmt.Errorf("check tag %s: %w", cleanedTag, err)
	}
	if !tagged {
		return false, nil
	}
	if opts.hashStore == nil {
		return true, nil
	}
	has, herr := opts.hashStore.Has(noteID)
	if herr != nil {
		return false, fmt.Errorf("check fingerprint for %s: %w", noteID, herr)
	}
	if !has {
		log.Printf("clean note %s: no fingerprint record; re-cleaning to store hash", noteID)
		return false, nil
	}
	bodyOK, verr := opts.hashStore.Verify(noteID, note.Body)
	if verr != nil {
		return false, fmt.Errorf("verify hash for %s: %w", noteID, verr)
	}
	if !bodyOK {
		log.Printf("clean note %s: body changed since last clean; re-cleaning", noteID)
		return false, nil
	}
	srcOK, serr := opts.hashStore.VerifySource(noteID, note.SourceURL)
	if serr != nil {
		return false, fmt.Errorf("verify source for %s: %w", noteID, serr)
	}
	if !srcOK {
		log.Printf("clean note %s: source_url changed since last clean; re-cleaning", noteID)
		return false, nil
	}
	return true, nil
}

// tagManualNote tags a note with no source URL as cleaned and refreshes its fingerprint.
func tagManualNote(ctx context.Context, client cleanClient, note joplin.Note, noteID, cleanedTag string, opts runCleanOpts) error {
	if opts.dryRun {
		return nil
	}
	if err := client.AddTag(ctx, noteID, cleanedTag); err != nil {
		return fmt.Errorf("tag manual note %s: %w", noteID, err)
	}
	if opts.hashStore != nil {
		if herr := opts.hashStore.Set(noteID, note.Body, ""); herr != nil {
			return fmt.Errorf("persist fingerprint for %s: %w", noteID, herr)
		}
	}
	return nil
}

// maybeFetchHTML fetches raw HTML when the cleaner has a rule for sourceURL.
// Returns ("", nil) when HTML is unavailable on a non-forced clean.
func maybeFetchHTML(ctx context.Context, cleaner articlecleaner.ArticleCleaner, fetcher htmlFetcher, sourceURL, noteID string, opts runCleanOpts) (string, error) {
	wantsHTML := true
	if checker, ok := cleaner.(articlecleaner.HTMLNeedChecker); ok {
		wantsHTML = checker.NeedsHTML(sourceURL)
	}
	if !wantsHTML {
		return "", nil
	}
	html, fetchErr := fetcher.FetchHTML(ctx, sourceURL)
	if fetchErr != nil {
		if opts.force {
			return "", fmt.Errorf("fetch HTML for %s: %w", sourceURL, fetchErr)
		}
		log.Printf("clean note %s: fetch failed (%v); trying markdown-only path", noteID, fetchErr)
		return "", nil
	}
	if html == "" && opts.force {
		return "", fmt.Errorf("fetch HTML for %s: fetcher returned no HTML (is fetcher.enabled set?)", sourceURL)
	}
	return html, nil
}
