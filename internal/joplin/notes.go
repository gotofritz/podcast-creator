package joplin

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// ListQueuedNotes returns all notes carrying the queued tag.
// Returns nil if the queued tag name is empty or the tag does not exist yet.
// All matching tag IDs are unioned and deduplicated by note ID to handle
// workspaces that contain multiple duplicate queued tag objects.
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
	seen := make(map[string]bool)
	var notes []Note
	for _, tagID := range tagIDs {
		batch, err := c.notesForTag(ctx, tagID)
		if err != nil {
			return nil, err
		}
		for _, n := range batch {
			if !seen[n.ID] {
				seen[n.ID] = true
				notes = append(notes, n)
			}
		}
	}
	return notes, nil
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

	excluded, err := c.taggedNoteIDs(ctx, c.tagQueued, c.tagPublished, c.tagRawBackup)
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
			// Also exclude notes matching the exact backup-title shape produced by
			// CreateBackupNote ("[raw:<alphanumeric-id>] <title>"). This catches
			// orphaned backups that survived a tag-link failure and therefore carry
			// no raw-backup tag. The check is intentionally narrow (alphanumeric ID
			// only, non-empty, followed by "] ") to avoid hiding user-authored notes
			// whose titles merely start with "[raw:" but don't match the shape.
			if !excluded[n.ID] && !isBackupTitle(n.Title) {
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

// isBackupTitle reports whether title matches the exact shape produced by
// CreateBackupNote: "[raw:<id>] <original-title>" where <id> is the Joplin
// source note ID — a non-empty alphanumeric-only string. The check is
// intentionally strict: the ID must contain only [a-zA-Z0-9] so that
// user-authored notes whose titles start with "[raw:" but contain spaces,
// hyphens, or other punctuation in that slot are not incorrectly excluded.
func isBackupTitle(title string) bool {
	const prefix = "[raw:"
	if !strings.HasPrefix(title, prefix) {
		return false
	}
	rest := title[len(prefix):]
	end := strings.Index(rest, "] ")
	if end <= 0 { // empty ID or no "] " terminator
		return false
	}
	isAlnum := func(c rune) bool {
		return ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9')
	}
	return strings.IndexFunc(rest[:end], func(c rune) bool { return !isAlnum(c) }) < 0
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

// GetNote returns full metadata for a single note (id, title, body, source_url).
func (c *HTTPClient) GetNote(ctx context.Context, noteID string) (Note, error) {
	if noteID == "" {
		return Note{}, fmt.Errorf("noteID must not be empty")
	}
	rawURL, err := c.buildURL("/notes/"+url.PathEscape(noteID), url.Values{
		"fields": {"id,title,body,source_url"},
	})
	if err != nil {
		return Note{}, err
	}
	var note Note
	if err := c.fetchPage(ctx, rawURL, &note); err != nil {
		return Note{}, err
	}
	return note, nil
}

// noteTagTitles returns the title of every tag attached to noteID,
// paginating through all pages of /notes/<id>/tags until has_more is false.
func (c *HTTPClient) noteTagTitles(ctx context.Context, noteID string) ([]string, error) {
	type tagTitle struct {
		Title string `json:"title"`
	}
	var titles []string
	for page := 1; ; page++ {
		rawURL, err := c.buildURL("/notes/"+url.PathEscape(noteID)+"/tags", url.Values{
			"fields": {"id,title"},
			"page":   {fmt.Sprintf("%d", page)},
		})
		if err != nil {
			return nil, err
		}
		var result listResponse[tagTitle]
		if err := c.fetchPage(ctx, rawURL, &result); err != nil {
			return nil, err
		}
		for _, t := range result.Items {
			titles = append(titles, t.Title)
		}
		if !result.HasMore {
			break
		}
	}
	return titles, nil
}

// FindRawBackupBodies returns the bodies of all backup notes for noteID tagged
// with backupTag, in the order they appear across tag IDs. An empty slice means
// no matching backup exists. All tag IDs for backupTag are searched to handle
// duplicate-tag workspaces.
func (c *HTTPClient) FindRawBackupBodies(ctx context.Context, noteID, backupTag string) ([]string, error) {
	if noteID == "" || backupTag == "" {
		return nil, nil
	}
	tagIDs, err := c.findTagIDs(ctx, backupTag)
	if err != nil {
		return nil, err
	}
	prefix := "[raw:" + noteID + "] "
	var bodies []string
	for _, tagID := range tagIDs {
		notes, err := c.notesForTag(ctx, tagID)
		if err != nil {
			return nil, err
		}
		for _, n := range notes {
			if strings.HasPrefix(n.Title, prefix) {
				body, err := c.GetNoteBody(ctx, n.ID)
				if err != nil {
					return nil, fmt.Errorf("fetch backup body %s: %w", n.ID, err)
				}
				bodies = append(bodies, body)
			}
		}
	}
	return bodies, nil
}

// HasTag reports whether noteID currently carries tagName.
// Paginates through all pages of /notes/<id>/tags until has_more is false.
func (c *HTTPClient) HasTag(ctx context.Context, noteID, tagName string) (bool, error) {
	titles, err := c.noteTagTitles(ctx, noteID)
	if err != nil {
		return false, err
	}
	for _, t := range titles {
		if t == tagName {
			return true, nil
		}
	}
	return false, nil
}
