# joplin-podcast

A CLI tool that pulls articles from Joplin, converts them to audio using
macOS `say` + `ffmpeg`, and publishes them as a podcast RSS feed via GitHub Pages.

## Prerequisites

- Go 1.22+
- macOS (for `say`)
- `ffmpeg` — `brew install ffmpeg`
- `golangci-lint` — `brew install golangci-lint` (for development)
- Joplin desktop app with Web Clipper service enabled

## Quick start

```bash
cp config.yaml config.local.yaml   # edit with your details
export JOPLIN_API_TOKEN=your_token_here

go run . hello                     # smoke test
make build                         # build binary to bin/podcast
```

## Usage

```bash
podcast select              # pick articles from Joplin to queue
podcast generate            # convert queued articles to audio
podcast feed                # build feed.xml
podcast publish             # push output/ to GitHub Pages
podcast archive --older-than 90d  # remove old episodes
podcast list                # show episode status
podcast all                 # generate + feed + publish

# Or run the full pipeline:
./scripts/new-episode.sh
```

## Development

```bash
make test           # run tests
make coverage       # run tests with per-package coverage summary
make coverage-html  # run tests and open an HTML coverage report in the browser
make lint           # run golangci-lint
make check          # fmt + vet + lint + test (run before committing)
```

## Docs

See `docs/plans/` for planning documents.
