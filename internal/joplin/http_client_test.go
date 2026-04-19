package joplin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/user/podcast-creator/internal/joplin"
)

func TestSearchNotes_ReturnsNotes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/notes" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"items": []map[string]any{
				{"id": "abc", "title": "Article One", "user_created_time": 1700000000000},
			},
			"has_more": false,
		})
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

func containsParam(query, param string) bool {
	return len(query) >= len(param) && (query == param ||
		len(query) > len(param) && (query[:len(param)+1] == param+"&" ||
			query[len(query)-len(param)-1:] == "&"+param ||
			containsSubstring(query, "&"+param+"&") ||
			containsSubstring(query, "&"+param)))
}

func containsSubstring(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
