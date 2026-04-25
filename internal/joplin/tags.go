package joplin

import (
	"context"
	"fmt"
	"net/url"
)

type tagItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// taggedNoteIDs returns a set of note IDs that carry any of the given tag names.
func (c *HTTPClient) taggedNoteIDs(ctx context.Context, tagNames ...string) (map[string]bool, error) {
	tagIDs, err := c.findTagIDs(ctx, tagNames...)
	if err != nil {
		return nil, err
	}
	excluded := make(map[string]bool)
	for _, tagID := range tagIDs {
		ids, err := c.noteIDsForTag(ctx, tagID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			excluded[id] = true
		}
	}
	return excluded, nil
}

// findTagIDs returns the Joplin tag IDs matching any of the given tag names.
// Paginates through all pages until has_more is false.
func (c *HTTPClient) findTagIDs(ctx context.Context, names ...string) ([]string, error) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		if n != "" {
			want[n] = true
		}
	}
	if len(want) == 0 {
		return nil, nil
	}

	var ids []string
	for page := 1; ; page++ {
		rawURL, err := c.buildURL("/tags", url.Values{"page": {fmt.Sprintf("%d", page)}})
		if err != nil {
			return nil, err
		}
		var result listResponse[tagItem]
		if err := c.fetchPage(ctx, rawURL, &result); err != nil {
			return nil, err
		}
		for _, t := range result.Items {
			if want[t.Title] {
				ids = append(ids, t.ID)
			}
		}
		if !result.HasMore {
			break
		}
	}
	return ids, nil
}

// noteIDsForTag returns the IDs of all notes carrying the given tag ID.
// Paginates through all pages until has_more is false.
func (c *HTTPClient) noteIDsForTag(ctx context.Context, tagID string) ([]string, error) {
	type noteID struct {
		ID string `json:"id"`
	}
	var ids []string
	for page := 1; ; page++ {
		rawURL, err := c.buildURL("/tags/"+url.PathEscape(tagID)+"/notes", url.Values{
			"fields": {"id"},
			"page":   {fmt.Sprintf("%d", page)},
		})
		if err != nil {
			return nil, err
		}
		var result listResponse[noteID]
		if err := c.fetchPage(ctx, rawURL, &result); err != nil {
			return nil, err
		}
		for _, item := range result.Items {
			ids = append(ids, item.ID)
		}
		if !result.HasMore {
			break
		}
	}
	return ids, nil
}

// AddTag adds a tag to a note by tag name, creating the tag if needed.
func (c *HTTPClient) AddTag(ctx context.Context, noteID string, tagName string) error {
	if noteID == "" {
		return fmt.Errorf("noteID must not be empty")
	}
	if tagName == "" {
		return fmt.Errorf("tagName must not be empty")
	}

	tagIDs, err := c.findTagIDs(ctx, tagName)
	if err != nil {
		return err
	}

	var tagID string
	if len(tagIDs) > 0 {
		tagID = tagIDs[0]
	} else {
		createURL, err := c.buildURL("/tags", nil)
		if err != nil {
			return err
		}
		var created tagItem
		if err := c.postJSON(ctx, createURL, map[string]string{"title": tagName}, &created); err != nil {
			return err
		}
		tagID = created.ID
	}

	linkURL, err := c.buildURL("/tags/"+url.PathEscape(tagID)+"/notes", nil)
	if err != nil {
		return err
	}
	return c.postJSON(ctx, linkURL, map[string]string{"id": noteID}, nil)
}
