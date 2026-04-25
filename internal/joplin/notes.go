package joplin

import (
	"context"
	"fmt"
	"net/url"
)

// ListQueuedNotes returns all notes carrying the queued tag.
// Returns nil if the queued tag name is empty or the tag does not exist yet.
func (c *HTTPClient) ListQueuedNotes(ctx context.Context) ([]Note, error) {
	if c.tagQueued == "" {
		return nil, nil
	}
	tagIDs, err := c.findTagIDs(ctx, c.tagQueued)
	if err != nil {
		return nil, err
	}
	if len(tagIDs) == 0 {
		return nil, nil
	}
	return c.notesForTag(ctx, tagIDs[0])
}

// notesForTag returns full Note records for every note carrying tagID,
// requesting the fields needed by the generate pipeline.
func (c *HTTPClient) notesForTag(ctx context.Context, tagID string) ([]Note, error) {
	var notes []Note
	for page := 1; ; page++ {
		rawURL, err := c.buildURL("/tags/"+url.PathEscape(tagID)+"/notes", url.Values{
			"fields": {"id,title,source_url,user_created_time"},
			"page":   {fmt.Sprintf("%d", page)},
		})
		if err != nil {
			return nil, err
		}
		var result listResponse[Note]
		if err := c.fetchPage(ctx, rawURL, &result); err != nil {
			return nil, err
		}
		notes = append(notes, result.Items...)
		if !result.HasMore {
			break
		}
	}
	return notes, nil
}

// SearchNotes returns up to limit untagged notes ordered by creation date descending.
// It paginates /notes until it has collected limit eligible notes or has_more is false.
func (c *HTTPClient) SearchNotes(ctx context.Context, limit int) ([]Note, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("limit must be positive, got %d", limit)
	}

	excluded, err := c.taggedNoteIDs(ctx, c.tagQueued, c.tagPublished)
	if err != nil {
		return nil, err
	}

	var notes []Note
	for page := 1; len(notes) < limit; page++ {
		rawURL, err := c.buildURL("/notes", url.Values{
			"limit":     {fmt.Sprintf("%d", limit)},
			"order_by":  {"user_created_time"},
			"order_dir": {"DESC"},
			"fields":    {"id,title,user_created_time,source_url"},
			"page":      {fmt.Sprintf("%d", page)},
		})
		if err != nil {
			return nil, err
		}
		var result listResponse[Note]
		if err := c.fetchPage(ctx, rawURL, &result); err != nil {
			return nil, err
		}
		for _, n := range result.Items {
			if !excluded[n.ID] {
				notes = append(notes, n)
				if len(notes) == limit {
					return notes, nil
				}
			}
		}
		if !result.HasMore {
			break
		}
	}
	return notes, nil
}

// GetNoteBody returns the markdown body of a single note.
func (c *HTTPClient) GetNoteBody(ctx context.Context, noteID string) (string, error) {
	if noteID == "" {
		return "", fmt.Errorf("noteID must not be empty")
	}
	rawURL, err := c.buildURL("/notes/"+url.PathEscape(noteID), url.Values{
		"fields": {"id,body"},
	})
	if err != nil {
		return "", err
	}
	var note Note
	if err := c.fetchPage(ctx, rawURL, &note); err != nil {
		return "", err
	}
	return note.Body, nil
}
