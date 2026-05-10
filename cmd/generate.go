package cmd

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/episode"
	"github.com/user/podcast-creator/internal/fetcher"
	"github.com/user/podcast-creator/internal/joplin"
	"github.com/user/podcast-creator/internal/markdown"
	"github.com/user/podcast-creator/internal/tts"
)

var generateCmd = &cobra.Command{
	Use:   "generate",
	Short: "Generate podcast episodes from Joplin notes",
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := newTTSProvider()
		if err != nil {
			return err
		}
		verbose, _ := cmd.Flags().GetBool("verbose")
		if verbose {
			provider.Log = cmd.ErrOrStderr()
		}
		client, err := newJoplinClient()
		if err != nil {
			return err
		}
		noClean, _ := cmd.Flags().GetBool("noclean")
		saveArtifacts, _ := cmd.Flags().GetBool("save-artifacts")
		if saveArtifacts {
			viper.Set("cleaner.save_artifacts", true)
		}
		var verboseLog io.Writer
		if verbose {
			verboseLog = cmd.ErrOrStderr()
		}
		c, collector := buildCleaner(noClean, cmd.ErrOrStderr(), verboseLog)
		f := buildFetcher(verboseLog)
		err = runGenerate(cmd.Context(), client, provider, viper.GetString("output.dir"), c, f)
		if verbose && collector != nil {
			printCleanerStats(cmd.ErrOrStderr(), collector.Stats())
		}
		return err
	},
}

func init() {
	generateCmd.Flags().BoolP("verbose", "v", false, "Print TTS request/response details to stderr")
	generateCmd.Flags().Bool("noclean", false, "Skip LLM cleaning even when cleaner.endpoint is configured")
	generateCmd.Flags().Bool("save-artifacts", false, "Save raw.md and cleaned.md alongside each episode")
	rootCmd.AddCommand(generateCmd)
}

// noteTask holds the parsed data for one queued note after the pre-validation
// pass, ready for synthesis.
type noteTask struct {
	note               joplin.Note
	article            *markdown.Article
	slug               string
	bodyHash           string // SHA-256 hex of the raw note body
	rawBody            string // original note body, used for artifact saving
	cleanedBody        string // cleaner output (may equal rawBody on fallback)
	alreadySynthesised bool   // true when files exist from a previous run
}

// bodyHash returns the SHA-256 hex digest of s.
func bodyHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", sum)
}

