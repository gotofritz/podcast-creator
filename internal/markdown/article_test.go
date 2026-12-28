package markdown

import (
	"strings"
	"testing"
)

// @openspec episode-text#introduction
func TestSpeakableText(t *testing.T) {
	a := &Article{Title: "Rust Wins", Body: "Some body text."}
	got := a.SpeakableText()
	if !strings.HasPrefix(got, "The following article is titled Rust Wins. ") {
		t.Errorf("wrong intro: %q", got)
	}
	if !strings.Contains(got, "Some body text.") {
		t.Errorf("body missing from: %q", got)
	}
}
