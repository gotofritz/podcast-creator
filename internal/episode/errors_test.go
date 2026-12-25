package episode_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/user/podcast-creator/internal/episode"
)

func TestWriteTo_MissingDir_ReturnsError(t *testing.T) {
	m := &episode.Meta{Slug: "ep"}
	if err := m.WriteTo(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("expected an error, got nil")
	}
}

// TestWriteTo_RenameFails_LeavesNoTempFile makes the final rename fail by
// putting a directory where the meta file goes.
func TestWriteTo_RenameFails_LeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "ep.meta.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	m := &episode.Meta{Slug: "ep"}
	if err := m.WriteTo(dir); err == nil {
		t.Fatal("expected an error, got nil")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("temp file left behind: %v", entries)
	}
}

func TestReadMeta_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	invalid := filepath.Join(dir, "invalid.meta.yaml")
	if err := os.WriteFile(invalid, []byte("title: [unclosed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{invalid, filepath.Join(dir, "missing.meta.yaml")} {
		if _, err := episode.ReadMeta(path); err == nil {
			t.Errorf("%s: expected an error, got nil", filepath.Base(path))
		}
	}
}
