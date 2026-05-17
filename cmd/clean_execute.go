package cmd

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/user/podcast-creator/internal/articlecleaner"
	"github.com/user/podcast-creator/internal/joplin"
)

// executionInput bundles every value executeDecision needs.
type executionInput struct {
	decision     cleanDecision
	noteID       string
	noteBody     string
	sourceURL    string
	result       articlecleaner.Result
	backups      []string // all backup bodies; nil when rawBackupTag==""
	html         string
	cleanedTag   string
	rawBackupTag string
	queuedTag    string
	publishedTag string
	opts         runCleanOpts
}

// staleBackups returns backups whose body differs from noteBody.
func (in executionInput) staleBackups() []string {
	var out []string
	for _, b := range in.backups {
		if b != in.noteBody {
			out = append(out, b)
		}
	}
	return out
}

// tagAndHash adds the cleaned tag and records the fingerprint.
func (in executionInput) tagAndHash(ctx context.Context, client cleanClient, body string) error {
	if err := client.AddTag(ctx, in.noteID, in.cleanedTag); err != nil {
		return fmt.Errorf("add cleaned tag: %w", err)
	}
	if in.opts.hashStore != nil {
		if herr := in.opts.hashStore.Set(in.noteID, body, in.sourceURL); herr != nil {
			return fmt.Errorf("persist fingerprint for %s: %w", in.noteID, herr)
		}
	}
	return nil
}

// createBackup captures the current note body as a raw backup note.
func (in executionInput) createBackup(ctx context.Context, client cleanClient) error {
	_, err := client.CreateBackupNote(ctx, in.noteID, in.noteBody, joplin.BackupOpts{
		TitlePrefix: fmt.Sprintf("[raw:%s] ", in.noteID),
		StripTags:   []string{in.queuedTag, in.publishedTag, in.cleanedTag, in.rawBackupTag},
		AddTags:     []string{in.rawBackupTag},
	})
	if err != nil {
		return fmt.Errorf("create backup note: %w", err)
	}
	return nil
}

// confirmOrTag runs confirmPriorRun on stale backups and, on confirmation,
// adds the cleaned tag. Returns a --force error when unconfirmed.
func (in executionInput) confirmOrTag(ctx context.Context, client cleanClient, cleaner articlecleaner.ArticleCleaner, html, errMsg string) error {
	if confirmPriorRun(ctx, cleaner, in.sourceURL, html, in.noteBody, in.staleBackups()) {
		if !in.opts.dryRun {
			return in.tagAndHash(ctx, client, in.noteBody)
		}
		return nil
	}
	return fmt.Errorf(errMsg, in.noteID)
}

// executeDecision performs the action prescribed by the dispatch table.
// It is the single switch over (outcome × backupState × path).
func executeDecision(ctx context.Context, client cleanClient, cleaner articlecleaner.ArticleCleaner, in executionInput) error {
	switch in.decision.outcome {
	case outcomePassthroughBenign:
		return execPassthroughBenign(ctx, client, cleaner, in)
	case outcomePassthroughError:
		return fmt.Errorf("cleaner skipped note %s: %s (rule=%s)", in.noteID, in.result.FailureReason, in.result.RuleApplied)
	case outcomeNoOp:
		return execNoOp(ctx, client, cleaner, in)
	case outcomeApply:
		return execApply(ctx, client, cleaner, in)
	default:
		return fmt.Errorf("unknown cleaner outcome %v for note %s", in.decision.outcome, in.noteID)
	}
}

// execPassthroughBenign handles the C-PT Passthrough-Benign row.
// All three backup states produce the same visible action (tag), but the
// no_change + RuleApplied sub-case needs a recovery check first.
func execPassthroughBenign(ctx context.Context, client cleanClient, cleaner articlecleaner.ArticleCleaner, in executionInput) error {
	if in.result.FailureReason == "no_rule" && in.opts.rulesLoaded == 0 {
		return fmt.Errorf("no cleaning rules loaded for %s — add rules to ~/.podcast/rules or set cleaner.rules_dir", in.noteID)
	}
	if in.result.FailureReason == "no_change" {
		if in.html == "" && in.result.RuleApplied != "" {
			log.Printf("clean note %s: rule %q matched but HTML fetch returned no content; note was not cleaned (is fetcher.enabled set?)", in.noteID, in.result.RuleApplied)
		}
		if in.result.RuleApplied != "" {
			shouldRecover := in.html != "" ||
				confirmPriorRun(ctx, cleaner, in.sourceURL, "", in.noteBody, in.staleBackups())
			if !shouldRecover {
				return fmt.Errorf("note %s: rule %q matched but HTML was unavailable and no prior backup confirms cleaning; enable fetcher.enabled or re-run with --force", in.noteID, in.result.RuleApplied)
			}
			if !in.opts.dryRun {
				return in.tagAndHash(ctx, client, in.noteBody)
			}
		}
		return nil
	}
	if !in.opts.dryRun {
		return in.tagAndHash(ctx, client, in.noteBody)
	}
	return nil
}

