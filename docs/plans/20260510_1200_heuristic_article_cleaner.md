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
   conversion), Markdown fallback when `note.SourceURL` is empty or the fetch
   fails.
2. **Rules location**: per-domain YAML files, **merged across multiple
   directories** (not single-dir precedence). Each rule file is keyed by its
   `domain` field. The loader scans every directory in the search list and
   builds one combined rule set; when the same `domain` key appears in
   multiple directories, the entry from the **higher-precedence** directory
   wins (full override of the rule, not a per-field merge — keeps semantics
   simple and predictable). Search list, lowest precedence first:

   1. **Shipped repo** `rules/` (illustrative examples; lowest precedence so
      a user can always override)
   2. **`$XDG_CONFIG_HOME/podcast-creator/rules/`** (fallback to
      `~/.config/podcast-creator/rules/` when `XDG_CONFIG_HOME` unset)
   3. **Directory beside the loaded user config** (`config.local.yaml` or
      `config.yaml`) under a `rules/` subdir
   4. **`cleaner.rules_dir`** config key, when set (highest precedence;
      *prepended* to the list, never replaces it)

   Effect: shipped examples ship; user-local rules override them; project
   config sits between, and `cleaner.rules_dir` is the explicit "I want
   these to win" hatch. Missing directories are skipped silently;
   malformed YAML files are skipped with a logged warning. `config doctor`
   prints the resolved list and the rule count contributed by each layer.
3. **Unknown domain**: do not auto-clean. Log a warning suggesting
   `podcast clean --interactive <note>`. Generate proceeds with the original
   markdown so the run is never blocked.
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
   types rather than migrating the existing `Cleaner` interface. `--noclean`
   flag is kept; it now suppresses heuristic cleaning.
6. **Shipped rules**: a single illustrative rule file in `rules/` (e.g.
   `en.wikipedia.org.yaml`). User-specific rules live in user dirs and are
   not committed.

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
| `rules/en.wikipedia.org.yaml`              | shipped illustrative rule                         |

Untouched, dormant: `internal/cleaner/*` (LLM cleaner, `Cleaner` interface,
NoOp, Stats, validators). No imports from the new pipeline. Available for a
later "summarise this region" feature.

### Interface

New, in `internal/articlecleaner`:

```go
type Input struct {
    SourceURL string // empty if note has no source URL
    HTML      string // empty if not fetched
    Markdown  string // always present (Joplin body)
}

type Result struct {
    Output       string
    UsedFallback bool   // true when no rule matched or validation failed
    FailureReason string // "no_rule", "fetch_failed", "validation_failed", ""
    RuleApplied  string // domain key of the rule used, or ""
    Duration     time.Duration
}

type ArticleCleaner interface {
    Clean(ctx context.Context, in Input) (Result, error)
}
```

Naming differs from `internal/cleaner.Cleaner` deliberately to keep the two
worlds isolated. `cmd/generate.go` calls only `ArticleCleaner`; the LLM
`Cleaner` is no longer constructed in this command. The
`internal/markdown.ParseWithCleaner` helper is replaced by either inlining
the cleaner call in `cmd/generate.go` or adding a similar helper that takes
an `ArticleCleaner`.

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
  keep:                         # first selector that matches becomes the root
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
markdown_only:                  # used when SourceURL absent or fetch failed
  strip_lines:
    - "^Share this:.*"
  strip_blocks:
    - between: ["^Tags:", "^---"]
