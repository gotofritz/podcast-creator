package articlecleaner_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/user/podcast-creator/internal/articlecleaner"
	"github.com/user/podcast-creator/internal/articlecleaner/rules"
)

// testDataRules is the path to rule fixtures used in heuristic tests.
const testDataRules = "testdata/rules"

func loadTestRules(t *testing.T) *rules.Set {
	t.Helper()
	set, err := rules.Load([]string{testDataRules})
	if err != nil {
		t.Fatalf("load test rules: %v", err)
	}
	return set
}

func newHeuristic(t *testing.T) articlecleaner.ArticleCleaner {
	t.Helper()
	return articlecleaner.NewHeuristicCleaner(loadTestRules(t))
}

func writeRuleFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
		t.Fatalf("write rule file %s: %v", name, err)
	}
}

const sampleHTML = `<!DOCTYPE html>
<html>
<head><title>Test</title></head>
<body>
<nav>Nav noise</nav>
<article class="post">
  <h1>Article Title</h1>
  <p>This is the main article content with useful information.</p>
  <div class="sidebar">Sidebar junk</div>
</article>
<footer>Footer noise</footer>
</body>
</html>`

// @openspec cleaning-rules#article-found
//
// TestHeuristicCleaner_HTMLPath_KeepsArticleContent verifies the HTML keep/strip
// pipeline produces output that contains the article content and omits navigation.
func TestHeuristicCleaner_HTMLPath_KeepsArticleContent(t *testing.T) {
	c := newHeuristic(t)
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://example.com/article",
		HTML:      sampleHTML,
		LiveBody:  "original body",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathHTML {
		t.Errorf("Path = %q, want PathHTML", result.Path)
	}
	if result.UsedFallback {
		t.Errorf("UsedFallback = true, want false on success")
	}
	if !strings.Contains(result.Output, "Article Title") {
		t.Errorf("output must contain article title; got: %q", result.Output)
	}
	if strings.Contains(result.Output, "Nav noise") {
		t.Errorf("output must not contain nav noise; got: %q", result.Output)
	}
	if strings.Contains(result.Output, "Footer noise") {
		t.Errorf("output must not contain footer noise; got: %q", result.Output)
	}
	if strings.Contains(result.Output, "Sidebar junk") {
		t.Errorf("output must not contain sidebar junk; got: %q", result.Output)
	}
}

// @openspec cleaning-rules#article-found
//
// TestHeuristicCleaner_HTMLPath_OutputIsSmallerThanInput verifies that the
// cleaned output is meaningfully smaller than the raw HTML.
func TestHeuristicCleaner_HTMLPath_OutputIsSmallerThanInput(t *testing.T) {
	c := newHeuristic(t)
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://example.com/article",
		HTML:      sampleHTML,
		LiveBody:  "original body",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Output) >= len(sampleHTML) {
		t.Errorf("output (%d bytes) not smaller than HTML input (%d bytes)", len(result.Output), len(sampleHTML))
	}
}

// @openspec cleaning-rules#lines-and-blocks
//
// TestHeuristicCleaner_HTMLPath_MarkdownPostApplied verifies strip_lines regex
// runs after HTML→Markdown conversion.
func TestHeuristicCleaner_HTMLPath_MarkdownPostApplied(t *testing.T) {
	html := `<!DOCTYPE html><html><body>
<article class="post">
<p>Great content here.</p>
<p>Subscribe to our newsletter today.</p>
</article>
</body></html>`

	c := newHeuristic(t)
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://example.com/article",
		HTML:      html,
		LiveBody:  "original",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.Output, "Subscribe to") {
		t.Errorf("markdown_post strip_lines should have removed Subscribe line; output: %q", result.Output)
	}
}

