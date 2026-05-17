package cmd

import (
	"context"

	"github.com/user/podcast-creator/internal/articlecleaner"
)

type backupState int

const (
	backupNone backupState = iota
	backupMatching
	backupOnlyStale
)

type cleanerOutcome int

const (
	outcomePassthroughBenign cleanerOutcome = iota
	outcomePassthroughError
	outcomeNoOp
	outcomeApply
)

type cleanDecision struct {
	outcome cleanerOutcome
	state   backupState
	path    articlecleaner.Path
}

// classifyBackups reduces a backup list to a backupState relative to noteBody.
func classifyBackups(noteBody string, backups []string) backupState {
	if len(backups) == 0 {
		return backupNone
	}
	for _, b := range backups {
		if b == noteBody {
			return backupMatching
		}
	}
	return backupOnlyStale
}

// confirmPriorRun re-cleans each stale backup and returns true if any reproduces
// noteBody, proving a prior partial run wrote the current body.
// html may be empty for markdown-only re-cleans.
// Clean errors are treated as non-confirming (same semantics as the original loops).
func confirmPriorRun(
	ctx context.Context,
	cleaner articlecleaner.ArticleCleaner,
	sourceURL, html, noteBody string,
	staleBackups []string,
) bool {
	for _, backupBody := range staleBackups {
		r, cleanErr := cleaner.Clean(ctx, articlecleaner.Input{
			SourceURL: sourceURL,
			HTML:      html,
			Markdown:  backupBody,
			LiveBody:  backupBody,
		})
		if cleanErr == nil && r.Output == noteBody {
			return true
		}
	}
	return false
}

// classifyCleanerResult reduces a Result to a cleanerOutcome.
func classifyCleanerResult(r articlecleaner.Result, noteBody string) cleanerOutcome {
	if r.Path == articlecleaner.PathPassthrough {
		switch r.FailureReason {
		case "", "no_rule", "no_source_url", "no_change":
			return outcomePassthroughBenign
		default:
			return outcomePassthroughError
		}
	}
	if r.Output == noteBody {
		return outcomeNoOp
	}
	return outcomeApply
}