```

`markdown_post` and `markdown_only` use the same shape; the former runs
after HTML conversion, the latter on the raw Joplin body. Both are simple
Go regex (`regexp.MustCompile`), anchored as written.

### Rule loader

`internal/cleaner/rules` exposes:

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

The caller (`cmd/cleaner.go` factory) builds `dirs` in the precedence order
defined in the Decisions section: shipped → XDG → config-adjacent →
`cleaner.rules_dir`. The factory drops empty / unset entries before the
call. `Set.sources` lets `config doctor` report which layer contributed
each rule.

### Cleaning pipeline

For each note in `cmd/generate.go`:

1. If `note.SourceURL` is set, call `fetcher.FetchHTML(ctx, url)` — returns
   raw HTML, no Readability stripping.
2. Build `Input{SourceURL, HTML, Markdown: note.Body}`.
3. `HeuristicCleaner.Clean(ctx, in)`:
   - `rule := ruleSet.Match(in.SourceURL)`
   - If `in.HTML != ""` and `rule != nil`:
     a. Parse with goquery.
     b. Reduce document to the first matching `html.keep` selector.
     c. Remove all `html.strip` selectors within.
     d. Convert to markdown via `JohannesKaufmann/html-to-markdown`.
     e. Apply `markdown_post` rules.
   - Else if `in.HTML == ""` and `rule != nil`:
     Apply `markdown_only` rules to `in.Markdown`.
   - Else (no rule): `UsedFallback=true`, `FailureReason="no_rule"`, output =
     `in.Markdown`. Log a warning naming the host and pointing at
     `podcast clean --interactive`.
4. Run validators (NonEmpty, MinWords, Unchanged where appropriate). On
   validator failure, fall back to original markdown and record reason.
5. Save artifacts (`{slug}.raw.md`, `{slug}.cleaned.md`) when configured.

### Interactive command

```
podcast clean --interactive [--ui=lines|tui|editor] [--queued | <note-id>]
```

Workflow regardless of UI:

1. Resolve target notes (single ID, or all notes carrying the queued tag).
2. For each note:
   a. Fetch HTML when `SourceURL` is set; else operate on Joplin body.
   b. Render via the selected UI.
   c. Capture user-marked regions to strip.
   d. For HTML mode: walk the goquery tree to derive the smallest selector
      covering each marked region (class/id chain). Show the proposed
      selectors; allow edits.
   e. For markdown mode: derive `strip_blocks` anchors from the first/last
      line of each marked range, escaped as regex.
   f. Merge into existing rule for the host (or create a new file).
   g. Re-run `HeuristicCleaner` against the note with the updated rule;
      print a unified diff before/after.
   h. Prompt to accept; on accept, write the YAML.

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
  enabled: true               # master switch (default true when at least one rule layer is non-empty)
  rules_dir: ""               # optional; when set, prepended to the search list as the highest-precedence layer (does not replace it)
  save_artifacts: false       # unchanged behaviour
```

The full search list is built unconditionally; `cleaner.rules_dir` only
adds a layer on top. `--noclean` short-circuits the cleaner regardless of
how many rules loaded.

