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

// fakeJoplinHandler builds a simple HTTP handler that records PUT bodies and
// responds to the calls needed by UpdateNoteBody and CreateBackupNote.
//
// Endpoints served:
//   GET  /notes/<id>          → return stubNote for that ID
//   PUT  /notes/<id>          → record the body JSON, return 200
//   GET  /tags                → return empty list
//   POST /tags                → create a tag, return id="new-tag"
//   GET  /notes/<id>/tags     → return []
//   POST /tags/<id>/notes     → link note to tag

type fakeNote struct {
	id       string
	title    string
	body     string
	tags     []string
	parentID string
}

type backupTestServer struct {
	notes      map[string]*fakeNote
	puts       map[string]string // noteID → last PUT body
	created    []*fakeNote       // notes created via POST /notes
	linkedTags []string          // tag IDs linked to notes
	srv        *httptest.Server
}

func newBackupTestServer(t *testing.T, notes ...*fakeNote) *backupTestServer {
	t.Helper()
	bts := &backupTestServer{
		notes: make(map[string]*fakeNote),
		puts:  make(map[string]string),
	}
	for _, n := range notes {
		bts.notes[n.id] = n
	}

	mux := http.NewServeMux()

	// GET /notes/<id> or GET /notes/<id>/tags
	mux.HandleFunc("/notes/", func(w http.ResponseWriter, r *http.Request) {
		// /notes/<id>/tags
		if r.Method == http.MethodGet {
			path := r.URL.Path
			if len(path) > len("/notes/") {
				rest := path[len("/notes/"):]
				// Check if ends with /tags
				if len(rest) > 5 && rest[len(rest)-5:] == "/tags" {
					noteID := rest[:len(rest)-5]
					n := bts.notes[noteID]
					if n == nil {
						http.NotFound(w, r)
						return
					}
					type tagItem struct {
						ID    string `json:"id"`
						Title string `json:"title"`
					}
					items := make([]tagItem, 0, len(n.tags))
					for _, tag := range n.tags {
						items = append(items, tagItem{ID: tag + "-id", Title: tag})
					}
					json.NewEncoder(w).Encode(map[string]any{"items": items, "has_more": false}) //nolint:errcheck
					return
				}
				// Regular note fetch
				noteID := rest
				n := bts.notes[noteID]
				if n == nil {
					http.NotFound(w, r)
					return
				}
				json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
					"id": n.id, "title": n.title, "body": n.body,
					"parent_id": n.parentID,
				})
				return
			}
		}
		// PUT /notes/<id>
		if r.Method == http.MethodPut {
			path := r.URL.Path
			noteID := path[len("/notes/"):]
			var payload map[string]string
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if body, ok := payload["body"]; ok {
				bts.puts[noteID] = body
				if n := bts.notes[noteID]; n != nil {
					n.body = body
				}
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	})

	// POST /notes — create note (exact path, no trailing slash)
	mux.HandleFunc("/notes", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var payload map[string]string
		_ = json.NewDecoder(r.Body).Decode(&payload)
		id := "backup-note-id"
		n := &fakeNote{id: id, title: payload["title"], body: payload["body"], parentID: payload["parent_id"]}
		bts.notes[id] = n
		bts.created = append(bts.created, n)
		json.NewEncoder(w).Encode(map[string]any{"id": id}) //nolint:errcheck
	})

	// GET /tags — return existing tags
	mux.HandleFunc("/tags", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
			return
		}
		// POST /tags — create tag
		if r.Method == http.MethodPost {
			var payload map[string]string
			_ = json.NewDecoder(r.Body).Decode(&payload)
			json.NewEncoder(w).Encode(map[string]any{"id": payload["title"] + "-id"}) //nolint:errcheck
			return
		}
	})

	// POST /tags/<id>/notes
	mux.HandleFunc("/tags/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			path := r.URL.Path
			tagID := path[len("/tags/"):]
			if len(tagID) > len("/notes") && tagID[len(tagID)-len("/notes"):] == "/notes" {
				bts.linkedTags = append(bts.linkedTags, tagID[:len(tagID)-len("/notes")])
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	})

	bts.srv = httptest.NewServer(mux)
	t.Cleanup(bts.srv.Close)
	return bts
}

func newTestClient(bts *backupTestServer) joplin.Client {
	return joplin.NewHTTPClient(bts.srv.URL, "test-token", "podcast:queued", "podcast:published", "")
}