// execNoOp handles the C-NO NoOp row (output == noteBody).
func execNoOp(ctx context.Context, client cleanClient, cleaner articlecleaner.ArticleCleaner, in executionInput) error {
	needsBackup := in.opts.backup || in.decision.path == articlecleaner.PathMarkdownOnly
	if needsBackup && in.rawBackupTag == "" {
		return fmt.Errorf("note %s: markdown-only clean requires a backup; set cleaner.raw_backup_tag", in.noteID)
	}

	switch in.decision.state {
	case backupNone:
		if in.decision.path == articlecleaner.PathHTML {
			// HTML no-op with no prior backup: body is raw, create backup as requested.
			if needsBackup && !in.opts.dryRun {
				if err := in.createBackup(ctx, client); err != nil {
					return err
				}
			}
			if !in.opts.dryRun {
				return in.tagAndHash(ctx, client, in.noteBody)
			}
			return nil
		}
		// PathMarkdownOnly + no backups: cannot distinguish first-time no-op from
		// a prior partial run that already cleaned the body.
		return fmt.Errorf("note %s: cleaned body already written but no raw backup found; original content is gone — re-run with HTML fetching enabled to reclean from source", in.noteID)

	case backupMatching:
		// A backup of the current body already exists; nothing more to capture.
		if !in.opts.dryRun {
			return in.tagAndHash(ctx, client, in.noteBody)
		}
		return nil

	case backupOnlyStale:
		// Stale backup: re-clean to verify the prior run wrote the current body.
		htmlForConfirm := ""
		if in.decision.path == articlecleaner.PathHTML {
			htmlForConfirm = in.html
		}
		errMsg := "note %s: raw backup exists but current body cannot be confirmed as the output of a prior clean; use --force to overwrite with fresh HTML or verify and tag manually"
		return in.confirmOrTag(ctx, client, cleaner, htmlForConfirm, errMsg)

	default:
		return fmt.Errorf("unknown backup state %v for note %s", in.decision.state, in.noteID)
	}
}

// execApply handles the C-AP Apply row (output != noteBody).
func execApply(ctx context.Context, client cleanClient, cleaner articlecleaner.ArticleCleaner, in executionInput) error {
	if strings.TrimSpace(in.result.Output) == "" {
		return fmt.Errorf("cleaner returned empty output for note %s (path=%s); refusing to overwrite", in.noteID, in.decision.path)
	}

	needsBackup := in.opts.backup || in.decision.path == articlecleaner.PathMarkdownOnly
	if needsBackup && in.rawBackupTag == "" {
		return fmt.Errorf("note %s: markdown-only clean requires a backup; set cleaner.raw_backup_tag", in.noteID)
	}

	switch in.decision.state {
	case backupNone:
		// No stale backup: no evidence of a prior partial run. For HTML cleans,
		// always create a backup when rawBackupTag is configured — this proves the
		// pre-clean state and prevents a later retry from silently overwriting an
		// already-cleaned body with fresh live-site output if the previous run
		// failed between UpdateNoteBody and AddTag/hashStore.Set.
		if in.opts.dryRun {
			return nil
		}
		if needsBackup || (in.decision.path == articlecleaner.PathHTML && in.rawBackupTag != "") {
			if err := in.createBackup(ctx, client); err != nil {
				return err
			}
		}
		return in.writeAndTag(ctx, client)

	case backupMatching:
		// Backup matches current body: note is in pre-clean state, safe to overwrite.
		if in.opts.dryRun {
			return nil
		}
		return in.writeAndTag(ctx, client)

	case backupOnlyStale:
		// Stale backup: guard against overwriting a prior HTML-cleaned body.
		if in.opts.force {
			// --force: caller explicitly wants a fresh overwrite.
			// backupOnlyStale invariant: no existing backup matches noteBody, so
			// always create one when needed.
			if in.opts.dryRun {
				return nil
			}
			if needsBackup {
				if err := in.createBackup(ctx, client); err != nil {
					return err
				}
			}
			return in.writeAndTag(ctx, client)
		}
		// Without --force, confirm the current body came from a prior run.
		htmlForConfirm := ""
		if in.decision.path == articlecleaner.PathHTML {
			htmlForConfirm = in.html
		}
		errMsg := "note %s: raw backup exists but current body cannot be confirmed as the output of a prior HTML clean; use --force to overwrite with fresh HTML or verify and tag manually"
		if in.decision.path == articlecleaner.PathMarkdownOnly {
			errMsg = "note %s: raw backup exists but current body cannot be confirmed as markdown-only output; re-run with HTML fetching enabled or use --force"
		}
		return in.confirmOrTag(ctx, client, cleaner, htmlForConfirm, errMsg)

	default:
		return fmt.Errorf("unknown backup state %v for note %s", in.decision.state, in.noteID)
	}
}

// writeAndTag writes the cleaned output to Joplin and adds the cleaned tag.
func (in executionInput) writeAndTag(ctx context.Context, client cleanClient) error {
	if err := client.UpdateNoteBody(ctx, in.noteID, in.result.Output); err != nil {
		return fmt.Errorf("update note body: %w", err)
	}
	if err := client.AddTag(ctx, in.noteID, in.cleanedTag); err != nil {
		return fmt.Errorf("add cleaned tag: %w", err)
	}
	if in.opts.hashStore != nil {
		if herr := in.opts.hashStore.Set(in.noteID, in.result.Output, in.sourceURL); herr != nil {
			return fmt.Errorf("persist fingerprint for %s: %w", in.noteID, herr)
		}
	}
	return nil
}
