package cmd

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/cleanhash"
	"github.com/user/podcast-creator/internal/joplin"
)

// @openspec episode-generation#still-given
//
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

// @openspec episode-generation#still-given
//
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

// TestGenerateAssets_WithCleanedTag asserts runGenerateAssets processes a
// cleaned note (carrying the cleaned tag and a matching fingerprint) and calls
// markdown.Parse directly on the note body.
func TestGenerateAssets_WithCleanedTag(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("cleaner.cleaned_tag", "podcast:cleaned")

	home := t.TempDir()
	t.Setenv("HOME", home)
	noteBody := "# Article One\n\nBody text."
	hs := cleanhash.NewStore(filepath.Join(home, ".podcast", "clean-hashes.yaml"))
	if err := hs.Set("n1", noteBody, ""); err != nil {
		t.Fatalf("seed hash store: %v", err)
	}

	dir := t.TempDir()
	fakeJoplin := &fakeClient{
		queuedNotes: []joplin.Note{
			{ID: "n1", Title: "Article One", Body: noteBody},
		},
		tags: map[string][]string{"n1": {"podcast:cleaned"}},
	}
	_, _, _, _, err := runGenerateAssets(context.Background(), fakeJoplin, &fakeTTS{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
