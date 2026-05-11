# Heuristic Article Cleaner
_Created: 2026-05-10_
_Supersedes: [20260503_1000_llm_article_cleaner.md](20260503_1000_llm_article_cleaner.md)_

---

## Background

The LLM-based cleaner (issue #29, shipped on this branch) did not achieve its goal:

1. Local LLMs time out on full-length articles. Throughput is too low for the
   pipeline to be unattended.
2. Refetching the original HTML and feeding that to the LLM made no
   measurable difference. The input size and ambiguity were the bottleneck,
   not the format.

This plan replaces the LLM cleaner with a deterministic per-domain heuristic
cleaner. Articles in the corpus are dominated by a small set of hosts; matching
on host and applying CSS/markdown rules per host is precise and fast. Unknown
hosts are handled by an interactive bootstrap command that helps the user
author a rule for that host, so the rule set grows organically.

## Corpus snapshot

Top hosts among Joplin notes (all notes, captured 2026-05-10):

| Count | Host                |
|-------|---------------------|
| 107   | pyimagesearch.com   |
| 49    | www.youtube.com     |
| 37    | simonwillison.net   |
| 33    | dev.to              |
| 31    | www.reddit.com      |

Article-class targets in scope: `pyimagesearch.com`, `simonwillison.net`,
`dev.to`, `www.reddit.com` (OP body + top-voted comment). YouTube is deferred:
it requires a transcript fetcher, not selector-based cleaning.

## Decisions

1. **Stage**: HTML primary (refetch + goquery selectors → HTML→Markdown
   conversion). Markdown fallback runs only when `note.SourceURL` is set
   but the fetch failed — the host is still known, so the rule still
   matches. Source-less notes (no `SourceURL`) cannot match any
   host-keyed rule and are passed through unchanged with a warning;
   the clean command leaves them untagged so a later run can pick them
   up if a `SourceURL` is added.
2. **Rules location**: per-domain YAML files, merged across three
   directories. Each file is keyed by its `domain` field; when the
   same `domain` appears in more than one directory, the
   higher-precedence layer's file wins wholesale (no per-field
   merging at load time).

   Search list, **highest precedence first**:

   1. `--rules-dir <path>` CLI flag, or `cleaner.rules_dir` config
      key when no flag is set.
   2. The `rules/` directory beside the loaded `config.yaml` (the
      "app rules" layer). For the committed repo `config.yaml` this
      is `<repo>/rules/`; for the global config at
      `~/.podcast/config.yaml` it is `~/.podcast/rules/`; for a
      file passed via `--config <path>`, it is `<dir-of-path>/rules/`.
   3. `~/.podcast/rules/` (the user's home rules, always included
      regardless of which config got loaded — handy when the user
      runs from a checkout but still wants their personal rules
      visible).

   This is the same shape Claude Code uses for layered settings/skills:
   one explicit override at the top, one project-or-app layer in the
   middle, one user-home layer at the bottom. Missing directories
   are skipped silently. The order is intentional — the app's own
   rules layer sits above the user's home layer, so a user
   experimenting in `~/.podcast/rules/` cannot accidentally shadow
   the rules a project-scoped checkout has chosen to commit. To
   override an app rule, the user puts a file with the same `domain`
   in their `--rules-dir` directory.

   Inside each directory, **a filename starting with `_` is a
   tombstone** that disables a rule for a given domain. The
   tombstone's `domain:` field (or, if the file is empty/unreadable,
   its basename minus the leading `_` and trailing `.yaml`) names
   the domain it suppresses. Effects across the layered merge:

   - The tombstone file itself never contributes a rule (no
     selectors are read from it; an empty body is fine).
   - During the low→high merge, encountering a tombstone for domain
     `D` **removes any rule for `D`** that earlier (lower-precedence)
     layers contributed and **prevents later layers from
     contributing** their `D` rule unless that later layer carries
     its own non-tombstone `D.yaml`. In other words: a tombstone
     masks `D` at its own layer and below; a higher layer can
     re-enable by shipping a regular `D.yaml`.
   - This makes the standard "drop the underscore to enable" idiom
     work both within a directory (rename `_D.yaml` → `D.yaml`) and
     across layers (a `_D.yaml` in `~/.podcast/rules/` suppresses a
     `D.yaml` shipped in `<dir-of-loaded-config>/rules/`).

   Loader behaviour: build one combined rule set by walking the
   list from lowest to highest. For each layer, first apply that
   layer's tombstones (drop suppressed domains from the in-progress
   set and mark them masked), then merge that layer's regular files
   (overriding earlier layers' rules per Decision 2). A regular
   rule for a previously-masked domain at the **current or higher**
   layer clears the mask and contributes normally; a regular rule
   at a lower layer that the merge already passed has no second
   chance.

   Malformed YAML is skipped with a logged warning so a single bad
   file cannot block `clean`. An **empty effective rule set is not
   an error** — it is the expected state on a fresh install. The
   cleaner still runs (subject to `cleaner.enabled`) and every
   target note exits via the `no_rule` passthrough; the interactive
   flow remains usable to author the first rule. `config doctor`
   prints the resolved list and per-layer rule count (zero is fine),
   plus any tombstones and which domain each one masks (and which
   layer's rule it suppressed, if any).
3. **Repairable rule failures**: do not auto-clean. The cleaner
   leaves the note unmodified (no `podcast:cleaned` tag, no body
   overwrite) and logs a warning that names the failure reason and
   suggests `podcast clean --interactive <note>`. The interactive
   trigger set covers every repairable case, not just unknown
   domains:
   - `no_rule` (no rule for this host yet) — UI seeds from empty.
   - `keep_no_match` (rule exists but every `html.keep` selector
     missed; typically a site redesign) — UI seeds from the existing
     effective rule so the user fixes only the broken selectors.
   - `validation_failed` (output cleared the rule but failed a
     validator) — UI seeds from the existing rule and names the
     failing validator.

   Non-repairable cases (`no_source_url`, forced-re-clean abort with
   no marker) do not open the UI; the user retries after a config
   or environment fix. Generate's behaviour against any uncleaned
   note is governed by the `--cleaned-only` selection flag (decision 8).
4. **Interactive UI**: three modes selectable per invocation:
   `--ui=lines` (numbered ranges), `--ui=tui` (Bubble Tea), `--ui=editor`
   (`$EDITOR` + diff). Default `lines` (no extra deps).
5. **LLM setup retained, unwired**: `internal/cleaner/llm.go`,
   `llm_test.go`, the existing `Cleaner` interface, and the
   `cleaner.endpoint` / `cleaner.model` / `cleaner.timeout_secs` /
   `cleaner.max_input_chars` / `cleaner.system_prompt` config keys all
   remain in the tree, untouched. The LLM cleaner is removed from the
   `cmd/generate` and `cmd/all` pipelines but is preserved as a building
   block for a future use case (summarising selected regions of an article
   — e.g. compressing code blocks that TTS reads poorly). To avoid touching
   working code, the heuristic cleaner uses its own dedicated interface and
   types rather than migrating the existing `Cleaner` interface.
6. **No shipped rules.** The repo does not include any rule files,
   active or disabled. Users author every rule themselves via
   `podcast clean --interactive` or by editing YAML directly. Schema
   examples live inline in the user-guide and as fixtures under
   `internal/articlecleaner/testdata/`, never under top-level
   `rules/`.

   The earlier "ship one disabled illustrative rule" idea is
   dropped: a committed `rules/` directory in the repo creates an
   `<dir-of-loaded-config>/rules/` layer collision in checkouts, and
   any committed selectors go stale when target sites redesign. The
   user-guide's inline schema doc covers the documentation need
   without either risk.

   The `_`-prefix-disables-a-file convention from Decision 2 still
   applies in user directories; users can park a draft rule by
   renaming with a leading `_` and re-enable it by removing the
   prefix.
7. **Command split + persistence**: cleaning is its own subcommand,
   `podcast clean`. It is **not** invoked from inside `podcast generate`.
   Cleaned content is persisted by **overwriting the source note body in
   Joplin** via the REST API and tagging the note `podcast:cleaned`. Joplin
   handles cross-device sync; no local cache layer.

   Backup behaviour:
   - **Default: no backup.** For HTML cleans (fetch succeeded, rule
     applied to fetched HTML), the original clipped body is overwritten
     in place. The original is recoverable via re-clean (`--force` will
     re-fetch the source URL).
   - **Mandatory backup on the markdown-only path.** When the cleaner
     applies `markdown_only` rules (fetch failed but the host has a
     rule), `--backup` is **forced on** regardless of CLI flags or
     config. Reason: the input to a markdown-only clean is the current
     Joplin body, and overwriting it destroys the only copy of the raw
     content — `--force` on a later run would re-fetch, but the fetch
     already failed once and may keep failing, and the user cannot
     refine the rule against the original input. Forcing the backup
     keeps the raw body recoverable in Joplin (synced across devices)
     for free. The backup is named, tagged, and linked exactly as for
     opt-in backups (see next bullet). The user is informed in the
     log line that a backup was created because the path was
     markdown-only.
   - **`--backup` flag** on `podcast clean`: before the overwrite, the
     cleaner creates a duplicate Joplin note in the same notebook with
     the original body verbatim, the title prefixed `[raw] `, and a
     **scrubbed tag set**. The duplicate carries exactly one tag,
     `podcast:raw-backup`. All workflow tags are stripped from the
     duplicate so it never re-enters any pipeline:
     - `podcast:queued` is stripped — backups must not be re-cleaned.
     - `podcast:cleaned` is stripped — backups must not be picked up
       by `generate`.
     - `podcast:published` is stripped — backups must not appear in
       feed or publish runs.
     - Any other configured workflow tag (the values of
       `cleaner.cleaned_tag`, `cleaner.raw_backup_tag`, plus the
       existing select/queued/published tag names from the Joplin
       client config) is stripped.
     - **Non-workflow tags on the source are preserved** verbatim
       (user-organisation tags, notebooks, etc.).

     The link from cleaned → backup is recorded as a single-line
     **HTML comment appended at the end of the cleaned body**, of the
     exact form:

     ```
     <!-- podcast:raw-backup-id=<backup-note-id> -->
     ```

     HTML comments are valid Markdown and ignored by typical renderers.
     `markdown.Parse` is extended (cheap addition) to strip HTML
     comments before TTS so the marker is never spoken. The marker is
     body-local, travels with the note through Joplin sync, and is
     trivial to scan for in a future `podcast restore` tool. No tags
     encode data; no extra metadata schema.
   - `cleaner.save_artifacts` (existing local-FS behaviour) is unchanged
     and orthogonal to `--backup`; either, both, or neither may be in
     effect on a given run.
   - Re-cleaning a note already tagged `podcast:cleaned` is a no-op
     unless `--force` is passed. With `--force`, the cleaner re-fetches
     the source URL fresh — the current Joplin body is already cleaned
     and **must not** be fed back into either the HTML or the
     markdown-only path. Fail-closed rules for `--force` when the
     re-fetch fails:
       i.  If the cleaned body carries a raw-backup marker
           (`<!-- podcast:raw-backup-id=<id> -->` from a previous
           `--backup` or forced markdown-only clean), the cleaner
           **resolves the marker, loads the backup note's body**, and
           uses that as the input to the markdown-only path. The
           freshly cleaned body is written back to the original
           cleaned note and the backup duplicate is left untouched
           (re-cleaning does not consume the backup; it stays available
           for any future restore).
       ii. If no marker is present, the cleaner has no safe input to
           operate on (the live body is already cleaned and feeding it
           through `markdown_only` would double-strip and corrupt the
           note). The forced re-clean **fails with a clear error**:
           `"forced re-clean: fetch failed and no raw-backup marker on
           note; original body is unrecoverable, will not double-strip
           the cleaned body"`. No Joplin write, no tag change. The user
           can retry later when the source URL is reachable, or supply
           a fresh raw body manually.
     **Invariant**: a backup note's body is *always* the raw input
     to a clean — never the cleaned output of a clean. Restore via
     marker is only safe under that invariant. Anywhere the plan
     creates or updates a backup, the body written is the
     pre-rule-application content (Joplin body for first cleans, or
     HTML→Markdown of the freshly fetched HTML for re-fetched
     cleans). The live (already-cleaned) body of the source note is
     never copied into a backup.

     **One backup per source note.** The marker links a source note
     to a single dedicated backup. New backup activity for that
     source either creates the backup (when no marker exists) or
     updates the existing backup's body in place (when a marker
     exists). This keeps the marker stable, avoids note
     proliferation, and trivialises restore semantics.

     `--force --backup` behaviour by branch (matches Cleaning
     pipeline step 8):
     - Re-fetch succeeded → the cleaner already converted the fresh
       HTML to markdown for `markdown_post`; the **raw markdown
       conversion** of that fetched HTML (i.e. `html-to-markdown` on
       the unmodified document, before any `html.keep` / `html.strip`
       /  `markdown_post`) is the snapshot the backup needs. If a
       marker exists, the existing backup's body is **updated** to
       that fresh raw markdown; if no marker exists, a new backup
       is created with that fresh raw markdown and the marker is
       written. In neither case is the live cleaned body copied.
     - Re-fetch failed and marker-restored body was used → markdown-
       only branch ran against the existing backup's body; the
       existing duplicate is reused as-is, **its body is not
       touched** (it is already raw and is the very thing that just
       served as input). The marker on the freshly cleaned body is
       rewritten to the same backup ID so the link survives.
     - Re-fetch failed and no marker → clean aborts (see ii above);
       no backup activity either way.
   - The `podcast:cleaned` tag is the source-of-truth signal that
     `generate` reads.
   - Dry-run mode (`--dry-run`) prints the unified diff between current
     body and proposed cleaned body; no Joplin write, no tag change, no
     backup.
8. **`generate` selection flag**: a new flag `--cleaned-only` (config
   key `generate.cleaned_only`, default `false`) controls which notes
   `generate` picks up from Joplin:
   - `false` (**default**): process every note tagged `podcast:queued`
     — the mix of already-cleaned and still-uncleaned. For each note
     that lacks `podcast:cleaned`, log a warning naming the note and
     proceed with whatever body Joplin holds.
   - `true`: process only notes tagged **both** `podcast:queued` **and**
     `podcast:cleaned`. Uncleaned queued notes are silently skipped
     (they are not failures, just deferred to the next clean run).

   `generate` is otherwise a pure consumer of Joplin notes. It
   **never** cleans, fetches, or invokes the article cleaner — even
   indirectly. Users wanting an inline clean+generate flow run
   `podcast all` (which chains `clean → generate → feed → publish`) or
   script `podcast clean --queued && podcast generate`. There is no
   `auto` mode: keeping cleaning out of `generate` is a structural
   property, not a configuration choice.

   `generate` no longer accepts `--noclean` at all. Scripts using it
   break in this release; this is intentional and documented in
   `docs/user-guide.md` and the changelog.
9. **`podcast all` chain semantics**: the chain is
   `clean → generate → feed → publish`. By default, `all` invokes
   `generate` with `--cleaned-only=true` so audio is produced **only**
   for notes the cleaner actually wrote back. Notes that the cleaner
   left untouched (`no_rule`, `no_source_url`, `keep_no_match`,
   validation failure, forced-re-clean abort, fetch failure with no
   rule, etc.) are silently skipped by `generate` for that run; the
   user fixes them with `podcast clean --interactive` (or by adding a
   rule, or by re-running once the source URL is reachable) and
   re-runs `all`.

   Two flags on `podcast all` adjust the chain:
   - `--noclean`: skip the `clean` step entirely. `generate` still
     runs in cleaned-only mode by default, so notes already tagged
     `podcast:cleaned` from earlier runs are processed and the rest
     are skipped.
   - `--include-uncleaned`: invert generate's selection so that every
     `podcast:queued` note is processed (cleaned + uncleaned mix).
     The warning per uncleaned note from `lenient`-style behaviour
     is emitted as before. **This is not the same as the pre-rewire
     all-in-one behaviour**: after Phase 4, `generate` no longer
     fetches source URLs, so uncleaned notes feed TTS from the
     stale clipped Joplin body, not from a freshly fetched article.
     The flag exists to let users force audio out of every queued
     note regardless of cleaning state, accepting the noisier output
     that comes with it. Users who want fetched-but-uncleaned
     content must run `podcast clean` (which fetches and writes
     cleaned bodies via the heuristic path); there is intentionally
     no fetch-without-clean mode.

   The two flags compose: `all --noclean --include-uncleaned` skips
   cleaning and feeds every queued note to TTS. `--noclean` alone
   skips cleaning but still filters to already-cleaned notes.

   `--noclean` is preserved on `all` to honour the existing CLI
   contract for that command.

## Architecture

### Package layout

A separate package, `internal/articlecleaner`, hosts the new code so the
existing `internal/cleaner` package (LLM + interface + validators + stats)
stays untouched and available for future summarisation work.

| Path                                       | Role                                              |
|--------------------------------------------|---------------------------------------------------|
| `internal/articlecleaner/articlecleaner.go`| `ArticleCleaner` interface, `Input`, `Result`     |
| `internal/articlecleaner/heuristic.go`     | `HeuristicCleaner` impl                           |
| `internal/articlecleaner/rules/`           | YAML rule loader, struct, host matcher            |
| `internal/articlecleaner/interactive/`     | UI strategies (lines, tui, editor)                |
| `internal/articlecleaner/noop.go`          | pass-through impl                                 |
| `internal/articlecleaner/validate.go`      | minimal validators if needed (NonEmpty)           |
| `internal/fetcher/fetcher.go`              | adds `FetchHTML(ctx, url) (string, error)`        |
| `cmd/clean.go`                             | new `podcast clean --interactive` command         |

Untouched, dormant: `internal/cleaner/*` (LLM cleaner, `Cleaner` interface,
NoOp, Stats, validators). No imports from the new pipeline. Available for a
later "summarise this region" feature.

**Path convention used throughout this plan**: every reference to a
heuristic-pipeline component (rules loader, host matcher, fixtures,
interactive UI, fetcher additions invoked by the heuristic path, tests)
lives under `internal/articlecleaner/...`. Every reference to
`internal/cleaner/...` is deliberate and refers only to the dormant LLM
package. If any later section appears to place new heuristic code under
`internal/cleaner`, treat it as a documentation bug — the implementation
goes under `internal/articlecleaner`.

### Interface

New, in `internal/articlecleaner`:

```go
type Input struct {
    SourceURL string // empty if note has no source URL
    HTML      string // empty if not fetched
    Markdown  string // raw markdown for the cleaner to consume; empty when
                     // there is no safe markdown input (e.g. a forced re-clean
                     // with a successful re-fetch — only the HTML branch may run)
    LiveBody  string // current Joplin body of the source note, captured
                     // before any cleaning. Output on every passthrough /
                     // failure path equals LiveBody, so a failed clean
                     // never proposes an empty body or alters the note.
}

// Path identifies which branch of HeuristicCleaner produced Output.
// The command layer uses this to decide whether backup is forced
// (PathMarkdownOnly) or whether to skip the Joplin write entirely
// (PathPassthrough).
type Path string

const (
    PathHTML         Path = "html"          // HTML keep/strip then HTML->Markdown
    PathMarkdownOnly Path = "markdown_only" // markdown_only rules applied
    PathPassthrough  Path = "passthrough"   // no rule / no source URL / keep_no_match / validation failed: Output == Input.LiveBody (note left unchanged)
)

type Result struct {
    Output        string
    Path          Path          // which branch ran; always set
    UsedFallback  bool          // true iff Path == PathPassthrough
    FailureReason string        // "no_rule", "no_source_url", "keep_no_match", "validation_failed", ""
    RuleApplied   string        // domain key of the rule used, or ""
    Duration      time.Duration
}

type ArticleCleaner interface {
    Clean(ctx context.Context, in Input) (Result, error)
}
```

Naming differs from `internal/cleaner.Cleaner` deliberately to keep the
two worlds isolated. `ArticleCleaner` is called only from `cmd/clean.go`;
`cmd/generate.go` does not import `internal/articlecleaner` at all and
does not invoke any cleaner. The LLM `Cleaner` is no longer constructed
in either command. `internal/markdown.ParseWithCleaner` is dropped from
the call path: `cmd/clean.go` invokes `ArticleCleaner` directly and
writes the result to Joplin; `cmd/generate.go` reads the persisted note
body and calls plain `markdown.Parse`. The helper itself remains in the
package only to keep the dormant test scaffolding compiling and is not
referenced from any command.

### Rule schema

```yaml
# rules/<host>.yaml
domain: pyimagesearch.com
match:
  hosts:
    - pyimagesearch.com
    - www.pyimagesearch.com
  path_regex: ""               # optional; matches URL path
html:
  keep:                         # first selector that matches becomes the root.
                                # If keep is empty: whole document is kept.
                                # If keep is non-empty and NONE match:
                                # explicit failure (no write, no tag).
    - "article.entry-content"
    - "main article"
  strip:                        # applied within the kept root
    - ".sharedaddy"
    - ".jp-relatedposts"
    - "nav"
    - "aside"
    - "figure.wp-caption .wp-caption-text"
markdown_post:                  # applied after HTML→Markdown conversion
  strip_lines:
    - "^Subscribe to.*"
    - "^Click here to download.*"
  strip_blocks:
    - between: ["^## Related Posts", "^## "]   # heading-anchored ranges
markdown_only:                  # used when SourceURL is set but the fetch failed; rule selection still uses the host
  strip_lines:
    - "^Share this:.*"
  strip_blocks:
    - between: ["^Tags:", "^---"]
```

`markdown_post` and `markdown_only` use the same shape; the former runs
after HTML conversion, the latter on the raw Joplin body. Both are simple
Go regex (`regexp.MustCompile`), anchored as written.

### Rule loader

`internal/articlecleaner/rules` exposes:

```go
type Rule struct { ... }                  // mirror of YAML schema
type Set struct {
    rules    []Rule
    byHost   map[string]*Rule             // exact host → effective rule
    sources  map[string]string            // domain key → directory it came from
}

// Load reads *.yaml from each directory in dirs and merges into one Set.
// dirs is ordered low → high precedence: when the same `domain` key
// appears in multiple directories, the entry from the higher-precedence
// directory replaces the earlier one wholesale (no per-field merging).
// Missing directories are skipped. Malformed YAML files are skipped with
// a logged warning so a single bad user rule cannot block generate.
func Load(dirs []string) (*Set, error)

// Match returns the effective rule for rawURL, or nil if no rule matches.
// Resolution: exact host match first, then any rule whose match.hosts
// contains the host, with optional path_regex narrowing.
func (s *Set) Match(rawURL string) *Rule
```

The caller (`cmd/cleaner.go` factory) builds `dirs` in low→high
precedence order, matching the loader contract: `~/.podcast/rules/`
→ `<dir-of-loaded-config>/rules/` → `--rules-dir` /
`cleaner.rules_dir`. The arrow direction reads as
"earlier entries are overridden by later entries"; the last entry on
the list (`cleaner.rules_dir` when set) wins on conflict. The factory
drops empty / unset entries before the call. `Set.sources` lets
`config doctor` report which layer contributed each rule.

### Cleaning pipeline (`podcast clean`)

`cmd/clean.go` is the only place cleaning runs. `generate` never invokes
the cleaner. For each target note:

1. **Skip-if-cleaned check.** If the note carries the `podcast:cleaned`
   tag and `--force` is not set, skip with an info-level log line.
2. **Fetch.** If `note.SourceURL` is set, call
   `fetcher.FetchHTML(ctx, url)` — raw HTML, no Readability.
3. **Resolve markdown input.** This step decides what feeds the
   markdown-only path if HTML is empty. Behaviour depends on whether
   the run is forced:
   - **Non-forced first clean.** `note.Body` is the original clipped
     content; use it as `Input.Markdown`. Fetch is best-effort: failure
     simply routes through the markdown-only branch in step 5.
   - **`--force` re-clean.** `note.Body` is already cleaned and **must
     not** be used as markdown input. Behaviour:
     - If the re-fetch in step 2 succeeded, `Input.Markdown` is left
       empty for safety; only the HTML branch can run.
     - If the re-fetch failed and the cleaned body carries a
       `<!-- podcast:raw-backup-id=<id> -->` marker, fetch the backup
       note via the Joplin client and use **its** body as
       `Input.Markdown`. Log the recovery
       (`forced re-clean: restored raw body from backup <id>`).
     - If the re-fetch failed and there is no marker, abort the clean
       for this note with the error described in Decision 7
       (no double-strip, no overwrite, no tag change). Continue with
       the next target note; record the failure in the run summary.
4. **Build input.** `Input{SourceURL, HTML, Markdown: <resolved above>, LiveBody: note.Body}`.
   `LiveBody` is the current Joplin body of the source note, always
   set, independent of `Markdown`. Failure paths return
   `Output = LiveBody` so the note never gets proposed as empty even
   when `Markdown` was deliberately blanked in step 3.
5. **Heuristic clean.** `HeuristicCleaner.Clean(ctx, in)`:
   - If `in.SourceURL == ""`: source-less note. No host to match.
     `UsedFallback=true`, `FailureReason="no_source_url"`,
     `Output=in.LiveBody`. Log a warning. **No Joplin write, no
     tag set.**
   - Otherwise `rule := ruleSet.Match(in.SourceURL)`:
     - If `in.HTML != ""` and `rule != nil`:
       a. Parse with goquery.
       b. Reduce document to the first matching `html.keep` selector.
          - When `rule.html.keep` is empty, the whole document is kept.
          - When `rule.html.keep` is non-empty but **no selector matches**,
            this is an explicit cleaner failure: `UsedFallback=true`,
            `FailureReason="keep_no_match"`, `Output=in.LiveBody`.
            Log a warning naming the host, listing the non-matching
            selectors, and pointing at `podcast clean --interactive`
            (which seeds the UI from this rule, per Decision 3).
            **No Joplin write, no tag set, no backup, no MD-fallback
            attempt** — falling through to `markdown_only` against the
            full HTML-derived text would be just as wrong as keeping
            the entire page.
       c. Remove all `html.strip` selectors within.
       d. Convert to markdown via `JohannesKaufmann/html-to-markdown`.
       e. Apply `markdown_post` rules.
     - Else if `in.HTML == ""`, `rule != nil`, and `in.Markdown != ""`
       (non-forced fetch failure with a known host, or a forced
       re-clean where step 3 restored the raw body from a backup
       marker): apply `markdown_only` rules to `in.Markdown`.
     - Else (no rule for this host, or forced re-clean with no HTML
       and no restored markdown — already aborted in step 3):
       `UsedFallback=true`, `FailureReason="no_rule"`,
       `Output=in.LiveBody`. Log a warning naming the host and
       pointing at `podcast clean --interactive`. **No Joplin write,
       no tag set** — the note is left exactly as it was.
6. **Validate.** Run validators (NonEmpty, MinWords, Unchanged where
   appropriate). On validator failure, set `UsedFallback=true`,
   `FailureReason="validation_failed"`, `Output=in.LiveBody`, and
   record the failing validator's name. **No write, no tag.**
7. **Diff and confirm.** When `--dry-run` is set, print the unified
   diff and stop. Without `--dry-run`, the run is non-interactive by
   default. When `--interactive` is passed, the UI opens for every
   **repairable rule failure** in the trigger set defined in
   Decision 3 and implemented in Phase 7 (`no_rule`,
   `keep_no_match`, `validation_failed`). The UI is seeded as
   described in Decision 3, the user edits and accepts, the cleaner
   re-runs against the same note, and steps 8–10 continue against
   the new result. Non-repairable failures (`no_source_url`,
   forced-re-clean abort) never open the UI even with
   `--interactive`. Re-open is bounded by
   `cleaner.interactive_max_attempts` (default 3).
8. **Backup (opt-in or forced).** Persist the **raw input** the
   cleaner consumed in step 5 to a Joplin note tagged
   `podcast:raw-backup`. There is at most one backup per source
   note; the marker on the cleaned body links them. The body of the
   backup is always the raw input — never the cleaned output.

   The "raw input" recorded depends on the branch in step 5:
   - PathHTML (fetch succeeded): `html-to-markdown` of the **freshly
     fetched HTML before any `html.keep` / `html.strip` /
     `markdown_post`** — i.e. the same conversion as the normal path
     applied to the unmodified document.
   - PathMarkdownOnly (fetch failed, marker-restored input from step
     3): the existing backup's body, unchanged. It already is the
     raw input that fed step 5.
   - PathMarkdownOnly (fetch failed, non-forced first clean): the
     pre-overwrite Joplin body (the original web-clipped content).

   Tag set on a newly created backup: every workflow tag
   (`podcast:queued`, the configured `cleaner.cleaned_tag`, the
   configured `cleaner.raw_backup_tag` itself, `podcast:published`,
   plus the select/published tag names from the Joplin client
   config) is stripped from the source's tags; non-workflow tags
   are preserved; `cleaner.raw_backup_tag` is added.

   Backup activity is gated by an OR of these conditions:
   - `--backup` is set (or `cleaner.backup_default: true`), **or**
   - the cleaner used the markdown-only path in step 5 against a
     fresh raw body — i.e. a non-forced clean whose fetch failed
     but the host had a rule. This is mandatory because overwriting
     consumes the only copy of the raw body the cleaner had —
     `--force` cannot recover it on a later run if the fetch keeps
     failing.

   When activity is gated on, the operation is one of:
   - **Create** a new backup note with the raw-input body, title
     `[raw] <original title>`, parent notebook = source's notebook,
     scrubbed tag set as above. Then write the
     `<!-- podcast:raw-backup-id=<new-id> -->` marker onto the
     cleaned body before step 9's PUT.
   - **Update** the existing backup note's body in place (via
     `UpdateNoteBody`) when a marker is present. Title, notebook,
     and tags on the backup are not touched. The marker on the
     cleaned body is rewritten with the same ID so the link is
     preserved across re-cleans.

   This is the **one backup per source note** rule that keeps the
   marker stable and prevents the marker from ever pointing at
   already-cleaned content.

   Specific outcomes for `--force --backup`:
   - Re-fetch succeeded → update existing backup body to fresh raw
     markdown (or create when no marker exists). Body is the raw
     `html-to-markdown` of the fetched HTML, never the live cleaned
     body.
   - Re-fetch failed + marker-restored body used → no body change
     to the backup; marker rewritten on the new cleaned body with
     the same ID.
   - Re-fetch failed + no marker → step 3 already aborted; never
     reaches step 8.

   The log line for a forced backup states the reason
   (`backup forced: markdown-only path`).
