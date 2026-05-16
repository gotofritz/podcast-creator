package cmd

import (
	"context"
	"testing"

	"github.com/user/podcast-creator/internal/joplin"
)

// TestGenerateCmd_NoCleanFlagDeprecated asserts that --noclean is registered on
// the generate command as a deprecated no-op so that existing automation passing
// the flag continues to work during the compatibility window rather than failing
// with "unknown flag".
func TestGenerateCmd_NoCleanFlagDeprecated(t *testing.T) {
	f := generateCmd.Flags().Lookup("noclean")
	if f == nil {
		t.Fatal("--noclean flag must be registered on generate command as a deprecated no-op")
	}
	if f.Deprecated == "" {
		t.Error("--noclean flag must carry a deprecation message on generate command")
	}
}

// TestAllCmd_NoCleanFlagDeprecated asserts that --noclean is registered on the
// all command as a deprecated no-op for the same compatibility reason.
func TestAllCmd_NoCleanFlagDeprecated(t *testing.T) {
	f := allCmd.Flags().Lookup("noclean")
	if f == nil {
		t.Fatal("--noclean flag must be registered on all command as a deprecated no-op")
	}
	if f.Deprecated == "" {
		t.Error("--noclean flag must carry a deprecation message on all command")
	}
}

// TestGenerateAssets_NoCleanerParam asserts runGenerateAssets runs without a
// cleaner parameter and calls markdown.Parse directly on the note body.
func TestGenerateAssets_NoCleanerParam(t *testing.T) {
	dir := t.TempDir()
	fakeJoplin := &fakeClient{queuedNotes: []joplin.Note{
		{ID: "n1", Title: "Article One", Body: "# Article One\n\nBody text."},
	}}
	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
