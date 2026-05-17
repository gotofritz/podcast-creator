package cmd

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/cleanhash"
	"github.com/user/podcast-creator/internal/episode"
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
		saveArtifacts, _ := cmd.Flags().GetBool("save-artifacts")
		if saveArtifacts {
			viper.Set("cleaner.save_artifacts", true)
		}
		return runGenerate(cmd.Context(), client, provider, viper.GetString("output.dir"))
	},
}

func init() {
	generateCmd.Flags().BoolP("verbose", "v", false, "Print TTS request/response details to stderr")
	generateCmd.Flags().Bool("save-artifacts", false, "Save body.md alongside each episode")
	generateCmd.Flags().Bool("noclean", false, "")
	_ = generateCmd.Flags().MarkDeprecated("noclean", "cleaning is now a separate step ('podcast clean'); this flag is a no-op and will be removed in a future release")
	rootCmd.AddCommand(generateCmd)
}

// osUserHomeDir is a package-level variable so tests can override it to simulate
// home-directory resolution failures without modifying the real environment.
var osUserHomeDir = os.UserHomeDir

// osRename is a package-level variable so tests can inject failures into
// rollbackSnapEntry's restore phase without modifying the real filesystem.
var osRename = os.Rename

// resolveHashStore returns a Store rooted at the default path. Returns an error
// when the home directory cannot be determined so callers can propagate it as a
// hard failure rather than silently disabling fingerprint enforcement.
func resolveHashStore() (*cleanhash.Store, error) {
	home, err := osUserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home dir for fingerprint store: %w", err)
	}
	return cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml")), nil
}