9. **Write back to Joplin.**
   a. **Preserve / refresh the backup marker.** The cleaned text
      coming out of step 5/`markdown_post` never contains a marker
      (the cleaner runs on raw input, not on a body that already
      had one). Determine the marker that must end up on the
      written body, in this order of precedence:
        - If step 8 created a new backup or updated an existing one,
          use the resulting backup ID.
        - Else, if the **pre-overwrite Joplin body** (captured before
          step 2) carried a `<!-- podcast:raw-backup-id=<id> -->`
          marker, use that ID. This is the case the reviewer flagged:
          a successful re-clean without `--backup` must not orphan
          the backup that an earlier run created. The existing marker
          is re-appended to the new cleaned body verbatim.
        - Else, no marker is appended (note has never had a backup;
          this is fine, `--force` recovery simply has nothing to
          restore from on a future fetch failure, exactly as
          documented).
      The single line `<!-- podcast:raw-backup-id=<id> --> ` is
      appended at the end of the cleaned body, separated from the
      preceding content by a single blank line.
   b. PUT the resulting body to the source note via the Joplin REST
      API. Add the `podcast:cleaned` tag. The note remains tagged
      `podcast:queued` (or whatever it had); tag changes are purely
      additive at this step.

   This rule guarantees the invariant **"a source note has at most
   one backup, and the marker either points at it or is absent"**
   across every clean operation, including re-cleans that did not
   themselves perform any backup activity.
