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
- When no endpoint is configured, the pipeline is unchanged (NoOpCleaner).

#### Config keys (additive, no breaking changes)
```yaml
cleaner:
  endpoint: "http://localhost:8080"  # llama-server default; set to enable
  model: ""                          # required for Ollama; llama-server ignores it
  timeout_secs: 60
```

#### Package design — extractable later
`internal/cleaner` must be designed so it can be spun out as a standalone CLI tool or Go module with minimal friction:
- Zero imports from other `internal/` packages in this repo.
- Config passed in as a plain struct, not via Viper directly.
- The `Cleaner` interface and all types are self-contained.
- No references to podcast-creator domain types.

#### Interface
```go
type Cleaner interface {
    Clean(ctx context.Context, markdown string) (string, error)
}
```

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
After receiving the LLM response, `LLMCleaner` runs sanity checks before returning:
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

When any check fails, `Clean` returns the **original markdown** plus a sentinel error:
```go
return markdown, fmt.Errorf("cleaner: %w (%s)", ErrSuspiciousOutput, reason)
```

`ErrSuspiciousOutput` is exported so callers can `errors.Is`-check it and distinguish
validation failures from network or parse errors. The caller decides policy:
- `cmd/generate` / `cmd/all` log a warning and continue with uncleaned text (silent fallback).
- A stricter caller could treat it as fatal.

`MinOutputWords = 50` is an exported constant so the threshold is adjustable without
touching call sites.

#### Out of Scope
- Streaming responses.
- Choosing between llama-server and Ollama at runtime — the config endpoint determines which server is used.

---

## Implementation Plan

### Approach

TDD throughout. The `internal/cleaner` package is built first in isolation, then wired into the markdown pipeline, then surfaced via CLI flags and config doctor.

---

### Task A — `internal/cleaner` package skeleton

Create `internal/cleaner/cleaner.go`:

```go
package cleaner

import "context"

// Cleaner removes noise from a web-clipped markdown article.
type Cleaner interface {
    Clean(ctx context.Context, markdown string) (string, error)
}

// Config holds all parameters needed to construct a Cleaner.
// Passed as a plain struct so the package has no Viper dependency.
type Config struct {
    Endpoint    string // e.g. "http://localhost:8080"
    Model       string // required for Ollama; ignored by llama-server
    TimeoutSecs int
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

func (NoOpCleaner) Clean(_ context.Context, markdown string) (string, error) {
    return markdown, nil
}
```

**Tests:** `cleaner_test.go` — verify `New("")` returns `NoOpCleaner`, `New("http://x")` returns `*LLMCleaner`; `NoOpCleaner.Clean` returns input unchanged.

---

### Task B — `LLMCleaner` implementation

Create `internal/cleaner/llm.go`.

#### Logging

Add a `Log io.Writer` field — nil by default (silent); set to `os.Stderr`
when `--verbose` is active. Matches the pattern in `internal/tts/pocket.go`.

```go
type LLMCleaner struct {
    cfg Config
    Log io.Writer // nil = silent; set to os.Stderr for verbose output
}
```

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
| Request sent | reqID, attempt number, input size (chars) |
| Response received | reqID, HTTP status, response size (chars), duration |
| Validation failed | reqID, which check, reason string |
| Retry triggered | reqID, attempt number |
| Fallback triggered | reqID, reason (`ErrSuspiciousOutput` or other error) |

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
You are a text cleaning assistant. The user will give you a markdown document
that was clipped from a web page. It may contain navigation links, social
sharing buttons, comment sections, footers, advertisements, and other page
chrome that is not part of the article body.

Return ONLY the article body as clean markdown prose. Do not add any
explanation, preamble, or commentary. Do not alter the article's wording.
Preserve paragraph structure, headings, and lists where they are part of the article content.
Remove repeated navigation text and boilerplate even if it appears multiple times.
Strip all non-content elements.
```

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
for i := 0; i < 2; i++ {
    result, err = doRequest(ctx, ...)
    if err == nil {
        break
    }
    if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
        return "", err // caller cancelled — do not retry
    }
}
```

