package episode

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	slugReplacer = strings.NewReplacer("'", "", "+", "p")
	nonAlnum     = regexp.MustCompile(`[^a-z0-9]+`)
)

func Slugify(input string) (string, error) {
	s := slugReplacer.Replace(input)
	s = strings.ToLower(s)
	s = nonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "", fmt.Errorf("slug: input %q produces an empty slug", input)
	}
	return s, nil
}
