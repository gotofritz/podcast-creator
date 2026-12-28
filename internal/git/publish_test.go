package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// simulateStagedChanges returns a *exec.ExitError with code 1, which is what
// `git diff --cached --quiet` produces when there are staged changes.
func simulateStagedChanges() error {
	cmd := exec.CommandContext(context.Background(), "sh", "-c", "exit 1")
	return cmd.Run()
}

// @openspec publishing#published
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

	_, err := Publish(context.Background(), dir, "podcast: publish 2026-04-19", "origin", "main", fakeRun)
	if err != nil {
		t.Fatal(err)
	}

	// add, diff, commit, push  (rev-parse is gone; HEAD is checked via filesystem)
	want := []string{
		"git add -A",
		"git diff --cached --quiet",
		"git commit -m podcast: publish 2026-04-19",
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

// @openspec publishing#no-changes
func TestPublish_SkipsCommitWhenClean(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	var ran []string
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		return nil // diff exits 0 = nothing staged
	}

	if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatalf("expected nil for clean tree, got %v", err)
	}

	// add + diff + push — commit must be absent, push must be present.
	if len(ran) != 3 {
		t.Fatalf("expected 3 commands (add, diff, push), got %v", ran)
	}
	for _, cmd := range ran {
		if strings.Contains(cmd, "commit") {
			t.Errorf("commit must not run on a clean tree, but ran: %v", ran)
		}
	}
	if !strings.Contains(ran[2], "push") {
		t.Errorf("push must still run on a clean tree, but last command was: %q", ran[2])
	}
}

// @openspec publishing#empty-repository
func TestPublish_SkipsWhenNoInitialCommit(t *testing.T) {
	// A freshly-initialised repo has no commits; HEAD is unborn.
	// git push … HEAD:<branch> would fail with a refspec error in this state.
	// Publish must detect this via the filesystem and return nil without pushing.
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}
	// Reproduce exactly what `git init` writes: HEAD is a symbolic ref pointing
	// at a branch whose ref file does not yet exist.
	if err := os.WriteFile(
		filepath.Join(dir, ".git", "HEAD"),
		[]byte("ref: refs/heads/main\n"), 0644,
	); err != nil {
		t.Fatal(err)
	}
	// refs/heads/main is intentionally absent.

	var pushCalled bool
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushCalled = true
		}
		return nil // diff exits 0 = clean index
	}

	if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatalf("expected nil for empty repo with clean index, got %v", err)
	}
	if pushCalled {
		t.Error("push must not be called when HEAD is unborn (no initial commit)")
	}
}

func TestPublish_PushesWhenLooseRefStatFails(t *testing.T) {
	// Regression: if os.Stat on the loose-ref path fails with something other
	// than ErrNotExist (e.g. ENOTDIR because a path component is a regular
	// file), isUnbornHead must return false and Publish must attempt push.
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, ".git", "HEAD"),
		[]byte("ref: refs/heads/main\n"), 0644,
	); err != nil {
		t.Fatal(err)
	}
	// Place a regular file at .git/refs so that os.Stat(".git/refs/heads/main")
	// returns ENOTDIR, not ErrNotExist.
	if err := os.WriteFile(
		filepath.Join(dir, ".git", "refs"),
		[]byte("not a directory\n"), 0644,
	); err != nil {
		t.Fatal(err)
	}

	var pushCalled bool
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushCalled = true
		}
		return nil
	}
	if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatal(err)
	}
	if !pushCalled {
		t.Error("push must be attempted when loose-ref Stat returns a non-ErrNotExist error")
	}
}

func TestPublish_PushesWhenPackedRefsUnreadable(t *testing.T) {
	// Regression: if packed-refs exists but cannot be read (e.g. it is a
	// directory due to corruption), isUnbornHead must return false and Publish
	// must attempt push rather than silently skipping it.
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, ".git", "HEAD"),
		[]byte("ref: refs/heads/main\n"), 0644,
	); err != nil {
		t.Fatal(err)
	}
	// No loose ref (ErrNotExist → proceed to packed-refs check).
	// packed-refs is a directory, so os.ReadFile returns EISDIR, not ErrNotExist.
	if err := os.Mkdir(filepath.Join(dir, ".git", "packed-refs"), 0755); err != nil {
		t.Fatal(err)
	}

	var pushCalled bool
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushCalled = true
		}
		return nil
	}
	if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatal(err)
	}
	if !pushCalled {
		t.Error("push must be attempted when packed-refs cannot be read (non-ErrNotExist error)")
	}
}

