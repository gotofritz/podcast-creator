// Package joplin provides a client for the Joplin local Data API.
// Joplin must be running with the Web Clipper service enabled (Tools → Options → Web Clipper).
package joplin

import "context"

// Note represents a Joplin note with the fields we care about.
type Note struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"user_created_time"` // Unix ms
	SourceURL string `json:"source_url"`
}

// Client is the interface for interacting with the Joplin API.
// A real implementation and a mock both satisfy this interface.
type Client interface {
	// ListQueuedNotes returns all notes carrying the queued tag, used by
	// the generate command to find work that has been explicitly selected.
	ListQueuedNotes(ctx context.Context) ([]Note, error)

	// SearchNotes returns notes ordered by creation date descending,
	// excluding notes already tagged with the queued or published tags.
	// Used by the select command to browse candidates for queueing.
	SearchNotes(ctx context.Context, limit int) ([]Note, error)

	// GetNoteBody returns the markdown body of a single note.
	GetNoteBody(ctx context.Context, noteID string) (string, error)

	// AddTag adds a tag to a note by tag name, creating the tag if needed.
	AddTag(ctx context.Context, noteID string, tagName string) error

	// HasTag reports whether noteID currently carries tagName.
	HasTag(ctx context.Context, noteID, tagName string) (bool, error)
}
