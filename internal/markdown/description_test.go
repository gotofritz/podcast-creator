package markdown

import (
	"strings"
	"testing"
)

// @openspec episode-text#several-sentences
func TestExtractDescription_ThreeSentences(t *testing.T) {
	body := "First sentence. Second sentence. Third sentence. Fourth sentence."
	desc := ExtractDescription(body)
	if len(desc) > 300 {
		t.Errorf("too long: %d chars", len(desc))
	}
	if !strings.HasSuffix(desc, ".") {
		t.Errorf("must end with period, got %q", desc)
	}
	if strings.Contains(desc, "Fourth") {
		t.Errorf("should stop at 3 sentences, got %q", desc)
	}
}

func TestExtractDescription_Short(t *testing.T) {
	body := "Short."
	if ExtractDescription(body) != "Short." {
		t.Errorf("got %q", ExtractDescription(body))
	}
}

// @openspec episode-text#long-sentences
func TestExtractDescription_StopsAt300Chars(t *testing.T) {
	long := strings.Repeat("word ", 30) + ". " + strings.Repeat("word ", 30) + "."
	desc := ExtractDescription(long)
	if len(desc) > 300 {
		t.Errorf("too long: %d chars", len(desc))
	}
}

func TestExtractDescription_Empty(t *testing.T) {
	if ExtractDescription("") != "" {
		t.Errorf("expected empty string")
	}
}