Retry on: network errors, 5xx responses, malformed JSON, `ErrSuspiciousOutput`
(a different generation may pass validation where the first did not).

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
- Happy path: server returns valid JSON → cleaned content returned.
- HTTP error (non-200) → error propagated.
- Malformed JSON response → error propagated.
- `choices` is JSON `null` → error returned.
- `choices` is an empty array → error returned.
- `choices[0].message` is `null` → error returned.
- `choices[0].message.content` is `""` (valid JSON, field present, empty string) →
  passes response parsing, reaches validation, fails check 1 (empty output) →
  `ErrSuspiciousOutput` returned. Distinct from the null/missing cases above.
- Response content has leading/trailing whitespace → stripped before returning.
- Context cancellation → request aborted, no retry.
- `TimeoutSecs: 0` → defaults to 60.
- Server returns 500 on first attempt, succeeds on second → success returned, two requests observed.
- Server returns 500 on both attempts → error returned.
- Server returns 400 → error returned immediately, no retry attempted.
- Server returns 404 → error returned immediately, no retry attempted.
- Server that never responds + short `TimeoutSecs` → times out and error returned (verifies `Client.Timeout` is wired independently of `ctx`).
- `Log` set to a `bytes.Buffer` → buffer receives output for each log site (request, response, validation failure, retry, fallback); exact format not asserted.
- `cfg.Model == ""` → request body contains `"model":"default"`.
- Any `cfg.Model` value → request body always contains `"stream":false`.

---

### Task B2 — Output validation

Create `internal/cleaner/validate.go`.

```go
// MinOutputWords is the minimum word count considered a valid cleaning result.
// Word count is input-independent: a ratio against the raw clipped note would
// wrongly reject valid output on heavily noisy pages where the article body
// is a small fraction of the total content.
const MinOutputWords = 50

// ErrSuspiciousOutput is returned when the LLM response fails sanity checks.
// The caller receives the original input alongside this error.
var ErrSuspiciousOutput = errors.New("suspicious output from cleaner")
```

`validate(input, output string) error` checks in order:
1. `len(strings.TrimSpace(output)) == 0` → empty output.
2. `len(strings.Fields(output)) < MinOutputWords` → too short.
3. `output == input` → unchanged (model did nothing).
4. Output begins with a preamble. Two independent weak signals; either triggers:

   **a) Explicit phrase list** (case-insensitive prefix match on first non-empty line):
   `"here is"`, `"here's"`, `"below is"`, `"below you"`, `"sure!"`, `"sure,"`
   `"certainly"`, `"of course"`, `"i've cleaned"`, `"the following is"`,
   `"the cleaned"`.
   Catches the most common patterns but will miss unlisted variants.

   **b) Structural colon heuristic**: first non-empty line ends with `:` AND
   has fewer than 12 words AND `!looksLikeTitle(firstLine)`.
   Catches unlisted variants ("Here's your cleaned version:", non-English
   equivalents) without an ever-growing phrase list.

   `looksLikeTitle` returns true when the line is 3 words or fewer — short
   enough to be a label or tag ("Breaking:", "Update:") rather than a
   conversational sentence. Note: "Opinion: Why this matters" does *not* end
   with `:` so it is never a candidate for this check.

Returns `ErrSuspiciousOutput` (wrapped with a reason string) on any failure, nil otherwise.

**Why not strip the preamble instead?** Detecting reliably where a preamble ends
and the article begins is as hard as the original problem. Failing validation and
retrying is simpler and reuses the mechanism already in place; a second generation
usually complies.

`LLMCleaner.Clean` calls `validate` after parsing the response. On failure it returns
`return markdown, fmt.Errorf("cleaner: %w (%s)", ErrSuspiciousOutput, reason)` — the
**original** markdown, not the suspicious output. `reason` is a short string identifying
which check failed (e.g. `"empty output"`, `"too short"`, `"identical to input"`,
`"preamble detected"`). `errors.Is` still works via `%w`; the reason appears in logs
and `err.Error()` without a second lookup.

