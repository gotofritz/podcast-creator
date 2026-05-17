package cmd

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/articlecleaner"
	"github.com/user/podcast-creator/internal/articlecleaner/rules"
	"github.com/user/podcast-creator/internal/cleanhash"
	"github.com/user/podcast-creator/internal/joplin"
)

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
	rulesLoaded int              // effective rule count from Set.Len(); 0 = no rules active
	hashStore   *cleanhash.Store // nil disables fingerprint tracking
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
	// Load the note first so source_url is available for the skip decision.
	// GetNote returns the full note (body + metadata) in one call, avoiding
	// a separate GetNoteBody round-trip in the hash-verification path below.
	note, err := client.GetNote(ctx, noteID)
	if err != nil {
		return fmt.Errorf("get note %s: %w", noteID, err)
	}

	// Skip already-cleaned notes unless --force, body changed, or source_url
	// changed since the last clean (e.g. a URL added after the first clean run).
	if !opts.force {
		tagged, err := client.HasTag(ctx, noteID, cleanedTag)
		if err != nil {
			return fmt.Errorf("check tag %s: %w", cleanedTag, err)
		}
		if tagged {
			// When a hash store is present, require a stored fingerprint, a body
			// match, AND a source URL match. A missing fingerprint means the note
			// was cleaned before fingerprinting — fall through to re-clean so a
			// fingerprint is written and the generate gate can enforce it. A body
			// mismatch means the note was edited. A source URL mismatch means the
			// URL was added or changed and HTML-based rules may now apply.
			if opts.hashStore != nil {
				has, herr := opts.hashStore.Has(noteID)
				if herr != nil {
					return fmt.Errorf("check fingerprint for %s: %w", noteID, herr)
				}
				if has {
					bodyOK, verr := opts.hashStore.Verify(noteID, note.Body)
					if verr != nil {
						return fmt.Errorf("verify hash for %s: %w", noteID, verr)
					}
					if bodyOK {
						srcOK, serr := opts.hashStore.VerifySource(noteID, note.SourceURL)
						if serr != nil {
							return fmt.Errorf("verify source for %s: %w", noteID, serr)
						}
						if srcOK {
							return nil
						}
						log.Printf("clean note %s: source_url changed since last clean; re-cleaning", noteID)
					} else {
						log.Printf("clean note %s: body changed since last clean; re-cleaning", noteID)
					}
				} else {
					log.Printf("clean note %s: no fingerprint record; re-cleaning to store hash", noteID)
				}
				// Fall through to re-clean.
			} else {
				return nil
			}
		}
	}

	// Notes without a source URL are manually authored and need no cleaning.
	// Tag them as cleaned so the generate gate can pass them through.
	// Always refresh the stored fingerprint: a note that previously had a source
	// URL may carry a stale hash from its last URL-based clean, causing generate
	// to reject it on hash mismatch even though the tag is present.
	if note.SourceURL == "" {
		if !opts.dryRun {
			if err := client.AddTag(ctx, noteID, cleanedTag); err != nil {
				return fmt.Errorf("tag manual note %s: %w", noteID, err)
			}
			if opts.hashStore != nil {
				if herr := opts.hashStore.Set(noteID, note.Body, ""); herr != nil {
					return fmt.Errorf("persist fingerprint for %s: %w", noteID, herr)
				}
			}
		}
		return nil
	}

	// Skip HTML fetch entirely when the cleaner has no rule for this URL.
	// Fetching for unsupported domains is wasted network work, and on --force
	// it would turn a benign no-rule passthrough into a hard fetch error.
	wantsHTML := true
	if checker, ok := cleaner.(articlecleaner.HTMLNeedChecker); ok {
		wantsHTML = checker.NeedsHTML(note.SourceURL)
	}

	// Fetch raw HTML. On a non-forced clean, treat fetch failures or empty HTML
	// as "no HTML" so the cleaner can fall back to the markdown-only path using
	// the current note body. On a forced re-clean we require fresh HTML: both
	// errors and empty-but-successful responses are hard failures, because
	// falling back to markdown-only contradicts --force's promise of a fresh
	// HTML-based re-clean.
	var html string
	if wantsHTML {
		if fetchErr := func() error {
			var err error
			html, err = fetcher.FetchHTML(ctx, note.SourceURL)
			return err
		}(); fetchErr != nil {
			if opts.force {
				return fmt.Errorf("fetch HTML for %s: %w", note.SourceURL, fetchErr)
			}
			log.Printf("clean note %s: fetch failed (%v); trying markdown-only path", noteID, fetchErr)
		} else if html == "" && opts.force {
			return fmt.Errorf("fetch HTML for %s: fetcher returned no HTML (is fetcher.enabled set?)", note.SourceURL)
		}
	}

	// Run heuristic cleaner.
	result, err := cleaner.Clean(ctx, articlecleaner.Input{
		SourceURL: note.SourceURL,
		HTML:      html,
		Markdown:  note.Body,
		LiveBody:  note.Body,
	})
	if err != nil {
		return fmt.Errorf("clean: %w", err)
	}

	// Passthrough: distinguish benign skips from actionable failures.
	if result.Path == articlecleaner.PathPassthrough {
		switch result.FailureReason {
		case "", "no_rule", "no_source_url":
			// When the failure reason is no_rule and no rules are loaded at all,
			// the empty set is a configuration error, not a benign unsupported
			// domain. Tagging the note would let completely uncleaned content
			// bypass the generate gate. Fail so the operator can add rules.
			if result.FailureReason == "no_rule" && opts.rulesLoaded == 0 {
				return fmt.Errorf("no cleaning rules loaded for %s — add rules to ~/.podcast/rules or set cleaner.rules_dir", noteID)
			}
			// No rule for this domain / no source URL recognised by cleaner:
			// the note cannot be HTML-cleaned but is otherwise safe to generate.
			// Add cleanedTag so the generate gate lets the note through, and
			// refresh the stored fingerprint so a stale hash from a prior
			// URL-based clean does not block generate on hash mismatch.
			if !opts.dryRun {
				if err := client.AddTag(ctx, noteID, cleanedTag); err != nil {
					return fmt.Errorf("tag passthrough note %s: %w", noteID, err)
				}
				if opts.hashStore != nil {
					if herr := opts.hashStore.Set(noteID, note.Body, note.SourceURL); herr != nil {
						return fmt.Errorf("persist fingerprint for %s: %w", noteID, herr)
					}
				}
			}
			return nil
		case "no_change":
			// If a rule was matched but HTML fetching returned nothing, the
			// markdown-only path was a no-op. Warn so the user knows the note
			// was silently skipped due to a disabled fetcher.
			if html == "" && result.RuleApplied != "" {
				log.Printf("clean note %s: rule %q matched but HTML fetch returned no content; note was not cleaned (is fetcher.enabled set?)", noteID, result.RuleApplied)
			}
			// Recovery: a previous run may have written the cleaned body and
			// created a backup but failed to add cleanedTag. HTML-path recovery
			// is confirmed when fresh HTML produces no_change (body already clean).
			// Markdown-only recovery is confirmed by re-cleaning the backup body
			// and verifying its output equals the current note body — ensuring the
			// backup is from the actual partial run and not a stale older backup.
			if result.RuleApplied != "" {
				shouldRecover := html != ""
				if !shouldRecover && rawBackupTag != "" {
					backupBodies, err := client.FindRawBackupBodies(ctx, noteID, rawBackupTag)
					if err != nil {
						return fmt.Errorf("check backup for no_change recovery %s: %w", noteID, err)
					} else {
						for _, backupBody := range backupBodies {
							if backupBody == note.Body {
								continue
							}
							recoveryResult, cleanErr := cleaner.Clean(ctx, articlecleaner.Input{
								SourceURL: note.SourceURL,
								Markdown:  backupBody,
								LiveBody:  backupBody,
							})
							if cleanErr == nil && recoveryResult.Output == note.Body {
								shouldRecover = true
								break
							}
						}
					}
				}
				if !shouldRecover {
					// HTML was unavailable and no backup confirms the note was
					// cleaned. The note is not tagged — generate would fail on it
					// immediately. Return an error so command exit reflects reality.
					return fmt.Errorf("note %s: rule %q matched but HTML was unavailable and no prior backup confirms cleaning; enable fetcher.enabled or re-run with --force", noteID, result.RuleApplied)
				}
				if !opts.dryRun {
					if err := client.AddTag(ctx, noteID, cleanedTag); err != nil {
						return fmt.Errorf("re-tag recovered note %s: %w", noteID, err)
					}
					if opts.hashStore != nil {
						if herr := opts.hashStore.Set(noteID, note.Body, note.SourceURL); herr != nil {
							return fmt.Errorf("persist fingerprint for %s: %w", noteID, herr)
						}
					}
				}
			}
			return nil
		default:
			// keep_no_match, empty_output, or any future failure reason: surface
			// so the caller knows the note was not cleaned despite a rule existing.
			return fmt.Errorf("cleaner skipped note %s: %s (rule=%s)", noteID, result.FailureReason, result.RuleApplied)
		}
	}

	// Defense-in-depth: refuse to persist an empty output regardless of path.
	// The cleaner should never return empty on a non-passthrough path, but this
	// prevents a silent data-loss bug if that invariant is ever violated.
	if strings.TrimSpace(result.Output) == "" {
		return fmt.Errorf("cleaner returned empty output for note %s (path=%s); refusing to overwrite", noteID, result.Path)
	}

	// Backup is mandatory when the markdown-only path was taken: HTML was
	// unavailable, so overwriting without a backup would destroy the only
	// raw web-clipped body, making a future --force re-clean impossible.
	// Validate before any early return so dry runs and already-clean notes
	// report the same preflight failures as normal runs.
	needsBackup := opts.backup || result.Path == articlecleaner.PathMarkdownOnly
	if needsBackup && rawBackupTag == "" {
		return fmt.Errorf("note %s: markdown-only clean requires a backup; set cleaner.raw_backup_tag", noteID)
	}

	// Output matches the current note body: the cleaner produced no change.
	// This has two distinct causes that require different backup handling.
	//
	// HTML path (result.Path == PathHTML): the HTML clean was a no-op for this
	// content — the note body is in its raw state and was never overwritten. Any
	// requested backup must be created now from the current (raw) body.
	//
	// Markdown-only path: could be a first-time no-op OR a prior partial run that
	// wrote a cleaned body and failed to tag. A backup proves the latter only when
	// its body matches the current note body exactly. A stale backup (body differs)
	// is not proof — fall through to partial-success detection which verifies by
	// re-cleaning the backup body. Without any backup we cannot safely create one
	// labelled "raw" from a body that may already be cleaned.
	if result.Output == note.Body {
		shortCircuit := true
		if needsBackup {
			backupBodies, err := client.FindRawBackupBodies(ctx, noteID, rawBackupTag)
			if err != nil {
				return fmt.Errorf("check backup existence for %s: %w", noteID, err)
			}
			hasMatchingBackup := false
			for _, b := range backupBodies {
				if b == note.Body {
					hasMatchingBackup = true
					break
				}
			}
			switch {
			case hasMatchingBackup:
				// A backup of the current body already exists — nothing more to capture.
			case result.Path == articlecleaner.PathHTML && len(backupBodies) == 0:
				// HTML clean was a no-op with no prior backup: body is still raw.
				// Create backup as requested.
				if !opts.dryRun {
					if _, err := client.CreateBackupNote(ctx, noteID, note.Body, joplin.BackupOpts{
						TitlePrefix: fmt.Sprintf("[raw:%s] ", noteID),
						StripTags:   []string{queuedTag, publishedTag, cleanedTag, rawBackupTag},
						AddTags:     []string{rawBackupTag},
					}); err != nil {
						return fmt.Errorf("create backup note: %w", err)
					}
				}
			case len(backupBodies) > 0:
				// Stale backup exists (body differs from current). The note may have
				// been written by a prior partial run; fall through to partial-success
				// detection which verifies via re-cleaning the backup body.
				shortCircuit = false
			default:
				// Markdown-only with no backup at all: cannot distinguish first-time
				// no-op from recovery after a prior clean. Refuse to create a backup
				// that may be mislabelled "raw" from an already-cleaned body.
				return fmt.Errorf("note %s: cleaned body already written but no raw backup found; original content is gone — re-run with HTML fetching enabled to reclean from source", noteID)
			}
		}
		if shortCircuit {
			if !opts.dryRun {
				if err := client.AddTag(ctx, noteID, cleanedTag); err != nil {
					return fmt.Errorf("add cleaned tag: %w", err)
				}
				if opts.hashStore != nil {
					if herr := opts.hashStore.Set(noteID, note.Body, note.SourceURL); herr != nil {
						return fmt.Errorf("persist fingerprint for %s: %w", noteID, herr)
					}
				}
			}
			return nil
		}
		// shortCircuit=false: stale backup present on markdown-only path.
		// Fall through to partial-success detection below.
	}

	// Partial-success detection for the markdown-only path: a previous run may
	// have already applied a clean (UpdateNoteBody succeeded) but failed to add
	// cleanedTag. If a raw backup exists whose markdown-only output matches the
	// current note body, that confirms the body came from this same path and we
	// can re-tag without overwriting.
	//
	// Safety guard: if a backup exists but its markdown-only output does NOT match
	// the current body, the body was likely written by a prior HTML-based clean
	// whose AddTag failed. Overwriting it with the weaker markdown-only output
	// would discard the better HTML-cleaned version. Refuse and require fresh HTML.
	if result.Path == articlecleaner.PathMarkdownOnly && rawBackupTag != "" {
		backupBodies, findErr := client.FindRawBackupBodies(ctx, noteID, rawBackupTag)
		if findErr != nil {
			return fmt.Errorf("check backup before markdown-only for %s: %w", noteID, findErr)
		}
		hasNonIdenticalBackup := false
		anyBackupMatchesNoteBody := false
		for _, backupBody := range backupBodies {
			if backupBody == note.Body {
				anyBackupMatchesNoteBody = true
				continue
			}
			hasNonIdenticalBackup = true
			recoveryResult, cleanErr := cleaner.Clean(ctx, articlecleaner.Input{
				SourceURL: note.SourceURL,
				Markdown:  backupBody,
				LiveBody:  backupBody,
			})
			if cleanErr == nil && recoveryResult.Output == note.Body {
				if !opts.dryRun {
					if err := client.AddTag(ctx, noteID, cleanedTag); err != nil {
						return fmt.Errorf("re-tag partial-success note %s: %w", noteID, err)
					}
					if opts.hashStore != nil {
						if herr := opts.hashStore.Set(noteID, note.Body, note.SourceURL); herr != nil {
							return fmt.Errorf("persist fingerprint for %s: %w", noteID, herr)
						}
					}
				}
				return nil
			}
		}
		// A backup exists whose body differs from the current note, but none of
		// those backups confirm the note came from a markdown-only transform, and
		// no backup matches the current body (which would indicate a pre-clean
		// state). The current body may have been written by a prior HTML-based
		// clean whose AddTag failed; overwriting it with the weaker markdown-only
		// output would discard the better version. Require fresh HTML to proceed.
		if hasNonIdenticalBackup && !anyBackupMatchesNoteBody {
			return fmt.Errorf("note %s: raw backup exists but current body cannot be confirmed as markdown-only output; re-run with HTML fetching enabled or use --force", noteID)
		}
	}

	// Partial-success detection for the HTML path: a previous run may have
	// written a cleaned body (UpdateNoteBody succeeded) but failed to add
	// cleanedTag. If a raw backup exists with a body that differs from the
	// current note body, check whether re-cleaning that backup with the same
	// live HTML produces the current body — which proves the prior run wrote it.
	//
	// Confirmed: re-tag without overwriting, preserving the reviewed content.
	// Ambiguous (re-cleaning does not reproduce the current body): the site may
	// have changed since the prior run; overwriting silently would discard
	// previously reviewed content. Return an error and require --force.
	// --force skips this guard: the caller explicitly wants a fresh re-clean.
	if result.Path == articlecleaner.PathHTML && !opts.force && rawBackupTag != "" {
		backupBodies, findErr := client.FindRawBackupBodies(ctx, noteID, rawBackupTag)
		if findErr != nil {
			return fmt.Errorf("check backup before HTML overwrite for %s: %w", noteID, findErr)
		}
		hasNonIdenticalBackup := false
		anyBackupMatchesNoteBody := false
		for _, backupBody := range backupBodies {
			if backupBody == note.Body {
				anyBackupMatchesNoteBody = true
				continue // backup equals current body — note is in pre-clean state
			}
			hasNonIdenticalBackup = true
			recoveryResult, cleanErr := cleaner.Clean(ctx, articlecleaner.Input{
				SourceURL: note.SourceURL,
				HTML:      html,
				Markdown:  backupBody,
				LiveBody:  backupBody,
			})
			if cleanErr == nil && recoveryResult.Output == note.Body {
				// Re-cleaning the backup with the same live HTML produces the current
				// note body: the prior run wrote this body and the site is unchanged.
				// Re-tag without overwriting.
				if !opts.dryRun {
					if err := client.AddTag(ctx, noteID, cleanedTag); err != nil {
						return fmt.Errorf("re-tag partial-success note %s: %w", noteID, err)
					}
					if opts.hashStore != nil {
						if herr := opts.hashStore.Set(noteID, note.Body, note.SourceURL); herr != nil {
							return fmt.Errorf("persist fingerprint for %s: %w", noteID, herr)
						}
					}
				}
				return nil
			}
		}
		if hasNonIdenticalBackup && !anyBackupMatchesNoteBody {
			return fmt.Errorf("note %s: raw backup exists but current body cannot be confirmed as the output of a prior HTML clean; use --force to overwrite with fresh HTML or verify and tag manually", noteID)
		}
	}

	if opts.dryRun {
		return nil
	}

	if needsBackup {
		backupBodies, err := client.FindRawBackupBodies(ctx, noteID, rawBackupTag)
		if err != nil {
			return fmt.Errorf("check backup existence for %s: %w", noteID, err)
		}
		hasMatchingBackup := false
		for _, b := range backupBodies {
			if b == note.Body {
				hasMatchingBackup = true
				break
			}
		}
		if !hasMatchingBackup {
			if _, err := client.CreateBackupNote(ctx, noteID, note.Body, joplin.BackupOpts{
				TitlePrefix: fmt.Sprintf("[raw:%s] ", noteID),
				StripTags:   []string{queuedTag, publishedTag, cleanedTag, rawBackupTag},
				AddTags:     []string{rawBackupTag},
			}); err != nil {
				return fmt.Errorf("create backup note: %w", err)
			}
		}
	}

	// Write cleaned body back to Joplin.
	// Do NOT delete backupID on failure: the source note may already be
	// mutated (Joplin can process a write before returning an error), so the
	// backup is the only safe recovery point. Keep it and surface the error.
	if err := client.UpdateNoteBody(ctx, noteID, result.Output); err != nil {
		return fmt.Errorf("update note body: %w", err)
	}

	// Tag as cleaned.
	// Source note body is already overwritten; deleting the backup here would
	// destroy the only raw copy. Keep it and surface the error.
	if err := client.AddTag(ctx, noteID, cleanedTag); err != nil {
		return fmt.Errorf("add cleaned tag: %w", err)
	}

	if opts.hashStore != nil {
		if herr := opts.hashStore.Set(noteID, result.Output, note.SourceURL); herr != nil {
			return fmt.Errorf("persist fingerprint for %s: %w", noteID, herr)
		}
	}

	return nil
}
