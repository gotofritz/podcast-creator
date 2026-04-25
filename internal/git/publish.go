package git

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

type runFunc func(dir, name string, args ...string) error

func defaultRun(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	return cmd.Run()
}

// Publish stages all changes, commits, and pushes in the git repository rooted
// at dir. dir must be the root of a standalone git repo (contains .git/), not a
// subdirectory of another repo, so that generated podcast files are not subject
// to a parent repo's .gitignore rules.
//
// remote and branch are pushed to explicitly (e.g. "origin", "main") so the
// operation is not sensitive to whatever upstream the current checkout happens
// to track.
func Publish(dir, msg, remote, branch string, run runFunc) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return fmt.Errorf("git.Publish: %s is not a git repository root: %w", dir, err)
	}
	if run == nil {
		run = defaultRun
	}
	if err := run(dir, "git", "add", "-A"); err != nil {
		return err
	}
	if err := run(dir, "git", "commit", "-m", msg); err != nil {
		return err
	}
	// HEAD:<branch> pushes the current commit to the target ref regardless of
	// which branch is checked out, avoiding stale pushes in detached-HEAD or
	// mismatched-branch situations.
	return run(dir, "git", "push", remote, "HEAD:"+branch)
}
