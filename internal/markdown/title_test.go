package markdown

import "testing"

// @openspec episode-text#heading
func TestExtractTitle_FromHeading(t *testing.T) {
	body := "# Why Rust Wins\n\nSome text."
	title, rest := ExtractTitle(body)
	if title != "Why Rust Wins" {
		t.Errorf("title: got %q", title)
	}
	if rest != "Some text." {
		t.Errorf("rest: got %q", rest)
	}
}

// @openspec episode-text#no-heading
func TestExtractTitle_None(t *testing.T) {
	body := "No heading here."
	title, rest := ExtractTitle(body)
	if title != "" {
		t.Errorf("expected empty title, got %q", title)
	}
	if rest != body {
		t.Errorf("rest should be unchanged, got %q", rest)
	}
}

// @openspec episode-text#heading
func TestExtractTitle_LeadingBlankLines(t *testing.T) {
	body := "\n\n# Trimmed\n\nBody here."
	title, rest := ExtractTitle(body)
	if title != "Trimmed" {
		t.Errorf("title: got %q", title)
	}
	if rest != "Body here." {
		t.Errorf("rest: got %q", rest)
	}
}
