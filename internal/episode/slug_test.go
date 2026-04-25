package episode_test

import "testing"
import "github.com/user/podcast-creator/internal/episode"

func TestSlugify(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Why Rust is eating C++'s lunch", "why-rust-is-eating-cpps-lunch"},
		{"  Spaces  & symbols!! ", "spaces-symbols"},
		{"Already-fine", "already-fine"},
	}
	for _, c := range cases {
		if got := episode.Slugify(c.in); got != c.want {
			t.Errorf("%q → %q, want %q", c.in, got, c.want)
		}
	}
}