**Tests:** `validate_test.go` — table-driven:
- Empty output → error.
- Output with 49 words → error.
- Output with 50 words → no error.
- Output with 51 words on a 10 000-char noisy input → no error (the case a ratio check would wrongly reject).
- Output identical to input → error.
- Output starts with `"Here is the cleaned article:\n\n..."` → error (phrase list).
- Output starts with `"Sure! Here's the article:\n\n..."` → error (phrase list).
- Output starts with `"Here's your cleaned version:\n\n..."` → error (structural: ends with `:`, 4 words, not a short label).
- Output starts with `"Opinion: Why this matters\n\n..."` → no error (does not end with `:`).
- Output starts with `"Update: Breaking changes\n\n..."` → no error (does not end with `:`).
- Output starts with `"Breaking:\n\n..."` → no error (structural: 1 word, `looksLikeTitle` true).
- Output starts with a normal paragraph → no error.
- Output starts with a markdown heading (`#`) → no error.
- Clean output passing all checks → no error.

`llm_test.go` — add cases verifying that `LLMCleaner.Clean` propagates `ErrSuspiciousOutput`
and returns the original input (not the bad output) when validation fails.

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

The cmd layer uses `article == nil` — not the error type — to decide whether to
abort. If `ParseWithCleaner` returns a non-nil article, the fallback already
happened internally; the error is informational regardless of its type:

```go
article, err := markdown.ParseWithCleaner(ctx, raw, c)
if article == nil {
    return err // fatal: parse itself failed
}
if err != nil {
    // cleaner failed (network, 5xx, bad JSON, ErrSuspiciousOutput, etc.)
    // ParseWithCleaner already fell back to raw; log and continue
    log.Warnf("cleaning failed, using uncleaned text: %v", err)
}
```

Checking `errors.Is(err, cleaner.ErrSuspiciousOutput)` at the call site would
be wrong: it would abort on network errors or 5xx responses even though
`ParseWithCleaner` has already recovered. The `article == nil` check is the
correct signal because it matches exactly what the contract guarantees.

`internal/markdown` never imports `internal/cleaner` — no `errors.Is` check
against cleaner-package sentinels is needed in the cmd layer.

**Tests:** `parse_test.go` — table-driven cases for `ParseWithCleaner`:
- Cleaner succeeds → non-nil article, nil error.
- Cleaner returns `ErrSuspiciousOutput` → non-nil article (from raw), non-nil error.
- Cleaner returns a network error → non-nil article (from raw), non-nil error.
- Parse fails on cleaned text → nil article, non-nil error (fatal path).

---

### Task D — Config wiring

In `cmd/root.go` (or wherever Viper config is read), map the new keys:

```go
viper.SetDefault("cleaner.timeout_secs", 60)
```

In `cmd/generate.go` and `cmd/all.go`:

1. Read `cleaner.endpoint`, `cleaner.model`, `cleaner.timeout_secs` from Viper.
2. Construct `cleaner.Config` and call `cleaner.New(cfg)`.
3. Pass resulting `Cleaner` to `markdown.ParseWithCleaner`.
4. Bind `--noclean` persistent flag; when set, pass `cleaner.NoOpCleaner{}` instead regardless of config.
5. Set `LLMCleaner.Log = os.Stderr` when `--verbose` is active (same flag already used for pocket-tts verbosity).
6. Check `article == nil` — not the error type — to decide whether to abort.
   Non-nil article + non-nil error → log warning and continue (cleaner failed
   but `ParseWithCleaner` already fell back to raw, regardless of error type).
   Nil article → fatal (parse itself failed).

Update `config.yaml` with commented-out cleaner block:
```yaml
# cleaner:
#   endpoint: "http://localhost:8080"   # llama-server default port
#   model: ""                           # leave empty for llama-server; set for Ollama
#   timeout_secs: 60
```

**Tests:** update `cmd/generate_test.go` and `cmd/all_test.go` for `--noclean`
flag and cleaner config path.

---

### Task E — `podcast config doctor` checks

In `cmd/config.go`, add two new checks to the doctor command:

1. If `cleaner.endpoint` is set: POST a minimal probe to
   `{endpoint}/v1/chat/completions` with a 3s timeout:
   ```json
   {"model":"default","stream":false,"messages":[{"role":"user","content":"ping"}]}
   ```
   Discard the response body. Any HTTP response (including 4xx/5xx) counts as
   reachable — only a connection error or timeout triggers a warning. This
   tests the real contract rather than a guessed health path.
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
- `ErrSuspiciousOutput` is exported and reachable via `errors.Is`.
- `cmd/generate` and `cmd/all` log a warning on `ErrSuspiciousOutput` and fall back to uncleaned text rather than aborting.
- `docs/initial-context.md` reflects the new package and config.
