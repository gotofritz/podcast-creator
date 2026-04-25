package git

import (
	"os"
	"strings"
	"testing"
)

func TestPublish_RunsGitCommands(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	var ran []string
	fakeRun := func(dir, name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		return nil
	}

	err := Publish(dir, "podcast: publish 2026-04-19", "origin", "main", fakeRun)
	if err != nil {
		t.Fatal(err)
	}

	if len(ran) != 3 {
		t.Fatalf("expected 3 git commands, got %v", ran)
	}
	if ran[0] != "git add -A" {
		t.Errorf("expected 'git add -A', got %q", ran[0])
	}
	if !strings.Contains(ran[1], "commit") {
		t.Error("missing git commit")
	}
	if ran[2] != "git push origin main" {
		t.Errorf("expected 'git push origin main', got %q", ran[2])
	}
}

func TestPublish_RejectsNonRepoDir(t *testing.T) {
	dir := t.TempDir() // no .git inside

	err := Publish(dir, "msg", "origin", "main", func(dir, name string, args ...string) error { return nil })
	if err == nil {
		t.Fatal("expected error for non-repo dir, got nil")
	}
	if !strings.Contains(err.Error(), "not a git repository root") {
		t.Errorf("unexpected error: %v", err)
	}
}

// makeGitDir creates a minimal .git directory so Publish's repo check passes.
func makeGitDir(dir string) error {
	return os.Mkdir(dir+"/.git", 0755)
}