// @openspec cleaning-rules#nothing-to-keep-is-named
//
// TestHeuristicCleaner_KeepEmpty_WholeDocumentKept verifies that when html.keep
// is empty the entire document body is kept (no keep selector = no filtering).
func TestHeuristicCleaner_KeepEmpty_WholeDocumentKept(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "nokeep.com.yaml", `
domain: nokeep.com
match:
  hosts:
    - nokeep.com
html:
  keep: []
  strip:
    - "nav"
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)

	html := `<html><body><nav>Nav</nav><p>Article text here.</p></body></html>`
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://nokeep.com/article",
		HTML:      html,
		LiveBody:  "original",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Path != articlecleaner.PathHTML {
		t.Errorf("Path = %q, want PathHTML", result.Path)
	}
	if !strings.Contains(result.Output, "Article text here") {
		t.Errorf("output must contain article text; got %q", result.Output)
	}
	if strings.Contains(result.Output, "Nav") {
		t.Errorf("stripped nav must not appear in output; got %q", result.Output)
	}
}

// @openspec article-cleaning#article-not-found
//
// TestHeuristicCleaner_KeepNoMatch_ReturnsFailure verifies that when html.keep
// is non-empty but no selector matches, the cleaner returns a failure result.
func TestHeuristicCleaner_KeepNoMatch_ReturnsFailure(t *testing.T) {
	c := newHeuristic(t)
	html := `<html><body><div class="other">content</div></body></html>` // no article.post
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://example.com/article",
		HTML:      html,
		LiveBody:  "live body",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathPassthrough {
		t.Errorf("Path = %q, want PathPassthrough", result.Path)
	}
	if !result.UsedFallback {
		t.Error("UsedFallback must be true on keep_no_match")
	}
	if result.FailureReason != "keep_no_match" {
		t.Errorf("FailureReason = %q, want keep_no_match", result.FailureReason)
	}
	if result.Output != "live body" {
		t.Errorf("Output = %q, want %q (LiveBody)", result.Output, "live body")
	}
}

// TestHeuristicCleaner_NoRule_ReturnsPassthrough verifies unknown host passthrough.
func TestHeuristicCleaner_NoRule_ReturnsPassthrough(t *testing.T) {
	c := newHeuristic(t)
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://unknown-host.io/article",
		HTML:      "<html><body><p>content</p></body></html>",
		LiveBody:  "live body",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Path != articlecleaner.PathPassthrough {
		t.Errorf("Path = %q, want PathPassthrough", result.Path)
	}
	if result.FailureReason != "no_rule" {
		t.Errorf("FailureReason = %q, want no_rule", result.FailureReason)
	}
	if result.Output != "live body" {
		t.Errorf("Output = %q, want LiveBody", result.Output)
	}
}

// TestHeuristicCleaner_NoSourceURL_ReturnsPassthrough verifies sourceless note passthrough.
func TestHeuristicCleaner_NoSourceURL_ReturnsPassthrough(t *testing.T) {
	c := newHeuristic(t)
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "",
		LiveBody:  "live body",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.FailureReason != "no_source_url" {
		t.Errorf("FailureReason = %q, want no_source_url", result.FailureReason)
	}
	if result.Output != "live body" {
		t.Errorf("Output = %q, want LiveBody", result.Output)
	}
}

// TestHeuristicCleaner_RuleApplied_ReportsDomainKey verifies RuleApplied is set.
func TestHeuristicCleaner_RuleApplied_ReportsDomainKey(t *testing.T) {
	c := newHeuristic(t)
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://example.com/article",
		HTML:      sampleHTML,
		LiveBody:  "original",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.RuleApplied != "example.com" {
		t.Errorf("RuleApplied = %q, want example.com", result.RuleApplied)
	}
}

// TestHeuristicCleaner_EmptyHTMLOutput_FallsBackToPassthrough verifies that when
// strip rules reduce the HTML-path output to nothing, the cleaner falls back to
// passthrough rather than writing an empty body.
func TestHeuristicCleaner_EmptyHTMLOutput_FallsBackToPassthrough(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "empty-out.com.yaml", `
domain: empty-out.com
match:
  hosts:
    - empty-out.com
html:
  keep:
    - "article"
  strip:
    - "p"
    - "h1"
    - "h2"
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)

	html := `<html><body><article><h1>Title</h1><p>Content.</p></article></body></html>`
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://empty-out.com/article",
		HTML:      html,
		LiveBody:  "live body",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathPassthrough {
		t.Errorf("Path = %q, want PathPassthrough on empty output", result.Path)
	}
	if result.FailureReason != "empty_output" {
		t.Errorf("FailureReason = %q, want empty_output", result.FailureReason)
	}
	if result.Output != "live body" {
		t.Errorf("Output = %q, want LiveBody", result.Output)
	}
}

