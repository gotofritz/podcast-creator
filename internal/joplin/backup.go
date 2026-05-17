package joplin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
)

// BackupOpts configures how a backup note is created from a source note.
type BackupOpts struct {
	TitlePrefix string   // prepended to the source note's title
	StripTags   []string // workflow tag names to remove from the copy of source tags
	AddTags     []string // tags to add to the backup note
}

// UpdateNoteBody replaces the body of an existing Joplin note.
func (c *HTTPClient) UpdateNoteBody(ctx context.Context, noteID, body string) error {
	if noteID == "" {
		return fmt.Errorf("noteID must not be empty")
	}
	endpoint, err := c.buildURL("/notes/"+url.PathEscape(noteID), nil)
	if err != nil {
		return err
	}
	payload := map[string]string{"body": body}
	return c.putJSON(ctx, endpoint, payload)
}

// CreateBackupNote creates a duplicate of sourceID in the same notebook with:
//   - Title = opts.TitlePrefix + source.Title
//   - Body = the supplied body (never the source's live body)
//   - Tags = (source.Tags - opts.StripTags) ∪ opts.AddTags
//
// It returns the new note's ID.
func (c *HTTPClient) CreateBackupNote(ctx context.Context, sourceID, body string, opts BackupOpts) (string, error) {
	if sourceID == "" {
		return "", fmt.Errorf("sourceID must not be empty")
	}

	// Fetch source note metadata.
	var sourceNote struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		ParentID  string `json:"parent_id"`
		SourceURL string `json:"source_url"`
	}
	sourceURL, err := c.buildURL("/notes/"+url.PathEscape(sourceID), url.Values{
		"fields": {"id,title,parent_id,source_url"},
	})
	if err != nil {
		return "", err
	}
	if err := c.fetchPage(ctx, sourceURL, &sourceNote); err != nil {
		return "", fmt.Errorf("fetch source note %s: %w", sourceID, err)
	}

	// Fetch all pages of source note's existing tags BEFORE creating the backup
	// note so that a tag-fetch failure never leaves an orphaned note behind.
	tagTitles, err := c.noteTagTitles(ctx, sourceID)
	if err != nil {
		return "", fmt.Errorf("fetch source note tags %s: %w", sourceID, err)
	}

	// Build O(1) strip set.
	stripSet := make(map[string]bool, len(opts.StripTags))
	for _, t := range opts.StripTags {
		stripSet[t] = true
	}

	// Create the backup note.
	createURL, err := c.buildURL("/notes", nil)
	if err != nil {
		return "", err
	}
	payload := map[string]string{
		"title":      opts.TitlePrefix + sourceNote.Title,
		"body":       body,
		"parent_id":  sourceNote.ParentID,
		"source_url": sourceNote.SourceURL,
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := c.postJSON(ctx, createURL, payload, &created); err != nil {
		return "", fmt.Errorf("create backup note: %w", err)
	}
	if created.ID == "" {
		return "", fmt.Errorf("create backup note: server returned empty ID")
	}

	// Copy non-stripped source tags to backup, then add opts.AddTags.
	// Deduplicate across both lists to handle workspaces with duplicate tag
	// objects sharing the same title (which would otherwise trigger redundant
	// or double AddTag calls).
	// On any failure, delete the backup note so that retrying does not leave
	// duplicate partial backups behind.
	addTag := func(tag string) error {
		if tagErr := c.AddTag(ctx, created.ID, tag); tagErr != nil {
			deleteErr := c.DeleteNote(ctx, created.ID)
			return errors.Join(fmt.Errorf("add tag %q to backup note: %w", tag, tagErr), deleteErr)
		}
		return nil
	}
	seen := make(map[string]bool)
	for _, t := range tagTitles {
		if stripSet[t] || seen[t] {
			continue
		}
		seen[t] = true
		if err := addTag(t); err != nil {
			return "", err
		}
	}
	for _, tag := range opts.AddTags {
		if seen[tag] {
			continue
		}
		seen[tag] = true
		if err := addTag(tag); err != nil {
			return "", err
		}
	}

	return created.ID, nil
}
