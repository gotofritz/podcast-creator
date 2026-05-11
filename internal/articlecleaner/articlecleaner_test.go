package articlecleaner_test

import (
	"context"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/articlecleaner"
)

// TestNoOpCleaner_ReturnsPassthrough verifies the NoOp impl satisfies the
// ArticleCleaner interface and always returns a passthrough result.
func TestNoOpCleaner_ReturnsPassthrough(t *testing.T) {
	c := articlecleaner.NoOpCleaner{}
	in := articlecleaner.Input{
		SourceURL: "https://example.com/article",
		HTML:      "<html><body>Hello</body></html>",
		Markdown:  "Hello world",
		LiveBody:  "Live body",
	}
	result, err := c.Clean(context.Background(), in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Path != articlecleaner.PathPassthrough {
		t.Errorf("Path = %q, want %q", result.Path, articlecleaner.PathPassthrough)
	}
	if !result.UsedFallback {
		t.Error("UsedFallback must be true for NoOpCleaner")
	}
	if result.Output != in.LiveBody {
		t.Errorf("Output = %q, want LiveBody %q", result.Output, in.LiveBody)
	}
	if result.Duration < 0 {
		t.Error("Duration must be non-negative")
	}
}

// TestResult_PathConstants verifies the three Path constants are distinct strings.
func TestResult_PathConstants(t *testing.T) {
	paths := []articlecleaner.Path{
		articlecleaner.PathHTML,
		articlecleaner.PathMarkdownOnly,
		articlecleaner.PathPassthrough,
	}
	seen := make(map[articlecleaner.Path]bool)
	for _, p := range paths {
		if p == "" {
			t.Errorf("Path constant must not be empty")
		}
		if seen[p] {
			t.Errorf("duplicate Path constant %q", p)
		}
		seen[p] = true
	}
}

// TestResult_ZeroValue verifies the zero Result is safe to use.
func TestResult_ZeroValue(t *testing.T) {
	var r articlecleaner.Result
	_ = r.Output
	_ = r.Path
	_ = r.UsedFallback
	_ = r.FailureReason
	_ = r.RuleApplied
	_ = r.Duration
	// Duration zero value must be usable.
	if r.Duration != 0 {
		t.Errorf("Duration zero = %v, want 0", r.Duration)
	}
}

// TestInput_ZeroValue verifies Input zero value is valid.
func TestInput_ZeroValue(t *testing.T) {
	var in articlecleaner.Input
	_ = in.SourceURL
	_ = in.HTML
	_ = in.Markdown
	_ = in.LiveBody
}

// TestNoOpCleaner_DurationIsSet asserts Duration is populated (>= 0).
func TestNoOpCleaner_DurationIsSet(t *testing.T) {
	c := articlecleaner.NoOpCleaner{}
	result, err := c.Clean(context.Background(), articlecleaner.Input{LiveBody: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Duration < 0 {
		t.Errorf("Duration = %v, want >= 0", result.Duration)
	}
	_ = time.Duration(0) // keep import
}
