---
name: pr
description: Create PRs with intelligent subticket bundling, split mode, or standard single PR. Use when user runs /fritz-pr or asks to create a pull request.
version: 1.0.0
---

# /pr [no-archive] [draft]

[current-plan] locate current in docs/plans/*.md, if any
[linear-id] derive from branch name ^(feature/|feat/|fix/)?([A-Z]+-[0-9]+).+ it would be $2

## Mode Detection

Check `git log origin/main..HEAD`:

- No commits: Error to ask user to commit
- No refs: **Standard**

## Standard

1. If `current-plan`, mark all work done in plan with ✅
2. If `current-plan`, and unless `no-archive`: if plan in docs/plans/ complete, prepend {yyyymmdd-} (from date) to filename, move to docs/archive. Commit
3. Push: `git push -u origin {branch}`
4. `gh pr create {--draft} --body "Ref {linear-id}\n\n{summary}"`

## Rules

- Never use `--no-verify`
- PRs must be independent
- Atomic Linear updates, revert on fail

## Errors

Cherry-pick/PR/Linear fails → show error, continue. Final summary shows all created PRs.