// runGenerateAssets synthesises MP3s and writes meta files for every queued
// note. It returns the Joplin IDs of all processed notes and, grouped by note,
// the paths of every file created. Callers that run a longer pipeline (e.g.
// "all") can defer tagging until the full pipeline succeeds and roll back the
// files if a subsequent step fails; per-note grouping lets them preserve files
// only for notes already tagged published in Joplin.
//
// The function is atomic with respect to the output directory: if any step
// fails after files have been written, the deferred rollback removes every file
// created during this call so that the next retry starts from a clean state.
func runGenerateAssets(ctx context.Context, client joplin.Client, provider tts.Provider, outputDir string, c markdown.Cleaner, f fetcher.Fetcher) (_ []string, _ [][]string, outErr error) {
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("create output dir: %w", err)
	}

	notes, err := client.ListQueuedNotes(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list queued notes: %w", err)
	}

	// Build a JoplinID → slug index from pre-existing meta files so we can
	// detect a note that was synthesised under a different slug (e.g. renamed
	// after a publish-success/tag-failure run) before generating a duplicate.
	existingByID, err := indexExistingMetas(outputDir)
	if err != nil {
		return nil, nil, err
	}

	// Phase 1: parse every note and validate all slugs before writing anything.
	// This ensures duplicate slugs and pre-existing files are caught atomically,
	// leaving no partial output behind on failure.
	tasks := make([]noteTask, 0, len(notes))
	seen := make(map[string]bool, len(notes))
	for _, note := range notes {
		body, err := client.GetNoteBody(ctx, note.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("get note body %s: %w", note.ID, err)
		}

		if note.SourceURL != "" {
			if fetched, fetchErr := f.Fetch(ctx, note.SourceURL); fetchErr != nil {
				_, _ = fmt.Fprintf(os.Stderr, "warning: fetch %s failed: %v, using Joplin body\n", note.SourceURL, fetchErr)
			} else if fetched != "" {
				body = fetched
			}
		}
		fmt.Fprintf(os.Stderr, "generate: %q (%d chars)\n", note.Title, len(body))
		cleaned, cleanErr := c.Clean(ctx, body)
		if cleanErr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "warning: cleaner failed for note %s, using uncleaned text: %v\n", note.ID, cleanErr)
			cleaned = body
		}
		article, parseErr := markdown.Parse(cleaned)
		if article == nil {
			return nil, nil, fmt.Errorf("parse markdown %s: %w", note.ID, parseErr)
		}
		if article.Title == "" {
			article.Title = note.Title
		}

		slug, err := episode.Slugify(article.Title)
		if err != nil {
			return nil, nil, fmt.Errorf("slugify %q: %w", article.Title, err)
		}

		if seen[slug] {
			return nil, nil, fmt.Errorf("duplicate slug %q — two queued notes share the same title", slug)
		}
		seen[slug] = true

		outPath := filepath.Join(outputDir, slug+".mp3")
		metaPath := filepath.Join(outputDir, slug+".meta.yaml")
		mp3Exists := fileExists(outPath)
		metaExists := fileExists(metaPath)
		switch {
		case mp3Exists && metaExists:
			// Both files exist. Reuse them only if the meta belongs to this exact
			// note — the slug alone is not sufficient because two different notes
			// could share a title. Any mismatch is a hard conflict.
			existing, readErr := episode.ReadMeta(metaPath)
			if readErr != nil || existing.JoplinID != note.ID {
				return nil, nil, fmt.Errorf("output file already exists: %s — a previous episode used this slug", outPath)
			}
			// Guard against reusing stale audio for an edited note. An empty
			// hash means the meta predates this check; treat it as potentially
			// stale rather than silently publishing wrong audio.
			hash := bodyHash(body)
			if existing.BodyHash != hash {
				return nil, nil, fmt.Errorf(
					"note body changed since last synthesis (slug %q) — delete %s and %s to regenerate",
					slug, outPath, metaPath,
				)
			}
			// Guard against a Joplin-title-only change on notes without a
			// markdown heading. SpeakableText prepends "The following article is
			// titled <title>." so a changed title produces different audio even
			// when the body hash is unchanged.
			if existing.Title != article.Title {
				return nil, nil, fmt.Errorf(
					"note title changed since last synthesis (slug %q) — delete %s and %s to regenerate",
					slug, outPath, metaPath,
				)
			}
			// Files belong to this note and the content is unchanged. Mark the
			// task so Phase 2 skips synthesis and reuses the existing files.
			tasks = append(tasks, noteTask{note: note, article: article, slug: slug, bodyHash: hash, rawBody: body, cleanedBody: cleaned, alreadySynthesised: true})
		case mp3Exists || metaExists:
			// Exactly one of the two files exists — partial/corrupt state. Treat
			// as a hard conflict to avoid silently building on broken output.
			conflicting := outPath
			if metaExists {
				conflicting = metaPath
			}
			return nil, nil, fmt.Errorf("output file already exists: %s — a previous episode used this slug", conflicting)
		default:
			// Guard against publishing a renamed note as a second episode. If
			// this note's JoplinID already appears in a meta file under a
			// different slug, the old files are still in the output directory.
			// Generating new files here would cause ScanMetas to advertise both
			// slugs in the feed, duplicating the episode.
			if oldSlug, ok := existingByID[note.ID]; ok {
				return nil, nil, fmt.Errorf(
					"note %q has existing files under old slug %q (title may have changed) — "+
						"delete %s and %s before retrying",
					note.ID, oldSlug,
					filepath.Join(outputDir, oldSlug+".meta.yaml"),
					filepath.Join(outputDir, oldSlug+".mp3"),
				)
			}
			tasks = append(tasks, noteTask{note: note, article: article, slug: slug, bodyHash: bodyHash(body), rawBody: body, cleanedBody: cleaned})
		}
	}

	// Phase 2: synthesise now that all slugs are confirmed unique and conflict-free.
	// noteFiles[i] holds the paths created for processedIDs[i]; the defer below
	// rolls back all of them on failure so the next retry starts from a clean state.
	var noteFiles [][]string
	defer func() {
		if outErr != nil {
			for _, files := range noteFiles {
				for _, f := range files {
					_ = os.Remove(f)
				}
			}
		}
	}()

	saveArtifacts := viper.GetBool("cleaner.save_artifacts")
	var processedIDs []string
	for _, task := range tasks {
		outPath := filepath.Join(outputDir, task.slug+".mp3")
		metaPath := filepath.Join(outputDir, task.slug+".meta.yaml")

		if task.alreadySynthesised {
			// Files were created by a previous run that published successfully
			// but failed to tag this note. Skip synthesis and reuse them.
			// nil entry ensures rollback never removes these preexisting files.
			noteFiles = append(noteFiles, nil)
			processedIDs = append(processedIDs, task.note.ID)
			continue
		}

		durationSeconds, err := provider.Synthesise(ctx, task.article.SpeakableText(), outPath)
		if err != nil {
			return nil, nil, fmt.Errorf("synthesise %s: %w", task.slug, err)
		}
		// Register paths so the defer removes any partial files on failure.
		paths := []string{outPath, metaPath}
		if saveArtifacts {
			rawPath := filepath.Join(outputDir, task.slug+".raw.md")
			cleanedPath := filepath.Join(outputDir, task.slug+".cleaned.md")
			paths = append(paths, rawPath, cleanedPath)
			if err := os.WriteFile(rawPath, []byte(task.rawBody), 0644); err != nil {
				return nil, nil, fmt.Errorf("write raw artifact %s: %w", task.slug, err)
			}
			if err := os.WriteFile(cleanedPath, []byte(task.cleanedBody), 0644); err != nil {
				return nil, nil, fmt.Errorf("write cleaned artifact %s: %w", task.slug, err)
			}
		}
		noteFiles = append(noteFiles, paths)

		var fileSize int64
		if info, err := os.Stat(outPath); err == nil {
			fileSize = info.Size()
		}

		meta := &episode.Meta{
			Title:           task.article.Title,
			Slug:            task.slug,
			JoplinID:        task.note.ID,
			SourceURL:       task.note.SourceURL,
			PublishedAt:     time.Now().UTC(),
			DurationSeconds: durationSeconds,
			FileSizeBytes:   fileSize,
			Description:     task.article.Description,
			BodyHash:        task.bodyHash,
		}
		if err := meta.WriteTo(outputDir); err != nil {
			return nil, nil, fmt.Errorf("write meta %s: %w", task.slug, err)
		}

		processedIDs = append(processedIDs, task.note.ID)
	}
	return processedIDs, noteFiles, nil
}

