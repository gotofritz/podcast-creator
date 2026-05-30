---
name: commit
description: >
  Full commit workflow: run make check, stage files, create atomic conventional commits with
  correct split-verification. Use when user runs /commit, /caveman-commit, or asks to commit work.
  Includes commit message format rules (Conventional Commits, ≤72 chars, imperative, no AI attribution).
version: 3.0.0
---

# /commit [description]

## Pre-flight

1. `git status` + `git diff` — no changes: error and stop. Wrong branch: warn + require confirmation.
2. `make check` — **hard stop on any failure**. Fix before proceeding. Never pass `--no-verify`.

## Splitting

Determine if staged/unstaged changes are logically distinct. If yes, split into atomic commits.

**For each logical subset:**

1. Reset the index to empty: `git reset HEAD`
2. Stage exactly that subset's files/hunks: `git add <files>` (use `git add -p` for hunk-level splits)
3. Stash everything not staged (including untracked): `git stash --keep-index --include-untracked`
4. Run `make check` to verify the subset compiles and passes in isolation
5. If check fails: `git stash pop`, fix, restart from step 1
6. Commit (see message format below)
7. `git stash pop`
8. Re-stage if hooks modified files, then verify commit succeeded

If changes are not logically distinct, skip splitting — one commit.

## Message format

`<type>(<scope>): <imperative summary>` — scope optional

Types: `feat`, `fix`, `refactor`, `perf`, `docs`, `test`, `chore`, `build`, `ci`, `style`, `revert`

- Imperative mood: "add", "fix", "remove" — not "added", "adds", "adding"
- Subject ≤50 chars preferred, hard cap 72
- No trailing period
- Match project capitalization convention after the colon

**Body — only when needed:**
- Non-obvious *why*, breaking changes, migration notes, linked issues
- Skip when subject is self-explanatory
- Wrap at 72 chars; bullets `-` not `*`
- References at end: `Closes #42`, `Refs #17`

**Never include:**
- "This commit does X", "I", "we", "now", "currently" — the diff says what
- "Generated with Claude Code" or any AI attribution
- Emoji (unless project convention requires)
- File name restatement when scope already says it

**Always include body for:** breaking changes, security fixes, data migrations, reverts.

## Rules

- Never `--no-verify`
- Never commit secrets or credential files
- Never push (user pushes explicitly)
- `make check` must be green before any commit lands — no exceptions
