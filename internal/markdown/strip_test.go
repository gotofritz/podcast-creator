package markdown

import "testing"

// @openspec episode-text#front-matter
func TestStripFrontmatter(t *testing.T) {
	input := "---\ntitle: Foo\n---\n\n# Real content\n\nSome text."
	got := StripFrontmatter(input)
	want := "# Real content\n\nSome text."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStripFrontmatter_NonePresent(t *testing.T) {
	input := "# No frontmatter\n\nJust text."
	got := StripFrontmatter(input)
	if got != input {
		t.Errorf("should be unchanged, got %q", got)
	}
}