// @openspec article-cleaning#cleaned
//
// TestUpdateNoteBody_WritesBodyToJoplin verifies the PUT request is sent.
func TestUpdateNoteBody_WritesBodyToJoplin(t *testing.T) {
	bts := newBackupTestServer(t, &fakeNote{id: "note1", title: "My Note", body: "old body"})
	c := newTestClient(bts)

	updater, ok := c.(interface {
		UpdateNoteBody(ctx context.Context, noteID, body string) error
	})
	if !ok {
		t.Skip("UpdateNoteBody not yet implemented")
	}

	if err := updater.UpdateNoteBody(context.Background(), "note1", "new body"); err != nil {
		t.Fatalf("UpdateNoteBody returned error: %v", err)
	}
	if got := bts.puts["note1"]; got != "new body" {
		t.Errorf("PUT body = %q, want %q", got, "new body")
	}
}

// @openspec raw-backups#text-and-address
//
// TestCreateBackupNote_CreatesNoteWithRawBody verifies backup note creation.
func TestCreateBackupNote_CreatesNoteWithRawBody(t *testing.T) {
	bts := newBackupTestServer(t, &fakeNote{
		id: "src1", title: "Source Note", body: "source body",
		tags: []string{"podcast:queued", "my-tag"}, parentID: "nb1",
	})
	c := newTestClient(bts)

	creator, ok := c.(interface {
		CreateBackupNote(ctx context.Context, sourceID, body string, opts joplin.BackupOpts) (string, error)
	})
	if !ok {
		t.Skip("CreateBackupNote not yet implemented")
	}

	newID, err := creator.CreateBackupNote(context.Background(), "src1", "raw body content", joplin.BackupOpts{
		TitlePrefix: "[raw] ",
		StripTags:   []string{"podcast:queued", "podcast:cleaned", "podcast:published"},
		AddTags:     []string{"podcast:raw-backup"},
	})
	if err != nil {
		t.Fatalf("CreateBackupNote returned error: %v", err)
	}
	if newID == "" {
		t.Fatal("CreateBackupNote returned empty ID")
	}

	// Verify the backup note has the supplied raw body.
	backup := bts.notes[newID]
	if backup == nil {
		t.Fatalf("backup note %q not found in server state", newID)
	}
	if backup.body != "raw body content" {
		t.Errorf("backup body = %q, want %q", backup.body, "raw body content")
	}
	if backup.title != "[raw] Source Note" {
		t.Errorf("backup title = %q, want %q", backup.title, "[raw] Source Note")
	}
}

