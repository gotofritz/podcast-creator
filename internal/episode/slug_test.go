package episode_test

import (
	"testing"

	"github.com/user/podcast-creator/internal/episode"
)

// @openspec episode-generation#title-to-slug
func TestSlugify(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Why Rust is eating C++'s lunch", "why-rust-is-eating-cpps-lunch"},
		{"  Spaces  & symbols!! ", "spaces-symbols"},
		{"Already-fine", "already-fine"},
	}
	for _, c := range cases {
		got, err := episode.Slugify(c.in)
		if err != nil {
			t.Errorf("%q: unexpected error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q → %q, want %q", c.in, got, c.want)
		}
	}
}

// @openspec episode-generation#nothing-left
func TestSlugify_EmptyResult(t *testing.T) {
	cases := []string{
		"!!!", // punctuation only
		"",    // empty string
		"日本語", // non-ASCII only
		"   ", // whitespace only
	}
	for _, in := range cases {
		got, err := episode.Slugify(in)
		if err == nil {
			t.Errorf("%q: expected error, got slug %q", in, got)
		}
	}
}