// noteTask holds the parsed data for one queued note after the pre-validation
// pass, ready for synthesis.
type noteTask struct {
	note                joplin.Note
	article             *markdown.Article
	slug                string
	bodyHash            string    // SHA-256 hex of the note body fed to TTS
	body                string    // note body fed to TTS (fetched or Joplin body)
	alreadySynthesised  bool      // true when files exist from a previous run
	existingSourceURL   string    // source_url from the existing meta (alreadySynthesised only)
	existingPublishedAt time.Time // published_at from the existing meta (alreadySynthesised only)
	isLegacyRegen       bool      // true when pre-existing files must be snapshotted before overwrite
	needsSnapshot       bool      // true when existing v2 files must be snapshotted before re-synthesis
	originalPublishedAt time.Time // non-zero: preserves published_at across forced re-synthesis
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
func runGenerateAssets(ctx context.Context, client joplin.Client, provider tts.Provider, outputDir string) (_ []string, _ [][]string, _ [][]string, _ string, outErr error) {
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, nil, nil, "", fmt.Errorf("create output dir: %w", err)
	}

	notes, err := client.ListQueuedNotes(ctx)
	if err != nil {
		return nil, nil, nil, "", fmt.Errorf("list queued notes: %w", err)
	}

	// Build a JoplinID → slug index from pre-existing meta files so we can
	// detect a note that was synthesised under a different slug (e.g. renamed
	// after a publish-success/tag-failure run) before generating a duplicate.
	existingByID, err := indexExistingMetas(outputDir)
	if err != nil {
		return nil, nil, nil, "", err
	}

	// Phase 1: parse every note and validate all slugs before writing anything.
	// This ensures duplicate slugs and pre-existing files are caught atomically,
	// leaving no partial output behind on failure.
	tasks := make([]noteTask, 0, len(notes))
	seen := make(map[string]bool, len(notes))
	for _, note := range notes {
		body, err := client.GetNoteBody(ctx, note.ID)
		if err != nil {
			return nil, nil, nil, "", fmt.Errorf("get note body %s: %w", note.ID, err)
		}
		fmt.Fprintf(os.Stderr, "generate: %q (%d chars)\n", note.Title, len(body))
		article, parseErr := markdown.Parse(body)
		if article == nil {
			return nil, nil, nil, "", fmt.Errorf("parse markdown %s: %w", note.ID, parseErr)
		}
		if article.Title == "" {
			article.Title = note.Title
		}

		slug, err := episode.Slugify(article.Title)
		if err != nil {
			return nil, nil, nil, "", fmt.Errorf("slugify %q: %w", article.Title, err)
		}

		if seen[slug] {
			return nil, nil, nil, "", fmt.Errorf("duplicate slug %q — two queued notes share the same title", slug)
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
				return nil, nil, nil, "", fmt.Errorf("output file already exists: %s — a previous episode used this slug", outPath)
			}
			// Guard against reusing stale audio for an edited note.
			// Legacy metas (hash_version absent) were produced by the old pipeline
			// which hashed fetched URL content, not the Joplin body. Their hash
			// cannot be compared to the current Joplin body. Rather than silently
			// reusing them forever (which would hide post-upgrade body edits), force
			// a one-time re-synthesis that writes a v2 meta, making future runs
			// fully verifiable.
			hash := bodyHash(body)
			if existing.HashVersion != "v2" {
				log.Printf("generate: %s: legacy meta (no hash_version); regenerating to migrate to hash_version v2", slug)
				tasks = append(tasks, noteTask{note: note, article: article, slug: slug, bodyHash: hash, body: body, isLegacyRegen: true, originalPublishedAt: existing.PublishedAt})
				break
			}
			if existing.BodyHash != hash {
				return nil, nil, nil, "", fmt.Errorf(
					"note body changed since last synthesis (slug %q) — delete %s and %s to regenerate",
					slug, outPath, metaPath,
				)
			}
			// Guard against a Joplin-title-only change on notes without a
			// markdown heading. SpeakableText prepends "The following article is
			// titled <title>." so a changed title produces different audio even
			// when the body hash is unchanged.
			if existing.Title != article.Title {
				return nil, nil, nil, "", fmt.Errorf(
					"note title changed since last synthesis (slug %q) — delete %s and %s to regenerate",
					slug, outPath, metaPath,
				)
			}
			// Files belong to this note and the content is unchanged. Mark the
			// task so Phase 2 skips synthesis and reuses the existing files.
			tasks = append(tasks, noteTask{note: note, article: article, slug: slug, bodyHash: hash, body: body, alreadySynthesised: true, existingSourceURL: existing.SourceURL, existingPublishedAt: existing.PublishedAt})
		case mp3Exists || metaExists:
			// Exactly one of the two files exists — partial/corrupt state. Treat
			// as a hard conflict to avoid silently building on broken output.
			conflicting := outPath
			if metaExists {
				conflicting = metaPath
			}
			return nil, nil, nil, "", fmt.Errorf("output file already exists: %s — a previous episode used this slug", conflicting)
		default:
			// Guard against publishing a renamed note as a second episode. If
			// this note's JoplinID already appears in a meta file under a
			// different slug, the old files are still in the output directory.
			// Generating new files here would cause ScanMetas to advertise both
			// slugs in the feed, duplicating the episode.
			if oldSlug, ok := existingByID[note.ID]; ok {
				return nil, nil, nil, "", fmt.Errorf(
					"note %q has existing files under old slug %q (title may have changed) — "+
						"delete %s and %s before retrying",
					note.ID, oldSlug,
					filepath.Join(outputDir, oldSlug+".meta.yaml"),
					filepath.Join(outputDir, oldSlug+".mp3"),
				)
			}
			tasks = append(tasks, noteTask{note: note, article: article, slug: slug, bodyHash: bodyHash(body), body: body})
		}
	}

	// Cleaned-tag gate: enforce for all notes except alreadySynthesised.
	// alreadySynthesised notes have a v2 meta whose body hash is verified against
	// the current Joplin body, proving the content is unchanged from a prior clean
	// run. isLegacyRegen notes are NOT exempt: their old meta stored a hash of
	// fetched URL content, not the Joplin body, so we cannot prove the current body
	// is unchanged or was ever cleaned. A body edit since the original publish would
	// otherwise let uncleaned content bypass the gate and go straight to TTS.
	cleanedTag := viper.GetString("cleaner.cleaned_tag")
	if cleanedTag == "" && viper.IsSet("cleaner.cleaned_tag") {
		// Explicitly set to empty string — misconfiguration; fail just like podcast clean does.
		return nil, nil, nil, "", fmt.Errorf("cleaner.cleaned_tag is not set — add it to config or set CLEANER_CLEANED_TAG (default: podcast:cleaned)")
	}
	if cleanedTag != "" {
		// Load fingerprint store; propagate error so enforcement is never silently disabled.
		hs, herr := resolveHashStore()
		if herr != nil {
			return nil, nil, nil, "", herr
		}

		var uncleaned []string
		for i := range tasks {
			task := &tasks[i]
			// alreadySynthesised notes skip tag + body checks (content unchanged from
			// a prior clean run) but must still pass the source URL check: if the
			// source URL drifted after the last synthesis the note must be re-cleaned.
			// Compare against the URL stored in the existing meta rather than
			// clean-hashes.yaml: the meta is always present (we just read it) and
			// does not have the VerifySource backward-compat hole where a missing
			// entry silently returns true.
			if task.alreadySynthesised {
				if task.note.SourceURL == task.existingSourceURL {
					continue // URL unchanged — safe to reuse existing files
				}
				// Source URL drifted. Check the fingerprint store: if podcast clean
				// already ran and stored the new URL, the note is clean and should be
				// accepted. To update the stale meta source_url, force re-synthesis
				// (same body → same audio) by un-marking alreadySynthesised and
				// preserving the original published_at across the new write.
				if hs != nil {
					has, herr := hs.Has(task.note.ID)
					if herr != nil {
						return nil, nil, nil, "", fmt.Errorf("check fingerprint for %s: %w", task.note.ID, herr)
					}
					if has {
						bodyOK, verr := hs.Verify(task.note.ID, task.body)
						if verr != nil {
							return nil, nil, nil, "", fmt.Errorf("verify hash for %s: %w", task.note.ID, verr)
						}
						if bodyOK {
							srcOK, serr := hs.VerifySource(task.note.ID, task.note.SourceURL)
							if serr != nil {
								return nil, nil, nil, "", fmt.Errorf("verify source URL for %s: %w", task.note.ID, serr)
							}
							if srcOK {
								// Store confirms clean ran with new URL. Force re-synthesis so
								// Phase 2 writes an updated meta carrying the new source_url.
								// Snapshot existing files first so rollback can restore them
								// rather than deleting a previously-published episode.
								task.alreadySynthesised = false
								task.needsSnapshot = true
								task.originalPublishedAt = task.existingPublishedAt
								continue
							}
						}
					}
				}
				uncleaned = append(uncleaned, task.note.ID)
				continue
			}
			tagged, err := client.HasTag(ctx, task.note.ID, cleanedTag)
			if err != nil {
				return nil, nil, nil, "", fmt.Errorf("check cleaned tag for %s: %w", task.note.ID, err)
			}
			if !tagged {
				uncleaned = append(uncleaned, task.note.ID)
				continue
			}
			// Tag present — require a stored fingerprint and verify it matches the
			// current body and source URL. Notes cleaned before fingerprinting was
			// introduced have no record; they must be re-cleaned so a fingerprint is
			// stored before generate can synthesize them.
			if hs != nil {
				has, herr := hs.Has(task.note.ID)
				if herr != nil {
					return nil, nil, nil, "", fmt.Errorf("check fingerprint for %s: %w", task.note.ID, herr)
				}
				if !has {
					uncleaned = append(uncleaned, task.note.ID)
					continue
				}
				ok, verr := hs.Verify(task.note.ID, task.body)
				if verr != nil {
					return nil, nil, nil, "", fmt.Errorf("verify hash for %s: %w", task.note.ID, verr)
				}
				if !ok {
					uncleaned = append(uncleaned, task.note.ID)
					continue
				}
				srcOK, serr := hs.VerifySource(task.note.ID, task.note.SourceURL)
				if serr != nil {
					return nil, nil, nil, "", fmt.Errorf("verify source URL for %s: %w", task.note.ID, serr)
				}
				if !srcOK {
					uncleaned = append(uncleaned, task.note.ID)
				}
			}
		}
		if len(uncleaned) > 0 {
			return nil, nil, nil, "", fmt.Errorf(
				"%d queued note(s) lack the %q tag and cannot be generated: %s — run 'podcast clean' first",
				len(uncleaned), cleanedTag, strings.Join(uncleaned, ", "),
			)
		}
	}

	// Phase 2: synthesise now that all slugs are confirmed unique and conflict-free.
	// noteFiles[i] holds the paths created/managed for processedIDs[i].
	// noteSnaps[i] holds snapshot paths for legacy-regen notes (old files renamed
	// aside before overwrite). On failure the deferred cleanup restores snaps and
	// removes any non-snapped files (e.g. body.md) for the same note. On success
	// snaps are left intact and returned so callers (runGenerate, runAll) can
	// delete them after the full pipeline (tagging, publishing) succeeds.
	//
	// snapDir is created as a sibling of outputDir (same filesystem, outside the
	// git repo) so that git add -A never stages snapshot files during publish.
	var noteFiles [][]string
	var noteSnaps [][]string
	var snapDir string
	defer func() {
		if outErr == nil {
			return // callers manage snap and snapDir cleanup on success
		}
		for i, files := range noteFiles {
			snaps := noteSnaps[i]
			if len(snaps) > 0 {
				if rollErr := rollbackSnapEntry(files, snaps); rollErr != nil {
					outErr = errors.Join(outErr, rollErr)
				}
			} else {
				for _, f := range files {
					_ = os.Remove(f)
				}
			}
		}
		// snapDir is empty after rollback (snaps renamed back); remove the dir.
		if snapDir != "" {
			_ = os.Remove(snapDir)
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
			// nil entries ensure rollback never touches these preexisting files.
			noteFiles = append(noteFiles, nil)
			noteSnaps = append(noteSnaps, nil)
			processedIDs = append(processedIDs, task.note.ID)
			continue
		}

		// For legacy-regen tasks, snapshot the existing files before overwriting
		// them. Snaps live in snapDir (a sibling of outputDir, outside the git
		// repo) so that git add -A never stages them during publish. They are
		// pre-registered in noteSnaps immediately so the outer defer can restore
		// them even if synthesis fails for this same note.
		bodyDestPath := filepath.Join(outputDir, task.slug+".body.md")
		var snaps []string
		if task.isLegacyRegen || task.needsSnapshot {
			if snapDir == "" {
				var mkErr error
				snapDir, mkErr = os.MkdirTemp(filepath.Dir(outputDir), ".podcast-snaps-")
				if mkErr != nil {
					return nil, nil, nil, "", fmt.Errorf("create snap dir: %w", mkErr)
				}
			}
			mp3Snap := filepath.Join(snapDir, task.slug+".mp3")
			metaSnap := filepath.Join(snapDir, task.slug+".meta.yaml")
			if err := os.Rename(outPath, mp3Snap); err != nil {
				return nil, nil, nil, "", fmt.Errorf("snapshot legacy mp3 %s: %w", task.slug, err)
			}
			if err := os.Rename(metaPath, metaSnap); err != nil {
				_ = os.Rename(mp3Snap, outPath) // restore mp3 snap on meta-snap failure
				return nil, nil, nil, "", fmt.Errorf("snapshot legacy meta %s: %w", task.slug, err)
			}
			snaps = []string{mp3Snap, metaSnap}
			// If a body.md from a prior --save-artifacts run exists, include it in
			// the snapshot so rollback can restore it and success can remove it
			// consistently. Without this, rollback deletes it (saveArtifacts=true)
			// or leaves it stale (saveArtifacts=false).
			if fileExists(bodyDestPath) {
				bodySnap := filepath.Join(snapDir, task.slug+".body.md")
				if err := os.Rename(bodyDestPath, bodySnap); err != nil {
					_ = os.Rename(mp3Snap, outPath)
					_ = os.Rename(metaSnap, metaPath)
					return nil, nil, nil, "", fmt.Errorf("snapshot legacy body %s: %w", task.slug, err)
				}
				snaps = append(snaps, bodySnap)
			}
			// Pre-register so the outer defer restores on any subsequent failure.
			// noteFiles placeholder (nil) is filled in after synthesis succeeds.
			noteFiles = append(noteFiles, nil)
			noteSnaps = append(noteSnaps, snaps)
		}

		// Build the full path list and register it before any write so the
		// deferred rollback can clean up partial files if Synthesise or any
		// subsequent write fails. bodyDestPath must be in paths when snapped
		// (len(snaps)>2) so rollbackSnapEntry maps it to its snap correctly.
		paths := []string{outPath, metaPath}
		if saveArtifacts || len(snaps) > 2 {
			paths = append(paths, bodyDestPath)
		}
		if task.isLegacyRegen || task.needsSnapshot {
			noteFiles[len(noteFiles)-1] = paths // fill the pre-registered placeholder
		} else {
			noteFiles = append(noteFiles, paths)
			noteSnaps = append(noteSnaps, nil)
		}

		durationSeconds, err := provider.Synthesise(ctx, task.article.SpeakableText(), outPath)
		if err != nil {
			return nil, nil, nil, "", fmt.Errorf("synthesise %s: %w", task.slug, err)
		}
		if saveArtifacts {
			if err := os.WriteFile(bodyDestPath, []byte(task.body), 0644); err != nil {
				return nil, nil, nil, "", fmt.Errorf("write body artifact %s: %w", task.slug, err)
			}
		}

		var fileSize int64
		if info, err := os.Stat(outPath); err == nil {
			fileSize = info.Size()
		}

		publishedAt := time.Now().UTC()
		if !task.originalPublishedAt.IsZero() {
			publishedAt = task.originalPublishedAt
		}
		meta := &episode.Meta{
			Title:           task.article.Title,
			Slug:            task.slug,
			JoplinID:        task.note.ID,
			SourceURL:       task.note.SourceURL,
			PublishedAt:     publishedAt,
			DurationSeconds: durationSeconds,
			FileSizeBytes:   fileSize,
			Description:     task.article.Description,
			BodyHash:        task.bodyHash,
			HashVersion:     "v2",
		}
		if err := meta.WriteTo(outputDir); err != nil {
			return nil, nil, nil, "", fmt.Errorf("write meta %s: %w", task.slug, err)
		}

		processedIDs = append(processedIDs, task.note.ID)
	}
	return processedIDs, noteFiles, noteSnaps, snapDir, nil
}

