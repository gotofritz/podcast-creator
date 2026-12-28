> Moved from `docs/plans/`, where it was a part of the plan for the heuristic article cleaner,
> written before OpenSpec. `internal/articlecleaner` and its rules are built; this is not.
> "Decision 1" and "Decision 2" are in the old plan, in git history: a note without a source address
> passes through unchanged, and rules come from layered folders. `validation_failed` does not exist
> in the code: `empty_output` is its nearest relative.

## The command

```
podcast clean --interactive [--ui=lines|tui|editor] [--queued | <note-id>]
```

Workflow regardless of UI:

1. Resolve target notes (single ID, or all notes carrying the queued tag).
2. **Reject source-less notes up front.** A note with empty
   `SourceURL` has no host, so no host-keyed rule can ever match
   it. Authoring a rule from such a note would either need a
   user-typed hostname that does not correspond to anything the
   cleaner can resolve, or a magic "applies-to-anything" rule that
   the loader does not support. Both options invite confusion. The
   interactive flow skips source-less targets with a clear log line
   (`note <id>: no SourceURL; cannot author a host rule. Set the
   note's source_url field in Joplin and retry.`) and continues
   with the next target. `clean` exits 0 if the entire set was
   source-less; otherwise it proceeds with the survivors. The
   non-interactive `clean` path keeps the `no_source_url`
   pass-through behaviour from Decision 1.
3. For each remaining (source-bearing) note:
   a. Fetch HTML via `FetchHTML(ctx, note.SourceURL)`.
   b. Render via the selected UI.
   c. Capture user-marked regions to strip.
   d. For HTML mode: walk the goquery tree to derive the smallest selector
      covering each marked region (class/id chain). Show the proposed
      selectors; allow edits.
   e. For markdown mode: derive `strip_blocks` anchors from the first/last
      line of each marked range, escaped as regex.
   f. Resolve the **rule write target** (see below). Determine the
      **base rule** for the host, in this order:
        i.  An existing file at the write target for that host, if
            present (the user is iterating on their own rule).
        ii. Otherwise the **effective merged rule** for that host as
            seen by the loader at this moment (i.e. the result of
            walking the full layer list and applying wholesale override
            up to but not including the write target). This captures
            every field a lower-layer rule already provides
            (`html.keep`, `match.hosts`, etc.).
        iii. Otherwise an empty `Rule{domain: <host>}` skeleton when
             no rule exists anywhere yet.

      Apply the user-derived selectors and `strip_blocks` to the base
      rule (additive merge into `html.strip` / `markdown_post.strip_*`
      / `markdown_only.strip_*`; replacement merge into anything the
      user explicitly edited in the UI). Write the resulting rule —
      complete with all fields — to the write target.

      This preserves the wholesale-override loader contract (the file
      at the write target is still the one that wins, no per-field
      merging at load time) while ensuring an authored rule is never a
      broken stub that drops required fields like `html.keep`.

      Read-only layers (e.g. an unwritable `cleaner.rules_dir`) are
      never written to.
   g. Re-run `HeuristicCleaner` against the note with the updated rule;
      print a unified diff before/after.
   h. Prompt to accept; on accept, write the YAML.

**Rule write target.** Reuses the three read layers from Decision 2,
picked in highest-precedence order (first existing or creatable
wins):

1. `--rules-dir <path>` flag or `cleaner.rules_dir` config key,
   when set.
2. Otherwise, `<dir-of-loaded-config>/rules/` (the app rules layer).
3. Otherwise, `~/.podcast/rules/`.

The chosen target is created on first write if absent. It is logged
once at startup of the interactive flow so the user can see where
authored rules will land. Because the chosen target sits at the
highest available precedence among the read layers, a freshly
authored rule always takes effect on the next run: under the low→high
merge order, the same `domain` key at the write target overrides any
matching rule lower down.

Edge case: if `cleaner.rules_dir` (or `--rules-dir`) is set but
unwritable (permission denied, read-only mount), the interactive
flow stops with a clear error rather than silently falling through
to a lower layer — falling through would author a rule the user
thinks is in their nominated directory but isn't.

UI implementations behind a small interface:

```go
type UI interface {
    SelectRegions(ctx context.Context, doc Document) ([]Region, error)
}
```

- `lines`: numbered markdown dump to stdout, prompt for ranges
  (`strip 1-12, 220-`). Region = line indices.
- `editor`: write current cleaned markdown to a tempfile, open `$EDITOR`,
  diff on save. Region = line indices of removed runs.