func TestPublish_PushesWhenLooseRefIsDanglingSymlink(t *testing.T) {
	// Regression: os.Stat follows symlinks and returns ENOENT from the missing
	// target, which errors.Is(err, os.ErrNotExist) treats as "path absent".
	// A dangling symlink at the loose-ref path signals corruption, not an
	// unborn HEAD. isUnbornHead must detect it via Lstat and return false.
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, ".git", "HEAD"),
		[]byte("ref: refs/heads/main\n"), 0644,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git", "refs", "heads"), 0755); err != nil {
		t.Fatal(err)
	}
	// Dangling symlink: the symlink itself exists but its target does not.
	if err := os.Symlink(
		"/nonexistent/target",
		filepath.Join(dir, ".git", "refs", "heads", "main"),
	); err != nil {
		t.Fatal(err)
	}

	var pushCalled bool
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushCalled = true
		}
		return nil
	}
	if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatal(err)
	}
	if !pushCalled {
		t.Error("push must be attempted when the loose-ref path is a dangling symlink")
	}
}

func TestPublish_PushesWhenPackedRefsIsDanglingSymlink(t *testing.T) {
	// Regression: os.ReadFile follows symlinks, so a dangling symlink at
	// .git/packed-refs returns ENOENT from the missing target, which
	// errors.Is(err, os.ErrNotExist) would treat as "file absent → unborn".
	// isUnbornHead must detect the symlink via Lstat and return false.
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, ".git", "HEAD"),
		[]byte("ref: refs/heads/main\n"), 0644,
	); err != nil {
		t.Fatal(err)
	}
	// No loose ref (truly absent via Lstat → proceed to packed-refs check).
	// Dangling symlink at packed-refs.
	if err := os.Symlink(
		"/nonexistent/target",
		filepath.Join(dir, ".git", "packed-refs"),
	); err != nil {
		t.Fatal(err)
	}

	var pushCalled bool
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushCalled = true
		}
		return nil
	}
	if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatal(err)
	}
	if !pushCalled {
		t.Error("push must be attempted when .git/packed-refs is a dangling symlink")
	}
}

func TestPublish_PushesWhenIntermediateRefDirIsDanglingSymlink(t *testing.T) {
	// Regression: isLooseRefAbsent walks each path component with os.Lstat.
	// A dangling symlink at an intermediate component (.git/refs or
	// .git/refs/heads) must be detected and cause isUnbornHead to return false,
	// so Publish still attempts push rather than silently skipping it.
	cases := []struct {
		name        string
		symlinkPath string   // path relative to .git to create as dangling symlink
		mkdirs      []string // real dirs to create under .git first
	}{
		{
			name:        "refs-is-dangling-symlink",
			symlinkPath: "refs",
		},
		{
			name:        "refs-heads-is-dangling-symlink",
			symlinkPath: filepath.Join("refs", "heads"),
			mkdirs:      []string{"refs"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := makeGitDir(dir); err != nil {
				t.Fatal(err)
			}
			gitDir := filepath.Join(dir, ".git")
			if err := os.WriteFile(
				filepath.Join(gitDir, "HEAD"),
				[]byte("ref: refs/heads/main\n"), 0644,
			); err != nil {
				t.Fatal(err)
			}
			for _, d := range tc.mkdirs {
				if err := os.Mkdir(filepath.Join(gitDir, d), 0755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink("/nonexistent/target", filepath.Join(gitDir, tc.symlinkPath)); err != nil {
				t.Fatal(err)
			}

			var pushCalled bool
			fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
				if name == "git" && len(args) > 0 && args[0] == "push" {
					pushCalled = true
				}
				return nil
			}
			if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
				t.Fatal(err)
			}
			if !pushCalled {
				t.Errorf("push must be attempted when .git/%s is a dangling symlink", tc.symlinkPath)
			}
		})
	}
}

func TestPublish_PushesWhenHeadAmbiguous(t *testing.T) {
	// If .git/HEAD is unreadable or contains unrecognised content (corruption,
	// detached HEAD after rebase gone wrong, etc.) isUnbornHead returns false
	// and Publish must still attempt push — not silently treat the repo as empty.
	// The push will fail on its own if the repo is truly broken.
	cases := []struct {
		name    string
		content string
	}{
		{"unparseable-content", "not a valid HEAD value\n"},
		// A bare commit hash = detached HEAD; there is always at least one commit.
		{"detached-head", "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := makeGitDir(dir); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(
				filepath.Join(dir, ".git", "HEAD"),
				[]byte(tc.content), 0644,
			); err != nil {
				t.Fatal(err)
			}

			var pushCalled bool
			fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
				if name == "git" && len(args) > 0 && args[0] == "push" {
					pushCalled = true
				}
				return nil
			}

			if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
				t.Fatal(err)
			}
			if !pushCalled {
				t.Errorf("push must be attempted when HEAD state is ambiguous (%s)", tc.name)
			}
		})
	}
}

