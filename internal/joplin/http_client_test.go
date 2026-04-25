package joplin_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/user/podcast-creator/internal/joplin"
)

func emptyTags(w http.ResponseWriter) {
	json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
}

func TestSearchNotes_ReturnsNotes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/notes":
			json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
				"items": []map[string]any{
					{"id": "abc", "title": "Article One", "user_created_time": 1700000000000},
				},
				"has_more": false,
			})
		case "/tags":
			emptyTags(w)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "podcast:published")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 {
		t.Fatalf("want 1 note, got %d", len(notes))
	}
	if notes[0].ID != "abc" {
		t.Errorf("wrong id: got %q", notes[0].ID)
	}
	if notes[0].Title != "Article One" {
		t.Errorf("wrong title: got %q", notes[0].Title)
	}
}

func TestSearchNotes_PassesTokenAndLimit(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tags" {
			emptyTags(w)
			return
		}
		gotQuery = r.URL.RawQuery
		json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "mytoken", "podcast:queued", "podcast:published")
	_, err := c.SearchNotes(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery == "" {
		t.Fatal("no query string sent")
	}
	for _, want := range []string{"token=mytoken", "limit=5"} {
		if !containsParam(gotQuery, want) {
			t.Errorf("query %q missing %q", gotQuery, want)
		}
	}
}

func TestSearchNotes_URLEncodesToken(t *testing.T) {
	var gotNotesQuery, gotTagsQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/notes":
			gotNotesQuery = r.URL.RawQuery
			json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
		case "/tags":
			gotTagsQuery = r.URL.RawQuery
			emptyTags(w)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "tok en+with&special=chars", "podcast:queued", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if gotNotesQuery == "" {
		t.Fatal("/notes was never called — test is not exercising the code path")
	}
	if gotTagsQuery == "" {
		t.Fatal("/tags was never called — test is not exercising the encoding assertion")
	}
	if strings.Contains(gotNotesQuery, "tok en") {
		t.Errorf("token was not URL-encoded in /notes query: %q", gotNotesQuery)
	}
	if strings.Contains(gotTagsQuery, "tok en") {
		t.Errorf("token was not URL-encoded in /tags query: %q", gotTagsQuery)
	}
}

func TestSearchNotes_PathEscapesTagID(t *testing.T) {
	var gotEscapedPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		// Route on EscapedPath so %2F-encoded slashes are not decoded before matching.
		switch r.URL.EscapedPath() {
		case "/notes":
			encode(map[string]any{"items": []map[string]any{{"id": "n1"}}, "has_more": false})
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "../../evil", "title": "podcast:queued"}},
				"has_more": false,
			})
		default:
			gotEscapedPath = r.URL.EscapedPath()
			encode(map[string]any{"items": []any{}, "has_more": false})
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(gotEscapedPath, "../") {
		t.Errorf("tag ID was not path-escaped: raw request path was %q", gotEscapedPath)
	}
}

func TestSearchNotes_EmptyTagNamesDoNotExcludeNotes(t *testing.T) {
	// tagPublished is empty; the server returns a tag with title "".
	// The if n != "" guard must prevent "" from entering the want set, so
	// the empty-titled tag's note (n1) must NOT be excluded from results.
	// Using a non-empty tagQueued ensures findTagIDs actually runs and /tags
	// is fetched — otherwise the early-return path would make this vacuous.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "n1"}, {"id": "n2"}},
				"has_more": false,
			})
		case "/tags":
			// Only return a tag with empty title — must not match anything in want.
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tempty", "title": ""}},
				"has_more": false,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// tagQueued is non-empty so findTagIDs runs; tagPublished is empty (skipped by guard).
	// The server has no "podcast:queued" tag, so nothing is excluded.
	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Errorf("expected 2 notes, got %d — empty-titled server tags must not exclude notes", len(notes))
	}
}

func TestSearchNotes_ExcludesQueuedAndPublished(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "n1", "title": "Keep me"},
					{"id": "n2", "title": "Already queued"},
					{"id": "n3", "title": "Already published"},
				},
				"has_more": false,
			})
		case "/tags":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "tq", "title": "podcast:queued"},
					{"id": "tp", "title": "podcast:published"},
				},
				"has_more": false,
			})
		case "/tags/tq/notes":
			encode(map[string]any{"items": []map[string]any{{"id": "n2"}}, "has_more": false})
		case "/tags/tp/notes":
			encode(map[string]any{"items": []map[string]any{{"id": "n3"}}, "has_more": false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "podcast:published")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 {
		t.Fatalf("want 1 note, got %d: %+v", len(notes), notes)
	}
	if notes[0].ID != "n1" {
		t.Errorf("wrong note returned: got %q", notes[0].ID)
	}
}