`config doctor` reports:
- the ordered list of rule directories (skipping ones that don't exist)
- per directory: rule count and which `domain` keys it contributed
- effective rule count after merge, plus any `domain` keys overridden by a
  higher-precedence layer
- per-queued-note: rule matched (and which layer) / "no rule" warning with
  host

## Phases (TDD per AGENTS.md)

### Phase 1 — Unwire the LLM cleaner from the pipeline (first commit)
The LLM article cleaner branch has already been merged to `main`. Before any
heuristic work, the LLM cleaner is removed from the active path so the
codebase reflects the new direction and `generate` no longer attempts a
cleaning step that does not work in practice.

The fetcher path (`fetcher.enabled`, `note.SourceURL` refetch) is **not**
touched in this phase. It stays exactly as shipped; only the LLM cleaning
step that runs after fetch is removed. After Phase 1 the pipeline is:

```
note → (fetcher.Fetch when SourceURL set) → markdown.Parse → TTS
```

i.e. the same as today minus the cleaner step. Phase 2 then attaches the
heuristic cleaner between fetch and `markdown.Parse`.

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
  "reserved (not currently used)". `--noclean` flag is removed (it has no
  cleaner to disable until Phase 2 lands; reintroduced in Phase 2).
- Leave `fetcher.*` config keys and behaviour untouched. No regression
  in source-URL fetching.
- Update `internal/markdown.ParseWithCleaner` callers to use plain
  `markdown.Parse` again. The helper itself is kept (still exercises the
  fallback path for tests) but no longer invoked from `cmd/`.
- Update tests in `cmd/` and `internal/markdown` that asserted cleaner
  invocation; coverage stays ≥ 85%. Fetcher tests stay as-is.
- Update `docs/user-guide.md` and `docs/developer-guide.md`: drop the
  cleaner step from pipeline diagrams and prose; the fetcher description
  stays. Mark the LLM cleaner as a planned future feature
  (region-summarisation).

### Phase 2 — HTML heuristic cleaner core
- Create `internal/articlecleaner` package with `ArticleCleaner` interface,
  `Input`, `Result`, and `NoOpCleaner`.
- `internal/articlecleaner/rules`: schema, loader, host matcher, tests.
- `internal/fetcher`: add `FetchHTML`, tests with fixture server.
- `internal/articlecleaner/heuristic.go`: HTML keep/strip + HTML→Markdown +
  `markdown_post`. Unit tests against captured fixtures for the top three
  article hosts (`pyimagesearch.com`, `simonwillison.net`, `dev.to`).
- Wire the `ArticleCleaner` call into `cmd/generate.go` and `cmd/all.go`.
- Reintroduce `--noclean` flag, now suppressing the heuristic cleaner.
- Ship `rules/en.wikipedia.org.yaml` as the shipped example.

### Phase 3 — Markdown fallback
- `markdown_only` rule application.
- Path when `SourceURL` empty or `FetchHTML` errors.
- Tests for both branches.

### Phase 4 — Reddit handling
- Rule for `www.reddit.com`: keep OP body + top comment. Likely needs the
  JSON endpoint (`<url>.json`) rather than HTML; if so, add a small
  Reddit-specific fetcher path.

### Phase 5 — Interactive bootstrap
- `cmd/clean.go` Cobra command.
- `internal/cleaner/interactive` with three UI strategies behind one
  interface.
- Selector derivation from marked DOM regions.
- YAML writer that merges into existing rule file without losing comments
  (use `yaml.v3` Node API).

### Phase 6 — Polish
- Keep `internal/cleaner/*` as-is. Mark the package with a doc comment
  noting it is reserved for future summarisation work and not part of the
  default article-cleaning pipeline.
- Keep `cleaner.endpoint` etc. config keys; document their current dormant
  status in `docs/user-guide.md` and `config init --interactive`.
- `config doctor`: rule-set summary and per-queued-note rule status. Drop
  the previous "endpoint reachability" check from the default report (or
  hide behind a flag).
- Per-domain stats in `articlecleaner`: hit count, bytes removed.
- Update `docs/user-guide.md` and `docs/developer-guide.md`.

### Phase 7 — YouTube (deferred)
Out of scope for this plan. Tracked as a follow-up. Likely path: separate
fetcher returning transcript text, no goquery stage.

## Tests and fixtures

- `internal/cleaner/heuristic_test.go` runs each fixture HTML through the
  cleaner with the corresponding rule and asserts the output is below a
  byte threshold relative to input and contains expected article phrases.
- Fixtures live in `internal/cleaner/testdata/<host>/{input.html,expected.md}`.
- Rules used by tests are checked into `internal/cleaner/testdata/rules/`,
  separate from the shipped `rules/` dir.
- Coverage stays ≥ 85%. The `lines` UI is unit-testable via stubbed
  reader/writer; the `editor` UI is tested with a stub `EDITOR=true`-style
  command; the `tui` UI is exercised through its model with synthetic
  messages (Bubble Tea testing pattern).

## Migration

- All existing `cleaner.*` config keys remain valid; the LLM cleaner code
  stays in the tree but is no longer invoked from `generate` / `all`.
- New keys (`cleaner.rules_dir`, `cleaner.enabled`) added; defaults make
  the heuristic cleaner active when a rule directory is resolvable.
- `cleaner.save_artifacts` and `--noclean` continue to work; `--noclean`
  now short-circuits the heuristic cleaner to `NoOpCleaner`.
- No existing config files need to be edited to keep working; the LLM
  endpoint, if set, is simply unused until a future feature wires it back
  in for summarisation.

## Open items

1. HTML→Markdown library: confirm `JohannesKaufmann/html-to-markdown` v2 is
   acceptable (GFM tables, reasonable code-fence behaviour). If not,
   alternative is `mattn/godown` or rendering via custom goquery walk.
2. Whether to embed the shipped example rule via `embed.FS` so the binary
   always has a default rule even when `rules/` is absent at runtime.
3. Whether to expose a `podcast rules` subcommand (`list`, `validate`,
   `show <host>`) for ergonomics, or defer.
