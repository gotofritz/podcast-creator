package cmd

import (
	"context"
	"testing"

	"github.com/user/podcast-creator/internal/articlecleaner"
)

func TestClassifyBackups_NoBackups(t *testing.T) {
	if got := classifyBackups("body", nil); got != backupNone {
		t.Errorf("got %v, want backupNone", got)
	}
}

func TestClassifyBackups_EmptySlice(t *testing.T) {
	if got := classifyBackups("body", []string{}); got != backupNone {
		t.Errorf("got %v, want backupNone", got)
	}
}

func TestClassifyBackups_Matching(t *testing.T) {
	if got := classifyBackups("body", []string{"old", "body"}); got != backupMatching {
		t.Errorf("got %v, want backupMatching", got)
	}
}

func TestClassifyBackups_MatchingFirst(t *testing.T) {
	if got := classifyBackups("body", []string{"body", "old"}); got != backupMatching {
		t.Errorf("got %v, want backupMatching", got)
	}
}

func TestClassifyBackups_OnlyStale(t *testing.T) {
	if got := classifyBackups("body", []string{"old", "older"}); got != backupOnlyStale {
		t.Errorf("got %v, want backupOnlyStale", got)
	}
}

func TestClassifyCleanerResult_PassthroughBenign_Empty(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathPassthrough, FailureReason: ""}
	if got := classifyCleanerResult(r, "body"); got != outcomePassthroughBenign {
		t.Errorf("got %v, want outcomePassthroughBenign", got)
	}
}

func TestClassifyCleanerResult_PassthroughBenign_NoRule(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathPassthrough, FailureReason: "no_rule"}
	if got := classifyCleanerResult(r, "body"); got != outcomePassthroughBenign {
		t.Errorf("got %v, want outcomePassthroughBenign", got)
	}
}

func TestClassifyCleanerResult_PassthroughBenign_NoSourceURL(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathPassthrough, FailureReason: "no_source_url"}
	if got := classifyCleanerResult(r, "body"); got != outcomePassthroughBenign {
		t.Errorf("got %v, want outcomePassthroughBenign", got)
	}
}

func TestClassifyCleanerResult_PassthroughBenign_NoChange(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathPassthrough, FailureReason: "no_change"}
	if got := classifyCleanerResult(r, "body"); got != outcomePassthroughBenign {
		t.Errorf("got %v, want outcomePassthroughBenign", got)
	}
}

func TestClassifyCleanerResult_PassthroughError_KeepNoMatch(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathPassthrough, FailureReason: "keep_no_match"}
	if got := classifyCleanerResult(r, "body"); got != outcomePassthroughError {
		t.Errorf("got %v, want outcomePassthroughError", got)
	}
}

func TestClassifyCleanerResult_PassthroughError_EmptyOutput(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathPassthrough, FailureReason: "empty_output"}
	if got := classifyCleanerResult(r, "body"); got != outcomePassthroughError {
		t.Errorf("got %v, want outcomePassthroughError", got)
	}
}

func TestClassifyCleanerResult_PassthroughError_NoContent(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathPassthrough, FailureReason: "no_content"}
	if got := classifyCleanerResult(r, "body"); got != outcomePassthroughError {
		t.Errorf("got %v, want outcomePassthroughError", got)
	}
}

func TestClassifyCleanerResult_NoOp_HTML(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathHTML, Output: "body"}
	if got := classifyCleanerResult(r, "body"); got != outcomeNoOp {
		t.Errorf("got %v, want outcomeNoOp", got)
	}
}

func TestClassifyCleanerResult_NoOp_MarkdownOnly(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathMarkdownOnly, Output: "body"}
	if got := classifyCleanerResult(r, "body"); got != outcomeNoOp {
		t.Errorf("got %v, want outcomeNoOp", got)
	}
}

func TestClassifyCleanerResult_Apply_HTML(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathHTML, Output: "cleaned"}
	if got := classifyCleanerResult(r, "body"); got != outcomeApply {
		t.Errorf("got %v, want outcomeApply", got)
	}
}

func TestClassifyCleanerResult_Apply_MarkdownOnly(t *testing.T) {
	r := articlecleaner.Result{Path: articlecleaner.PathMarkdownOnly, Output: "cleaned"}
	if got := classifyCleanerResult(r, "body"); got != outcomeApply {
		t.Errorf("got %v, want outcomeApply", got)
	}
}

// confirmPriorRun tests use markdownMapCleaner / htmlMapCleaner from clean_test.go
// (same package).

func TestConfirmPriorRun_EmptyStale(t *testing.T) {
	c := markdownMapCleaner{}
	if confirmPriorRun(context.Background(), c, "https://example.com", "", "body", nil) {
		t.Error("want false for empty stale backups")
	}
}

func TestConfirmPriorRun_MarkdownConfirmed(t *testing.T) {
	c := markdownMapCleaner{"raw": "body"}
	if !confirmPriorRun(context.Background(), c, "https://example.com", "", "body", []string{"raw"}) {
		t.Error("want true: stale backup re-clean confirms current body")
	}
}

func TestConfirmPriorRun_HTMLConfirmed(t *testing.T) {
	c := htmlMapCleaner{"raw": "body"}
	if !confirmPriorRun(context.Background(), c, "https://example.com", "<html>", "body", []string{"raw"}) {
		t.Error("want true: stale backup html re-clean confirms current body")
	}
}

func TestConfirmPriorRun_Ambiguous(t *testing.T) {
	c := markdownMapCleaner{"raw": "other"}
	if confirmPriorRun(context.Background(), c, "https://example.com", "", "body", []string{"raw"}) {
		t.Error("want false: stale backup re-clean does not reproduce current body")
	}
}

func TestConfirmPriorRun_FirstConfirmsStopsEarly(t *testing.T) {
	c := markdownMapCleaner{"raw1": "body", "raw2": "other"}
	if !confirmPriorRun(context.Background(), c, "https://example.com", "", "body", []string{"raw1", "raw2"}) {
		t.Error("want true: first backup confirms")
	}
}
