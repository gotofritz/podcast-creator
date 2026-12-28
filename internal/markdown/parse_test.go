package markdown

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	raw := "---\ntitle: Foo\ndescription: From frontmatter.\n---\n\n# Real Title\n\nFirst sentence. Second sentence.\n\n[a link](http://x.com) and `code`."
	art, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if art.Title != "Real Title" {
		t.Errorf("title: got %q", art.Title)
	}
	if art.Description == "" {
		t.Error("description empty")
	}
	if strings.Contains(art.Body, "[") {
		t.Error("link syntax not stripped")
	}
	if strings.Contains(art.Body, "`") {
		t.Error("code syntax not stripped")
	}
}

func TestParse_NoFrontmatter(t *testing.T) {
	raw := "# My Title\n\nSome body text."
	art, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if art.Title != "My Title" {
		t.Errorf("title: got %q", art.Title)
	}
	if art.Body == "" {
		t.Error("body empty")
	}
}

// @openspec episode-text#long-article
func TestParse_BodyCappedAt4000Words(t *testing.T) {
	body := "# Title\n\n" + strings.Repeat("word ", 5000)
	art, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.Fields(art.Body)) > 4000 {
		t.Errorf("body exceeds 4000 words: %d", len(strings.Fields(art.Body)))
	}
}