// runGenerate is the implementation for the standalone 'generate' command.
// It calls runGenerateAssets and immediately tags every processed note as
// published.
//
// Files for notes that AddTag has already marked published are preserved: those
// notes will no longer appear in ListQueuedNotes and deleting their files would
// lose those episodes permanently. Files for notes not yet tagged are removed on
// failure so the batch can be retried cleanly once the transient error is fixed.
func runGenerate(ctx context.Context, client joplin.Client, provider tts.Provider, outputDir string, c markdown.Cleaner, f fetcher.Fetcher) error {
	tagPublished := viper.GetString("joplin.tag_published")
	ids, noteFiles, err := runGenerateAssets(ctx, client, provider, outputDir, c, f)
	if err != nil {
		return err
	}
	for i, id := range ids {
		if err := client.AddTag(ctx, id, tagPublished); err != nil {
			// Notes 0..i-1 are definitively tagged; preserve their files.
			// Note i is uncertain: AddTag is an HTTP POST that can succeed
			// server-side before the response fails, so the tag may have been
			// applied. Preserve its files too; the alreadySynthesised check
			// handles retries. Notes i+1..N-1 were never touched; remove their
			// files so the batch can be retried without a conflict check error.
			for j := i + 1; j < len(noteFiles); j++ {
				for _, f := range noteFiles[j] {
					_ = os.Remove(f)
				}
			}
			return fmt.Errorf("add tag %s: %w", id, err)
		}
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// indexExistingMetas scans dir for *.meta.yaml files and returns a map from
// JoplinID to slug. The index is used to detect notes that were previously
// synthesised under a different slug (e.g. after the note was renamed in Joplin
// between a publish-success/tag-failure run and the retry).
//
// A corrupt or unreadable meta is treated as a fatal error: silently skipping
// it would leave the index incomplete and allow a renamed note to bypass
// old-slug detection, get published under a new slug, and only then cause feed
// to fail — after the note has already left the queue.
func indexExistingMetas(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read output dir: %w", err)
	}
	index := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".meta.yaml") {
			continue
		}
		m, readErr := episode.ReadMeta(filepath.Join(dir, e.Name()))
		if readErr != nil {
			return nil, fmt.Errorf("read meta %s: %w", e.Name(), readErr)
		}
		if m.JoplinID == "" {
			continue // predates joplin_id field — rename detection unavailable for this episode
		}
		if existingSlug, ok := index[m.JoplinID]; ok {
			return nil, fmt.Errorf(
				"joplin note %q appears in both %s and %s — "+
					"delete the stale episode pair (.meta.yaml and .mp3) before retrying",
				m.JoplinID,
				filepath.Join(dir, existingSlug+".meta.yaml"),
				filepath.Join(dir, m.Slug+".meta.yaml"),
			)
		}
		index[m.JoplinID] = m.Slug
	}
	return index, nil
}