// @openspec raw-backups#tags
//
// TestCreateBackupNote_StripsWorkflowTagsAddsBackupTag verifies tag scrubbing.
func TestCreateBackupNote_StripsWorkflowTagsAddsBackupTag(t *testing.T) {
	bts := newBackupTestServer(t, &fakeNote{
		id: "src1", title: "Source", body: "body",
		tags:     []string{"podcast:queued", "podcast:cleaned", "my-user-tag"},
		parentID: "nb1",
	})
	c := newTestClient(bts)

	creator, ok := c.(interface {
		CreateBackupNote(ctx context.Context, sourceID, body string, opts joplin.BackupOpts) (string, error)
	})
	if !ok {
		t.Skip("CreateBackupNote not yet implemented")
	}

	_, err := creator.CreateBackupNote(context.Background(), "src1", "raw", joplin.BackupOpts{
		TitlePrefix: "[raw] ",
		StripTags:   []string{"podcast:queued", "podcast:cleaned", "podcast:published"},
		AddTags:     []string{"podcast:raw-backup"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// podcast:raw-backup tag should be linked.
	found := false
	for _, tag := range bts.linkedTags {
		if tag == "podcast:raw-backup-id" {
			found = true
		}
	}
	if !found {
		t.Errorf("podcast:raw-backup tag not linked; linkedTags=%v", bts.linkedTags)
	}
}

// @openspec raw-backups#text-and-address
//
// TestCreateBackupNote_SuppliedBodyWinsOverSourceBody verifies the caller's body
// is always used, never the source note's live body.
func TestCreateBackupNote_SuppliedBodyWinsOverSourceBody(t *testing.T) {
	bts := newBackupTestServer(t, &fakeNote{
		id: "src1", title: "Source", body: "LIVE BODY (must not appear in backup)",
		parentID: "nb1",
	})
	c := newTestClient(bts)

	creator, ok := c.(interface {
		CreateBackupNote(ctx context.Context, sourceID, body string, opts joplin.BackupOpts) (string, error)
	})
	if !ok {
		t.Skip("CreateBackupNote not yet implemented")
	}

	newID, err := creator.CreateBackupNote(context.Background(), "src1", "RAW BODY", joplin.BackupOpts{
		TitlePrefix: "[raw] ",
		StripTags:   []string{"podcast:queued"},
		AddTags:     []string{"podcast:raw-backup"},
	})
	if err != nil {
		t.Fatal(err)
	}
	backup := bts.notes[newID]
	if backup == nil {
		t.Fatal("backup note not found")
	}
	if backup.body == "LIVE BODY (must not appear in backup)" {
		t.Error("CreateBackupNote must use supplied body, not source note's live body")
	}
	if backup.body != "RAW BODY" {
		t.Errorf("backup body = %q, want RAW BODY", backup.body)
	}
}

// @openspec raw-backups#tags
//
// TestCreateBackupNote_PreservesNonStrippedTags verifies user tags not in StripTags
// are copied to the backup note.
func TestCreateBackupNote_PreservesNonStrippedTags(t *testing.T) {
	bts := newBackupTestServer(t, &fakeNote{
		id: "src1", title: "Source", body: "body",
		tags:     []string{"podcast:queued", "my-user-tag", "another-tag"},
		parentID: "nb1",
	})
	c := newTestClient(bts)

	creator, ok := c.(interface {
		CreateBackupNote(ctx context.Context, sourceID, body string, opts joplin.BackupOpts) (string, error)
	})
	if !ok {
		t.Skip("CreateBackupNote not yet implemented")
	}

	_, err := creator.CreateBackupNote(context.Background(), "src1", "raw", joplin.BackupOpts{
		TitlePrefix: "[raw] ",
		StripTags:   []string{"podcast:queued", "podcast:cleaned", "podcast:published"},
		AddTags:     []string{"podcast:raw-backup"},
	})
	if err != nil {
		t.Fatal(err)
	}

	linked := make(map[string]bool, len(bts.linkedTags))
	for _, id := range bts.linkedTags {
		linked[id] = true
	}

	if !linked["my-user-tag-id"] {
		t.Errorf("my-user-tag must be preserved; linkedTags=%v", bts.linkedTags)
	}
	if !linked["another-tag-id"] {
		t.Errorf("another-tag must be preserved; linkedTags=%v", bts.linkedTags)
	}
	if !linked["podcast:raw-backup-id"] {
		t.Errorf("podcast:raw-backup must be added; linkedTags=%v", bts.linkedTags)
	}
}

// TestCreateBackupNote_DoesNotAddStrippedTags verifies StripTags are never applied
// to the backup note.
func TestCreateBackupNote_DoesNotAddStrippedTags(t *testing.T) {
	bts := newBackupTestServer(t, &fakeNote{
		id: "src1", title: "Source", body: "body",
		tags:     []string{"podcast:queued", "podcast:cleaned"},
		parentID: "nb1",
	})
	c := newTestClient(bts)

	creator, ok := c.(interface {
		CreateBackupNote(ctx context.Context, sourceID, body string, opts joplin.BackupOpts) (string, error)
	})
	if !ok {
		t.Skip("CreateBackupNote not yet implemented")
	}

	_, err := creator.CreateBackupNote(context.Background(), "src1", "raw", joplin.BackupOpts{
		TitlePrefix: "[raw] ",
		StripTags:   []string{"podcast:queued", "podcast:cleaned", "podcast:published"},
		AddTags:     []string{"podcast:raw-backup"},
	})
	if err != nil {
		t.Fatal(err)
	}

	linked := make(map[string]bool, len(bts.linkedTags))
	for _, id := range bts.linkedTags {
		linked[id] = true
	}

	if linked["podcast:queued-id"] {
		t.Errorf("podcast:queued must not be on backup; linkedTags=%v", bts.linkedTags)
	}
	if linked["podcast:cleaned-id"] {
		t.Errorf("podcast:cleaned must not be on backup; linkedTags=%v", bts.linkedTags)
	}
}

// TestUpdateNoteBody_PathEscapesNoteID verifies traversal IDs are path-escaped.
func TestUpdateNoteBody_PathEscapesNoteID(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	_ = c.UpdateNoteBody(context.Background(), "../../evil", "body")
	if strings.Contains(gotPath, "../") {
		t.Errorf("noteID not path-escaped; raw path = %q", gotPath)
	}
}

// TestCreateBackupNote_PaginatesSourceTags verifies that CreateBackupNote fetches
// all pages of /notes/<sourceID>/tags so tags beyond page 1 are not silently lost.
func TestCreateBackupNote_PaginatesSourceTags(t *testing.T) {
	// Use a raw httptest server so we can return paginated tags for the source note.
	var linkedTags []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/notes/src1":
			encode(map[string]any{"id": "src1", "title": "Source", "parent_id": "nb1"})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tags"):
			// Page 1 has tag-a; page 2 has tag-b (the one that would be lost without pagination).
			page := r.URL.Query().Get("page")
			if page == "2" {
				encode(map[string]any{
					"items":    []map[string]any{{"id": "tag-b-id", "title": "tag-b"}},
					"has_more": false,
				})
			} else {
				encode(map[string]any{
					"items":    []map[string]any{{"id": "tag-a-id", "title": "tag-a"}},
					"has_more": true,
				})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/notes":
			encode(map[string]any{"id": "backup-1"})
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/tags":
			var p map[string]string
			_ = json.NewDecoder(r.Body).Decode(&p)
			encode(map[string]any{"id": p["title"] + "-id"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/notes"):
			tagID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/tags/"), "/notes")
			linkedTags = append(linkedTags, tagID)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "test-token", "", "", "")
	_, err := c.CreateBackupNote(context.Background(), "src1", "raw body", joplin.BackupOpts{
		TitlePrefix: "[raw] ",
		StripTags:   []string{"podcast:queued"},
		AddTags:     []string{"podcast:raw-backup"},
	})
	if err != nil {
		t.Fatalf("CreateBackupNote returned error: %v", err)
	}

	linked := make(map[string]bool, len(linkedTags))
	for _, id := range linkedTags {
		linked[id] = true
	}
	if !linked["tag-a-id"] {
		t.Errorf("tag-a (page 1) not linked; linkedTags=%v", linkedTags)
	}
	if !linked["tag-b-id"] {
		t.Errorf("tag-b (page 2) not linked — pagination is broken; linkedTags=%v", linkedTags)
	}
}

// @openspec raw-backups#text-and-address
//
// TestCreateBackupNote_PreservesSourceURL verifies source_url from the source
// note is included in the POST /notes create payload so the backup retains
// full provenance.
func TestCreateBackupNote_PreservesSourceURL(t *testing.T) {
	var createdPayload map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/notes/src1":
			encode(map[string]any{
				"id": "src1", "title": "Source", "parent_id": "nb1",
				"source_url": "https://example.com/article",
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tags"):
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/notes":
			_ = json.NewDecoder(r.Body).Decode(&createdPayload)
			encode(map[string]any{"id": "backup-1"})
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "test-token", "", "", "")
	_, err := c.CreateBackupNote(context.Background(), "src1", "raw body", joplin.BackupOpts{
		TitlePrefix: "[raw] ",
	})
	if err != nil {
		t.Fatalf("CreateBackupNote returned error: %v", err)
	}
	if got := createdPayload["source_url"]; got != "https://example.com/article" {
		t.Errorf("backup note source_url = %q, want %q", got, "https://example.com/article")
	}
}

// TestCreateBackupNote_FetchesExplicitFields verifies the source-note GET
// request includes fields=id,title,parent_id,source_url so the response is
// not dependent on the API's default field set.
func TestCreateBackupNote_FetchesExplicitFields(t *testing.T) {
	var sourceNoteQuery url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/notes/src1":
			sourceNoteQuery = r.URL.Query()
			encode(map[string]any{"id": "src1", "title": "T", "parent_id": "nb1", "source_url": ""})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tags"):
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/notes":
			encode(map[string]any{"id": "backup-1"})
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "test-token", "", "", "")
	_, err := c.CreateBackupNote(context.Background(), "src1", "raw", joplin.BackupOpts{TitlePrefix: "[raw] "})
	if err != nil {
		t.Fatalf("CreateBackupNote returned error: %v", err)
	}

	fields := sourceNoteQuery.Get("fields")
	for _, want := range []string{"id", "title", "parent_id", "source_url"} {
		if !strings.Contains(fields, want) {
			t.Errorf("fields param %q missing %q; got fields=%q", fields, want, fields)
		}
	}
}

// path-escaped in both the note fetch and the tags fetch.
func TestCreateBackupNote_PathEscapesSourceID(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		switch r.Method {
		case http.MethodGet:
			if strings.HasSuffix(r.URL.Path, "/tags") {
				json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
			} else {
				json.NewEncoder(w).Encode(map[string]any{"id": "x", "title": "T", "parent_id": "p"}) //nolint:errcheck
			}
		case http.MethodPost:
			json.NewEncoder(w).Encode(map[string]any{"id": "backup-1"}) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "token", "", "", "")
	_, _ = c.CreateBackupNote(context.Background(), "../../evil", "body", joplin.BackupOpts{})
	for _, p := range paths {
		if strings.Contains(p, "../") {
			t.Errorf("sourceID not path-escaped; path = %q", p)
		}
	}
}

// TestCreateBackupNote_TagFetchFailure_DoesNotCreateNote verifies that when
// /notes/<sourceID>/tags returns an error, POST /notes is never called and
// no orphan backup note is left behind.
func TestCreateBackupNote_TagFetchFailure_DoesNotCreateNote(t *testing.T) {
	var postNotesCalled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/notes/src1":
			encode(map[string]any{"id": "src1", "title": "T", "parent_id": "nb1", "source_url": ""})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tags"):
			http.Error(w, "internal server error", http.StatusInternalServerError)
		case r.Method == http.MethodPost && r.URL.Path == "/notes":
			postNotesCalled = true
			encode(map[string]any{"id": "backup-1"})
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "test-token", "", "", "")
	id, err := c.CreateBackupNote(context.Background(), "src1", "raw", joplin.BackupOpts{})
	if err == nil {
		t.Fatal("expected error when tag fetch fails")
	}
	if postNotesCalled {
		t.Error("POST /notes must not be called when tag fetch fails")
	}
	if id != "" {
		t.Errorf("returned ID must be empty when tag fetch fails, got %q", id)
	}
}

// @openspec raw-backups#tagging-fails
//
// TestCreateBackupNote_AddTagFailure_DeletesBackupNote verifies that when
// AddTag fails after the backup note is created, the backup note is deleted
// so that retrying clean --backup does not create duplicate notes.
func TestCreateBackupNote_AddTagFailure_DeletesBackupNote(t *testing.T) {
	var deletedIDs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/notes/src1":
			encode(map[string]any{"id": "src1", "title": "T", "parent_id": "nb1", "source_url": ""})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tags") && strings.HasPrefix(r.URL.Path, "/notes/"):
			// source note has one tag
			encode(map[string]any{
				"items":    []map[string]any{{"id": "tag-a-id", "title": "keep-tag"}},
				"has_more": false,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/notes":
			encode(map[string]any{"id": "backup-1"})
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/tags":
			var p map[string]string
			_ = json.NewDecoder(r.Body).Decode(&p)
			encode(map[string]any{"id": p["title"] + "-id"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/notes"):
			// Fail when linking tag to backup note.
			http.Error(w, "link failed", http.StatusInternalServerError)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/notes/"):
			deletedIDs = append(deletedIDs, strings.TrimPrefix(r.URL.Path, "/notes/"))
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "test-token", "", "", "")
	id, err := c.CreateBackupNote(context.Background(), "src1", "raw", joplin.BackupOpts{
		AddTags: []string{"my-tag"},
	})
	if err == nil {
		t.Fatal("expected error when AddTag fails")
	}
	if id != "" {
		t.Errorf("returned ID must be empty when backup is cleaned up, got %q", id)
	}
	found := false
	for _, d := range deletedIDs {
		if d == "backup-1" {
			found = true
		}
	}
	if !found {
		t.Errorf("backup note must be deleted on AddTag failure; deleted=%v", deletedIDs)
	}
}

// @openspec raw-backups#deleting-fails-too
//
// TestCreateBackupNote_AddTagFailure_DeleteFails_ReturnsBothErrors verifies
// that when AddTag fails and the subsequent DeleteNote also fails, the returned
// error contains both failures so callers can distinguish a clean rollback from
// a leaked backup note.
func TestCreateBackupNote_AddTagFailure_DeleteFails_ReturnsBothErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := func(v any) { json.NewEncoder(w).Encode(v) } //nolint:errcheck
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/notes/src1":
			encode(map[string]any{"id": "src1", "title": "T", "parent_id": "nb1", "source_url": ""})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tags") && strings.HasPrefix(r.URL.Path, "/notes/"):
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/notes":
			encode(map[string]any{"id": "backup-1"})
		case r.Method == http.MethodGet && r.URL.Path == "/tags":
			encode(map[string]any{"items": []any{}, "has_more": false})
		case r.Method == http.MethodPost && r.URL.Path == "/tags":
			var p map[string]string
			_ = json.NewDecoder(r.Body).Decode(&p)
			encode(map[string]any{"id": p["title"] + "-id"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/notes"):
			// Fail when linking tag to backup note.
			http.Error(w, "link failed", http.StatusInternalServerError)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/notes/"):
			// Delete also fails.
			http.Error(w, "delete failed", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := joplin.NewHTTPClient(srv.URL, "test-token", "", "", "")
	_, err := c.CreateBackupNote(context.Background(), "src1", "raw", joplin.BackupOpts{
		AddTags: []string{"my-tag"},
	})
	if err == nil {
		t.Fatal("expected error when both AddTag and DeleteNote fail")
	}
	msg := err.Error()
	if !strings.Contains(msg, "link failed") {
		t.Errorf("error must mention AddTag failure; got: %q", msg)
	}
	if !strings.Contains(msg, "delete failed") {
		t.Errorf("error must mention DeleteNote failure; got: %q", msg)
	}
}

// TestCreateBackupNote_DeduplicatesDuplicateSourceTagTitles verifies that when
// noteTagTitles returns duplicate titles (e.g. two tag objects with the same
// name in the workspace), AddTag is called only once per unique title.
func TestCreateBackupNote_DeduplicatesDuplicateSourceTagTitles(t *testing.T) {
	// Source note has "podcast:article" listed twice (duplicate tag objects).
	src := &fakeNote{
		id:    "src1",
		title: "My Article",
		tags:  []string{"podcast:article", "podcast:article"},
	}
	bts := newBackupTestServer(t, src)
	c := newTestClient(bts)

	creator, ok := c.(interface {
		CreateBackupNote(ctx context.Context, sourceID, body string, opts joplin.BackupOpts) (string, error)
	})
	if !ok {
		t.Skip("CreateBackupNote not yet implemented")
	}

	_, err := creator.CreateBackupNote(context.Background(), "src1", "body", joplin.BackupOpts{
		AddTags: []string{"podcast:raw-backup"},
	})
	if err != nil {
		t.Fatalf("CreateBackupNote returned error: %v", err)
	}

	// "podcast:article" appears twice in source tags — must only be linked once.
	count := 0
	for _, id := range bts.linkedTags {
		if id == "podcast:article-id" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("podcast:article must be linked exactly once; linked %d times (linkedTags=%v)", count, bts.linkedTags)
	}
}

// TestCreateBackupNote_DeduplicatesAddTagsAgainstSourceTags verifies that when
// opts.AddTags contains a title already in the source tags, AddTag is called
// only once — not once for the source copy and once for the explicit add.
func TestCreateBackupNote_DeduplicatesAddTagsAgainstSourceTags(t *testing.T) {
	// Source note already carries "podcast:raw-backup".
	src := &fakeNote{
		id:    "src1",
		title: "My Article",
		tags:  []string{"podcast:article", "podcast:raw-backup"},
	}
	bts := newBackupTestServer(t, src)
	c := newTestClient(bts)

	creator, ok := c.(interface {
		CreateBackupNote(ctx context.Context, sourceID, body string, opts joplin.BackupOpts) (string, error)
	})
	if !ok {
		t.Skip("CreateBackupNote not yet implemented")
	}

	_, err := creator.CreateBackupNote(context.Background(), "src1", "body", joplin.BackupOpts{
		AddTags: []string{"podcast:raw-backup"}, // already in source tags
	})
	if err != nil {
		t.Fatalf("CreateBackupNote returned error: %v", err)
	}

	count := 0
	for _, id := range bts.linkedTags {
		if id == "podcast:raw-backup-id" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("podcast:raw-backup must be linked exactly once; linked %d times (linkedTags=%v)", count, bts.linkedTags)
	}
}
