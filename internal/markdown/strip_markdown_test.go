package markdown

import (
	"strings"
	"testing"
)

// @openspec episode-text#marked-text
func TestStripMarkdown(t *testing.T) {
	cases := []struct{ in, want string }{
		{"[link text](http://x.com)", "link text"},
		{"![img](http://x.com/a.png)", ""},
		{"`code`", "code"},
		{"```\nblock\n```", ""},
		{"| col | col |\n|-----|-----|\n| a   | b   |", ""},
		{"**bold**", "bold"},
		{"_italic_", "italic"},
		{"*italic*", "italic"},
	}
	for _, c := range cases {
		got := strings.TrimSpace(StripMarkdown(c.in))
		if got != c.want {
			t.Errorf("in=%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

// @openspec episode-text#plain-text
func TestStripMarkdown_PreservesPlainText(t *testing.T) {
	plain := "Just a normal sentence with no markdown."
	if StripMarkdown(plain) != plain {
		t.Errorf("plain text should be unchanged, got %q", StripMarkdown(plain))
	}
}
