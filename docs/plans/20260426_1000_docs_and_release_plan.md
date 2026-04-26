# Joplin Podcast CLI — Docs Restructure & Release Plan
_Created: 2026-04-26_

---

## Approach

No TDD here — this cycle is documentation and release infrastructure.
Each task is self-contained and can be done independently.

---

## Cycle 24 — Documentation restructure + GitHub Releases

### Overview

- Slim down `README.md` to a short description + links
- Create `docs/developer-guide.md` for contributors and self-hosters (content currently in `README.md`)
- Create `docs/user-guide.md` for people who will just run the tool
- Add GoReleaser to produce signed binaries on GitHub Releases
- Reference download/install instructions in both guides

---

### Task 24a — Slim README

Replace the current `README.md` with a short paragraph describing what the tool does,
followed by links to the two new guides.

**Target structure:**

```markdown
# joplin-podcast

A CLI tool that pulls articles from Joplin, converts them to audio using
macOS `say` + `ffmpeg`, and publishes them as a podcast RSS feed via GitHub Pages.
Fully self-hosted, free, EU-friendly, no third-party podcast platform required.

- [User guide](docs/user-guide.md) — install and use the tool, no coding required
- [Developer guide](docs/developer-guide.md) — build from source, contribute, extend
```

---

### Task 24b — Developer guide

Create `docs/developer-guide.md`. Audience: developers who want to build from source,
run tests, contribute, or extend the tool.

**Sections:**

1. **Prerequisites** — Go 1.22+, macOS, ffmpeg, golangci-lint, Joplin desktop
2. **Build from source** — `git clone …`, `make build`, `cp config.yaml config.local.yaml`
3. **Configuration** — annotated `config.yaml` reference (all keys, defaults, env vars)
4. **Make targets** — `test`, `coverage`, `coverage-html`, `lint`, `check`
5. **Project layout** — directory tree with one-line description per package
6. **Release** — how to cut a release (see Task 24d)
7. **Future phases** — list from the initial plan (RSS autodiscovery, HTML→MD, LLM summarisation, TUI, more TTS providers)

---

### Task 24c — User guide

Create `docs/user-guide.md`. Audience: people who will run pre-built binaries and never
touch the source code.

**Sections:**

1. **What you need**
   - macOS (Apple Silicon or Intel)
   - Joplin desktop app with Web Clipper service enabled (Settings → Web Clipper)
   - `ffmpeg` — `brew install ffmpeg`
   - A GitHub account and a GitHub Pages repository for hosting audio files

2. **Install**
   - Download the latest `podcast-darwin-arm64` (Apple Silicon) or `podcast-darwin-amd64` (Intel)
     from the [Releases page](https://github.com/gotofritz/podcast-creator/releases)
   - Make it executable and move it to your PATH:
     ```bash
     chmod +x podcast-darwin-arm64
     mv podcast-darwin-arm64 /usr/local/bin/podcast
     ```

3. **First-time setup**
   - Copy the sample config and fill in your details:
     ```bash
     cp config.yaml config.local.yaml
     ```
   - Set your Joplin API token (found in Joplin → Settings → Web Clipper):
     ```bash
     export JOPLIN_API_TOKEN=your_token_here
     ```
   - Set up the `output/` directory as a git repo pointing at your GitHub Pages branch
     (do this once; `podcast publish` will push to it automatically)

4. **Daily use**
   ```bash
   podcast select              # pick articles from Joplin to queue
   podcast generate            # convert queued articles to audio
   podcast feed                # build feed.xml
   podcast publish             # push output/ to GitHub Pages
   podcast archive --older-than 90d   # remove old episodes
   podcast list                # show episode status
   podcast all                 # generate + feed + publish in one shot
   ```
   Or run the full pipeline in one go: `./scripts/new-episode.sh`

5. **Submit your feed to podcast directories** (one-time)
   - Your feed URL is `https://<yourname>.github.io/<your-podcast>/feed.xml`
   - Submit it at [Spotify for Podcasters](https://podcasters.spotify.com) and
     [Apple Podcasts Connect](https://podcastsconnect.apple.com)

---

### Task 24d — GoReleaser setup

Add GoReleaser to automate building and publishing macOS binaries to GitHub Releases.

**New file: `.goreleaser.yaml`**

```yaml
version: 2

builds:
  - main: ./main.go
    binary: podcast
    goos: [darwin]
    goarch: [amd64, arm64]
    env: [CGO_ENABLED=0]
    ldflags:
      - -s -w -X main.version={{.Version}}

archives:
  - format: tar.gz
    name_template: "{{ .ProjectName }}-{{ .Version }}-{{ .Os }}-{{ .Arch }}"

checksum:
  name_template: "checksums.txt"

release:
  github:
    owner: gotofritz
    name: podcast-creator
  draft: false
  prerelease: auto
```

**New Makefile target:**

```makefile
release:
    goreleaser release --clean
```

**Install goreleaser** (developer machine only, not a Go dependency):

```bash
brew install goreleaser
```

**Cutting a release:**

```bash
git tag v1.0.0
git push origin v1.0.0
make release          # builds, signs checksums, uploads to GitHub Releases
```

GoReleaser reads `GITHUB_TOKEN` from the environment; set it once in your shell profile.

---

## Summary table

| Task | What | Output |
|------|------|--------|
| 24a  | Slim README | `README.md` |
| 24b  | Developer guide | `docs/developer-guide.md` |
| 24c  | User guide | `docs/user-guide.md` |
| 24d  | GoReleaser config + Makefile target | `.goreleaser.yaml`, `Makefile` |