// @openspec publishing#last-push-failed
func TestPublish_PushesWhenCommitOutstanding(t *testing.T) {
	// Regression: a previous run committed successfully but push failed.
	// On re-run the index is clean (nothing new to stage), yet HEAD is ahead
	// of the remote. Publish must still attempt push and not return nil early.
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}
	// HEAD points at a branch that has a commit (loose ref file exists).
	if err := os.MkdirAll(filepath.Join(dir, ".git", "refs", "heads"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, ".git", "HEAD"),
		[]byte("ref: refs/heads/main\n"), 0644,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, ".git", "refs", "heads", "main"),
		[]byte("a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2\n"), 0644,
	); err != nil {
		t.Fatal(err)
	}

	var pushCalled bool
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushCalled = true
		}
		return nil // diff exits 0 = clean index, push is still needed
	}

	if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
		t.Fatal(err)
	}
	if !pushCalled {
		t.Error("push must be called even when the index is clean (outstanding unpushed commit)")
	}
}

// @openspec publishing#not-a-repository
func TestPublish_RejectsNonRepoDir(t *testing.T) {
	dir := t.TempDir() // no .git inside

	_, err := Publish(context.Background(), dir, "msg", "origin", "main",
		func(ctx context.Context, dir, name string, args ...string) error { return nil })
	if err == nil {
		t.Fatal("expected error for non-repo dir, got nil")
	}
	if !strings.Contains(err.Error(), "not a git repository root") {
		t.Errorf("unexpected error: %v", err)
	}
}

// @openspec publishing#another-branch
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

	if _, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); err != nil {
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

// @openspec publishing#reason-shown
func TestDefaultRun_ErrorIncludesStderr(t *testing.T) {
	// sh -c 'echo sentinel >&2; exit 1' produces a known stderr message.
	err := DefaultRun(context.Background(), t.TempDir(), "sh", "-c", "echo sentinel >&2; exit 1")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "sentinel") {
		t.Errorf("error should include stderr output, got: %v", err)
	}
}

// TestPublish_CommitMadeFalseOnPreCommitError verifies that commitMade=false is
// returned whenever Publish fails before git-commit runs — the caller can then
// safely remove any generated files and retry from scratch.
func TestPublish_CommitMadeFalseOnPreCommitError(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "add" {
			return errors.New("simulated git-add failure")
		}
		return nil
	}

	commitMade, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if commitMade {
		t.Error("commitMade must be false when Publish fails before git-commit")
	}
}

// TestPublish_CommitMadeTrueAfterCommitBeforePushFailure verifies that
// commitMade=true is returned when git-commit succeeds but git-push fails.
// Generated files must NOT be removed in this case — they are already in the
// local commit and removing them would leave the repo dirty.
func TestPublish_CommitMadeTrueAfterCommitBeforePushFailure(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "diff" {
			return simulateStagedChanges() // pretend there are staged changes
		}
		if name == "git" && len(args) > 0 && args[0] == "push" {
			return errors.New("simulated push failure")
		}
		return nil
	}

	commitMade, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun)
	if err == nil {
		t.Fatal("expected push error, got nil")
	}
	if !commitMade {
		t.Error("commitMade must be true when git-commit succeeded before push failed")
	}
}

// TestPublish_CommitMadeFalseOnCleanTree verifies that commitMade=false is
// returned on a clean working tree (nothing to commit). The caller should still
// treat push failure as "no new local state" for the purpose of rollback.
func TestPublish_CommitMadeFalseOnCleanTree(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "push" {
			return errors.New("simulated push failure")
		}
		return nil // diff exits 0 → nothing staged, no commit
	}

	commitMade, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun)
	if err == nil {
		t.Fatal("expected push error, got nil")
	}
	if commitMade {
		t.Error("commitMade must be false when nothing was staged (no git-commit ran)")
	}
}

// TestPublish_ResetsIndexOnDiffError verifies that when git diff --cached
// --quiet fails with an unexpected error (not exit-code 1), Publish resets the
// index before returning. Without this, git add -A leaves files staged while
// runAll removes them from disk — a subsequent manual commit publishes the
// rolled-back batch.
func TestPublish_ResetsIndexOnDiffError(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	var resetCalled bool
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "diff" {
			// A plain error (not *exec.ExitError) triggers the unexpected-failure
			// branch, which previously returned without resetting the index.
			return errors.New("simulated: git diff internal error")
		}
		if name == "git" && len(args) > 0 && args[0] == "reset" {
			resetCalled = true
		}
		return nil
	}

	_, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun)
	if err == nil {
		t.Fatal("expected diff error, got nil")
	}
	if !resetCalled {
		t.Error("Publish must reset the index when git diff fails — otherwise staged files survive the working-tree rollback")
	}
}