10. **Save local artifacts.** When `cleaner.save_artifacts` is true,
    write `<output.dir>/raw/<note-id>.md` (pre-clean body) and
    `<output.dir>/cleaned/<note-id>.md` (post-clean body) for offline
    inspection. Independent of `--backup`.

### Generate pipeline (`podcast generate`)

`cmd/generate.go` is a pure consumer of Joplin notes. It does **not**
fetch, **not** clean, and **not** invoke any code path that does
either. Selection is the only behavioural knob.

1. Resolve the note set:
   - When `--cleaned-only=false` (default), list notes tagged
     `podcast:queued`. The set is a mix of cleaned and uncleaned.
   - When `--cleaned-only=true`, list notes tagged with **both**
     `podcast:queued` and `podcast:cleaned`. Uncleaned notes never enter
     the loop.
2. For each note in the resolved set:
   a. Read body and tags from Joplin.
   b. If `--cleaned-only=false` and the note lacks `podcast:cleaned`,
      log a warning naming the note (and its host, when `SourceURL` is
      set). Proceed regardless.
   c. `markdown.Parse(note.Body)` → article struct. The body is
      whatever Joplin currently holds — already-cleaned body for tagged
      notes, the original clipped body for untagged ones.
   d. TTS as before.

There is intentionally no inline-clean mode. Keeping cleaning out of
`generate` is a structural decision: it removes the class of bug where
`generate` writes a cleaned body to Joplin but then generates audio
from the stale pre-clean body it already loaded into memory. Users
wanting the previous all-in-one behaviour run `podcast all` (which
chains `clean → generate → feed → publish`) or script
`podcast clean --queued && podcast generate`.