// runGenerate is the implementation for the standalone 'generate' command.
// It calls runGenerateAssets and immediately tags every processed note as
// published.
//
// Files for notes that AddTag has already marked published are preserved: those
// notes will no longer appear in ListQueuedNotes and deleting their files would
// lose those episodes permanently. Files for notes not yet tagged are removed on
// failure so the batch can be retried cleanly once the transient error is fixed.
func runGenerate(ctx context.Context, client joplin.Client, provider tts.Provider, outputDir string) error {
	tagPublished := viper.GetString("joplin.tag_published")
	ids, noteFiles, noteSnaps, snapDir, err := runGenerateAssets(ctx, client, provider, outputDir)
	// Remove snapDir only when empty. If AddTag fails for an ambiguous note its
	// snaps remain in snapDir for manual recovery; os.Remove on a non-empty dir
	// fails silently, preserving the recovery files.
	defer func() { _ = os.Remove(snapDir) }()
	if err != nil {
		return err
	}
	for i, id := range ids {
		if err := client.AddTag(ctx, id, tagPublished); err != nil {
			// Notes 0..i-1 are definitively tagged; preserve their new files and
			// delete their snaps (no longer needed).
			// Note i is uncertain: AddTag is an HTTP POST that can succeed
			// server-side before the response fails, so the tag may have been
			// applied. Preserve its new files AND its snap files; for legacy-regen
			// notes the snaps are the only copy of the previously published assets
			// and must survive for manual recovery if the tag was not applied.
			for j := 0; j < i; j++ {
				if j < len(noteSnaps) {
					for _, snap := range noteSnaps[j] {
						_ = os.Remove(snap)
					}
				}
			}
			// Notes i+1..N-1 were never tagged. For legacy-regen notes, restore
			// the old files from their snapshots and remove any non-snapped files
			// (e.g. body.md). For new notes, remove new files so the batch can be
			// retried without a conflict check error.
			var rollbackErrs []error
			for j := i + 1; j < len(noteFiles); j++ {
				if j < len(noteSnaps) && len(noteSnaps[j]) > 0 {
					if rollErr := rollbackSnapEntry(noteFiles[j], noteSnaps[j]); rollErr != nil {
						rollbackErrs = append(rollbackErrs, rollErr)
					}
				} else {
					for _, f := range noteFiles[j] {
						_ = os.Remove(f)
					}
				}
			}
			return errors.Join(fmt.Errorf("add tag %s: %w", id, err), errors.Join(rollbackErrs...))
		}
		// Tag succeeded: delete snap for this note.
		if i < len(noteSnaps) {
			for _, snap := range noteSnaps[i] {
				_ = os.Remove(snap)
			}
		}
	}
	return nil
}

