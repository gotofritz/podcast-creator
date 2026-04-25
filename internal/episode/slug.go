package episode

import (
	"regexp"
	"strings"
)

var (
	slugReplacer = strings.NewReplacer("'", "", "+", "p")
	nonAlnum     = regexp.MustCompile(`[^a-z0-9]+`)
)

func Slugify(s string) string {
	s = slugReplacer.Replace(s)
	s = strings.ToLower(s)
	s = nonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	return s
}
