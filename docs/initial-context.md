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
Makefile        all dev tasks
```

## Key Commands

```
make test        # go test ./... -v
make coverage    # test + coverage %
make lint        # golangci-lint run ./...
make fmt         # gofmt -w .
make vet         # go vet ./...
make check       # fmt + vet + lint + test (run before committing)
make check-ci    # lint + build + coverage >= 85% (mirrors CI)
make build       # produces bin/podcast
```

## Testing Standards

- 85% coverage minimum (enforced in CI)
- Test files live alongside source: `foo.go` → `foo_test.go`
- TDD: write the failing test first, watch it fail, then implement

## Linting Rules

golangci-lint with: `govet`, `errcheck`, `staticcheck`, `unused`, `ineffassign`, `godot` (comments end with `.`), `noctx`

## Config System

`config.yaml` is the committed base; `config.local.yaml` (git-ignored) overlays secrets locally. Viper maps env vars: `JOPLIN_API_TOKEN` → `joplin.api_token`.

## CI

`.github/workflows/ci.yml` — build + test on every push/PR to `main`
`.github/workflows/quality-check.yml` — lint + 85% coverage gate
`.github/workflows/release.yml` — goreleaser on tags

## Release

`make release` — requires `GITHUB_TOKEN` in env and a pushed git tag. Produces macOS (amd64 + arm64) `.tar.gz` archives via GoReleaser.