func TestSearchNotes_401ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"Invalid token"}`)) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "badtoken", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err == nil {
		t.Fatal("expected error for 401, got nil")
	}
}

func TestSearchNotes_500ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"internal error"}`)) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err == nil {
		t.Fatal("expected error for 500, got nil")
	}
}

func TestSearchNotes_TagsEndpoint500ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/notes":
			json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
		case "/tags":
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error":"db error"}`)) //nolint:errcheck
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err == nil {
		t.Fatal("expected error when /tags returns 500, got nil")
	}
}

func TestSearchNotes_InvalidLimitReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "")
	for _, limit := range []int{0, -1, -100} {
		_, err := c.SearchNotes(context.Background(), limit)
		if err == nil {
			t.Errorf("expected error for limit=%d, got nil", limit)
		}
	}
}

// bodyTrackingTransport wraps a RoundTripper and tracks how many response bodies
// are open simultaneously. If more than maxConcurrent bodies are open at once,
// it means a body was not closed before the next request started.
type bodyTrackingTransport struct {
	inner         http.RoundTripper
	active        atomic.Int32
	maxConcurrent atomic.Int32
}

func (t *bodyTrackingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.inner.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	current := t.active.Add(1)
	for {
		prev := t.maxConcurrent.Load()
		if current <= prev || t.maxConcurrent.CompareAndSwap(prev, current) {
			break
		}
	}
	resp.Body = &onCloseBody{ReadCloser: resp.Body, done: func() { t.active.Add(-1) }}
	return resp, nil
}

type onCloseBody struct {
	io.ReadCloser
	done func()
}

func (b *onCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.done()
	return err
}

func TestSearchNotes_TagNotesEndpoint500ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{"items": []any{}, "has_more": false})
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tq", "title": "podcast:queued"}},
				"has_more": false,
			})
		case "/tags/tq/notes":
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error":"db error"}`)) //nolint:errcheck
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err == nil {
		t.Fatal("expected error when /tags/{id}/notes returns 500, got nil")
	}
}

func TestSearchNotes_ClosesBodyAfterEachPage(t *testing.T) {
	// Verifies that each response body is closed before the next request is sent.
	// If defer were used inside the loop (function-scoped), multiple bodies would
	// be open simultaneously. The bodyTrackingTransport detects this directly,
	// without relying on connection-pool reuse or RemoteAddr heuristics.
	// Uses a non-empty tagQueued so findTagIDs actually paginates /tags.
	var tagPagesFetched int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{"items": []any{}, "has_more": false})
		case "/tags":
			tagPagesFetched++
			if page == "2" {
				encode(map[string]any{"items": []any{}, "has_more": false})
			} else {
				encode(map[string]any{"items": []any{}, "has_more": true})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tracker := &bodyTrackingTransport{inner: http.DefaultTransport}
	c := joplin.NewHTTPClientWithTransport(srv.URL, "token", "podcast:queued", "", tracker)
	_, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}

	if tagPagesFetched < 2 {
		t.Fatalf("expected at least 2 /tags pages to be fetched (got %d) — test is not exercising pagination", tagPagesFetched)
	}
	if got := tracker.maxConcurrent.Load(); got > 1 {
		t.Errorf("body not closed per iteration: up to %d bodies open concurrently (want ≤1)", got)
	}
}

func TestSearchNotes_PaginatesTags(t *testing.T) {
	// Tags span two pages; podcast:queued is on page 2.
	// If pagination is broken, n2 will not be excluded.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "n1"}, {"id": "n2"}},
				"has_more": false,
			})
		case "/tags":
			if page == "2" {
				encode(map[string]any{
					"items":    []map[string]any{{"id": "tq", "title": "podcast:queued"}},
					"has_more": false,
				})
			} else {
				encode(map[string]any{
					"items":    []map[string]any{{"id": "other", "title": "something-else"}},
					"has_more": true,
				})
			}
		case "/tags/tq/notes":
			encode(map[string]any{"items": []map[string]any{{"id": "n2"}}, "has_more": false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].ID != "n1" {
		t.Errorf("expected only n1, got %+v", notes)
	}
}