The fetcher is no longer called from `generate`. Fetch happens only
inside `clean`, since the result is already persisted in Joplin.

### Interactive command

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

## Configuration

```yaml
cleaner:
  enabled: true               # master switch; default true unconditionally. Independent of rule-count discovery so a fresh install with zero rules can still run `podcast clean --interactive` to author its first rule. Setting false short-circuits `clean` to a no-op (clean exits 0 with a log line; generate's selection flag still works against whatever happens to already carry podcast:cleaned).
  rules_dir: ""               # optional explicit override directory; same effect as --rules-dir. Sits at the top of the three-layer merge (highest precedence). Does not replace the lower layers; CLI flag wins per-invocation.
  save_artifacts: false       # write <output.dir>/raw/<id>.md and cleaned/<id>.md alongside the run; orthogonal to --backup
  backup_default: false       # default value of --backup on `podcast clean`; CLI flag still wins per-invocation
  cleaned_tag: "podcast:cleaned"      # tag set on the source note after a successful clean
  raw_backup_tag: "podcast:raw-backup" # tag set on the duplicate Joplin note when --backup is used
  interactive_max_attempts: 3 # cap on how many times `clean --interactive` may re-open the UI per note before giving up (prevents loops on malformed rules)

generate:
  cleaned_only: false         # false = process all podcast:queued notes (mix of cleaned + uncleaned, warns for uncleaned); true = process only notes tagged both podcast:queued and podcast:cleaned. CLI --cleaned-only wins per-invocation.
```

