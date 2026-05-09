# LLM Article Cleaner
_Created: 2026-05-03_
_Issue: [#29](https://github.com/gotofritz/podcast-creator/issues/29)_

---

## Issue #29 — Clean web-clipped Joplin notes with a local LLM before TTS

### Problem

Joplin notes created with the web clipper contain significant noise: navigation menus, social sharing links, comment sections, footers, ads, and other page chrome that the Mozilla Readability library fails to strip cleanly. When these notes are fed to TTS they produce unlistenable episodes.

### Proposed Solution

Add a pre-processing step that sends raw note content to a local LLM before the existing markdown pipeline. The LLM is instructed to return only the article body prose, stripping all non-content elements.

The implementation uses the OpenAI-compatible `/v1/chat/completions` REST API, so it works with any compatible local server. **llama-server** (llama.cpp) is the primary target; Ollama is a drop-in alternative requiring no code changes.

### Requirements

#### Behaviour
- Cleaning is enabled automatically when `cleaner.endpoint` is set in config; no separate `enabled` flag needed.
- A `--noclean` flag on `generate` and `all` overrides config and skips cleaning for that run.
- When no endpoint is configured, the pipeline is unchanged (NoOpCleaner). `--noclean`
  in that case is a silent no-op — the user gets a NoOpCleaner either way.
- Cleaning runs on the raw note body before `markdown.Parse`. The system prompt
  instructs the model to preserve markdown headings, so `ExtractTitle` continues
  to find a title in the cleaned text. As a backstop, `cmd/generate` already
  falls back to `note.Title` (the Joplin note title) when `article.Title` is
  empty (`cmd/generate.go:104-106`); this guarantees a usable title even if a
  future prompt change or model regression strips the leading heading.
- Input is truncated before sending when it exceeds `MaxInputChars` (default 120,000).
  Truncation occurs at the last paragraph break (`\n\n`) before the limit, so the model
  never receives a sentence fragment as its final line. If no paragraph break exists
  within the limit the cut is at exactly `MaxInputChars`. `Result.Truncated` is set so
  callers can log a warning or flag the episode for human review.

#### Config keys (additive, no breaking changes)
```yaml
cleaner:
  endpoint: "http://localhost:8080"  # llama-server default; set to enable
  model: ""                          # required for Ollama; llama-server ignores it
  timeout_secs: 60
  max_input_chars: 120000            # truncate input before sending; 0 = use default
```

#### Package design — extractable later
`internal/cleaner` must be designed so it can be spun out as a standalone CLI tool or Go module with minimal friction:
- Zero imports from other `internal/` packages in this repo.
- Config passed in as a plain struct, not via Viper directly.
- The `Cleaner` interface and all types are self-contained.
- No references to podcast-creator domain types.

#### Interface

```go
// Result carries structured metadata about a cleaning attempt.
// Output is always a usable string — either the cleaned article or the
// original input when fallback occurred. error from Clean is reserved for
// unrecoverable failures (context cancellation); degraded-but-usable results
// are signalled via UsedFallback, not via error.
type Result struct {
    Output         string
    UsedFallback   bool          // true when original input was returned instead of cleaned output
    ValidationFail bool          // true when a sanity check caused the fallback
    RetryCount     int           // number of additional attempts beyond the first
    Duration       time.Duration // wall time for the entire Clean call
}

type Cleaner interface {
    Clean(ctx context.Context, markdown string) (Result, error)
}
```

**Why `Result` instead of `(string, error)`:**  encoding fallback, retry counts, and validation
failures inside error semantics works for the initial case but scales poorly.  As soon as
metrics, benchmarking, model comparisons, or quality telemetry are needed those signals must
come back out of logs.  `Result` puts them in the return value where the compiler enforces
their presence.  The error return is then reserved for a single semantic: *the operation could
not complete at all* (context cancelled, etc.).

**Propagation to `internal/markdown`:** the `markdown` package cannot import `internal/cleaner`
(isolation constraint — see Package design).  The cmd layer supplies a thin adapter that
satisfies `markdown.Cleaner` (which keeps its `(string, error)` shape) by extracting
`result.Output` and discarding or logging `result.UsedFallback` / `result.RetryCount` /
`result.Duration` locally.  This gives the cmd layer full access to telemetry without
threading `Result` through `internal/markdown`.

#### Implementations
- `NoOpCleaner` — returns input unchanged; used when no endpoint is configured.
- `LLMCleaner` — POSTs to `/v1/chat/completions`; system prompt instructs model to strip noise and return clean article prose only.

#### Testing
- Mock HTTP server for `LLMCleaner`; no real model required in CI.
- Table-driven tests for system prompt construction and response parsing.
- 85% coverage minimum (project standard).

#### `podcast config doctor`
- Warn if `cleaner.endpoint` is set but unreachable.
- Warn if `cleaner.model` is empty (required by Ollama but not llama-server).

#### Output validation

Validation runs as a pipeline of `Validator` values. The default pipeline checks in order:
1. Output is not empty.
2. Output word count is ≥ `MinOutputWords` (default 50) — guards against the model
   returning just a title or a single sentence. Word count (`len(strings.Fields(output))`)
   is input-independent, which matters because heavily noisy clipped pages can be 10×
   the length of their article body; a ratio check against raw input would wrongly reject
   valid cleaned output.
3. Output is not identical to input (guards against the model silently doing nothing).
4. Output begins with a preamble — two weak signals combined: an explicit LLM
   phrase list, and a structural check (first line ends with `:`, fewer than 12
   words, not a short title/label). Either signal alone can miss cases; together
   they reduce misses without constant list maintenance.

The pipeline is pluggable via `Config.Validators`. Nil or empty uses the default pipeline.
This allows callers to add multilingual phrase lists, model-specific heuristics, or
custom quality checks without modifying the package.

When any check fails, `Clean` returns the **original markdown** in `Result.Output` with
`UsedFallback: true`, the specific `FailureReason`, and a **nil error**:

```go
return Result{
    Output:        markdown, // original, not the suspicious output
    UsedFallback:  true,
    FailureReason: ValidationEmpty, // or TooShort / Unchanged / Preamble
    RetryCount:    attempts - 1,
    Duration:      time.Since(start),
}, nil
```

`error` is non-nil only for unrecoverable failures such as `context.Canceled` or
`context.DeadlineExceeded` — situations where returning the original markdown and
continuing would silently ignore a deliberate cancellation.

`errSuspiciousOutput` is dropped entirely.  `validate()` returns a `*validationError`
(unexported struct carrying a `ValidationReason`) which the retry loop inspects via
`errors.As`.  Callers see only the exported `ValidationReason` in `Result.FailureReason`;
no `errors.Is` check is needed.

`MinOutputWords = 50` is an exported constant so the threshold is adjustable without
touching call sites.

#### Out of Scope
- Streaming responses.
- Choosing between llama-server and Ollama at runtime — the config endpoint determines which server is used.

#### Deferred — Artifact Preservation

Save `raw.md` and `cleaned.md` alongside episode metadata in the episode output
directory, enabling debugging, regression testing, prompt iteration, and model
comparison after the fact.

```
output.dir/<episode-slug>/
  raw.md        # original Joplin note as received
  cleaned.md    # Result.Output after the cleaner ran
  final.txt     # text handed to TTS (post-markdown parsing)
  episode.mp3
  metadata.json
```

**When to implement:** after the cleaner has been in production long enough to
generate real failure cases worth examining.

**Architectural constraints to observe when implementing:**

- `internal/cleaner` must not write files — it has zero imports from other internal
  packages and must stay extractable. File writing belongs entirely in `cmd/generate`.
- Both the original markdown and `Result.Output` are already available in
  `cmd/generate` at the point where the cleaner is called. No API changes to
  `internal/cleaner` or `internal/markdown` are required.
- Artifact writing should be gated by a config key (`cleaner.save_artifacts: true`)
  or a flag (`--save-artifacts`), not enabled by default — the files are large and
  most runs do not need them.
- The episode subdirectory structure (`<slug>/`) may not exist yet; adopting it is a
  separate change that affects `internal/episode`, `internal/feed`, and `cmd/generate`.
  Do not couple artifact preservation to that refactor — write `raw.md` and
  `cleaned.md` into the flat `output.dir` with the slug as a filename prefix if
  subdirectories are not yet in place.

#### Deferred — Alternative Ingestion Path

The current design treats Joplin markdown as the input boundary. That means all
quality improvements are repair-based: the LLM cleaner works on content that has
already lost DOM structure, link density, and layout signals during the
HTML → Readability → Markdown conversion inside Joplin's web clipper.

A more robust long-term design shifts the input boundary upstream to **article
acquisition** — Joplin becomes a queue and curation tool rather than the structural
source of truth:

```
Joplin notes OR direct URLs
    ↓
URL → fetch HTML → extract article (Readability, trafilatura, etc.)
    ↓
standardized clean text or markdown
    ↓
LLM cleaner (optional, lighter work)
    ↓
TTS pipeline
```

This shifts from "repairing noise" to "preventing noise" — a different scaling curve.

**Why this does not require redesigning the current plan:**

- `internal/cleaner` takes a plain string. It has no knowledge of where that string
  came from. A future ingestion path that produces markdown or clean text feeds the
  same interface without any API changes.
- The `Cleaner` interface in `internal/markdown` is equally source-agnostic.
- The cmd layer is the only place that knows the source; adding a URL-based ingestion
  path is a cmd-layer addition, not a change to any existing internal package.

**Do not anchor the current implementation to Joplin as a permanent structural
dependency.** Avoid any design decision that assumes the input is always a Joplin note
specifically (e.g., do not parse Joplin-specific metadata inside `internal/cleaner`).
The isolation constraint already in the plan ("zero imports from other `internal/`
packages") enforces this naturally.

**When to consider:** if `ValidationUnchanged` or `ValidationTooShort` failures become
frequent on a class of articles despite prompt tuning, the root cause is likely upstream
signal loss in the Joplin clipper, not a fixable cleaner issue. That is the signal to
evaluate Option B.

---

## Implementation Plan

### Approach

TDD throughout. The `internal/cleaner` package is built first in isolation, then wired into the markdown pipeline, then surfaced via CLI flags and config doctor.

---

### Task A — `internal/cleaner` package skeleton

Create `internal/cleaner/cleaner.go`:

```go
package cleaner

import (
    "context"
    "time"
)

// ValidationReason identifies which sanity check caused a cleaning fallback.
// String values appear verbatim in logs and metric tags.
type ValidationReason string

const (
    ValidationEmpty     ValidationReason = "empty"
    ValidationTooShort  ValidationReason = "too_short"
    ValidationUnchanged ValidationReason = "unchanged"
    ValidationPreamble  ValidationReason = "preamble"
)

// DefaultMaxInputChars is the character limit applied to input before sending
// to the LLM. Truncation occurs at the last paragraph break before this limit.
// Override via Config.MaxInputChars.
const DefaultMaxInputChars = 120_000

// Result carries structured metadata about a cleaning attempt.
// Output is always a usable string: either the cleaned article body, or the
// original input when the cleaner fell back. error from Clean is reserved for
// unrecoverable failures (context cancellation); all degraded-but-usable
// outcomes are signalled via the Result fields, not via error.
type Result struct {
    Output        string
    Truncated     bool             // true when input was truncated before sending
    UsedFallback  bool             // true when the original input was returned
    FailureReason ValidationReason // non-zero when UsedFallback && a sanity check triggered it
    RetryCount    int              // retries beyond the first attempt
    Duration      time.Duration    // wall time for the entire Clean call
}

// Cleaner removes noise from a web-clipped markdown article.
type Cleaner interface {
    Clean(ctx context.Context, markdown string) (Result, error)
}

// Config holds all parameters needed to construct a Cleaner.
// Passed as a plain struct so the package has no Viper dependency.
// All configuration — including logging — is fixed at construction; LLMCleaner
// has no exported fields and requires no post-construction mutation.
type Config struct {
    Endpoint      string      // e.g. "http://localhost:8080"
    Model         string      // required for Ollama; ignored by llama-server
    TimeoutSecs   int
    MaxInputChars int         // 0 = use DefaultMaxInputChars
    Log           io.Writer   // nil = silent; set to os.Stderr for --verbose
    Validators    []Validator // nil = use defaultValidators()
    SystemPrompt  string      // empty = use DefaultSystemPrompt (English)
}

// New returns an LLMCleaner when cfg.Endpoint is non-empty,
// otherwise a NoOpCleaner.
func New(cfg Config) Cleaner {
    if cfg.Endpoint == "" {
        return NoOpCleaner{}
    }
    return &LLMCleaner{cfg: cfg}
}
```

Create `internal/cleaner/noop.go`:

```go
package cleaner

import "context"

// NoOpCleaner returns the markdown unchanged.
type NoOpCleaner struct{}

func (NoOpCleaner) Clean(_ context.Context, markdown string) (Result, error) {
    return Result{Output: markdown}, nil
}
```

Create `internal/cleaner/stats.go`:

```go
package cleaner

import (
    "context"
    "sync"
    "time"
)

// CleanerStats accumulates counters and timing across multiple Clean calls.
// AvgLatency is a computed method rather than a stored field so that the
// stored state (TotalDuration + Requests) remains exact.
type CleanerStats struct {
    Requests           int
    Retries            int
    Fallbacks          int
    Truncated          int
    ValidationFailures map[ValidationReason]int
    TotalDuration      time.Duration
}

// AvgLatency returns the mean duration per Clean call.
func (s CleanerStats) AvgLatency() time.Duration {
    if s.Requests == 0 {
        return 0
    }
    return s.TotalDuration / time.Duration(s.Requests)
}

// StatsCollector wraps any Cleaner and accumulates CleanerStats across calls.
// It satisfies the Cleaner interface and is safe for concurrent use.
type StatsCollector struct {
    inner Cleaner
    mu    sync.Mutex
    stats CleanerStats
}

// NewStatsCollector wraps c in a StatsCollector.
func NewStatsCollector(c Cleaner) *StatsCollector {
    return &StatsCollector{
        inner: c,
        stats: CleanerStats{ValidationFailures: make(map[ValidationReason]int)},
    }
}

func (s *StatsCollector) Clean(ctx context.Context, md string) (Result, error) {
    result, err := s.inner.Clean(ctx, md)
    s.mu.Lock()
    s.stats.Requests++
    s.stats.Retries += result.RetryCount
    s.stats.TotalDuration += result.Duration
    if result.Truncated {
        s.stats.Truncated++
    }
    if result.UsedFallback {
        s.stats.Fallbacks++
        if result.FailureReason != "" {
            s.stats.ValidationFailures[result.FailureReason]++
        }
    }
    s.mu.Unlock()
    return result, err
}

// Stats returns a snapshot of the accumulated statistics.
func (s *StatsCollector) Stats() CleanerStats {
    s.mu.Lock()
    defer s.mu.Unlock()
    // copy the map so the caller gets an independent snapshot
    snap := s.stats
    snap.ValidationFailures = make(map[ValidationReason]int, len(s.stats.ValidationFailures))
    for k, v := range s.stats.ValidationFailures {
        snap.ValidationFailures[k] = v
    }
    return snap
}
```

`StatsCollector` satisfies `Cleaner` and composes with both `LLMCleaner` and
`NoOpCleaner` without changes to either.  `ValidationFailures` is a
`map[ValidationReason]int` rather than a flat counter — the typed reason was
introduced to preserve exactly this signal; collapsing it back to one number would
defeat the purpose.

**Tests:** `cleaner_test.go` — verify `New("")` returns `NoOpCleaner`, `New("http://x")` returns `*LLMCleaner`; `NoOpCleaner.Clean` returns `Result{Output: input}` with nil error.

`stats_test.go` — table-driven:
- Zero calls → `Stats()` returns zero-value `CleanerStats`, `AvgLatency()` returns 0.
- Single successful call → `Requests: 1`, `Fallbacks: 0`, `Retries: 0`, `AvgLatency()` matches `Result.Duration`.
- Call with `UsedFallback: true, FailureReason: ValidationTooShort` → `Fallbacks: 1`, `ValidationFailures[ValidationTooShort]: 1`.
- Call with `Truncated: true` → `Truncated: 1`.
- Call with `RetryCount: 1` → `Retries: 1`.
- Multiple calls → all counters accumulate correctly; `AvgLatency()` is the mean.
- Concurrent calls from multiple goroutines → no race detected under `-race`.
- `Stats()` returns an independent snapshot: mutating the returned map does not affect internal state.

---

### Task B — `LLMCleaner` implementation

Create `internal/cleaner/llm.go`.

#### Logging

`Log io.Writer` lives in `Config` (defined in Task A), not as a mutable public
field on the struct. This eliminates the two-step construction anti-pattern
(`New(cfg)` followed by `c.Log = os.Stderr`) where the object is valid but
misconfigured between the two lines. `LLMCleaner` has no exported fields; all
configuration is fixed at construction.

```go
type LLMCleaner struct {
    cfg Config // see cleaner.go for the Config struct definition
}
```

The `Config` struct is declared once in `cleaner.go` (Task A) and reused here —
do not re-declare it in `llm.go`.

`New(cfg Config) Cleaner` stores the config as-is; `Clean` reads `cfg.Log` for all
log writes.  The cmd layer sets `cfg.Log = os.Stderr` before calling `New` when
`--verbose` is active — a single construction point, no post-construction mutation.

`io.Writer` matches the existing convention in `internal/tts/pocket.go`.  When the
repo converges on `*slog.Logger`, `Config.Log` is the only field to migrate; the
structured log fields already planned (reqID, sizes, durations, `ValidationReason`)
map directly onto `slog` attributes without further API changes.

`Clean` records `start := time.Now()` at entry and sets `result.Duration` before every
return path.  `result.RetryCount` is incremented each time the inner loop retries.

At the start of `Clean`, before building the request, apply input truncation:

```go
maxChars := cfg.MaxInputChars
if maxChars == 0 {
    maxChars = DefaultMaxInputChars
}
input, truncated := truncateAtParagraph(markdown, maxChars)
```

`truncateAtParagraph(s string, maxChars int) (string, bool)` finds the last `\n\n`
before `maxChars` and cuts there; if no paragraph break exists it cuts at exactly
`maxChars`. The bool return is true when any truncation occurred. When `truncated`
is true, log the event (reqID, original size, truncated size) and set
`result.Truncated = true` on every return path for that call.

At the top of `Clean()`, generate a cheap request ID for log correlation:

```go
reqID := time.Now().UnixNano()
```

Include `reqID` in every log line for that call. Without it, concurrent runs
(multiple episodes in the same `podcast all` invocation) produce interleaved
log lines with no way to tell which line belongs to which note.

Log these events, never to stdout:

| Event | Fields |
|---|---|
| Input truncated | reqID, original size (chars), truncated size (chars) |
| Request sent | reqID, attempt number, input size (chars) |
| Response received | reqID, HTTP status, response size (chars), duration |
| Validation failed | reqID, `ValidationReason` value, attempt number |
| Retry triggered | reqID, attempt number |
| Fallback triggered | reqID, `ValidationReason` value (or "network" / "parse" for non-validation failures) |

Format: single line per event, `→` prefix for requests, `←` for responses
(matches pocket-tts conventions).

#### Request shape
POST to `{endpoint}/v1/chat/completions` with JSON body:
```json
{
  "model": "<cfg.Model, or \"default\" if empty>",
  "stream": false,
  "messages": [
    {"role": "system", "content": "<system prompt>"},
    {"role": "user",   "content": "<raw markdown>"}
  ]
}
```

`model` always has a non-empty value — some servers reject an empty string.
`"default"` is used as the fallback so llama-server (which ignores the field)
and Ollama (which requires it) both behave predictably.

Note: `"default"` is not part of any spec. A server could theoretically try to
resolve it as a real model name. If that causes issues in practice, the fix is
to omit the field entirely when `cfg.Model` is empty rather than substituting a
string. For the current target servers this has not been a problem.

`stream: false` is sent explicitly; some servers stream by default and the
response parser cannot handle chunked transfer.

#### System prompt
```
Your task is extraction, not rewriting.

The user will provide a markdown document clipped from a web page. It may
contain navigation links, social sharing buttons, comment sections, footers,
advertisements, and other page chrome that is not part of the article body.

Rules:
1. Preserve the original wording exactly.
2. Remove only non-article content: navigation, menus, footers, ads, sharing
   buttons, comment sections, and repeated boilerplate.
3. Do not summarize, paraphrase, explain, or reformat.
4. Preserve markdown headings, lists, blockquotes, and paragraphs that belong
   to the article.
5. Output only the cleaned markdown. Do not add preamble, commentary, or
   any text that was not in the original article.
```

The opening sentence ("extraction, not rewriting") is load-bearing: local models drift
into summarization on longer articles and paraphrasing on shorter ones.  Separating the
rules into preserve / remove / do-not-do makes the decision tree unambiguous and reduces
the chance the model conflates formatting fidelity with content changes.

This text is exposed as the exported constant `DefaultSystemPrompt`. `LLMCleaner`
uses `cfg.SystemPrompt` when non-empty, otherwise `DefaultSystemPrompt`. Callers
processing non-English content can supply a translated prompt via
`Config.SystemPrompt` without modifying the package — the same extension model
already used for `Config.Validators`. The prompt is fixed at construction; the
package has no language-detection logic.

#### Response parsing
Parse the JSON response defensively:
1. Check `choices != nil` — return error if nil.
2. Check `len(choices) > 0` — return error if empty.
3. Check `choices[0].message != nil` — return error if nil.
4. Read `.content` and `strings.TrimSpace` it before returning.

Each failure path returns a distinct error string to aid debugging.

#### Retry
Two attempts total (one retry), no backoff:

```go
start := time.Now()
var lastErr error
for i := 0; i < 2; i++ {
    output, err := doRequest(ctx, ...)
    if err == nil {
        return Result{Output: output, RetryCount: i, Duration: time.Since(start)}, nil
    }
    if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
        return Result{}, err // caller cancelled — do not retry
    }
    lastErr = err
}
// all attempts exhausted; fall back to original input
var ve *validationError
var reason ValidationReason
if errors.As(lastErr, &ve) {
    reason = ve.Reason
}
return Result{
    Output:        markdown,
    UsedFallback:  true,
    FailureReason: reason, // zero value when failure was network/parse, not validation
    RetryCount:    1,
    Duration:      time.Since(start),
}, nil
```

Retry on: network errors, 5xx responses, malformed JSON, all `ValidationReason` failures
(a different generation may pass validation where the first did not; temperature makes
retries non-deterministic even for `ValidationUnchanged`).

Do not retry on: 4xx responses (bad request, wrong endpoint, auth failure — these
are configuration errors, not transient failures; retrying wastes time and hides
the real problem), `context.Canceled`, or `context.DeadlineExceeded`.

#### Timeout
Use both mechanisms — they cover different failure modes:

```go
client := &http.Client{Timeout: time.Duration(cfg.TimeoutSecs) * time.Second}
req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
```

`http.Client.Timeout` enforces a wall-clock deadline over the entire request
(DNS, connect, response body). It fires even when the caller context has no
deadline.

`http.NewRequestWithContext` carries caller cancellation (Ctrl-C, parent
timeout). It fires even when `Client.Timeout` has not elapsed.

Default `TimeoutSecs` to 60 when zero.

**Tests:** `llm_test.go` — use `httptest.NewServer` to mock the endpoint.
Table-driven cases:
- Happy path: server returns valid JSON → `Result{Output: cleaned, RetryCount: 0}`, nil error.
- HTTP error (non-200) on both attempts → `Result{UsedFallback: true, RetryCount: 1, Output: original}`, nil error.
- Malformed JSON response on both attempts → same fallback shape, nil error.
- `choices` is JSON `null` → fallback result, nil error.
- `choices` is an empty array → fallback result, nil error.
- `choices[0].message` is `null` → fallback result, nil error.
- `choices[0].message.content` is `""` (valid JSON, field present, empty string) →
  passes response parsing, reaches validation, fails check 1 (empty output) →
  `Result{UsedFallback: true, FailureReason: ValidationEmpty}`, nil error. Distinct from the null/missing cases above.
- Response content has leading/trailing whitespace → stripped before returning in `Result.Output`.
- Context cancellation → `Result{}`, `context.Canceled` error (not a fallback).
- `TimeoutSecs: 0` → defaults to 60.
- Server returns 500 on first attempt, succeeds on second → `Result{Output: cleaned, RetryCount: 1}`, nil error; two requests observed.
- Server returns 500 on both attempts → fallback result, nil error.
- Server returns 400 → fallback result returned immediately (nil error), no retry attempted.
- Server returns 404 → fallback result returned immediately, no retry attempted.
- Server that never responds + short `TimeoutSecs` → fallback result with nil error (verifies `Client.Timeout` is wired independently of `ctx`); `Result.Duration` ≥ timeout duration.
- `cfg.Log` set to a `bytes.Buffer` → buffer receives output for each log site (request, response, validation failure, retry, fallback); exact format not asserted.
- `cfg.Model == ""` → request body contains `"model":"default"`.
- `cfg.SystemPrompt == ""` → request body's system message contains `DefaultSystemPrompt`.
- `cfg.SystemPrompt = "custom"` → request body's system message contains exactly `"custom"`, not the default.
- Any `cfg.Model` value → request body always contains `"stream":false`.
- Successful clean → `Result.Duration > 0`; fallback → `Result.Duration > 0`.
- Input shorter than `MaxInputChars` → request body contains full input, `Result.Truncated == false`.
- Input longer than `MaxInputChars` with a paragraph break before the limit → request body is truncated at the last `\n\n`, `Result.Truncated == true`.
- Input longer than `MaxInputChars` with no paragraph break → request body is cut at exactly `MaxInputChars`, `Result.Truncated == true`.
- `MaxInputChars == 0` → defaults to `DefaultMaxInputChars` (verify by setting input just over `DefaultMaxInputChars`).
- Truncated input + happy path response → `Result.Truncated == true`, `Result.UsedFallback == false`.
- Truncated input + validation failure → both `Result.Truncated == true` and `Result.UsedFallback == true`.

---

### Task B2 — Output validation

Create `internal/cleaner/validate.go`.  This file owns both input pre-processing
(`truncateAtParagraph`) and output post-processing (`validate`).

```go
// MinOutputWords is the minimum word count considered a valid cleaning result.
// Word count is input-independent: a ratio against the raw clipped note would
// wrongly reject valid output on heavily noisy pages where the article body
// is a small fraction of the total content.
const MinOutputWords = 50

```go
// Validator checks one property of the LLM output.
// It returns &validationError{Reason: ...} on failure, nil on success.
// Validator is exported so callers can supply custom implementations.
type Validator interface {
    Validate(input, output string) error
}

// validationError is the internal error type returned by Validator.Validate.
// Unexported because the public signal is Result.FailureReason; the retry
// loop extracts the Reason via errors.As and never surfaces this type externally.
type validationError struct {
    Reason ValidationReason
}

func (e *validationError) Error() string {
    return "cleaner: validation failed: " + string(e.Reason)
}

// Concrete validator types — all exported so callers can assemble custom pipelines.

// NonEmptyValidator rejects blank output.
type NonEmptyValidator struct{}

// MinWordsValidator rejects output below a word-count threshold.
// MinWords == 0 uses MinOutputWords.
type MinWordsValidator struct{ MinWords int }

// UnchangedValidator rejects output identical to the input.
type UnchangedValidator struct{}

// PreambleValidator rejects output that begins with a conversational preamble.
// Phrases is the case-insensitive prefix list; nil uses the built-in defaults.
// The structural colon heuristic always runs regardless of Phrases.
type PreambleValidator struct{ Phrases []string }

// defaultValidators returns the standard pipeline used when Config.Validators is nil.
func defaultValidators() []Validator {
    return []Validator{
        NonEmptyValidator{},
        MinWordsValidator{MinWords: MinOutputWords},
        UnchangedValidator{},
        PreambleValidator{}, // nil Phrases = built-in list
    }
}

// runValidators executes validators in order and returns the first failure.
func runValidators(validators []Validator, input, output string) error {
    for _, v := range validators {
        if err := v.Validate(input, output); err != nil {
            return err
        }
    }
    return nil
}
```

`ValidationReason` and its constants (`ValidationEmpty`, `ValidationTooShort`,
`ValidationUnchanged`, `ValidationPreamble`) are defined in `cleaner.go` alongside
`Result` — they are part of the exported public API.

`PreambleValidator.Validate` uses two independent weak signals (either triggers):

**a) Explicit phrase list** (case-insensitive prefix match on first non-empty line):
`"here is"`, `"here's"`, `"below is"`, `"below you"`, `"sure!"`, `"sure,"`
`"certainly"`, `"of course"`, `"i've cleaned"`, `"the following is"`,
`"the cleaned"`. When `Phrases` is non-nil, that slice replaces the built-in list
entirely — callers add multilingual or model-specific patterns without modifying
the package.

**b) Structural colon heuristic**: first non-empty line ends with `:` AND
has fewer than 12 words AND `!looksLikeTitle(firstLine)`.
Catches unlisted variants ("Here's your cleaned version:", non-English
equivalents) without an ever-growing phrase list. Always runs.

`looksLikeTitle` returns true when the line is 3 words or fewer.

**Why not strip the preamble instead?** Detecting reliably where a preamble ends
and the article begins is as hard as the original problem. Failing validation and
retrying is simpler and reuses the mechanism already in place; a second generation
usually complies.

`LLMCleaner.Clean` resolves the validator pipeline at call time:
```go
validators := cfg.Validators
if len(validators) == 0 {
    validators = defaultValidators()
}
```
On validation failure, `runValidators` returns a `*validationError` to the retry
loop. After all retries are exhausted, `errors.As` extracts the `ValidationReason`
and the caller receives `Result{UsedFallback: true, FailureReason: ValidationXxx,
Output: originalMarkdown}` with a nil error.

**Tests:** `validate_test.go` — table-driven.

`truncateAtParagraph` cases:
- Input shorter than limit → returned unchanged, bool false.
- Input exactly at limit → returned unchanged, bool false.
- Input over limit with `\n\n` before limit → cut at last paragraph break, bool true.
- Input over limit with `\n\n` only after limit → cut at exactly `maxChars`, bool true.
- Input over limit with no `\n\n` anywhere → cut at exactly `maxChars`, bool true.
- Multiple `\n\n` before limit → cut at the last one (not the first).

Per-validator cases (each tested independently via `Validate(input, output)`):
- `NonEmptyValidator`: empty output → `ValidationEmpty`; non-empty → nil.
- `MinWordsValidator{MinWords: 50}`: 49 words → `ValidationTooShort`; 50 words → nil; 51 words on 10,000-char input → nil.
- `MinWordsValidator{MinWords: 0}`: treated as `MinOutputWords`.
- `UnchangedValidator`: output == input → `ValidationUnchanged`; output ≠ input → nil.
- `PreambleValidator{}` (default phrases):
  - `"Here is the cleaned article:\n\n..."` → `ValidationPreamble`.
  - `"Sure! Here's the article:\n\n..."` → `ValidationPreamble`.
  - `"Here's your cleaned version:\n\n..."` → `ValidationPreamble` (structural heuristic).
  - `"Opinion: Why this matters\n\n..."` → nil (does not end with `:`).
  - `"Breaking:\n\n..."` → nil (`looksLikeTitle` true).
  - Normal paragraph → nil; markdown heading (`#`) → nil.
- `PreambleValidator{Phrases: []string{"bonjour,"}}`: custom phrase triggers `ValidationPreamble`; built-in phrases do not (caller has replaced the list).

Pipeline cases (`runValidators`):
- Empty validators slice → nil (no checks run).
- First validator fails → returns immediately, subsequent validators not called.
- All validators pass → nil.

`llm_test.go` — verify `LLMCleaner.Clean` uses `cfg.Validators` when non-nil, and
falls back to `defaultValidators()` when nil. Inject a custom validator that always
fails to confirm the pipeline is wired correctly without depending on LLM output.
Verify `Result.FailureReason` matches the custom validator's reason.

---

### Task C — Wire cleaner into `markdown.Parse`

Modify `internal/markdown/parse.go` to define a local `Cleaner` interface
and accept it in a new `ParseWithCleaner` entry point:

```go
// Cleaner is satisfied by any type that can pre-process raw markdown
// before parsing. internal/cleaner implements it implicitly.
type Cleaner interface {
    Clean(ctx context.Context, markdown string) (string, error)
}

// ParseWithCleaner runs the full pipeline, optionally pre-cleaning the raw
// markdown with the supplied Cleaner before processing.
//
// Contract: a valid *Article is returned whenever parse succeeds, regardless
// of whether cleaning succeeded. A non-nil error alongside a non-nil *Article
// means cleaning failed and the article was parsed from uncleaned text — the
// caller should log a warning but can continue. A nil *Article means parse
// itself failed and the error is always fatal.
func ParseWithCleaner(ctx context.Context, raw string, c Cleaner) (*Article, error) {
    cleaned, cleanErr := c.Clean(ctx, raw)
    if cleanErr != nil {
        cleaned = raw // fall back to uncleaned; cleanErr returned for caller visibility
    }
    article, err := parse(cleaned)
    if err != nil {
        return nil, err // parse failure is always fatal
    }
    return article, cleanErr
}

// Parse is unchanged for callers that do not use cleaning.
func Parse(raw string) (*Article, error) {
    return parse(raw)
}

func parse(s string) (*Article, error) { /* existing logic */ }
```

The interface is defined where it is consumed (`internal/markdown`), not where
it is implemented (`internal/cleaner`). Go structural typing means no import is
needed in either direction. The cmd layer is the only place that imports both
packages and wires them together.

**Adapter pattern (cmd layer):** `internal/cleaner.Cleaner` returns `(Result, error)`;
`internal/markdown.Cleaner` still uses `(string, error)`.  The cmd layer bridges
them with a small adapter that logs and records metrics before handing off to
`ParseWithCleaner`:

```go
type cleanerAdapter struct {
    inner cleaner.Cleaner
    log   io.Writer
}

func (a cleanerAdapter) Clean(ctx context.Context, md string) (string, error) {
    result, err := a.inner.Clean(ctx, md)
    if err != nil {
        return md, err // unrecoverable; propagate
    }
    if result.Truncated {
        fmt.Fprintf(a.log, "cleaner: input truncated before send\n")
    }
    if result.UsedFallback {
        reason := "network_or_parse"
        if result.FailureReason != "" {
            reason = string(result.FailureReason)
        }
        fmt.Fprintf(a.log, "cleaner: fallback to original (reason=%s retries=%d duration=%s)\n",
            reason, result.RetryCount, result.Duration)
    }
    return result.Output, nil
}
```

This keeps `internal/markdown` ignorant of `Result` while giving the cmd layer
full access to telemetry.  Future callers that want raw `Result` values (metrics
exporters, benchmarking tools) can call `inner.Clean` directly.

The cmd layer uses `article == nil` — not the error type — to decide whether to
abort. If `ParseWithCleaner` returns a non-nil article, the fallback already
happened inside the adapter; the error is informational:

```go
article, err := markdown.ParseWithCleaner(ctx, raw, adapter)
if article == nil {
    return err // fatal: parse itself failed
}
if err != nil {
    // unrecoverable cleaner failure (context cancelled, etc.)
    // ParseWithCleaner already fell back to raw; log and continue
    log.Warnf("cleaning failed, using uncleaned text: %v", err)
}
```

`internal/markdown` never imports `internal/cleaner` — no cross-package sentinel
checks are needed in the cmd layer.

**Tests:** `parse_test.go` — table-driven cases for `ParseWithCleaner`:
- Cleaner succeeds → non-nil article, nil error.
- Cleaner adapter returns fallback string (UsedFallback internally) → non-nil article (from original), nil error.
- Cleaner adapter returns unrecoverable error (context cancelled) → non-nil article (from raw), non-nil error.
- Parse fails on cleaned text → nil article, non-nil error (fatal path).

---

### Task D — Config wiring

In `cmd/root.go` (or wherever Viper config is read), map the new keys:

```go
viper.SetDefault("cleaner.timeout_secs", 60)
// max_input_chars intentionally has no Viper default; zero value triggers
// DefaultMaxInputChars inside LLMCleaner.
```

In `cmd/generate.go` and `cmd/all.go`:

1. Read `cleaner.endpoint`, `cleaner.model`, `cleaner.timeout_secs`, `cleaner.max_input_chars` from Viper.
2. Construct `cleaner.Config` and call `cleaner.New(cfg)`.
3. Wrap the resulting `Cleaner` in a `cleaner.StatsCollector`:
   ```go
   collector := cleaner.NewStatsCollector(cleaner.New(cfg))
   ```
4. Pass `collector` (via the adapter) to `markdown.ParseWithCleaner`.
5. Bind `--noclean` persistent flag; when set, pass `cleaner.NoOpCleaner{}` instead regardless of config (no stats collector needed for a no-op).
6. Set `cfg.Log = os.Stderr` before calling `cleaner.New(cfg)` when `--verbose` is active — all configuration is supplied at construction, no post-construction mutation.
7. After all episodes are processed, when `--verbose` is active, print `collector.Stats()` to stderr:
   ```
   cleaner stats: requests=N fallbacks=N retries=N truncated=N avg_latency=Xms
   cleaner validation failures: empty=N too_short=N unchanged=N preamble=N
   ```
   Only emit the validation failures line when `len(stats.ValidationFailures) > 0`.
8. Check `article == nil` — not the error type — to decide whether to abort.
   Non-nil article + non-nil error → log warning and continue (cleaner failed
   but `ParseWithCleaner` already fell back to raw, regardless of error type).
   Nil article → fatal (parse itself failed).

Update `config.yaml` with commented-out cleaner block:
```yaml
# cleaner:
#   endpoint: "http://localhost:8080"   # llama-server default port
#   model: ""                           # leave empty for llama-server; set for Ollama
#   timeout_secs: 60
#   max_input_chars: 120000             # 0 or omit to use the built-in default
```

**Tests:** update `cmd/generate_test.go` and `cmd/all_test.go` for `--noclean`
flag and cleaner config path.

---

### Task E — `podcast config doctor` checks

In `cmd/config.go`, add two new checks to the doctor command:

1. If `cleaner.endpoint` is set: send `GET {endpoint}/health` with a 3s timeout.
   Discard the response body. Any HTTP response (including 4xx/5xx) counts as
   reachable — only a connection error or timeout triggers a warning.

   Do **not** probe `/v1/chat/completions` even with a minimal payload: some
   inference servers log, meter, or warm a model on every inference call,
   regardless of how short the content is. A reachability check should have
   no side-effects.

   `/health` is the conventional liveness path for llama-server and Ollama.
   If the server does not implement it, a 404 response still confirms the
   server is reachable — the check logic is identical either way.
2. If `cleaner.endpoint` is set and `cleaner.model` is empty: print an
   informational note that `model` is required for Ollama but not llama-server.

**Tests:** `cmd/config_test.go` — mock server for reachability check:
- Server responds with any status → no warning.
- Connection refused → warning printed.
- Server hangs past 3s → warning printed.

---

### Task F — Update `docs/initial-context.md`

Add `cleaner` to the directory layout table and document the new config keys
and `--noclean` flag in the CLI subcommands section.

---

### Sequence

```
A (skeleton)  →  B (LLMCleaner)  →  B2 (validation)  →  C (wire into parse)  →  D (config + flags)  →  E (doctor)  →  F (docs)
```

A, B, and B2 can be done in a single sitting (all within `internal/cleaner`);
C–D are the integration step; E and F are polish.

---

### Definition of Done

- `make check` passes (fmt + vet + lint + test).
- Coverage ≥ 85%.
- `--noclean` flag present on `generate` and `all`.
- `podcast config doctor` reports cleaner endpoint status.
- `internal/cleaner` has zero imports from other `internal/` packages.
- `Result` struct is exported from `internal/cleaner` with `Output`, `Truncated`, `UsedFallback`, `FailureReason`, `RetryCount`, and `Duration` fields.
- Input is truncated at the last paragraph break before `MaxInputChars` (default 120,000) before every LLM request; `Result.Truncated` is set when this occurs.
- `ValidationReason` type and constants (`ValidationEmpty`, `ValidationTooShort`, `ValidationUnchanged`, `ValidationPreamble`) are exported.
- `Validator` interface and concrete types (`NonEmptyValidator`, `MinWordsValidator`, `UnchangedValidator`, `PreambleValidator`) are exported; callers can supply a custom `Config.Validators` slice.
- `DefaultSystemPrompt` is exported; callers can override via `Config.SystemPrompt` for non-English content without modifying the package.
- `validationError` is unexported; callers read `Result.FailureReason` directly, no `errors.Is`/`errors.As` needed at call sites.
- `cmd/generate` and `cmd/all` log a warning (including the `FailureReason` value) when the adapter sees `Result.UsedFallback` and fall back to uncleaned text rather than aborting.
- `StatsCollector` wraps the `LLMCleaner` in `cmd/generate` and `cmd/all`; `--verbose` prints aggregated stats (requests, fallbacks, retries, truncated, avg latency, per-reason validation failure counts) to stderr after all episodes are processed.
- `docs/initial-context.md` reflects the new package and config.