func TestSearchNotes_PaginatesTagNotes(t *testing.T) {
	// Notes under a tag span two pages; n2 is on page 2.
	// If pagination is broken, n2 passes through the filter.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "n1"}, {"id": "n2"}},
				"has_more": false,
			})
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tq", "title": "podcast:queued"}},
				"has_more": false,
			})
		case "/tags/tq/notes":
			if page == "2" {
				encode(map[string]any{"items": []map[string]any{{"id": "n2"}}, "has_more": false})
			} else {
				encode(map[string]any{"items": []map[string]any{{"id": "other"}}, "has_more": true})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].ID != "n1" {
		t.Errorf("expected only n1, got %+v", notes)
	}
}

func TestSearchNotes_SkipsTagFetchWhenBothNamesEmpty(t *testing.T) {
	var tagsFetched bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tags" {
			tagsFetched = true
		}
		json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if tagsFetched {
		t.Error("fetched /tags even though both tag names are empty")
	}
}

func TestSearchNotes_TrailingSlashInBaseURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A double-slash path like //notes would not match this case.
		if r.URL.Path != "/notes" && r.URL.Path != "/tags" {
			http.Error(w, "unexpected path: "+r.URL.Path, http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL+"/", "token", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Errorf("trailing slash in baseURL caused error: %v", err)
	}
}

func TestSearchNotes_PaginatesNotesUntilLimitMet(t *testing.T) {
	// Page 1 has n1 (excluded as queued) and n2 (kept).
	// Page 2 has n3 (kept).
	// With limit=2, the client must fetch both pages to collect 2 untagged notes.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/notes":
			if page == "2" {
				encode(map[string]any{"items": []map[string]any{{"id": "n3"}}, "has_more": false})
			} else {
				encode(map[string]any{
					"items":    []map[string]any{{"id": "n1"}, {"id": "n2"}},
					"has_more": true,
				})
			}
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tq", "title": "podcast:queued"}},
				"has_more": false,
			})
		case "/tags/tq/notes":
			encode(map[string]any{"items": []map[string]any{{"id": "n1"}}, "has_more": false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "")
	notes, err := c.SearchNotes(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Fatalf("expected 2 notes, got %d: %+v", len(notes), notes)
	}
	if notes[0].ID != "n2" || notes[1].ID != "n3" {
		t.Errorf("expected [n2 n3], got %v", []string{notes[0].ID, notes[1].ID})
	}
}

func TestSearchNotes_StopsWhenLimitMet(t *testing.T) {
	// Page 1 yields one untagged note; limit=1 so page 2 must not be fetched.
	var page2Fetched bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/notes":
			if page == "2" {
				page2Fetched = true
				encode(map[string]any{"items": []map[string]any{{"id": "n2"}}, "has_more": false})
			} else {
				encode(map[string]any{"items": []map[string]any{{"id": "n1"}}, "has_more": true})
			}
		case "/tags":
			emptyTags(w)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	notes, err := c.SearchNotes(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].ID != "n1" {
		t.Errorf("expected [n1], got %+v", notes)
	}
	if page2Fetched {
		t.Error("fetched page 2 after limit was already satisfied on page 1")
	}
}

func TestGetNoteBody_ReturnsBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"id": "abc", "body": "# Hello\n\nWorld."}) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	body, err := c.GetNoteBody(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if body != "# Hello\n\nWorld." {
		t.Errorf("got %q", body)
	}
}

func TestGetNoteBody_PassesTokenAndRequestsBodyField(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		json.NewEncoder(w).Encode(map[string]any{"id": "abc", "body": "text"}) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "mytoken", "", "")
	_, err := c.GetNoteBody(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if !containsParam(gotQuery, "token=mytoken") {
		t.Errorf("token missing from query: %q", gotQuery)
	}
	if !containsParam(gotQuery, "fields=id,body") {
		t.Errorf("fields=id,body missing from query: %q", gotQuery)
	}
}

func TestGetNoteBody_UsesCorrectPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		json.NewEncoder(w).Encode(map[string]any{"id": "note42", "body": "text"}) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	_, err := c.GetNoteBody(context.Background(), "note42")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/notes/note42" {
		t.Errorf("expected path /notes/note42, got %q", gotPath)
	}
}

func TestGetNoteBody_PathEscapesNoteID(t *testing.T) {
	var gotEscapedPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEscapedPath = r.URL.EscapedPath()
		json.NewEncoder(w).Encode(map[string]any{"id": "x", "body": "text"}) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	_, err := c.GetNoteBody(context.Background(), "../../evil")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(gotEscapedPath, "../") {
		t.Errorf("note ID not path-escaped: got %q", gotEscapedPath)
	}
}

