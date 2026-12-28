package joplin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/user/podcast-creator/internal/joplin"
)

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

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "podcast:published", "")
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

	c := joplin.NewHTTPClient(srv.URL, "mytoken", "podcast:queued", "podcast:published", "")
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

	c := joplin.NewHTTPClient(srv.URL, "tok en+with&special=chars", "podcast:queued", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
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
	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Errorf("expected 2 notes, got %d — empty-titled server tags must not exclude notes", len(notes))
	}
}

// @openspec note-queue#queued-or-published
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

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "podcast:published", "")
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

// @openspec note-queue#raw-backup
func TestSearchNotes_ExcludesRawBackupNotes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "n1", "title": "Keep me"},
					{"id": "n2", "title": "Raw backup"},
				},
				"has_more": false,
			})
		case "/tags":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "tr", "title": "podcast:raw-backup"},
				},
				"has_more": false,
			})
		case "/tags/tr/notes":
			encode(map[string]any{"items": []map[string]any{{"id": "n2"}}, "has_more": false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "podcast:raw-backup")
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

// TestSearchNotes_OrphanedBackupWithoutTag_IsIncluded verifies that an
// orphaned backup note (raw-backup tag lost due to a failure) is returned by
// SearchNotes. Title-based exclusion is not used; only the raw-backup tag
// (already in the excluded map) is authoritative. An orphaned backup appearing
// in the select list is a recoverable nuisance; hiding a legitimate user note
// with a similar title is a silent data loss.
func TestSearchNotes_OrphanedBackupWithoutTag_IsIncluded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "n1", "title": "Normal note"},
					{"id": "n2", "title": "[raw:src1] Orphaned backup"},
				},
				"has_more": false,
			})
		case "/tags":
			// No tags — orphan has no raw-backup tag.
			encode(map[string]any{"items": []any{}, "has_more": false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "podcast:raw-backup")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	// Orphaned backup has no tag; both notes must be returned.
	if len(notes) != 2 {
		t.Fatalf("want 2 notes (untagged orphan must not be hidden by title), got %d: %+v", len(notes), notes)
	}
}

// TestSearchNotes_NoteWithBackupShapeTitle_NotExcludedWithoutTag verifies that
// notes whose titles happen to start with "[raw:" are included in SearchNotes
// regardless of whether the ID portion is alphanumeric or contains other chars.
// Only the raw-backup tag is authoritative for exclusion.
func TestSearchNotes_NoteWithBackupShapeTitle_NotExcludedWithoutTag(t *testing.T) {
	titles := []string{
		"[raw: has space] My Article",
		"[raw:has-hyphen] My Article",
		"[raw:] My Article",
		"[raw:abc123] My Article", // exact backup shape — but no tag, must be included
		"[raw:src1] Backup",       // exact backup shape — but no tag, must be included
	}

	for _, title := range titles {
		title := title
		t.Run(title, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
				switch r.URL.Path {
				case "/notes":
					encode(map[string]any{
						"items":    []map[string]any{{"id": "n1", "title": title}},
						"has_more": false,
					})
				case "/tags":
					encode(map[string]any{"items": []any{}, "has_more": false})
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			c := joplin.NewHTTPClient(srv.URL, "token", "", "", "podcast:raw-backup")
			notes, err := c.SearchNotes(context.Background(), 10)
			if err != nil {
				t.Fatal(err)
			}
			if len(notes) != 1 {
				t.Errorf("title %q: want 1 note (no tag = not excluded), got %d", title, len(notes))
			}
		})
	}
}