The full rule-directory search list is built unconditionally;
`cleaner.rules_dir` only adds a layer on top of it.

Tag names are configurable so users with conflicting tag schemes can adapt;
defaults match the existing `podcast:queued` / `podcast:published`
convention.

`config doctor` reports:
- the ordered list of rule directories (skipping ones that don't exist)
- per directory: rule count and which `domain` keys it contributed
- effective rule count after merge, plus any `domain` keys overridden by a
  higher-precedence layer
- per-queued-note: rule matched (and which layer) / "no rule" warning with
  host
- per-queued-note: whether `podcast:cleaned` is set, so the user can see
  what `generate` will pick up under each `--cleaned-only` setting

## Phases (TDD per AGENTS.md)

### Phase 1 — Unwire the LLM cleaner from `generate` and `all` (first commit)
The LLM article cleaner branch has already been merged to `main`. Before
introducing the new architecture, the LLM cleaner is removed from
`generate` and `all`. This is purely subtractive: the fetcher path and
all `internal/cleaner/*` code stay in tree.

The fetcher path (`fetcher.enabled`, `note.SourceURL` refetch) is **not**
touched in this phase. Fetcher behaviour in `generate` is preserved
exactly as shipped; only the LLM cleaning step that runs after fetch is
removed. After Phase 1 the `generate` pipeline is:

```
note → (fetcher.Fetch when SourceURL set) → markdown.Parse → TTS
```

i.e. the same as today minus the cleaner step. Phase 2 introduces the
`clean` command and shifts fetch out of `generate` once cleaned bodies
live in Joplin.

- Remove the LLM cleaner construction and `cleanerAdapter` wiring from
  `cmd/generate.go`, `cmd/all.go`, and `cmd/cleaner.go`. Keep the fetcher
  parameter and call site in `runGenerateAssets` unchanged — fetched HTML
  is still used as the body input. The output of `fetcher.Fetch` flows
  straight into `markdown.Parse` (no cleaner in between).
- Leave `internal/cleaner/*` (`cleaner.go`, `llm.go`, `llm_test.go`,
  `noop.go`, `stats.go`, `validate.go` and their tests) intact and
  unreferenced by `cmd/`. The package is dormant, reserved for future
  region-summarisation work. Add a package doc comment stating this.
- Keep `cleaner.endpoint` / `cleaner.model` / `cleaner.timeout_secs` /
  `cleaner.max_input_chars` / `cleaner.system_prompt` / `cleaner.save_artifacts`
  config keys defined; `config doctor` either skips them or reports them as
  "reserved (not currently used)".
- **`--noclean` on `generate`**: removed in this phase. This is a
  deliberate CLI break. Without a cleaner step in `generate`, the flag
  has nothing to disable, and Phase 2 re-shapes `generate` around a
  different concept (`--cleaned-only`). Document the break in the
  changelog and `docs/user-guide.md`.
- **`--noclean` on `all`**: kept and remains a no-op in this phase
  (there is no clean step to skip yet). The flag's semantics are
  redefined in Phase 2 ("skip the `clean` step in the chain"). Keeping
  it registered avoids a transient CLI break that would otherwise be
  re-paved one commit later.
- Leave `fetcher.*` config keys and behaviour untouched. No regression
  in source-URL fetching.
- Update `internal/markdown.ParseWithCleaner` callers to use plain
  `markdown.Parse` again. The helper itself is kept (still exercises the
  fallback path for tests) but no longer invoked from `cmd/`.
- Update tests in `cmd/` and `internal/markdown` that asserted cleaner
  invocation; coverage stays ≥ 85%. Fetcher tests stay as-is.
- Update `docs/user-guide.md` and `docs/developer-guide.md`: drop the
  cleaner step from pipeline diagrams and prose; the fetcher description
  stays. Note the `generate --noclean` removal. Mark the LLM cleaner as a
  planned future feature (region-summarisation).

### Phase 2 — HTML heuristic cleaner core
- Create `internal/articlecleaner` package with `ArticleCleaner`
  interface, `Input`, `Result` (including the `Path` enum:
  `PathHTML`, `PathMarkdownOnly`, `PathPassthrough`), and
  `NoOpCleaner` (always returns `Path: PathPassthrough`).
- `internal/articlecleaner/rules`: schema, loader, host matcher, tests.
- `internal/fetcher`: add `FetchHTML` (raw HTML, no Readability), tests
  with fixture server. Existing `Fetch` (text via Readability) stays for
  any callers; this phase introduces the new method only.
- `internal/articlecleaner/heuristic.go`: HTML keep/strip + HTML→Markdown
  + `markdown_post`. Unit tests against captured fixtures for the top
  three article hosts (`pyimagesearch.com`, `simonwillison.net`,
  `dev.to`). Additional unit tests cover the
  `html.keep`-no-match failure path: a fixture whose DOM does not
  contain any of the rule's `keep` selectors must produce
  `UsedFallback=true`, `FailureReason="keep_no_match"`, no Joplin
  write, no tag, and no backup. A second test confirms the
  `keep`-empty case still keeps the whole document (intentional
  fallback for hosts without a precise root selector).
- Add Joplin client methods needed by `clean`:
  `UpdateNoteBody(ctx, id, body string) error` (used both to write
  cleaned bodies back to source notes and to refresh the body of an
  existing backup with new raw markdown),
  `CreateBackupNote(ctx, sourceID string, body string, opts BackupOpts) (newID string, err error)`
  where `BackupOpts` carries `TitlePrefix string`,
  `StripTags []string` (workflow tag names to remove from the copy
  of the source's tags), and `AddTags []string` (tags to add —
  typically just `cleaner.raw_backup_tag`). Implementation reads the
  source note's title and tags (not its body — caller supplies the
  raw body), creates a new note in the source's parent notebook with
  the supplied raw body, prefixed title, and `(sourceTags - StripTags) ∪ AddTags`.
  This shape makes it impossible for the call site to accidentally
  copy the source's live body (which on a forced re-clean would
  already be cleaned) into the backup. Tests against the existing
  `httptest`-based Joplin fake cover: source carrying
  `podcast:queued`, `podcast:cleaned`, `podcast:published`, plus a
  user tag → backup ends up with only the user tag plus
  `podcast:raw-backup`; source carrying no workflow tags → backup
  ends up with the user tags plus `podcast:raw-backup`; source
  already tagged `podcast:raw-backup` (defensive) → backup has it
  exactly once. Plus a test that supplying a body to
  `CreateBackupNote` always wins over the source's body (i.e. the
  caller cannot accidentally inherit the source's current body).
