# podcast-creator: Agent Context

## Purpose

CLI tool (Go) that converts Joplin notes into a self-hosted podcast: pulls articles from the Joplin API, converts text to speech via pocket-tts + `ffmpeg`, builds an RSS feed, and publishes to GitHub Pages.

## Tech Stack

- Go 1.22, Cobra (CLI), Viper (config)
- macOS build target; requires pocket-tts (separate install) and ffmpeg
- golangci-lint for linting

## Directory Layout

```
cmd/            CLI commands (one file per subcommand)
internal/
  cleaner/      LLM-based article pre-cleaner (strips web-clipper noise before TTS)
  episode/      episode metadata & slug generation
  feed/         RSS feed building & scanning
  git/          GitHub Pages publishing
  joplin/       Joplin REST API client
  markdown/     article parsing & text cleanup
  tts/          text-to-speech provider interface + pocket-tts HTTP client
docs/           user and developer guides
scripts/        helper shell scripts
main.go         entry point
config.yaml     base config (committed, no secrets)
Makefile        settings and this repository's own targets
mk/             targets shared by every Go repository, managed by frip
```

## Key Commands

```
make test        # go test ./... (narrow with ARGS="./cmd -run TestX")
make test-cov    # test, fail under 85% coverage
make lint        # golangci-lint run ./...
make fmt         # gofmt -w .
make vet         # go vet ./...
make qa          # lint + build + test-cov (run before committing)
make build       # produces bin/podcast
```

## Testing Standards

- 85% coverage minimum (enforced in CI)
- Test files live alongside source: `foo.go` → `foo_test.go`
- TDD: write the failing test first, watch it fail, then implement

## Linting Rules

golangci-lint with: `govet`, `errcheck`, `staticcheck`, `unused`, `ineffassign`, `godot` (comments end with `.`), `noctx`

## CLI Subcommands

```
podcast select                   # browse Joplin notes and tag chosen ones as queued
podcast generate [-v] [--noclean]  # synthesise MP3s + write metadata for queued notes, mark published
podcast feed                     # rebuild feed.xml from episode metadata in output.dir
podcast publish                  # git add/commit/push the output directory to GitHub Pages
podcast all [-v] [--noclean]     # generate → feed → publish in one step (tags only on full success)
podcast list                     # list published episodes
podcast archive                  # remove old episodes from the output directory
podcast config init              # scaffold config.yaml (--global, --interactive, --force)
podcast config doctor            # validate loaded config; reports missing token, bad paths, etc.
```

`-v` / `--verbose` on `generate` and `all` prints TTS request/response details to stderr.

`--noclean` on `generate` and `all` skips the LLM cleaner even when `cleaner.endpoint` is configured.

## Config System

`config.yaml` is the committed base; `config.local.yaml` (git-ignored) overlays secrets locally. Viper maps env vars: `JOPLIN_API_TOKEN` → `joplin.api_token`.

### Cleaner config (optional)

```yaml
cleaner:
  endpoint: "http://localhost:8080"   # llama-server default port; set to enable LLM cleaning
  model: ""                           # leave empty for llama-server; required for Ollama
  timeout_secs: 60                    # per-request timeout (default 60)
  max_input_chars: 120000             # truncate input before sending (default 120000)
```

When `cleaner.endpoint` is absent the cleaner is disabled and notes pass through unchanged. `podcast config doctor` reports endpoint reachability when the key is set.

## CI

`.github/workflows/ci.yml` — build + test on every push/PR to `main`
`.github/workflows/quality-check.yml` — lint + 85% coverage gate
`.github/workflows/release.yml` — goreleaser on tags

## Release

`make release` — requires `GITHUB_TOKEN` in env and a pushed git tag. Produces macOS (amd64 + arm64) `.tar.gz` archives via GoReleaser.