// TestHeuristicCleaner_EmptyMarkdownOutput_FallsBackToPassthrough verifies that
// when strip_lines removes all markdown lines, the cleaner falls back to passthrough.
func TestHeuristicCleaner_EmptyMarkdownOutput_FallsBackToPassthrough(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "strip-all.com.yaml", `
domain: strip-all.com
match:
  hosts:
    - strip-all.com
markdown_only:
  strip_lines:
    - ".*"
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)

	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://strip-all.com/article",
		Markdown:  "some markdown content",
		LiveBody:  "live body",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathPassthrough {
		t.Errorf("Path = %q, want PathPassthrough on empty output", result.Path)
	}
	if result.FailureReason != "empty_output" {
		t.Errorf("FailureReason = %q, want empty_output", result.FailureReason)
	}
	if result.Output != "live body" {
		t.Errorf("Output = %q, want LiveBody", result.Output)
	}
}

// TestHeuristicCleaner_EmptyRuleSet_ReturnsNoRule verifies empty set passes through.
func TestHeuristicCleaner_EmptyRuleSet_ReturnsNoRule(t *testing.T) {
	set, err := rules.Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := articlecleaner.NewHeuristicCleaner(set)
	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://example.com/article",
		HTML:      sampleHTML,
		LiveBody:  "live body",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.FailureReason != "no_rule" {
		t.Errorf("FailureReason = %q, want no_rule", result.FailureReason)
	}
}

// TestHeuristicCleaner_MarkdownOnly_NoTransforms_IsPassthrough verifies that
// when a rule has no markdown_only transforms, a no-HTML clean is passthrough.
// Without this guard a transient fetch failure tags the note as cleaned even
// though applyMarkdownSpec was a no-op.
func TestHeuristicCleaner_MarkdownOnly_NoTransforms_IsPassthrough(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "no-md-transforms.com.yaml", `
domain: no-md-transforms.com
match:
  hosts:
    - no-md-transforms.com
html:
  keep:
    - "article"
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)

	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://no-md-transforms.com/article",
		HTML:      "",
		Markdown:  "# Title\n\nSome content here.",
		LiveBody:  "# Title\n\nSome content here.",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathPassthrough {
		t.Errorf("Path = %q, want PathPassthrough when no markdown_only transforms defined", result.Path)
	}
	if result.FailureReason != "no_change" {
		t.Errorf("FailureReason = %q, want no_change", result.FailureReason)
	}
}

// TestHeuristicCleaner_MarkdownOnly_TransformsMatchNothing_IsPassthrough verifies
// that when markdown_only transforms exist but match no lines, the result is
// passthrough — output equals input, so the note must not be tagged as cleaned.
func TestHeuristicCleaner_MarkdownOnly_TransformsMatchNothing_IsPassthrough(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "no-match-transforms.com.yaml", `
domain: no-match-transforms.com
match:
  hosts:
    - no-match-transforms.com
markdown_only:
  strip_lines:
    - "^IMPOSSIBLE_SENTINEL_LINE_XYZ$"
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)

	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://no-match-transforms.com/article",
		HTML:      "",
		Markdown:  "# Title\n\nSome content here.",
		LiveBody:  "# Title\n\nSome content here.",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathPassthrough {
		t.Errorf("Path = %q, want PathPassthrough when transforms match nothing", result.Path)
	}
	if result.FailureReason != "no_change" {
		t.Errorf("FailureReason = %q, want no_change", result.FailureReason)
	}
}

// @openspec cleaning-rules#not-fetched
//
// TestHeuristicCleaner_MarkdownOnly_EffectiveTransforms_IsMarkdownOnly verifies
// that when transforms actually change the content, PathMarkdownOnly is returned.
func TestHeuristicCleaner_MarkdownOnly_EffectiveTransforms_IsMarkdownOnly(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "effective-transforms.com.yaml", `
domain: effective-transforms.com
match:
  hosts:
    - effective-transforms.com
markdown_only:
  strip_lines:
    - "^Subscribe.*"
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)

	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://effective-transforms.com/article",
		HTML:      "",
		Markdown:  "# Title\n\nSome content.\n\nSubscribe to our newsletter.",
		LiveBody:  "# Title\n\nSome content.\n\nSubscribe to our newsletter.",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathMarkdownOnly {
		t.Errorf("Path = %q, want PathMarkdownOnly when transforms change content", result.Path)
	}
	if strings.Contains(result.Output, "Subscribe") {
		t.Errorf("output must not contain stripped line; got: %q", result.Output)
	}
}

