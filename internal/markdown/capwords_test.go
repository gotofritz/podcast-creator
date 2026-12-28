package markdown

import (
	"strings"
	"testing"
)

// @openspec episode-text#long-article
func TestCapWords_OverLimit(t *testing.T) {
	words := strings.Repeat("word ", 5000)
	got := CapWords(words, 4000)
	count := len(strings.Fields(got))
	if count != 4000 {
		t.Errorf("got %d words, want 4000", count)
	}
}

func TestCapWords_UnderLimit(t *testing.T) {
	s := "only three words"
	if CapWords(s, 4000) != s {
		t.Errorf("got %q, want unchanged", CapWords(s, 4000))
	}
}

func TestCapWords_ExactLimit(t *testing.T) {
	words := strings.Repeat("word ", 4000)
	s := strings.TrimSpace(words)
	got := CapWords(s, 4000)
	if len(strings.Fields(got)) != 4000 {
		t.Errorf("got %d words", len(strings.Fields(got)))
	}
}
