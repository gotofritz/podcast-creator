package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// RunFunc runs a single command in dir. Injectable for testing.
type RunFunc func(ctx context.Context, dir, name string, args ...string) error

// DefaultRun is the production RunFunc: exec.CommandContext with Dir set.
func DefaultRun(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	return cmd.Run()
}

// Publish stages all changes, commits, and pushes in the git repository rooted
// at dir. dir must be the root of a standalone git repo (contains .git/), not a
// subdirectory of another repo, so that generated podcast files are not subject
// to a parent repo's .gitignore rules.
//
// remote and branch are pushed to explicitly via HEAD:<branch> so the operation
// is not sensitive to which branch is currently checked out.
//
// If git add -A produces nothing to stage, Publish returns nil without
// committing or pushing, so automation/cron runs are not treated as errors
// when there are no new episodes.
func Publish(ctx context.Context, dir, msg, remote, branch string, run RunFunc) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return fmt.Errorf("git.Publish: %s is not a git repository root: %w", dir, err)
	}
	if err := run(ctx, dir, "git", "add", "-A"); err != nil {
		return err
	}
	// git diff --cached --quiet exits 0 when the index is clean (nothing was
	// staged), exits 1 when staged changes are present. Treat exit 0 as a
	// successful no-op so that runs with no new episodes do not fail.
	diffErr := run(ctx, dir, "git", "diff", "--cached", "--quiet")
	if diffErr == nil {
		return nil // nothing to commit
	}
	var exitErr *exec.ExitError
	if !errors.As(diffErr, &exitErr) || exitErr.ExitCode() != 1 {
		return diffErr
	}
	if err := run(ctx, dir, "git", "commit", "-m", msg); err != nil {
		return err
	}
	return run(ctx, dir, "git", "push", remote, "HEAD:"+branch)
}