// @openspec note-queue#title-of-a-backup-only
//
// TestSearchNotes_LegitimateNoteWithBackupShapeTitle_IsIncluded verifies that a
// user-authored note whose title happens to match the exact backup shape
// ("[raw:<alphanumeric-id>] <title>") is NOT hidden from SearchNotes results
// when the note carries no raw-backup tag. Title-only exclusion incorrectly
// hides legitimate notes; the backup tag (already in the excluded map) is the
// authoritative signal.
func TestSearchNotes_LegitimateNoteWithBackupShapeTitle_IsIncluded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "n1", "title": "Normal note"},
					// Title matches backup shape but note has no backup tag — must appear.
					{"id": "n2", "title": "[raw:abc123] My Article"},
				},
				"has_more": false,
			})
		case "/tags":
			// No tags — neither note is tagged as a backup.
			encode(map[string]any{"items": []any{}, "has_more": false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "podcast:raw-backup")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Fatalf("want 2 notes (title-only filter must not hide untagged note), got %d: %+v", len(notes), notes)
	}
}

// @openspec note-queue#refused-or-broken
func TestSearchNotes_401ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"Invalid token"}`)) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "badtoken", "", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err == nil {
		t.Fatal("expected error for 401, got nil")
	}
}

// @openspec note-queue#refused-or-broken
func TestSearchNotes_500ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"internal error"}`)) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err == nil {
		t.Fatal("expected error for 500, got nil")
	}
}

// @openspec note-queue#refused-or-broken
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

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err == nil {
		t.Fatal("expected error when /tags returns 500, got nil")
	}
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

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err == nil {
		t.Fatal("expected error when /tags/{id}/notes returns 500, got nil")
	}
}

func TestSearchNotes_InvalidLimitReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "", "")
	for _, limit := range []int{0, -1, -100} {
		_, err := c.SearchNotes(context.Background(), limit)
		if err == nil {
			t.Errorf("expected error for limit=%d, got nil", limit)
		}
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
	c := joplin.NewHTTPClientWithTransport(srv.URL, "token", "podcast:queued", "", "", tracker)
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

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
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

	c := joplin.NewHTTPClient(srv.URL+"/", "token", "", "", "")
	_, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Errorf("trailing slash in baseURL caused error: %v", err)
	}
}

// @openspec note-queue#many-excluded-notes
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

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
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

// @openspec note-queue#many-excluded-notes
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "mytoken", "", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	_, err := c.GetNoteBody(context.Background(), "missing")
	if err == nil {
		t.Fatal("expected error for 404, got nil")
	}
}

func TestGetNoteBody_EmptyIDReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "", "")
	_, err := c.GetNoteBody(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty note ID, got nil")
	}
}

// @openspec note-queue#only-queued-notes
func TestListQueuedNotes_ReturnsQueuedNotes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tq", "title": "podcast:queued"}},
				"has_more": false,
			})
		case "/tags/tq/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "n1", "title": "Article One"},
					{"id": "n2", "title": "Article Two"},
				},
				"has_more": false,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "podcast:published", "")
	notes, err := c.ListQueuedNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Fatalf("want 2 queued notes, got %d", len(notes))
	}
	if notes[0].ID != "n1" || notes[1].ID != "n2" {
		t.Errorf("wrong IDs: %q %q", notes[0].ID, notes[1].ID)
	}
}

// @openspec note-queue#only-queued-notes
func TestListQueuedNotes_ExcludesUnqueuedNotes(t *testing.T) {
	// The unqueued note n3 lives in /notes but not under the queued tag.
	// ListQueuedNotes must return only n1 and n2, never n3.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/notes":
			// Should never be called by ListQueuedNotes.
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "n1", "title": "Queued One"},
					{"id": "n2", "title": "Queued Two"},
					{"id": "n3", "title": "Not Queued"},
				},
				"has_more": false,
			})
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tq", "title": "podcast:queued"}},
				"has_more": false,
			})
		case "/tags/tq/notes":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "n1"}, {"id": "n2"}},
				"has_more": false,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "podcast:published", "")
	notes, err := c.ListQueuedNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Fatalf("want 2 notes (only queued), got %d", len(notes))
	}
	for _, n := range notes {
		if n.ID == "n3" {
			t.Error("unqueued note n3 must not appear in ListQueuedNotes result")
		}
	}
}

