package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// simulateStagedChanges returns a *exec.ExitError with code 1, which is what
// `git diff --cached --quiet` produces when there are staged changes.
func simulateStagedChanges() error {
	cmd := exec.Command("sh", "-c", "exit 1")
	return cmd.Run()
}

func TestPublish_RunsGitCommands(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	var ran []string
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		if name == "git" && len(args) > 0 && args[0] == "diff" {
			return simulateStagedChanges()
		}
		return nil
	}

	err := Publish(context.Background(), dir, "podcast: publish 2026-04-19", "origin", "main", fakeRun)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"git add -A",
		"git diff --cached --quiet",
		fmt.Sprintf("git commit -m podcast: publish 2026-04-19"),
		"git push origin HEAD:main",
	}
	if len(ran) != len(want) {
		t.Fatalf("expected %d commands, got %v", len(want), ran)
	}
	if ran[0] != want[0] {
		t.Errorf("cmd[0]: got %q, want %q", ran[0], want[0])
	}
	if !strings.Contains(ran[2], "commit") {
		t.Errorf("cmd[2]: expected commit, got %q", ran[2])
	}
	if ran[3] != want[3] {
		t.Errorf("cmd[3]: got %q, want %q", ran[3], want[3])
	}
}

func TestPublish_SkipsCommitWhenClean(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	var ran []string
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		return nil // diff returns 0 = nothing staged
	}

	if err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatalf("expected nil for clean tree, got %v", err)
	}

	if len(ran) != 2 {
		t.Fatalf("expected 2 commands (add + diff), got %v", ran)
	}
	for _, cmd := range ran {
		if strings.Contains(cmd, "commit") || strings.Contains(cmd, "push") {
			t.Errorf("commit/push must not run on a clean tree, but ran: %v", ran)
		}
	}
}

func TestPublish_RejectsNonRepoDir(t *testing.T) {
	dir := t.TempDir() // no .git inside

	err := Publish(context.Background(), dir, "msg", "origin", "main",
		func(ctx context.Context, dir, name string, args ...string) error { return nil })
	if err == nil {
		t.Fatal("expected error for non-repo dir, got nil")
	}
	if !strings.Contains(err.Error(), "not a git repository root") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestPublish_PushUsesHEADRefspec(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	var pushArgs []string
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "diff" {
			return simulateStagedChanges()
		}
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushArgs = args
		}
		return nil
	}

	if err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatal(err)
	}

	want := []string{"push", "origin", "HEAD:main"}
	if len(pushArgs) != len(want) {
		t.Fatalf("push args = %v, want %v", pushArgs, want)
	}
	for i, w := range want {
		if pushArgs[i] != w {
			t.Errorf("push arg[%d] = %q, want %q", i, pushArgs[i], w)
		}
	}
}

func TestDefaultRun_ExecutesCommand(t *testing.T) {
	// Use "true" (always exits 0) to exercise DefaultRun without side effects.
	if err := DefaultRun(context.Background(), t.TempDir(), "true"); err != nil {
		t.Fatalf("DefaultRun: %v", err)
	}
}

// makeGitDir creates a minimal .git directory so Publish's repo check passes.
func makeGitDir(dir string) error {
	return os.Mkdir(dir+"/.git", 0755)
}