- No shipped rules (per Decision 6). Repo intentionally does not
  include a `rules/` directory. User-guide schema examples are
  inline; tests use fixtures under
  `internal/articlecleaner/testdata/`.
- The rules loader treats `_<name>.yaml` as a **tombstone** that
  masks the named domain across the layered merge (per Decision 2).
  The tombstone file itself never contributes selectors (an empty
  body is acceptable). Tests cover:
  - enabled-only file (`example.com.yaml`) → loads normally;
  - tombstone with no other layer carrying that domain → no
    contribution; `config doctor` lists the tombstone;
  - tombstone in higher layer + enabled in lower layer →
    lower-layer rule is masked, no rule for that domain in the
    effective set;
  - tombstone in lower layer + enabled in higher layer →
    higher-layer rule clears the mask and contributes;
  - tombstone in same directory as enabled-with-the-same-domain
    file → the tombstone wins for that layer (the enabled
    sibling is treated as if removed; users wanting to keep both
    must pick one), with a logged warning so the conflict is not
    silent;
  - tombstone whose `domain:` field disagrees with the basename →
    the `domain:` field wins (basename is only used as a fallback
    when the file is empty/unreadable).
  `config doctor` lists tombstones with the domain each one masks
  and the layer that produced the now-suppressed rule, if any.
