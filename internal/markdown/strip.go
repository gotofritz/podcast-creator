package markdown

import "strings"

// StripFrontmatter removes a leading YAML frontmatter block (--- … ---) if present.
func StripFrontmatter(s string) string {
	if !strings.HasPrefix(s, "---\n") {
		return s
	}
	rest := s[4:]
	end := strings.Index(rest, "\n---\n")
	if end == -1 {
		return s
	}
	return strings.TrimPrefix(rest[end+5:], "\n")
}
