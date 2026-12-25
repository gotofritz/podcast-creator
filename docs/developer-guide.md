# Developer Guide

For end-user install instructions see [user-guide.md](user-guide.md).

## Prerequisites

- Go 1.22+
- macOS (Apple Silicon or Intel)
- `ffmpeg` — `brew install ffmpeg`
- `pocket-tts` ([kyutai-labs/pocket-tts](https://github.com/kyutai-labs/pocket-tts)) — the
  recommended way is via `uv` (no permanent install required):
  ```bash
  uvx pocket-tts serve        # starts the TTS server at http://localhost:8000
  ```
  Or install it permanently first:
  ```bash
  uv tool install pocket-tts
  pocket-tts serve
  ```
  The server must be running whenever you call `podcast generate`.
  Python 3.10+ and PyTorch 2.5+ are required.
- `golangci-lint` — `brew install golangci-lint`
- `goreleaser` — `brew install goreleaser` (only needed to cut releases)
- Joplin desktop app with Web Clipper service enabled (Settings → Web Clipper)

## Build from source

```bash
git clone https://github.com/gotofritz/podcast-creator.git
cd podcast-creator
make build          # produces bin/podcast
```

## Configuration

`config.yaml` is the committed base config with placeholder values. It is safe to commit
because it contains no secrets.

For local development, copy it and fill in your real values:

```bash
cp config.yaml config.local.yaml
```

`config.local.yaml` is gitignored. The tool automatically merges it on top of `config.yaml`
at startup, so your local values silently override the defaults without any flags.

### config.yaml reference

```yaml
podcast:
  title: "My Reading List"        # feed title shown in podcast apps
  description: "Articles I found interesting"
  author: "Your Name"
  email: "you@example.com"
  language: "en"
  base_url: "https://yourname.github.io/your-podcast"   # GitHub Pages root URL
  image_url: "https://yourname.github.io/your-podcast/artwork.png"

tts:
  provider: pocket-tts        # run: uvx pocket-tts serve
  url: http://localhost:8000  # pocket-tts default address

output:
  dir: ./output       # path to the GitHub Pages git repo (any location on disk)

publish:
  branch: main        # branch podcast publish pushes to

joplin:
  api_url: "http://localhost:41184"
  api_token: ""       # set via JOPLIN_API_TOKEN env var — never hardcode
  tag_queued: "podcast:queued"
  tag_published: "podcast:published"

# cleaner — optional; omit the entire block to disable
# cleaner:
#   endpoint: "http://localhost:8080"   # llama-server default port; set to enable
#   model: ""                           # leave empty for llama-server; required for Ollama
#   timeout_secs: 60                    # per-request timeout (default 60)
#   max_input_chars: 120000             # truncate input before sending (default 120000)
```

The `cleaner` section is optional. When `cleaner.endpoint` is absent the cleaner
is disabled and a `NoOpCleaner` is used — the article text passes through unchanged.
`podcast config doctor` reports endpoint reachability when the key is set.

`cleaner.timeout_secs` defaults to 60 via `viper.SetDefault` in `cmd/root.go`.
`cleaner.max_input_chars` has no Viper default; zero triggers `DefaultMaxInputChars`
(120 000) inside `LLMCleaner`. The `--noclean` flag on `generate` and `all`
substitutes a `NoOpCleaner` for that run regardless of config.

`JOPLIN_API_TOKEN` is read from the environment automatically (Viper's `AutomaticEnv`).
Add it to your shell profile:

```bash
export JOPLIN_API_TOKEN=your_token_here
```

## Make targets

| Target | Description |
|--------|-------------|
| `make build` | Compile binary to `bin/podcast` |
| `make install` | Install `podcast` to `$GOPATH/bin` |
| `make test` | Run all tests; narrow with `ARGS="./cmd -run TestX"` |
| `make test-verbose` | Run all tests with verbose output |
| `make test-race` | Run tests with race detector |
| `make test-cov` | Run tests, fail under 85% coverage in total or in an `internal/` package |
| `make coverage-html` | Run tests, open HTML coverage report |
| `make lint` | Run golangci-lint, installing the version pinned in CI first |
| `make fmt` | Format all Go files with gofmt |
| `make vet` | Run go vet |
| `make qa` | Lint, build and `test-cov` (run before committing) |
| `make serve` | Serve `output/` at http://localhost:8080 for local feed testing |
| `make release` | Build and publish a GitHub Release via GoReleaser |
| `make release-patch` | Tag the next patch version and push it (also `-minor`, `-major`) |

`make help` lists every target. The shared ones are in `mk/common.mk` and
`mk/go.mk`, kept in step by [frip](https://github.com/gotofritz/fripouille).

## Local testing

### Starting the TTS server

pocket-tts must be running in a separate terminal before you call `podcast generate`.
The first invocation downloads model weights from Hugging Face automatically.

```bash
uvx pocket-tts serve --voice alba
```

The server starts at `http://localhost:8000`, matching the default `tts.url` in
`config.yaml`. To use a different port, pass `--port` and update `tts.url` accordingly.

Available voices: `alba`, `anna`, `jane`, `mary`, `eve`, `vera`, `marius`, `jean`,
`paul`, `george`, `charles`, `michael`, and others — see the
[pocket-tts README](https://github.com/kyutai-labs/pocket-tts) for the full list.

**Check audio** — open any `.mp3` in `output/` directly in Finder or QuickLook.

**Check the feed** — start a local HTTP server:

```bash
make serve
```

Open `http://localhost:8080/feed.xml` in a browser to inspect the XML. Subscribe to
`http://localhost:8080/feed.xml` in [gPodder](https://gpodder.github.io) or
[AntennaPod](https://antennapod.org) for a realistic podcast app test.

If `output.dir` in your config points somewhere other than `./output`, run the server
from that directory directly:

```bash
cd /path/to/your/output && python3 -m http.server 8080
```

## Project layout

```
podcast-creator/
├── main.go                   # entry point; injects version into cmd
├── config.yaml               # committed base config (no secrets)
├── go.mod / go.sum
├── Makefile
├── .goreleaser.yaml          # release config for GoReleaser
├── cmd/
│   ├── root.go               # Cobra root command + Viper config loading
│   ├── cleaner.go            # cleanerAdapter, buildCleaner, printCleanerStats
│   ├── select.go             # podcast select — Joplin triage UI
│   ├── generate.go           # podcast generate — notes → MP3 + meta.yaml
│   ├── feed.go               # podcast feed — meta.yaml files → feed.xml
│   ├── publish.go            # podcast publish — git push output/ to GitHub Pages
│   ├── archive.go            # podcast archive — remove old episodes
│   ├── list.go               # podcast list — show episode status
│   └── all.go                # podcast all — generate + feed + publish
├── internal/
│   ├── cleaner/              # LLM-based article pre-cleaner (strips web-clipper noise)
│   ├── joplin/               # Joplin Data API client (search, body, tag)
│   ├── markdown/             # text extraction and cleaning pipeline
│   ├── tts/                  # Provider interface + pocket-tts HTTP client
│   ├── feed/                 # RSS 2.0 feed builder and meta.yaml scanner
│   ├── episode/              # meta.yaml read/write, slug generation
│   └── git/                  # shell-out to git for publish
├── scripts/
│   └── new-episode.sh        # full pipeline: select + all
├── .claude/                  # Claude Code skills + hooks (see claude-addons.md)
│   ├── settings.json         # hook + statusline registration
│   ├── hooks/                # bash SessionStart / UserPromptSubmit / statusline
│   └── skills/               # tdd + caveman skill modules
└── docs/
    ├── developer-guide.md    # this file
    ├── user-guide.md
    ├── claude-addons.md      # .claude/ skills + hooks reference
    └── plans/                # timestamped planning documents
```

## Claude Code addons

The `.claude/` directory ships skill modules and hooks that shape how Claude
Code behaves in this repo (TDD workflow, caveman compression mode, statusline
badge). They are optional — nothing under `.claude/` is required to build,
test, or run the `podcast` binary. See [claude-addons.md](claude-addons.md)
for the full reference, including how to switch modes, configure defaults, or
remove the addons entirely.

## Cutting a release

Releases are automated. Pushing a version tag triggers the release workflow
(`.github/workflows/release.yml`), which runs GoReleaser on GitHub Actions and
publishes the binaries to a new GitHub Release — no local tooling required.

```bash
git tag v1.2.3
git push origin v1.2.3
```

That's it. GitHub Actions builds `podcast-darwin-amd64` and `podcast-darwin-arm64`,
packages them as `.tar.gz` archives with a `checksums.txt`, and uploads everything
to the release page automatically.

Use a pre-release tag (e.g. `v1.2.3-rc.1`) to publish a draft that won't appear
as "latest" to users.

`make release` still works for testing GoReleaser locally (requires
`brew install goreleaser`), but is not needed for normal releases.

## Future phases

1. **RSS autodiscovery** — fetch and parse RSS feeds automatically
2. **HTML → Markdown** — scrape and clean article pages (shift input boundary upstream of Joplin)
3. **Artifact preservation** — save `raw.md` and `cleaned.md` alongside episode files for prompt iteration and model comparison
4. **Theme classification** — group articles into themed episodes
5. **TUI** — replace the key-binding select UI with a proper terminal UI
6. **Additional TTS providers** — ElevenLabs, Azure (West Europe)