// @openspec note-queue#no-such-tag
func TestListQueuedNotes_EmptyWhenTagMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		if r.URL.Path == "/tags" {
			encode(map[string]any{"items": []any{}, "has_more": false})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
	notes, err := c.ListQueuedNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Errorf("want 0 notes when tag does not exist, got %d", len(notes))
	}
}

func TestListQueuedNotes_EmptyWhenTagNameIsEmpty(t *testing.T) {
	var tagsFetched bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tagsFetched = true
		json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	notes, err := c.ListQueuedNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Errorf("want 0 notes, got %d", len(notes))
	}
	if tagsFetched {
		t.Error("must not call the server when tagQueued is empty")
	}
}

// @openspec note-queue#several-pages
func TestListQueuedNotes_PaginatesTagNotes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tq", "title": "podcast:queued"}},
				"has_more": false,
			})
		case "/tags/tq/notes":
			if page == "2" {
				encode(map[string]any{"items": []map[string]any{{"id": "n2"}}, "has_more": false})
			} else {
				encode(map[string]any{"items": []map[string]any{{"id": "n1"}}, "has_more": true})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
	notes, err := c.ListQueuedNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Fatalf("want 2 notes across pages, got %d", len(notes))
	}
}

// @openspec note-queue#refused-or-broken
func TestListQueuedNotes_TagsEndpointErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
	_, err := c.ListQueuedNotes(context.Background())
	if err == nil {
		t.Fatal("expected error when /tags returns 500, got nil")
	}
}

// @openspec note-queue#same-tag-twice
func TestListQueuedNotes_UnionsAllDuplicateTagIDs(t *testing.T) {
	// Joplin workspaces can have duplicate tag objects with the same title.
	// ListQueuedNotes must union notes from all matching tag IDs and dedupe by note ID.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/tags":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "tq1", "title": "podcast:queued"},
					{"id": "tq2", "title": "podcast:queued"},
				},
				"has_more": false,
			})
		case "/tags/tq1/notes":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "n1", "title": "A"}, {"id": "n2", "title": "B"}},
				"has_more": false,
			})
		case "/tags/tq2/notes":
			// n2 appears in both tag IDs — must be deduped.
			encode(map[string]any{
				"items":    []map[string]any{{"id": "n2", "title": "B"}, {"id": "n3", "title": "C"}},
				"has_more": false,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "podcast:queued", "", "")
	notes, err := c.ListQueuedNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 3 {
		t.Fatalf("want 3 unique queued notes (n1, n2, n3), got %d: %v", len(notes), notes)
	}
	seen := map[string]bool{}
	for _, n := range notes {
		if seen[n.ID] {
			t.Errorf("duplicate note ID %q in result", n.ID)
		}
		seen[n.ID] = true
	}
	for _, id := range []string{"n1", "n2", "n3"} {
		if !seen[id] {
			t.Errorf("note %q missing from result", id)
		}
	}
}

func TestGetNote_ReturnsTitleAndSourceURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/notes/abc" {
			json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
				"id": "abc", "title": "My Note", "body": "body text", "source_url": "https://example.com/article",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	note, err := c.GetNote(context.Background(), "abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if note.Title != "My Note" {
		t.Errorf("Title = %q, want My Note", note.Title)
	}
	if note.SourceURL != "https://example.com/article" {
		t.Errorf("SourceURL = %q, want https://example.com/article", note.SourceURL)
	}
}

func TestGetNote_EmptyIDReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "", "")
	_, err := c.GetNote(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty noteID, got nil")
	}
}

func TestHasTag_ReturnsTrueWhenTagPresent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"items":    []map[string]string{{"id": "t1", "title": "podcast:cleaned"}},
			"has_more": false,
		})
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	got, err := c.HasTag(context.Background(), "note1", "podcast:cleaned")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got {
		t.Error("HasTag = false, want true when tag present")
	}
}