- The rules-directory factory builds `dirs` in the canonical order
  (`~/.podcast/rules/` → `<dir-of-loaded-config>/rules/` →
  `--rules-dir` / `cleaner.rules_dir`), reading the loaded config
  path from Viper's `ConfigFileUsed()`. Tests cover four scenarios:
  no `--rules-dir`, no global config, no app rules → only the
  user-home layer present (skipped if missing); repo checkout with
  `./config.yaml` loaded → app layer = `./rules/`; global config
  loaded from `~/.podcast/config.yaml` → app layer collapses with
  the user-home layer (the loader detects identical paths and
  walks the directory once); `--rules-dir <path>` → top layer
  added.
- **Fresh-install / empty-rule-set bootstrap test**: the loader
  returns a non-error empty `Set` when every layer is missing or
  empty, and the heuristic cleaner still constructs cleanly with
  that `Set`. `cleaner.enabled` defaults to `true` regardless of
  rule count, so `podcast clean --interactive` is usable to author
  the very first rule. A zero-rule cleaner Run on a single test
  note returns `Path == PathPassthrough`,
  `FailureReason == "no_rule"`, no Joplin write, no tag.
  `cleaner.enabled = false` short-circuits the cleaner before any
  rule lookup; tests assert `clean` exits 0 with a log line and
  performs no fetch and no write.

### Phase 3 — `podcast clean` command
- New `cmd/clean.go` Cobra command. Flags: `--queued | <note-id>`,
  `--force`, `--backup`, `--dry-run`, `--save-artifacts` (overrides
  config), `--interactive`, `--ui=lines|tui|editor`,
  `--rules-dir <path>` (per-invocation override of
  `cleaner.rules_dir`; sits at the top of the layer chain).
- Implement the cleaning pipeline as described in the
  "Cleaning pipeline (`podcast clean`)" section: skip-if-cleaned, fetch,
  heuristic clean, validate, optional backup, Joplin write-back, tag,
  optional local artifacts.
- Tests: end-to-end against the Joplin fake covering: first clean,
  re-clean without `--force` (no-op), `--force` (re-fetches), `--backup`
  (duplicate created), `--dry-run` (no writes), no-rule (no tag).

### Phase 4 — `podcast generate` rewired around cleaned bodies
- Add `--cleaned-only` boolean flag plus `generate.cleaned_only` config
  key (default `false`).
- Implement the two selection modes per the "Generate pipeline"
  section.
- `generate` does not import `internal/articlecleaner` at all; the
  package boundary enforces the "no inline cleaning" rule.
- **Remove the fetcher call from `runGenerateAssets`.** Fetch is now
  exclusively a `clean` concern; once a note is cleaned, its body in
  Joplin is the input. Drop the `f fetcher.Fetcher` parameter from
  `runGenerateAssets` and `runGenerate`. Keep `internal/fetcher` itself
  (still used by `cmd/clean.go`) and its config keys (no breaking
  config changes).
- Update `cmd/all.go`:
  - Chain becomes `clean → generate → feed → publish`.
  - **`generate` is invoked with `--cleaned-only=true` by default**,
    so notes the cleaner left uncleaned for any reason (`no_rule`,
    `no_source_url`, `keep_no_match`, validation failure, forced-
    re-clean abort) do not produce audio in the same run.
  - `--noclean`: skip the `clean` step. Selection stays cleaned-only
    by default.
  - `--include-uncleaned`: pass `--cleaned-only=false` to `generate`.
    Takes every queued note through TTS regardless of cleaning
    state, **using whatever body Joplin currently holds** — no
    fetcher call from `generate`, so uncleaned notes are TTS'd from
    the stale clipped body. This is intentionally not the same as
    the pre-rewire all-in-one behaviour (which fetched fresh content
    inside `generate`); users wanting fetched content for an
    uncleaned-but-fetched output must run `podcast clean` and
    accept whatever the heuristic path produces, or skip the flag.
  - The two flags compose; both are pure selection knobs on the
    chain, never on the cleaner itself.
- Update tests: remove fetcher assertions from generate tests; add
  selection-flag coverage (mix mode warns; cleaned-only mode skips
  uncleaned silently); add `all` end-to-end tests for each of
  `[default]`, `--noclean`, `--include-uncleaned`,
  `--noclean --include-uncleaned`. The default test asserts that a
  note left uncleaned by `clean` (e.g. `no_rule`) does not appear in
  the generated episode list.
- Update `docs/user-guide.md` workflow diagrams.

### Phase 5 — Markdown-only fallback
- `markdown_only` rule application in `HeuristicCleaner` for the
  fetch-failed path: `SourceURL` is set (so `ruleSet.Match` resolves a
  rule by host) but `FetchHTML` returned an error and `HTML` is empty.
- Source-less notes (`SourceURL == ""`) keep the pass-through path
  added in Phase 2 — they are not a `markdown_only` case because no
  host means no rule.
- **Force backup on the markdown-only path** in `cmd/clean.go`. The
  cleaner's `Result.Path` (set in Phase 2 to `PathHTML`,
  `PathMarkdownOnly`, or `PathPassthrough`) tells the command layer
  exactly which branch ran; on `Result.Path == PathMarkdownOnly` the
  command layer promotes `--backup` to true for that note even when
  the user did not pass it. `PathPassthrough` short-circuits to
  no-write/no-tag. Behaviour documented in Decision 7 and the
  user-guide.
- **`--force` raw-input safety** in `cmd/clean.go`. Implement the
  step-3 logic from the Cleaning pipeline: on a forced re-clean,
  empty `Input.Markdown` when re-fetch succeeds; restore from the
  raw-backup marker when re-fetch fails and a marker exists; abort
  the clean for that note with a clear error when re-fetch fails and
  no marker exists. Add `BackupNoteID(body string) (id string, ok bool)`
  helper next to the marker constant.
- Tests (each test asserts the **raw-only invariant**: backup body
  never equals the post-clean body of any note):
  - rule found + fetch failed (non-forced) → `markdown_only` applied
    **and** a backup created with the pre-overwrite Joplin body
    (regardless of `--backup`);
  - rule found + fetch failed + `--backup` already true → still one
    backup, log notes the forced reason;
  - no rule for host + fetch failed → pass-through with `no_rule`,
    no overwrite, no backup;
  - source-less note → pass-through with `no_source_url`, no
    overwrite, no backup;
  - `--force` + re-fetch succeeded + no marker yet + `--backup`
    set → backup created with the **raw `html-to-markdown` of the
    fetched HTML** (assert body equality against the raw conversion
    fixture, not against the cleaned body);
  - `--force` + re-fetch succeeded + marker present + `--backup`
    set → existing backup body **updated in place** to the fresh
    raw conversion via `UpdateNoteBody`; marker ID unchanged on the
    cleaned body; no new backup note created;
  - `--force` + re-fetch failed + marker present → backup body
    fetched and used as `Input.Markdown`, `markdown_only` applied,
    cleaned body written back, marker rewritten with the same ID,
    **backup body untouched** (no `UpdateNoteBody` call against
    it);
  - `--force` + re-fetch failed + no marker → clean aborts for that
    note, no PUT, no tag change, no backup activity;
  - regression: a forced re-clean against a note whose backup was
    last updated on a prior forced run still produces sane output
    (drives the "marker stable across re-cleans" guarantee);
  - **marker preservation on no-backup re-clean**: source note
    already carries `<!-- podcast:raw-backup-id=<id> -->` from a
    previous `--backup` run; subsequent `clean --force` (no
    `--backup`) with a successful re-fetch overwrites the body with
    fresh cleaned content. Assert the same marker re-appears
    verbatim at the end of the new body, the backup note is
    untouched (no `UpdateNoteBody` call against it), and a
    follow-up `--force` re-clean with a *failed* fetch still
    resolves the marker and recovers via the backup as documented.
  - **no-marker preservation**: source note has never had a backup;
    successful `clean` (no `--backup`) writes the cleaned body
    without appending any marker. No spurious marker leaks in.
  - **failure path Output equals LiveBody, not Markdown**: a
    forced re-clean with a successful re-fetch that subsequently
    fails the HTML branch (e.g. `keep_no_match` on the freshly
    fetched DOM) returns `Result.Output == in.LiveBody`, not the
    empty `in.Markdown` that step 3 deliberately blanked.
    `--dry-run` against the same note shows an empty diff (live
    body == proposed body); the note is not overwritten. Same
    assertion for `validation_failed` after a forced HTML-branch
    success (Output is the live body, not the validator-rejected
    cleaned candidate).

