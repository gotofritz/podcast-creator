package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RunFunc runs a single command in dir. Injectable for testing.
type RunFunc func(ctx context.Context, dir, name string, args ...string) error

// DefaultRun is the production RunFunc: exec.CommandContext with Dir set.
// On failure the error message includes the command's stderr so callers see
// the actual git error rather than a bare exit status.
func DefaultRun(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	stderrBytes, _ := io.ReadAll(stderr)
	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(string(stderrBytes))
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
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
// Publish returns commitMade=true when it successfully ran git-commit in this
// invocation. Callers that track generated files use this to decide whether
// rollback is safe: once a local commit exists, deleting those files would
// leave the repo dirty.
func Publish(ctx context.Context, dir, msg, remote, branch string, run RunFunc) (commitMade bool, outErr error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return false, fmt.Errorf("git.Publish: %s is not a git repository root: %w", dir, err)
	}
	// Snapshot the index before staging so that a failed rollback restores only
	// the pre-existing staged state, not a blank slate. Without this, git reset
	// HEAD after git add -A would clear any changes the user had already staged
	// before running Publish, silently discarding unrelated in-progress work.
	priorTree := captureIndexTree(ctx, dir)
	if err := run(ctx, dir, "git", "add", "-A"); err != nil {
		return false, err
	}
	// Any failure after git-add and before a successful commit must restore the
	// index so it matches the pre-Publish state again. Without this, runAll
	// removes the generated files from disk while they remain staged; a
	// subsequent manual git commit would publish the rolled-back batch.
	defer func() {
		if outErr != nil && !commitMade {
			if restoreErr := restoreIndex(ctx, dir, priorTree, run); restoreErr != nil {
				outErr = errors.Join(outErr, restoreErr)
			}
		}
	}()
	// git diff --cached --quiet exits 0 when the index is clean (nothing to
	// commit), exits 1 when staged changes are present.
	diffErr := run(ctx, dir, "git", "diff", "--cached", "--quiet")
	if diffErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(diffErr, &exitErr) || exitErr.ExitCode() != 1 {
			return false, diffErr
		}
		// Staged changes are present — commit them before pushing.
		if err := run(ctx, dir, "git", "commit", "-m", msg); err != nil {
			return false, err
		}
		commitMade = true
	}
	// Skip push on a brand-new repo with no commits. isUnbornHead inspects the
	// git internals directly; unlike `git rev-parse --verify HEAD`, it is not
	// fooled by exit-code 128, which git also uses for broken refs and other
	// fatal errors that should not be silently suppressed.
	if isUnbornHead(dir) {
		return commitMade, nil
	}
	return commitMade, run(ctx, dir, "git", "push", remote, "HEAD:"+branch)
}

// captureIndexTree runs git write-tree and returns the SHA of the tree object
// that represents the current index. It uses exec directly (not the injectable
// RunFunc) so the snapshot is taken even in test environments where RunFunc is
// mocked. Returns "" when git is unavailable or the directory is not a real
// repository; callers must fall back to a full index reset in that case.
func captureIndexTree(ctx context.Context, dir string) string {
	cmd := exec.CommandContext(ctx, "git", "write-tree")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// restoreIndex restores the git index to the tree captured by captureIndexTree.
// When priorTree is empty (captureIndexTree failed), it falls back to resetting
// the entire index, which is the behaviour that existed before the snapshot
// approach was introduced.
func restoreIndex(ctx context.Context, dir, priorTree string, run RunFunc) error {
	if priorTree != "" {
		if err := run(ctx, dir, "git", "read-tree", priorTree); err != nil {
			return fmt.Errorf("restore index (read-tree): %w", err)
		}
		return nil
	}
	if isUnbornHead(dir) {
		if err := run(ctx, dir, "git", "rm", "--cached", "-r", "."); err != nil {
			return fmt.Errorf("restore index (rm --cached): %w", err)
		}
	} else {
		if err := run(ctx, dir, "git", "reset", "HEAD"); err != nil {
			return fmt.Errorf("restore index (reset): %w", err)
		}
	}
	return nil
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
	absent, err := isLooseRefAbsent(filepath.Join(dir, ".git"), ref)
	if err != nil || !absent {
		return false
	}
	// Loose ref is confirmed absent. Check packed-refs.
	_, packedLstatErr := os.Lstat(filepath.Join(dir, ".git", "packed-refs"))
	if errors.Is(packedLstatErr, os.ErrNotExist) {
		return true // no loose ref and no packed-refs path at all → genuinely unborn
	}
	if packedLstatErr != nil {
		return false // unexpected Lstat error — be conservative
	}
	// packed-refs path exists — read it. If the read fails for any reason
	// (broken symlink → ENOENT from target, EISDIR, permission denied, …),
	// return false conservatively so push surfaces the real problem.
	packed, readErr := os.ReadFile(filepath.Join(dir, ".git", "packed-refs"))
	if readErr != nil {
		return false
	}
	return !bytes.Contains(packed, []byte(" "+ref+"\n"))
}

// isLooseRefAbsent reports whether the loose ref file at gitDir/ref is
// genuinely absent. It Lstat-checks each path component individually rather
// than calling Lstat once on the full path. A single Lstat only prevents
// following the final path element's symlink; intermediate components are
// still traversed. A dangling symlink at .git/refs or .git/refs/heads would
// therefore surface as ErrNotExist on the full path even though those
// components do exist, misclassifying a corrupt repo as an unborn HEAD.
//
// Returns:
//
//	(true,  nil) – every component exists as a real entry and the leaf is absent
//	(false, nil) – the ref exists, or a dangling symlink was found (conservative)
//	(false, err) – unexpected filesystem error
func isLooseRefAbsent(gitDir, ref string) (bool, error) {
	current := gitDir
	for _, part := range strings.Split(ref, "/") {
		current = filepath.Join(current, part)
		fi, err := os.Lstat(current)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return true, nil // this component is genuinely absent
			}
			return false, err // unexpected error (ENOTDIR, permission denied, …)
		}
		// Component exists. If it is a symlink, verify its target is reachable.
		// A dangling symlink signals corruption, not an absent ref.
		if fi.Mode()&os.ModeSymlink != 0 {
			if _, statErr := os.Stat(current); statErr != nil {
				return false, nil // dangling symlink — be conservative
			}
		}
	}
	return false, nil // all components exist — ref is present
}
