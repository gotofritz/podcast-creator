# cleanNote state-machine refactor plan

Status: done. Commit: 574225e (branch claude/heuristic-article-cleaner-995mR). Step 6 (collapse duplicate tests) skipped — not required by acceptance criteria.
Author: design pass after ~100 review/fix iterations on the heuristic-article-cleaner branch.

## Why

`cmd/clean.go:cleanNote` has accumulated review-driven patches in nested
conditionals and switch cases that are not orthogonal. Recent bug clusters
share root causes:

- The same backup state is read multiple times in different places and
  interpreted differently in each (no-op block switch vs partial-success
  guards vs final write block).
- Switch cases couple multiple state axes into a single condition (e.g.
  `result.Path == PathHTML` firing whether or not backups exist).
- "Recover from ambiguous" heuristics keep being added (partial-success
  guards, stale-backup confirmation, matching-backup unblocking) — each one
  patches one case and opens edges in another.

The bugs are not random: they all live in the same 200-line range of
`cleanNote` and the same 100-line range of `runGenerateAssets`.

## Target architecture: classify then act

Separate three concerns that are currently interleaved:

1. **Read state** — gather all inputs (note, backups, hash store).
2. **Classify** — reduce the state to a small, enumerated value.
3. **Act** — switch once on the classification, execute exactly the action
   the table prescribes.

This kills nested conditionals. Every reviewer-found edge case becomes
"which table cell handles this?" — answerable without reading 200 lines of
control flow.

## State dimensions

After excluding the early-exit cases (manual note, already-clean), the
state of an in-flight note collapses to two axes plus a few one-off flags:

### Axis A — backup state (against current note.Body)

| Code | Name              | Meaning                                                            |
| ---- | ----------------- | ------------------------------------------------------------------ |
| BN   | NoBackups         | `FindRawBackupBodies` returned empty                               |
| BM   | HasMatchingBackup | at least one backup body == note.Body (proves note is pre-clean)   |
| BS   | OnlyStaleBackups  | backups exist, none match note.Body                                |

### Axis B — cleaner outcome

| Code | Name              | Trigger                                                                                |
| ---- | ----------------- | -------------------------------------------------------------------------------------- |
| C-PT | PassthroughBenign | `Path=Passthrough` with `FailureReason ∈ {"", no_rule, no_source_url, no_change}`      |
| C-PE | PassthroughError | `Path=Passthrough` with error reason (`keep_no_match`, `empty_output`, `no_content`) |
| C-NO | NoOp              | `Path∈{HTML, MarkdownOnly}`, `Output == note.Body`                                     |
| C-AP | Apply             | `Path∈{HTML, MarkdownOnly}`, `Output != note.Body`                                     |

### Orthogonal flags

- `path` — `HTML` or `MarkdownOnly` (only relevant for `C-NO`/`C-AP`).
- `opts.force` — caller demands fresh re-clean.
- `opts.dryRun` — log only, no writes.
- `opts.backup` — caller requested a backup capture.

## Early exits (Stage 0)

Run before classification; no state machine needed:

1. `note.SourceURL == ""` → tag cleanedTag, persist `Set(noteID, body, "")`, return.
2. `!force && tagged && hash store confirms` → return (skip).
3. `cleaner.NeedsHTML(SourceURL) == false` → skip HTML fetch (already
   implemented).

## Dispatch table (Stage 2 — act)

Indexed by (cleaner-outcome × backup-state). Cells produce one action.

| ↓ Outcome \ Backup → | BN (no backups)                                         | BM (matching)              | BS (only stale)                                                   |
| -------------------- | ------------------------------------------------------- | -------------------------- | ----------------------------------------------------------------- |
| **C-PT Passthrough** | `tag`                                                   | `tag`                      | `tag`                                                             |
| **C-PE Error**       | `error(reason)` (try HTML-backup recovery for keep_no_match) | same                  | same                                                              |
| **C-NO NoOp, HTML**  | `createBackup; tag`                                     | `tag` (no new backup)      | `confirmOrError` (re-clean stale backup; if matches body → tag, else `--force` error) |
| **C-NO NoOp, MdOnly** | `error("no raw backup found")`                         | `tag` (no new backup)      | `confirmOrError`                                                  |
| **C-AP Apply, HTML** | `createBackup; write; tag`                              | `write; tag` (matching backup already covers) | `confirmOrError` (if confirms → re-tag without overwrite; else `--force` error) |
| **C-AP Apply, MdOnly** | `error` (md-only requires a backup we trust)          | `write; tag`               | `confirmOrError`                                                  |