func TestGetNoteBody_NonOKReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"not found"}`)) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	_, err := c.GetNoteBody(context.Background(), "missing")
	if err == nil {
		t.Fatal("expected error for 404, got nil")
	}
}

func TestGetNoteBody_EmptyIDReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "")
	_, err := c.GetNoteBody(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty note ID, got nil")
	}
}

func TestAddTag_CreatesTagAndLinksNote(t *testing.T) {
	var tagCreated bool
	var noteLinked bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/tags":
			tagCreated = true
			encode(map[string]any{"id": "tag1", "title": "podcast:queued"})
		case r.Method == http.MethodPost && r.URL.Path == "/tags/tag1/notes":
			noteLinked = true
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err != nil {
		t.Fatal(err)
	}
	if !tagCreated {
		t.Error("expected POST /tags to create missing tag")
	}
	if !noteLinked {
		t.Error("expected POST /tags/tag1/notes to link note")
	}
}

func TestAddTag_UsesExistingTag(t *testing.T) {
	var tagCreateCalled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "existing", "title": "podcast:queued"}},
				"has_more": false,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/tags":
			tagCreateCalled = true
			encode(map[string]any{"id": "new", "title": "podcast:queued"})
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err != nil {
		t.Fatal(err)
	}
	if tagCreateCalled {
		t.Error("should not POST /tags when tag already exists")
	}
}

func TestAddTag_PassesTokenInAllRequests(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/tags":
			encode(map[string]any{"id": "t1", "title": "newtag"})
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "mytoken", "", "")
	if err := c.AddTag(context.Background(), "note1", "newtag"); err != nil {
		t.Fatal(err)
	}
	if len(queries) < 3 {
		t.Fatalf("expected at least 3 requests, got %d", len(queries))
	}
	for i, q := range queries {
		if !containsParam(q, "token=mytoken") {
			t.Errorf("request %d missing token: %q", i, q)
		}
	}
}

func TestAddTag_PathEscapesTagID(t *testing.T) {
	var gotLinkPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tag/with/slashes", "title": "newtag"}},
				"has_more": false,
			})
		case r.Method == http.MethodPost:
			gotLinkPath = r.URL.EscapedPath()
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	if err := c.AddTag(context.Background(), "note1", "newtag"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(gotLinkPath, "tag/with/slashes") {
		t.Errorf("tag ID not path-escaped in link request: %q", gotLinkPath)
	}
}

func TestAddTag_EmptyNoteIDReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "")
	if err := c.AddTag(context.Background(), "", "podcast:queued"); err == nil {
		t.Fatal("expected error for empty noteID, got nil")
	}
}

func TestAddTag_EmptyTagNameReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "")
	if err := c.AddTag(context.Background(), "note1", ""); err == nil {
		t.Fatal("expected error for empty tagName, got nil")
	}
}

func TestAddTag_GetTagsErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err == nil {
		t.Fatal("expected error when GET /tags fails, got nil")
	}
}

func TestAddTag_CreateTagErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/tags":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err == nil {
		t.Fatal("expected error when POST /tags fails, got nil")
	}
}

func TestAddTag_LinkNoteErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "t1", "title": "podcast:queued"}},
				"has_more": false,
			})
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err == nil {
		t.Fatal("expected error when POST /tags/{id}/notes fails, got nil")
	}
}

func TestAddTag_PaginatesToFindTag(t *testing.T) {
	var noteLinked bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		page := r.URL.Query().Get("page")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			if page == "2" {
				encode(map[string]any{
					"items":    []map[string]any{{"id": "t2", "title": "podcast:queued"}},
					"has_more": false,
				})
			} else {
				encode(map[string]any{
					"items":    []map[string]any{{"id": "other", "title": "something-else"}},
					"has_more": true,
				})
			}
		case r.Method == http.MethodPost:
			noteLinked = true
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err != nil {
		t.Fatal(err)
	}
	if !noteLinked {
		t.Error("note was not linked to the tag found on page 2")
	}
}

// containsParam checks that query (a raw URL query string) contains key=value exactly.
func containsParam(query, param string) bool {
	vals, err := url.ParseQuery(query)
	if err != nil {
		return false
	}
	kv := strings.SplitN(param, "=", 2)
	if len(kv) != 2 {
		return false
	}
	return vals.Get(kv[0]) == kv[1]
}
