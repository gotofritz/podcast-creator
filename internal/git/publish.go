package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
// On a brand-new repo with no commits and nothing staged it returns nil
// without pushing (HEAD is unborn, so the refspec would be invalid).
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
	// Skip push on a brand-new repo with no commits. isUnbornHead inspects the
	// git internals directly; unlike `git rev-parse --verify HEAD`, it is not
	// fooled by exit-code 128, which git also uses for broken refs and other
	// fatal errors that should not be silently suppressed.
	if isUnbornHead(dir) {
		return nil
	}
	return run(ctx, dir, "git", "push", remote, "HEAD:"+branch)
}

// isUnbornHead reports whether dir's repository has no commits yet (HEAD is a
// symbolic ref pointing at a branch whose ref file does not exist).
//
// It reads git's internal files rather than invoking git so it is not misled
// by exit-code 128, which git uses for both "unborn HEAD" and unrelated fatal
// errors such as broken refs or repository corruption.
//
// Conservative: any read error or unrecognised HEAD content returns false,
// letting Publish attempt the push so the real failure is surfaced there.
func isUnbornHead(dir string) bool {
	head, err := os.ReadFile(filepath.Join(dir, ".git", "HEAD"))
	if err != nil {
		return false
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: ")
	if !ok {
		return false // detached HEAD — there is at least one commit
	}
	_, statErr := os.Stat(filepath.Join(dir, ".git", ref))
	if statErr == nil {
		return false // loose ref file exists — branch has commits
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return false // unexpected error (e.g. ENOTDIR, permission denied) — be conservative
	}
	// Loose ref is confirmed absent. Check packed-refs.
	packed, readErr := os.ReadFile(filepath.Join(dir, ".git", "packed-refs"))
	if readErr != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return true // no loose ref and no packed-refs → genuinely unborn
		}
		return false // unexpected error (e.g. EISDIR, permission denied) — be conservative
	}
	return !bytes.Contains(packed, []byte(" "+ref+"\n"))
}
