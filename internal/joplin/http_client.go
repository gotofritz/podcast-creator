package joplin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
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
	return NewHTTPClientWithTransport(baseURL, token, tagQueued, tagPublished, http.DefaultTransport)
}

// NewHTTPClientWithTransport returns a Client using the provided RoundTripper.
// Useful in tests to inject a transport with specific connection limits.
func NewHTTPClientWithTransport(baseURL, token, tagQueued, tagPublished string, rt http.RoundTripper) *HTTPClient {
	return &HTTPClient{
		baseURL:      strings.TrimRight(baseURL, "/"),
		token:        token,
		tagQueued:    tagQueued,
		tagPublished: tagPublished,
		http:         &http.Client{Transport: rt},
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

// fetchPage performs a GET to rawURL, checks the status, decodes JSON into out,
// and closes the response body before returning. Safe to call in a loop.
func (c *HTTPClient) fetchPage(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("joplin API error: %s: %s", resp.Status, body)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// SearchNotes returns up to limit notes ordered by creation date descending.
// Known limitation: the limit is applied before tag-based exclusion, so the
// caller may receive fewer than limit results when queued/published notes are
// present in the first page. Callers that need exactly limit eligible notes
// should pass a larger limit or loop until satisfied.
func (c *HTTPClient) SearchNotes(ctx context.Context, limit int) ([]Note, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("limit must be positive, got %d", limit)
	}
	rawURL, err := c.buildURL("/notes", url.Values{
		"limit":     {fmt.Sprintf("%d", limit)},
		"order_by":  {"user_created_time"},
		"order_dir": {"DESC"},
		"fields":    {"id,title,user_created_time,source_url"},
	})
	if err != nil {
		return nil, err
	}

	var result listResponse[Note]
	if err := c.fetchPage(ctx, rawURL, &result); err != nil {
		return nil, err
	}

	excluded, err := c.taggedNoteIDs(ctx, c.tagQueued, c.tagPublished)
	if err != nil {
		return nil, err
	}
	if len(excluded) == 0 {
		return result.Items, nil
	}
	notes := make([]Note, 0, len(result.Items))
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
			q.Add(k, v)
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

// postJSON marshals payload, POSTs to rawURL, checks status, and optionally
// decodes the response into out (pass nil to discard the body).
func (c *HTTPClient) postJSON(ctx context.Context, rawURL string, payload, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("joplin API error: %s: %s", resp.Status, b)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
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
