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

type searchResponse struct {
	Items   []Note `json:"items"`
	HasMore bool   `json:"has_more"`
}

// SearchNotes returns up to limit notes ordered by creation date descending.
func (c *HTTPClient) SearchNotes(ctx context.Context, limit int) ([]Note, error) {
	u, err := url.Parse(c.baseURL + "/notes")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("token", c.token)
	q.Set("limit", fmt.Sprintf("%d", limit))
	q.Set("order_by", "user_created_time")
	q.Set("order_dir", "DESC")
	q.Set("fields", "id,title,user_created_time,source_url")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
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

	var result searchResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return result.Items, nil
}

// GetNoteBody returns the markdown body of a single note.
func (c *HTTPClient) GetNoteBody(ctx context.Context, noteID string) (string, error) {
	return "", fmt.Errorf("not implemented")
}

// AddTag adds a tag to a note by tag name, creating the tag if needed.
func (c *HTTPClient) AddTag(ctx context.Context, noteID string, tagName string) error {
	return fmt.Errorf("not implemented")
}