### Phase 6 — Reddit handling
- Rule for `www.reddit.com`: keep OP body + top comment. Likely needs
  the JSON endpoint (`<url>.json`) rather than HTML; if so, add a small
  Reddit-specific fetcher path inside `clean` (does not affect the
  generic `FetchHTML`).

### Phase 7 — Interactive bootstrap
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

### Phase 8 — Polish
- Keep `internal/cleaner/*` as-is. Mark the package with a doc comment
  noting it is reserved for future summarisation work and not part of
  the default article-cleaning pipeline.
- Keep `cleaner.endpoint` etc. config keys; document their current
  dormant status in `docs/user-guide.md` and `config init --interactive`.
- `config doctor`: rule-set summary, per-queued-note rule status,
  `podcast:cleaned` tag status per queued note. Drop the previous
  "endpoint reachability" check from the default report (or hide behind
  a flag).
- Per-domain stats in `articlecleaner`: hit count, bytes removed.
- Update `docs/user-guide.md` and `docs/developer-guide.md`.

### Phase 9 — YouTube (deferred)
Out of scope for this plan. Tracked as a follow-up. Likely path:
separate fetcher returning transcript text, no goquery stage.

## Tests and fixtures

- `internal/articlecleaner/heuristic_test.go` runs each fixture HTML
  through the cleaner with the corresponding rule and asserts the output
  is below a byte threshold relative to input and contains expected
  article phrases.
- Fixtures live in
  `internal/articlecleaner/testdata/<host>/{input.html,expected.md}`.
- Rules used by tests are checked into
  `internal/articlecleaner/testdata/rules/`. The repo top level has
  no `rules/` directory; nothing under `internal/articlecleaner/testdata/`
  is on the rules-loader search list at runtime.
- Coverage stays ≥ 85%. The `lines` UI is unit-testable via stubbed
  reader/writer; the `editor` UI is tested with a stub `EDITOR=true`-style
  command; the `tui` UI is exercised through its model with synthetic
  messages (Bubble Tea testing pattern).

## Migration

User-visible CLI changes, in the order they land:

- **Phase 1**: `podcast generate --noclean` is removed. Any script using
  it must drop the flag. `podcast all --noclean` keeps working (no-op in
  Phase 1, meaningful from Phase 4 onward).
- **Phase 2**: no user-visible behaviour change; new types and Joplin
  client methods land but nothing new is wired in.
- **Phase 3**: new command `podcast clean` ships. `--backup` is opt-in.
  Running `clean` on a note **overwrites the Joplin body** by design; the
  user-guide makes this prominent and documents `--backup` and
  `cleaner.save_artifacts` as the two backup options.
- **Phase 4**: `podcast generate` no longer fetches source URLs. The
  new `--cleaned-only` flag (default `false` for the standalone
  command) selects which notes feed the run: default processes every
  `podcast:queued` note (mix of cleaned and uncleaned, warning per
  uncleaned note); `--cleaned-only` filters to notes tagged both
  `podcast:queued` and `podcast:cleaned`.

  `podcast all` semantics change to `clean → generate → feed →
  publish`. The chain invokes `generate --cleaned-only=true` **by
  default** so audio is produced only for notes the cleaner actually
  wrote back; notes the cleaner left uncleaned (no rule, no source
  URL, keep_no_match, validation failure, forced-re-clean abort) are
  silently skipped for that run. `--noclean` on `all` skips the clean
  step (selection stays cleaned-only by default). New on `all`:
  `--include-uncleaned` flips generate's selection to take every
  queued note. Note this is **not** identical to the pre-rewire
  all-in-one behaviour: `generate` no longer fetches, so uncleaned
  notes are TTS'd from the stale Joplin clipped body, not from a
  freshly fetched article. This is a deliberate consequence of
  making `generate` a pure consumer; the changelog and user-guide
  call it out so users do not expect the old fetch-on-generate
  semantics. The two flags compose. This is the largest behavioural shift; the
  changelog and user-guide flag it as a breaking change.

Config changes:

- All existing `cleaner.*` config keys (`endpoint`, `model`, `timeout_secs`,
  `max_input_chars`, `system_prompt`, `save_artifacts`) remain valid and
  parsed; the LLM cleaner code stays in tree but is no longer invoked.
- New keys: `cleaner.rules_dir`, `cleaner.enabled`, `cleaner.backup_default`,
  `cleaner.cleaned_tag`, `cleaner.raw_backup_tag`, `generate.cleaned_only`.
  Defaults are chosen so existing config files continue to work without
  edits.
- The LLM endpoint, if set, is simply unused until the future
  region-summarisation feature wires it back in.

Workflow recommendation in the user-guide post-Phase-4: use
`podcast all`. By default it cleans the queue, then generates audio
only for notes the cleaner actually wrote back; uncleaned notes
(`no_rule`, `no_source_url`, `keep_no_match`, validation failure,
forced-re-clean abort) are surfaced in the clean log and skipped by
`generate`. The user fixes them via `podcast clean --interactive` or
by adding a rule, then re-runs `all`. To produce audio for every
queued note regardless of cleaning state, run
`podcast all --include-uncleaned`. The user-guide notes that this
TTSes uncleaned notes from the stale Joplin body (no fetch happens
in `generate` any more) and is therefore not equivalent to the
pre-rewire all-in-one path; users who want fresh content must let
`clean` handle the fetch. To run the steps separately, the equivalent
is `podcast clean --queued && podcast generate --cleaned-only`.
`generate` itself remains a pure consumer with no cleaning knobs,
no fetcher, and no inline write-backs.

## Open items

1. HTML→Markdown library: confirm `JohannesKaufmann/html-to-markdown` v2 is
   acceptable (GFM tables, reasonable code-fence behaviour). If not,
   alternative is `mattn/godown` or rendering via custom goquery walk.
2. Whether to expose a `podcast rules` subcommand (`list`, `validate`,
   `show <host>`) for ergonomics, or defer.
