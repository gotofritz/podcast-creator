package markdown

import "strings"

// Parse runs the full markdown processing pipeline on a raw Joplin note body.
func Parse(raw string) (*Article, error) {
	s := StripFrontmatter(raw)
	title, body := ExtractTitle(s)
	body = StripMarkdown(body)
	body = strings.TrimSpace(body)
	description := ExtractDescription(body)
	body = CapWords(body, 4000)
	return &Article{
		Title:       title,
		Description: description,
		Body:        body,
	}, nil
}