`opts.force` rewrites every "ERROR" / "confirmOrError" cell into:
`createBackup-if-needed; write-if-Apply; tag`.

`opts.dryRun` rewrites every action into a `log.Printf` and returns nil.

That table is the entire contract. 12 cells, fully enumerated.

### `confirmOrError` subroutine

```
for each stale backup:
  re-clean it with current live HTML
  if re-clean output == note.Body:
    return CONFIRMED (caller does: tag, no overwrite, no new backup)
return AMBIGUOUS (caller does: error directing --force)
```

This is the only recovery heuristic left. Used identically across cells.

## Concrete refactor in `cmd/clean.go`

### New types

```go
type backupState int

const (
    backupNone backupState = iota
    backupMatching
    backupOnlyStale
)

type cleanerOutcome int

const (
    outcomePassthroughBenign cleanerOutcome = iota
    outcomePassthroughError
    outcomeNoOp
    outcomeApply
)

type cleanDecision struct {
    outcome cleanerOutcome
    state   backupState
    path    articlecleaner.Path // only meaningful for outcomeNoOp / outcomeApply
}
```

### New functions

```go
// classifyBackups reduces backups to a backupState relative to noteBody.
func classifyBackups(noteBody string, backups []string) backupState

// classifyCleanerResult reduces a Result to a cleanerOutcome.
func classifyCleanerResult(r articlecleaner.Result, noteBody string) cleanerOutcome

// confirmPriorRun re-cleans each stale backup with the current live HTML and
// returns true if any reproduces noteBody (proving the prior partial run
// wrote the current body).
func confirmPriorRun(
    ctx context.Context,
    cleaner articlecleaner.ArticleCleaner,
    sourceURL, html, noteBody string,
    staleBackups []string,
) (bool, error)
```

### Refactored `cleanNote` skeleton

```go
func cleanNote(ctx context.Context, /* … */) error {
    note, err := client.GetNote(ctx, noteID)
    if err != nil { return … }

    // Stage 0: early exits
    if reason, skip := shouldSkipEarly(ctx, client, note, cleanedTag, opts); skip {
        return reason // nil or an error
    }
    if note.SourceURL == "" {
        return tagManualNote(ctx, client, note, cleanedTag, opts)
    }

    // Stage 1: read state
    html, htmlErr := maybeFetchHTML(ctx, cleaner, fetcher, note.SourceURL, opts)
    if htmlErr != nil { return htmlErr } // --force path only

    result, err := cleaner.Clean(ctx, articlecleaner.Input{
        SourceURL: note.SourceURL, HTML: html,
        Markdown: note.Body, LiveBody: note.Body,
    })
    if err != nil { return … }

    // Stage 2: classify
    outcome := classifyCleanerResult(result, note.Body)

    backups, err := client.FindRawBackupBodies(ctx, noteID, rawBackupTag)
    if err != nil { return … }
    state := classifyBackups(note.Body, backups)

    // Stage 3: act
    return executeDecision(ctx, client, cleaner, executionInput{
        decision:    cleanDecision{outcome: outcome, state: state, path: result.Path},
        note:        note,
        result:      result,
        backups:     backups,
        html:        html,
        cleanedTag:  cleanedTag,
        rawBackupTag: rawBackupTag,
        opts:        opts,
    })
}
```

`executeDecision` is a single switch over `(outcome, state, path)` that
mirrors the dispatch table 1:1.

## Implementation steps (TDD, incremental)

Each step keeps `make check` green.

### Step 1 — add classifiers + tests
- Add `backupState` / `cleanerOutcome` / `cleanDecision` types.
- Add `classifyBackups`, `classifyCleanerResult` with tests covering every
  enum value.
- Do not call them yet from `cleanNote`.
- Acceptance: new unit tests pass; no existing tests touched.

### Step 2 — extract `confirmPriorRun`
- Inline the two near-identical partial-success guard loops into a single
  helper.
- Replace call sites in `cleanNote` with the helper.
- Acceptance: existing partial-success tests still pass; helper has its own
  tests for confirmed/ambiguous/empty-stale branches.

### Step 3 — extract `executeDecision` for one cell at a time
- Start with `outcomeApply + backupMatching` (simplest, well-tested).
- Move the inline write+tag code into the helper; keep all other branches in
  `cleanNote` untouched.
