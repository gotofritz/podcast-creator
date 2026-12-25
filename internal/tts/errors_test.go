package tts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	osexec "os/exec"
	"path/filepath"
	"testing"
)

func TestPocketProvider_InvalidBaseURL(t *testing.T) {
	p := &PocketProvider{BaseURL: "://no-scheme"}
	if _, err := p.Synthesise(context.Background(), "hi", filepath.Join(t.TempDir(), "out.mp3")); err == nil {
		t.Error("expected an error, got nil")
	}
}

// TestPocketProvider_RenameFails_LeavesNoTempFile makes the final rename fail
// by putting a directory at outPath.
func TestPocketProvider_RenameFails_LeavesNoTempFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("fake audio"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")
	if err := os.Mkdir(outPath, 0o700); err != nil {
		t.Fatal(err)
	}
	p := &PocketProvider{
		BaseURL: srv.URL,
		execCmd: func(ctx context.Context, _ string, _ ...string) *osexec.Cmd {
			return osexec.CommandContext(ctx, "cat")
		},
	}
	if _, err := p.Synthesise(context.Background(), "hi", outPath); err == nil {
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
