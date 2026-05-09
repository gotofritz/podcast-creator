package markdown

import (
	"context"
	"strings"
)

// Cleaner pre-processes raw markdown before parsing.
// Satisfied implicitly by internal/cleaner via the cmd adapter; no import needed here.
type Cleaner interface {
	Clean(ctx context.Context, markdown string) (string, error)
}

// ParseWithCleaner runs the full pipeline, optionally pre-cleaning the raw markdown.
//
// Contract: a valid *Article is returned whenever parse succeeds, regardless of
// whether cleaning succeeded. A non-nil error alongside a non-nil *Article means
// cleaning failed and the article was parsed from uncleaned text — the caller should
// log a warning but can continue. A nil *Article means parse itself failed and the
// error is always fatal.
func ParseWithCleaner(ctx context.Context, raw string, c Cleaner) (*Article, error) {
	cleaned, cleanErr := c.Clean(ctx, raw)
	if cleanErr != nil {
		cleaned = raw
	}
	article, err := parse(cleaned)
	if err != nil {
		return nil, err
	}
	return article, cleanErr
}

// Parse runs the full markdown processing pipeline on a raw Joplin note body.
func Parse(raw string) (*Article, error) {
	return parse(raw)
}

func parse(s string) (*Article, error) {
	s = StripFrontmatter(s)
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
