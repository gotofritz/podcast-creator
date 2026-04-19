package markdown

import "regexp"

var (
	reFencedCode  = regexp.MustCompile("(?s)```.*?```")
	reInlineCode  = regexp.MustCompile("`([^`]+)`")
	reImage       = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	reLink        = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	reTable       = regexp.MustCompile(`(?m)^\|.*\|$`)
	reBold        = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reItalicStar  = regexp.MustCompile(`\*([^*]+)\*`)
	reItalicUnd   = regexp.MustCompile(`_([^_]+)_`)
	reBlankLines  = regexp.MustCompile(`\n{3,}`)
)

// StripMarkdown removes markdown syntax from s, keeping human-readable text.
func StripMarkdown(s string) string {
	s = reFencedCode.ReplaceAllString(s, "")
	s = reInlineCode.ReplaceAllString(s, "$1")
	s = reImage.ReplaceAllString(s, "")
	s = reLink.ReplaceAllString(s, "$1")
	s = reTable.ReplaceAllString(s, "")
	s = reBold.ReplaceAllString(s, "$1")
	s = reItalicStar.ReplaceAllString(s, "$1")
	s = reItalicUnd.ReplaceAllString(s, "$1")
	s = reBlankLines.ReplaceAllString(s, "\n\n")
	return s
}