func TestHasTag_ReturnsFalseWhenTagAbsent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"items":    []map[string]string{{"id": "t1", "title": "other-tag"}},
			"has_more": false,
		})
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	got, err := c.HasTag(context.Background(), "note1", "podcast:cleaned")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got {
		t.Error("HasTag = true, want false when tag absent")
	}
}

// TestHasTag_PaginatesNoteTags verifies that HasTag fetches all pages of
// /notes/<id>/tags and finds the tag even when it is on page 2.
func TestHasTag_PaginatesNoteTags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		page := r.URL.Query().Get("page")
		if page == "2" {
			encode(map[string]any{
				"items":    []map[string]string{{"id": "t2", "title": "podcast:cleaned"}},
				"has_more": false,
			})
		} else {
			encode(map[string]any{
				"items":    []map[string]string{{"id": "t1", "title": "other-tag"}},
				"has_more": true,
			})
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	got, err := c.HasTag(context.Background(), "note1", "podcast:cleaned")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got {
		t.Error("HasTag = false, want true when tag is on page 2 of /notes/<id>/tags")
	}
}

// TestNoteTagTitles_RequestsExplicitFields verifies that /notes/<id>/tags is
// called with fields=id,title so the response does not depend on the API's
// default field set.
func TestNoteTagTitles_RequestsExplicitFields(t *testing.T) {
	var capturedQuery url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedQuery = r.URL.Query()
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"items":    []map[string]string{{"id": "t1", "title": "my-tag"}},
			"has_more": false,
		})
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	_, err := c.HasTag(context.Background(), "note1", "my-tag")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	fields := capturedQuery.Get("fields")
	for _, want := range []string{"id", "title"} {
		if !strings.Contains(fields, want) {
			t.Errorf("/notes/<id>/tags fields param missing %q; got fields=%q", want, fields)
		}
	}
}

func TestFindRawBackupBodies_ReturnsBodyWhenFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tr", "title": "podcast:raw-backup"}},
				"has_more": false,
			})
		case "/tags/tr/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "b1", "title": "[raw:src1] Article"},
				},
				"has_more": false,
			})
		case "/notes/b1":
			encode(map[string]any{"id": "b1", "body": "raw article body"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	bodies, err := c.FindRawBackupBodies(context.Background(), "src1", "podcast:raw-backup")
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 1 {
		t.Fatalf("expected 1 body, got %d: %v", len(bodies), bodies)
	}
	if bodies[0] != "raw article body" {
		t.Errorf("expected body %q, got %q", "raw article body", bodies[0])
	}
}

func TestFindRawBackupBodies_ReturnsEmptyWhenNoteIDDiffers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tr", "title": "podcast:raw-backup"}},
				"has_more": false,
			})
		case "/tags/tr/notes":
			// Backup belongs to src2, not src1.
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "b1", "title": "[raw:src2] Article"},
				},
				"has_more": false,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	bodies, err := c.FindRawBackupBodies(context.Background(), "src1", "podcast:raw-backup")
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 0 {
		t.Errorf("expected empty when backup note ID does not match, got %v", bodies)
	}
}

func TestFindRawBackupBodies_ReturnsAllBodies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tr", "title": "podcast:raw-backup"}},
				"has_more": false,
			})
		case "/tags/tr/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "b1", "title": "[raw:src1] First Article"},
					{"id": "b2", "title": "[raw:src1] Second Article"},
				},
				"has_more": false,
			})
		case "/notes/b1":
			encode(map[string]any{"id": "b1", "body": "first raw body"})
		case "/notes/b2":
			encode(map[string]any{"id": "b2", "body": "second raw body"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	bodies, err := c.FindRawBackupBodies(context.Background(), "src1", "podcast:raw-backup")
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("expected 2 bodies, got %d: %v", len(bodies), bodies)
	}
	if bodies[0] != "first raw body" {
		t.Errorf("bodies[0] = %q, want %q", bodies[0], "first raw body")
	}
	if bodies[1] != "second raw body" {
		t.Errorf("bodies[1] = %q, want %q", bodies[1], "second raw body")
	}
}

