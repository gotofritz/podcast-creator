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
// Publish skips git commit when the index is clean, but always attempts
// git push if HEAD exists — so a failed push from a previous run is retried.
// On a brand-new repo with no commits and nothing staged, it returns nil
// without pushing (HEAD does not yet exist, so the refspec would be invalid).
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
	// Verify HEAD exists before pushing. On a repo with no commits and nothing
	// staged, HEAD is unborn and `git push … HEAD:<branch>` would fail with a
	// refspec error. git rev-parse --verify HEAD exits 128 specifically for an
	// unborn HEAD; treat only that exit code as a successful no-op. All other
	// errors (missing binary, repository corruption, context cancellation, …)
	// are real failures and must be propagated.
	if err := run(ctx, dir, "git", "rev-parse", "--verify", "HEAD"); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 128 {
			return nil
		}
		return err
	}
	return run(ctx, dir, "git", "push", remote, "HEAD:"+branch)
}