// @openspec publishing#commit-fails
//
// TestPublish_ResetsIndexWhenCommitFails verifies that Publish runs git reset to
// unstage files after a git commit failure. Without this, the generated files
// remain staged in the index even after the working-tree rollback performed by
// runAll, and a subsequent manual git commit can accidentally publish the
// rolled-back batch.
func TestPublish_ResetsIndexWhenCommitFails(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	var resetCalled bool
	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "diff" {
			return simulateStagedChanges()
		}
		if name == "git" && len(args) > 0 && args[0] == "commit" {
			return errors.New("simulated: user.email not configured")
		}
		if name == "git" && len(args) > 0 && args[0] == "reset" {
			resetCalled = true
		}
		return nil
	}

	_, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun)
	if err == nil {
		t.Fatal("expected commit error, got nil")
	}
	if !resetCalled {
		t.Error("Publish must run git reset to unstage files when git commit fails — otherwise a manual commit can publish rolled-back files")
	}
}

// @openspec publishing#commit-fails
//
// TestPublish_PreservesPreExistingStagedChangesOnRollback verifies that when
// Publish rolls back after a commit failure, files the user had already staged
// before calling Publish remain staged. The old "git reset HEAD" approach
// cleared the entire index, losing pre-existing staged changes.
func TestPublish_PreservesPreExistingStagedChangesOnRollback(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found: " + err.Error())
	}

	dir := t.TempDir()
	ctx := context.Background()
	mustGit := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	mustGit("init")
	mustGit("config", "user.email", "test@test.com")
	mustGit("config", "user.name", "Test")
	mustGit("config", "commit.gpgsign", "false")
	mustGit("commit", "--allow-empty", "-m", "init")

	// Pre-stage a file that Publish must not disturb during its rollback.
	preStagedPath := filepath.Join(dir, "pre-staged.txt")
	if err := os.WriteFile(preStagedPath, []byte("content"), 0644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", "pre-staged.txt")

	// Also write a new episode file that Publish should stage and then roll back.
	if err := os.WriteFile(filepath.Join(dir, "episode.mp3"), []byte("audio"), 0644); err != nil {
		t.Fatal(err)
	}

	// fakeRun: use the real git binary for everything except commit, which fails.
	fakeRun := func(ctx context.Context, runDir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "commit" {
			return errors.New("simulated commit failure")
		}
		return DefaultRun(ctx, runDir, name, args...)
	}

	if _, pubErr := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun); pubErr == nil {
		t.Fatal("expected commit error, got nil")
	}

	staged, err := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--cached", "--name-only").Output()
	if err != nil {
		t.Fatalf("git diff --cached: %v", err)
	}
	// pre-staged.txt must still be staged; episode.mp3 must not be.
	if !strings.Contains(string(staged), "pre-staged.txt") {
		t.Errorf("pre-existing staged file must remain staged after rollback, got: %q", string(staged))
	}
	if strings.Contains(string(staged), "episode.mp3") {
		t.Errorf("newly-staged file must be unstaged after rollback, got: %q", string(staged))
	}
}

// TestPublish_SurfacesIndexRestoreFailure verifies that when the index restore
// command fails (git read-tree / git reset / git rm --cached), its error is
// joined with the original publish failure so callers know the index was not
// cleaned. Without this, callers like runAll proceed as if the index is clean
// and rolled-back episode files remain staged for the next manual commit.
func TestPublish_SurfacesIndexRestoreFailure(t *testing.T) {
	dir := t.TempDir()
	if err := makeGitDir(dir); err != nil {
		t.Fatal(err)
	}

	origErr := errors.New("simulated diff failure")
	restoreErr := errors.New("simulated reset failure")

	fakeRun := func(ctx context.Context, dir, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "diff" {
			// Non-exit-1 error triggers the unexpected-diff-failure branch,
			// which sets outErr and causes the deferred restoreIndex to run.
			return origErr
		}
		if name == "git" && len(args) > 0 &&
			(args[0] == "reset" || args[0] == "read-tree" || args[0] == "rm") {
			return restoreErr
		}
		return nil
	}

	_, err := Publish(context.Background(), dir, "msg", "origin", "main", fakeRun)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, origErr) {
		t.Errorf("original error must be accessible via errors.Is, got: %v", err)
	}
	if !errors.Is(err, restoreErr) {
		t.Errorf("index restore failure must be joined into returned error, got: %v", err)
	}
}

// makeGitDir creates a minimal .git directory so Publish's repo check passes.
func makeGitDir(dir string) error {
	return os.Mkdir(dir+"/.git", 0755)
}