func TestFindRawBackupBodies_SearchesAllTagIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/tags":
			// Two duplicate tag objects for podcast:raw-backup (can happen in Joplin).
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "tr1", "title": "podcast:raw-backup"},
					{"id": "tr2", "title": "podcast:raw-backup"},
				},
				"has_more": false,
			})
		case "/tags/tr1/notes":
			// No matching backup under first tag ID.
			encode(map[string]any{"items": []any{}, "has_more": false})
		case "/tags/tr2/notes":
			// Backup is here, under the second tag ID.
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "b1", "title": "[raw:src1] Article"},
				},
				"has_more": false,
			})
		case "/notes/b1":
			encode(map[string]any{"id": "b1", "body": "raw body"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	bodies, err := c.FindRawBackupBodies(context.Background(), "src1", "podcast:raw-backup")
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) == 0 {
		t.Error("expected bodies from second duplicate tag ID; got empty")
	}
}

func TestFindRawBackupBodies_ReturnsEmptyWhenTagMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tags" {
			json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	bodies, err := c.FindRawBackupBodies(context.Background(), "src1", "podcast:raw-backup")
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 0 {
		t.Errorf("expected empty when backupTag not found in Joplin, got %v", bodies)
	}
}

// TestFindRawBackupBodies_ReturnsAllMatchingBodies verifies that when multiple
// backup notes exist for the same source note ID, all their bodies are returned
// so callers can pick the one that matches the current pre-clean body.
func TestFindRawBackupBodies_ReturnsAllMatchingBodies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tr", "title": "podcast:raw-backup"}},
				"has_more": false,
			})
		case "/tags/tr/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "b1", "title": "[raw:src1] First backup"},
					{"id": "b2", "title": "[raw:src1] Second backup"},
				},
				"has_more": false,
			})
		case "/notes/b1":
			encode(map[string]any{"id": "b1", "body": "old raw body"})
		case "/notes/b2":
			encode(map[string]any{"id": "b2", "body": "current raw body"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	bodies, err := c.FindRawBackupBodies(context.Background(), "src1", "podcast:raw-backup")
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("expected 2 bodies, got %d: %v", len(bodies), bodies)
	}
	if bodies[0] != "old raw body" {
		t.Errorf("bodies[0] = %q, want %q", bodies[0], "old raw body")
	}
	if bodies[1] != "current raw body" {
		t.Errorf("bodies[1] = %q, want %q", bodies[1], "current raw body")
	}
}

// @openspec note-queue#raw-backup
//
// TestNewHTTPClient_RawBackupTagExcludedViaConstructor verifies that the
// raw-backup tag passed to the constructor is used by SearchNotes to exclude
// backup notes, without requiring a separate SetRawBackupTag call.
func TestNewHTTPClient_RawBackupTagExcludedViaConstructor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch r.URL.Path {
		case "/notes":
			encode(map[string]any{
				"items": []map[string]any{
					{"id": "n1", "title": "Normal note"},
					{"id": "rb1", "title": "Backup note"},
				},
				"has_more": false,
			})
		case "/tags":
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tr", "title": "podcast:raw-backup"}},
				"has_more": false,
			})
		case "/tags/tr/notes":
			encode(map[string]any{"items": []map[string]any{{"id": "rb1"}}, "has_more": false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "podcast:raw-backup")
	notes, err := c.SearchNotes(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 {
		t.Fatalf("want 1 note (backup excluded via constructor tag), got %d: %+v", len(notes), notes)
	}
	if notes[0].ID != "n1" {
		t.Errorf("wrong note returned: got %q, want %q", notes[0].ID, "n1")
	}
}
