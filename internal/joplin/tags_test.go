package joplin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/user/podcast-creator/internal/joplin"
)

// @openspec note-queue#new-tag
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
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

// @openspec note-queue#existing-tag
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "mytoken", "", "", "")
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	if err := c.AddTag(context.Background(), "note1", "newtag"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(gotLinkPath, "tag/with/slashes") {
		t.Errorf("tag ID not path-escaped in link request: %q", gotLinkPath)
	}
}

func TestAddTag_EmptyNoteIDReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "", "")
	if err := c.AddTag(context.Background(), "", "podcast:queued"); err == nil {
		t.Fatal("expected error for empty noteID, got nil")
	}
}

func TestAddTag_EmptyTagNameReturnsError(t *testing.T) {
	c := joplin.NewHTTPClient("http://localhost", "token", "", "", "")
	if err := c.AddTag(context.Background(), "note1", ""); err == nil {
		t.Fatal("expected error for empty tagName, got nil")
	}
}

// @openspec note-queue#tag-not-given
func TestAddTag_GetTagsErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err == nil {
		t.Fatal("expected error when GET /tags fails, got nil")
	}
}

// @openspec note-queue#tag-not-given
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err == nil {
		t.Fatal("expected error when POST /tags fails, got nil")
	}
}

// @openspec note-queue#tag-not-given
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err == nil {
		t.Fatal("expected error when POST /tags/{id}/notes fails, got nil")
	}
}

// @openspec note-queue#existing-tag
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

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	if err := c.AddTag(context.Background(), "note1", "podcast:queued"); err != nil {
		t.Fatal(err)
	}
	if !noteLinked {
		t.Error("note was not linked to the tag found on page 2")
	}
}