- `tui`: Bubble Tea TUI, sections grouped by heading, `space` toggles strip,
  `?` shows derived selector. Compiled in unconditionally; pulls in
  `charmbracelet/bubbletea`.

## Details
- `internal/articlecleaner/interactive` with three UI strategies behind
  one interface.
- Selector derivation from marked DOM regions.
- **Source-less note rejection.** The interactive flow skips notes
  with empty `SourceURL` up front (per the Interactive command
  workflow) with the documented log line and proceeds to the next
  target. `clean --interactive --queued` with an entirely
  source-less queue exits 0 with a per-note skip log; mixed queues
  process only the source-bearing notes. Tests cover the all-skip,
  all-process, and mixed cases.
- **Scope-at-save prompt.** After the UI captures regions and the
  resolver derives selectors, prompt the user for the rule's match
  scope before writing:
    - `match.hosts`: comma-separated list, defaulting to the current
      note's host (with and without `www.`).
    - `match.path_regex`: optional URL-path regex, default empty
      (matches every path on the host). The prompt offers the
      current note's path as a starter so the user can keep, narrow,
      or wipe it.
  The prompt is part of every UI mode (`lines` reads stdin,
  `editor` includes a header block in the temp file, `tui` renders
  inline). The user can also widen scope across runs by re-running
  `--interactive` on a different note.
- Write-target resolver per the "Rule write target" section:
  `--rules-dir` / `cleaner.rules_dir` → `<dir-of-loaded-config>/rules/`
  → `~/.podcast/rules/`. Resolver is shared with any future
  `podcast rules write` ergonomics command. Tests cover all three
  resolution outcomes plus the unwritable-dir error case (when
  `--rules-dir` is set but cannot be written, the flow stops;
  no silent fallthrough).
- **Base-rule seeding** before the YAML write, per the Interactive
  command section: existing file at write target → effective merged
  rule from lower layers → empty skeleton (with the user's chosen
  scope filled in). The seed step uses the rule loader's `Set` to
  read the effective rule for the host without re-implementing merge
  logic. Tests cover all three seed sources plus a regression test
  that confirms a lower-layer `html.keep` field survives an
  interactive write that only adds new `html.strip` selectors.
- YAML writer that merges the seeded base + user edits into the file
  at the write target without losing comments (use `yaml.v3` Node
  API). When no file exists at the write target for the host, a
  fresh one is created from the seed.
- `--interactive` on `clean` triggers the UI for any **repairable
  rule failure**, not only the no-rule case. The triggering set:
  - `FailureReason == "no_rule"` → no rule for the host yet; UI
    bootstraps from an empty skeleton.
  - `FailureReason == "keep_no_match"` → a rule exists but every
    `html.keep` selector failed against the fetched DOM (stale rule,
    site redesign). UI is seeded from the existing effective rule
    so the user keeps the working `match.hosts`, `html.strip`,
    `markdown_post`, etc. and only edits the broken `html.keep`
    selectors. The non-matching selectors are pre-listed in the UI
    header so the user can see what to fix.
  - `FailureReason == "validation_failed"` → output cleared a rule
    but failed a validator (e.g. `MinWords`, `Unchanged`). UI is
    seeded from the existing rule and the validator that failed is
    named in the header so the user can adjust selectors or
    `markdown_post` rules.

  Failure reasons that are **not** UI-triggerable (because the
  problem is not a rule problem and authoring would do nothing):
  - `no_source_url`: no host, no rule possible.
  - The forced-re-clean abort from step 3 (re-fetch failed, no
    marker): not a rule failure; the user retries later or supplies
    a fresh raw body manually.

  After the user authors or edits a rule, the cleaner re-runs
  against the same note with the new rule, prints a diff, and (on
  accept) proceeds with the normal write-back path. If the re-run
  hits another repairable failure, the UI re-opens for that
  failure too; the loop is bounded by a small attempt count
  (default 3, configurable as `cleaner.interactive_max_attempts`)
  to keep a malformed rule from spinning forever.

  Tests cover each entry path: no-rule (empty seed),
  keep_no_match (seed includes existing strip + match), and
  validation_failed (seed includes everything; validator name in
  header). Plus a no-trigger test for `no_source_url` confirming
  the UI does not open.


## Open questions

- Whether to begin with one way of marking (`lines`) and add the others when it proves useful. Bubble
  Tea would be a new dependency.
- Whether to have a `podcast rules` command (`list`, `validate`, `show <host>`) as well.
