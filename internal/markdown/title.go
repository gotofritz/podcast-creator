package markdown

import "strings"

// ExtractTitle pulls the first `# Heading` from s, returning the title text
// and the remaining body with the heading line removed.
// Returns ("", s) if no h1 heading is found.
func ExtractTitle(s string) (title, rest string) {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			title = strings.TrimPrefix(trimmed, "# ")
			remaining := strings.TrimLeft(strings.Join(lines[i+1:], "\n"), "\n")
			return title, remaining
		}
		if trimmed != "" {
			break
		}
	}
	return "", s
}