- Repeat per cell until every code path in `cleanNote` is in
  `executeDecision`.
- After each cell, run full test suite.

### Step 4 — collapse `cleanNote` into the orchestrator ✓ done (f7cae28)
- `cleanNote` shrinks to: GetNote → early-exits → maybeFetchHTML →
  cleaner.Clean → classify → executeDecision.
- Delete the now-dead nested switches, the no-op block, both old
  partial-success guards.
- Acceptance: full test suite green; `cleanNote` ≤ 60 lines.

### Step 5 — fill table holes
- For each cell in the dispatch table, ensure at least one test exists.
- Some cells already have tests (matching backup, partial-success
  confirmed/ambiguous, no-backup). Others are gaps (e.g. matching backup +
  apply on md-only path) — add minimal regression tests.

### Step 6 — collapse duplicate tests
- Tests like `TestRunClean_OutputEqualsBody_HTMLPath_*` and
  `TestRunClean_HTMLPath_NoOpClean_*` now overlap. Keep one per cell,
  delete the rest. Document the kept test's cell in its comment.

## Acceptance criteria

- `cleanNote` ≤ 60 lines.
- `executeDecision` switch has exactly 12 branches (one per dispatch-table
  cell), each ≤ 20 lines.
- No nested switch statements.
- No bool flag like `shortCircuit` that re-routes mid-function.
- Every reviewer-found bug since `<commit hash here>` has a regression test
  in the new shape.
- Coverage ≥ 85% (project minimum).

## Non-goals

- Do not touch `runGenerateAssets` in this pass. (Same classify-then-act
  pattern applies there — see follow-up plan.)
- Do not change the on-disk format of `clean-hashes.yaml`, episode meta,
  or raw backup notes.
- Do not change the public `ArticleCleaner` interface.
- Do not change `runCleanOpts` flags exposed to users.

## Follow-up (separate plan, do not include here)

`runGenerateAssets` has the same shape:

- State: `(alreadySynthesised, isLegacyRegen, needsSnapshot)` is a 3-bit
  field with 8 combinations, only 4 of which are reachable. Replace with
  an explicit `taskMode` enum (`FreshSynthesis`, `ReuseExisting`,
  `LegacyRegen`, `URLDriftReSynthesis`).
- Snapshot/restore is hand-rolled; replace with "write to sibling temp dir
  + atomic rename over dest" pattern, drop `rollbackSnapEntry` entirely.

Pursue after the `cleanNote` refactor lands and stabilises.

## Prototype skeleton for a follow-up implementer

```go
// cmd/clean_classify.go (new file)

package cmd

import "github.com/user/podcast-creator/internal/articlecleaner"

type backupState int

const (
    backupNone backupState = iota
    backupMatching
    backupOnlyStale
)

func classifyBackups(noteBody string, backups []string) backupState {
    if len(backups) == 0 {
        return backupNone
    }
    for _, b := range backups {
        if b == noteBody {
            return backupMatching
        }
    }
    return backupOnlyStale
}

type cleanerOutcome int

const (
    outcomePassthroughBenign cleanerOutcome = iota
    outcomePassthroughError
    outcomeNoOp
    outcomeApply
)

func classifyCleanerResult(r articlecleaner.Result, noteBody string) cleanerOutcome {
    if r.Path == articlecleaner.PathPassthrough {
        switch r.FailureReason {
        case "", "no_rule", "no_source_url", "no_change":
            return outcomePassthroughBenign
        default:
            return outcomePassthroughError
        }
    }
    if r.Output == noteBody {
        return outcomeNoOp
    }
    return outcomeApply
}
```

Tests for `classifyBackups`:

```go
func TestClassifyBackups_NoBackups(t *testing.T) {
    if got := classifyBackups("body", nil); got != backupNone {
        t.Errorf("got %v, want backupNone", got)
    }
}

func TestClassifyBackups_Matching(t *testing.T) {
    if got := classifyBackups("body", []string{"old", "body"}); got != backupMatching {
        t.Errorf("got %v, want backupMatching", got)
    }
}

func TestClassifyBackups_OnlyStale(t *testing.T) {
    if got := classifyBackups("body", []string{"old", "older"}); got != backupOnlyStale {
        t.Errorf("got %v, want backupOnlyStale", got)
    }
}
```

A cheaper model can take this file, this plan, and the dispatch table, then
implement Steps 1–6 in order without making design decisions.
