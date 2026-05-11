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
	tagRawBackup string
	http         *http.Client
}

// SetRawBackupTag configures the tag name used to identify raw backup notes.
// SearchNotes will exclude notes carrying this tag.
func (c *HTTPClient) SetRawBackupTag(tag string) { c.tagRawBackup = tag }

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

// putJSON marshals payload and PUTs to rawURL; the response body is discarded.
func (c *HTTPClient) putJSON(ctx context.Context, rawURL string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, rawURL, bytes.NewReader(body))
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
	return nil
}

// DeleteNote sends DELETE /notes/<id> and discards the response body.
func (c *HTTPClient) DeleteNote(ctx context.Context, noteID string) error {
	rawURL, err := c.buildURL("/notes/"+url.PathEscape(noteID), nil)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("joplin API error: %s: %s", resp.Status, b)
	}
	return nil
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