// TestHeuristicCleaner_RuleMatchedButNoContent verifies that when a rule
// matches the source URL but both HTML and Markdown are empty, the cleaner
// returns FailureReason "no_content" (not "no_rule"), so the caller knows
// the note has a supported domain but no recoverable content.
func TestHeuristicCleaner_RuleMatchedButNoContent(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "empty-content.com.yaml", `
domain: empty-content.com
match:
  hosts:
    - empty-content.com
html:
  keep:
    - article
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)

	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://empty-content.com/article",
		HTML:      "",
		Markdown:  "",
		LiveBody:  "",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathPassthrough {
		t.Errorf("Path = %q, want PathPassthrough", result.Path)
	}
	if result.FailureReason != "no_content" {
		t.Errorf("FailureReason = %q, want %q", result.FailureReason, "no_content")
	}
	if result.RuleApplied == "" {
		t.Errorf("RuleApplied must be set when a rule matched; got empty")
	}
}

// TestHeuristicCleaner_NeedsHTML_KnownDomain returns true for a URL whose
// domain has a matching rule, so the caller knows to fetch HTML before cleaning.
func TestHeuristicCleaner_NeedsHTML_KnownDomain(t *testing.T) {
	c := newHeuristic(t)
	checker, ok := c.(articlecleaner.HTMLNeedChecker)
	if !ok {
		t.Fatal("HeuristicCleaner must implement HTMLNeedChecker")
	}
	if !checker.NeedsHTML("https://example.com/article") {
		t.Error("NeedsHTML = false for known domain, want true")
	}
}

// TestHeuristicCleaner_NeedsHTML_UnknownDomain returns false for a URL with no
// matching rule; callers can skip the HTML fetch entirely.
func TestHeuristicCleaner_NeedsHTML_UnknownDomain(t *testing.T) {
	c := newHeuristic(t)
	checker, ok := c.(articlecleaner.HTMLNeedChecker)
	if !ok {
		t.Fatal("HeuristicCleaner must implement HTMLNeedChecker")
	}
	if checker.NeedsHTML("https://no-rule.example.org/article") {
		t.Error("NeedsHTML = true for unknown domain, want false")
	}
}

// TestHeuristicCleaner_NeedsHTML_EmptyURL returns false when the source URL is
// empty (manually authored notes): no fetch is needed.
func TestHeuristicCleaner_NeedsHTML_EmptyURL(t *testing.T) {
	c := newHeuristic(t)
	checker, ok := c.(articlecleaner.HTMLNeedChecker)
	if !ok {
		t.Fatal("HeuristicCleaner must implement HTMLNeedChecker")
	}
	if checker.NeedsHTML("") {
		t.Error("NeedsHTML = true for empty URL, want false")
	}
}

// @openspec cleaning-rules#not-fetched
//
// TestHeuristicCleaner_NeedsHTML_MarkdownOnlyRule_ReturnsFalse verifies that
// NeedsHTML returns false for a pure markdown_only rule (no html or
// markdown_post sections). Fetching HTML for such a rule is wasteful and
// breaks --force when the URL is unavailable.
func TestHeuristicCleaner_NeedsHTML_MarkdownOnlyRule_ReturnsFalse(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "md-only.com.yaml", `
domain: md-only.com
match:
  hosts:
    - md-only.com
markdown_only:
  strip_lines:
    - "^Subscribe.*"
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)
	checker, ok := c.(articlecleaner.HTMLNeedChecker)
	if !ok {
		t.Fatal("HeuristicCleaner must implement HTMLNeedChecker")
	}
	if checker.NeedsHTML("https://md-only.com/article") {
		t.Error("NeedsHTML = true for markdown_only rule, want false")
	}
}

// @openspec cleaning-rules#not-fetched
//
// TestHeuristicCleaner_MarkdownOnlyRule_HTMLPresent_TakesMarkdownPath is a
// regression test: a markdown_only rule must use PathMarkdownOnly even when
// HTML is available. Previously, non-empty HTML unconditionally triggered the
// HTML→Markdown conversion path, ignoring the rule's markdown_only intent.
func TestHeuristicCleaner_MarkdownOnlyRule_HTMLPresent_TakesMarkdownPath(t *testing.T) {
	dir := t.TempDir()
	writeRuleFile(t, dir, "md-only2.com.yaml", `
domain: md-only2.com
match:
  hosts:
    - md-only2.com
markdown_only:
  strip_lines:
    - "^Subscribe.*"
`)
	set, _ := rules.Load([]string{dir})
	c := articlecleaner.NewHeuristicCleaner(set)

	result, err := c.Clean(context.Background(), articlecleaner.Input{
		SourceURL: "https://md-only2.com/article",
		HTML:      sampleHTML, // HTML is present but rule is markdown_only
		Markdown:  "# Title\n\nGood content.\n\nSubscribe to our newsletter.",
		LiveBody:  "# Title\n\nGood content.\n\nSubscribe to our newsletter.",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathMarkdownOnly {
		t.Errorf("Path = %q, want PathMarkdownOnly for markdown_only rule even with HTML present", result.Path)
	}
	if strings.Contains(result.Output, "Subscribe") {
		t.Errorf("markdown_only strip_lines must remove Subscribe line; output: %q", result.Output)
	}
}
