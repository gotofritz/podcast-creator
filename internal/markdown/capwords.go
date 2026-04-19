package markdown

import "strings"

// CapWords truncates s to at most max words, rejoining with single spaces.
func CapWords(s string, max int) string {
	fields := strings.Fields(s)
	if len(fields) <= max {
		return s
	}
	return strings.Join(fields[:max], " ")
}
