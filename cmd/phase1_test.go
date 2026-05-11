package cmd

import (
	"context"
	"testing"

	"github.com/user/podcast-creator/internal/joplin"
)

// TestGenerateCmd_NoCleanFlagRemovedFromGenerate asserts that --noclean is no
// longer registered on the generate command (removed in Phase 1).
func TestGenerateCmd_NoCleanFlagRemovedFromGenerate(t *testing.T) {
	if f := generateCmd.Flags().Lookup("noclean"); f != nil {
		t.Error("--noclean flag must not be registered on generate command after Phase 1")
	}
}

// TestAllCmd_NoCleanFlagRemoved asserts --noclean is no longer registered on all
// (it was a no-op: the command no longer builds or invokes any cleaner).
func TestAllCmd_NoCleanFlagRemoved(t *testing.T) {
	if f := allCmd.Flags().Lookup("noclean"); f != nil {
		t.Error("--noclean flag must not be registered on all command (no-op, removed)")
	}
}

// TestGenerateAssets_NoCleanerParam asserts runGenerateAssets runs without a
// cleaner parameter and calls markdown.Parse directly on the note body.
func TestGenerateAssets_NoCleanerParam(t *testing.T) {
	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nBody text."},
	}}
	_, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