// rollbackSnapEntry restores snapped files (old mp3/meta) and removes any
// files in files that are not snap targets (e.g. slug.body.md written by
// --save-artifacts). Used on error rollback for legacy-regen notes.
//
// Operates in two phases to guarantee no destination is ever left deleted
// without a recovery path:
//
//  1. Stage: rename each current destination to a temp file within snapDir
//     (same filesystem as both snap and dest). On any stage failure, undo all
//     completed stages, leaving every destination intact.
//  2. Restore: rename each snap to its destination. On any restore failure,
//     undo completed restores and move all staged files back to their
//     destinations so the entire set returns to its pre-call state.
func rollbackSnapEntry(files []string, snaps []string) error {
	// Validate the full snap set before touching any destination.
	for _, snap := range snaps {
		if _, err := os.Stat(snap); err != nil {
			return fmt.Errorf("restore snap %s: snap missing: %w", snap, err)
		}
	}

	type entry struct{ snap, dest, stage string }
	entries := make([]entry, len(snaps))
	snapDir := filepath.Dir(snaps[0])
	for i := range entries {
		entries[i] = entry{snap: snaps[i], dest: files[i]}
	}

	// Phase 1: stage every destination that currently exists. A dest may be
	// absent when synthesis failed before writing it; in that case the dest
	// slot is already vacant and no staging is needed.
	// All-or-nothing: on failure undo completed stages, leaving dests intact.
	for i := range entries {
		e := &entries[i]
		if !fileExists(e.dest) {
			continue // no current synthesised file to stage
		}
		e.stage = filepath.Join(snapDir, filepath.Base(e.dest)+".stage")
		if err := os.Rename(e.dest, e.stage); err != nil {
			for j := 0; j < i; j++ {
				if entries[j].stage != "" {
					_ = os.Rename(entries[j].stage, entries[j].dest)
				}
			}
			return fmt.Errorf("stage dest %s: %w", e.dest, err)
		}
	}

	// Phase 2: rename each snap to its now-vacant destination. Stage files are
	// kept alive until the entire loop succeeds so that a mid-loop failure can
	// return every "new" file to its destination — deleting a stage early would
	// lose the current synthesised file if a later restore fails.
	for i := range entries {
		e := &entries[i]
		if err := osRename(e.snap, e.dest); err != nil {
			for j := 0; j < i; j++ {
				_ = os.Rename(entries[j].dest, entries[j].snap)
				if entries[j].stage != "" {
					_ = os.Rename(entries[j].stage, entries[j].dest)
				}
			}
			for j := i; j < len(entries); j++ {
				if entries[j].stage != "" {
					_ = os.Rename(entries[j].stage, entries[j].dest)
				}
			}
			return fmt.Errorf("restore snap %s: %w", e.snap, err)
		}
	}
	// Phase 2 commit: all restores succeeded — now safe to discard staged files.
	for i := range entries {
		if entries[i].stage != "" {
			_ = os.Remove(entries[i].stage)
		}
	}

	for _, f := range files[len(snaps):] {
		_ = os.Remove(f)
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
