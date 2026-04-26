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
// If git add -A produces nothing to stage, Publish skips the commit but still
// runs git push. This handles the case where a previous run committed
// successfully but the push failed: the index is clean, yet HEAD is ahead of
// the remote and the push must be retried.
func Publish(ctx context.Context, dir, msg, remote, branch string, run RunFunc) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return fmt.Errorf("git.Publish: %s is not a git repository root: %w", dir, err)
	}
	if err := run(ctx, dir, "git", "add", "-A"); err != nil {
		return err
	}
	// git diff --cached --quiet exits 0 when the index is clean (nothing to
	// commit), exits 1 when staged changes are present.
	diffErr := run(ctx, dir, "git", "diff", "--cached", "--quiet")
	if diffErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(diffErr, &exitErr) || exitErr.ExitCode() != 1 {
			return diffErr
		}
		// Staged changes are present — commit them before pushing.
		if err := run(ctx, dir, "git", "commit", "-m", msg); err != nil {
			return err
		}
	}
	// Always push, even when there was nothing new to commit: a previous run
	// may have committed but failed to push, leaving HEAD ahead of the remote.
	return run(ctx, dir, "git", "push", remote, "HEAD:"+branch)
}
