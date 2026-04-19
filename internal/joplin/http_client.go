package joplin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// HTTPClient is a Client implementation that talks to the Joplin local Data API.
type HTTPClient struct {
	baseURL      string
	token        string
	tagQueued    string
	tagPublished string
	http         *http.Client
}

// NewHTTPClient returns a Client backed by the Joplin HTTP API at baseURL.
func NewHTTPClient(baseURL, token, tagQueued, tagPublished string) *HTTPClient {
	return &HTTPClient{
		baseURL:      baseURL,
		token:        token,
		tagQueued:    tagQueued,
		tagPublished: tagPublished,
		http:         &http.Client{},
	}
}

type listResponse[T any] struct {
	Items   []T  `json:"items"`
	HasMore bool `json:"has_more"`
}

type tagItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// SearchNotes returns up to limit notes ordered by creation date descending.
func (c *HTTPClient) SearchNotes(ctx context.Context, limit int) ([]Note, error) {
	rawURL, err := c.buildURL("/notes", url.Values{
		"limit":     {fmt.Sprintf("%d", limit)},
		"order_by":  {"user_created_time"},
		"order_dir": {"DESC"},
		"fields":    {"id,title,user_created_time,source_url"},
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("joplin API error: %s: %s", resp.Status, body)
	}

	var result listResponse[Note]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	excluded, err := c.taggedNoteIDs(ctx, c.tagQueued, c.tagPublished)
	if err != nil {
		return nil, err
	}
	if len(excluded) == 0 {
		return result.Items, nil
	}
	notes := result.Items[:0]
	for _, n := range result.Items {
		if !excluded[n.ID] {
			notes = append(notes, n)
		}
	}
	return notes, nil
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

// buildURL constructs an API URL for the given path with the token and any extra params.
func (c *HTTPClient) buildURL(path string, extra url.Values) (string, error) {
	u, err := url.Parse(c.baseURL + path)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("token", c.token)
	for k, vs := range extra {
		for _, v := range vs {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// findTagIDs returns the Joplin tag IDs matching any of the given tag names.
// Paginates through all pages until has_more is false.
func (c *HTTPClient) findTagIDs(ctx context.Context, names ...string) ([]string, error) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}

	var ids []string
	for page := 1; ; page++ {
		rawURL, err := c.buildURL("/tags", url.Values{"page": {fmt.Sprintf("%d", page)}})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close() //nolint:errcheck

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(resp.Body)
			return nil, fmt.Errorf("joplin API error: %s: %s", resp.Status, body)
		}

		var result listResponse[tagItem]
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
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
		rawURL, err := c.buildURL("/tags/"+tagID+"/notes", url.Values{
			"fields": {"id"},
			"page":   {fmt.Sprintf("%d", page)},
		})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close() //nolint:errcheck

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(resp.Body)
			return nil, fmt.Errorf("joplin API error: %s: %s", resp.Status, body)
		}

		var result listResponse[noteID]
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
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

// GetNoteBody returns the markdown body of a single note.
func (c *HTTPClient) GetNoteBody(ctx context.Context, noteID string) (string, error) {
	return "", fmt.Errorf("not implemented")
}

// AddTag adds a tag to a note by tag name, creating the tag if needed.
func (c *HTTPClient) AddTag(ctx context.Context, noteID string, tagName string) error {
	return fmt.Errorf("not implemented")
}
