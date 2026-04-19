package markdown

import "strings"

// ExtractDescription returns the first 1–3 sentences of s, capped at 300 chars.
func ExtractDescription(s string) string {
	if s == "" {
		return ""
	}
	parts := strings.SplitAfter(s, ". ")
	var desc string
	for i, part := range parts {
		candidate := desc + part
		if i >= 3 || len(candidate) > 300 {
			break
		}
		desc = candidate
	}
	desc = strings.TrimSpace(desc)
	if !strings.HasSuffix(desc, ".") {
		desc += "."
	}
	return desc
}
