// Package articlecleaner implements the heuristic per-domain article cleaner.
// It is separate from internal/cleaner (the dormant LLM cleaner) and is the
// only cleaner wired into cmd/clean. cmd/generate does not import this package.
package articlecleaner

import (
	"context"
	"time"
)

// Input holds everything the cleaner needs to process one note.
type Input struct {
	SourceURL string // empty when the note has no source URL
	HTML      string // raw fetched HTML; empty when fetch was skipped or failed
	Markdown  string // raw markdown for the markdown-only path; deliberately
	// empty on a forced re-clean with a successful re-fetch
	LiveBody string // current Joplin body of the source note before any clean;
	// passthrough and failure paths return this as Output
}

// Path identifies which branch of HeuristicCleaner produced the Output.
type Path string

const (
	PathHTML         Path = "html"          // HTML keep/strip → HTML→Markdown
	PathMarkdownOnly Path = "markdown_only" // markdown_only rules applied to Markdown
	PathPassthrough  Path = "passthrough"   // no rule / no source URL / keep_no_match / validation failed
)

// Result is returned by ArticleCleaner.Clean.
type Result struct {
	Output        string
	Path          Path
	UsedFallback  bool
	FailureReason string // "no_rule" | "no_source_url" | "no_content" | "keep_no_match" | "empty_output" | "no_change" | ""
	RuleApplied   string // domain key of the rule used, or ""
	Duration      time.Duration
}

// ArticleCleaner cleans a single article note.
type ArticleCleaner interface {
	Clean(ctx context.Context, in Input) (Result, error)
}

// NoOpCleaner is a pass-through ArticleCleaner that always returns the live
// body unchanged. Useful as a safe default and in tests.
type NoOpCleaner struct{}

// Clean implements ArticleCleaner. Always returns PathPassthrough.
func (NoOpCleaner) Clean(_ context.Context, in Input) (Result, error) {
	return Result{
		Output:       in.LiveBody,
		Path:         PathPassthrough,
		UsedFallback: true,
	}, nil
}
