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
- Document how to set up the `output/` GitHub Pages repo (one-time)
- Document local testing before publish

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
2. **Build from source** — `git clone …`, `make build`
3. **Configuration** — annotated `config.yaml` reference (all keys, defaults, env vars).
   For local development, copy to `config.local.yaml` and edit; the tool auto-merges it
   on top of `config.yaml` (see Task 24f). `config.local.yaml` is gitignored.
4. **Make targets** — `test`, `coverage`, `coverage-html`, `lint`, `check`, `serve`
5. **Local testing** — same as user guide; `make serve` is a shorthand for
   `cd $(output.dir) && python3 -m http.server 8080`. Note: reads `output.dir` from
   config, or defaults to `./output`.
6. **Project layout** — directory tree with one-line description per package
7. **Release** — how to cut a release (see Task 24d)
8. **Future phases** — list from the initial plan (RSS autodiscovery, HTML→MD, LLM summarisation, TUI, more TTS providers)

---

### Task 24c — User guide

Create `docs/user-guide.md`. Audience: people who will run pre-built binaries and never
touch the source code. They have no local clone of this repo.

**Sections:**

1. **What you need**
   - macOS (Apple Silicon or Intel)
   - Joplin desktop app with Web Clipper service enabled (Settings → Web Clipper)
   - `ffmpeg` — `brew install ffmpeg`
   - A GitHub account

2. **Install**
   - Download the latest `podcast-darwin-arm64` (Apple Silicon) or `podcast-darwin-amd64` (Intel)
     from the [Releases page](https://github.com/gotofritz/podcast-creator/releases)
   - Unpack, make executable, and move it to your PATH:
     ```bash
     tar -xzf podcast-*.tar.gz
     chmod +x podcast
     mv podcast /usr/local/bin/podcast
     ```
   - Create your config file in the standard location:
     ```bash
     mkdir -p ~/.podcast
     curl -o ~/.podcast/config.yaml https://raw.githubusercontent.com/gotofritz/podcast-creator/main/config.yaml
     ```
   - Edit `~/.podcast/config.yaml` with your podcast title, author, GitHub Pages URL, etc.
   - The tool always finds this file automatically — no flags needed, works from any directory.

3. **One-time: set up a GitHub Pages audio repository**

   The tool needs a local folder that is a git repo pointing at GitHub Pages.
   This is where your MP3 files and RSS feed will live. It is completely separate
   from the `podcast` binary — you can have multiple such repos for different podcasts,
   each with its own `config.local.yaml`.

   **Step 1 — Create the GitHub repository**
   - Go to github.com → New repository, e.g. `yourname/podcast-audio`
   - Leave it empty (no README, no .gitignore)

   **Step 2 — Enable GitHub Pages**
   - In the new repo: Settings → Pages → Source: "Deploy from a branch"
   - Branch: `main`, folder: `/ (root)` → Save
   - Your feed will be at `https://yourname.github.io/podcast-audio/feed.xml`

   **Step 3 — Clone it locally**
   ```bash
   git clone https://github.com/yourname/podcast-audio.git ~/podcast-audio
   ```
   (The folder can be anywhere on your machine — it does not need to be inside
   any other project.)

   **Step 4 — Point the config at it**

   In `config.local.yaml` set:
   ```yaml
   output:
     dir: ~/podcast-audio
   publish:
     base_url: https://yourname.github.io/podcast-audio
   ```

   **Step 5 — Add your podcast artwork**
   - Drop a square PNG (minimum 1400×1400 px) into `~/podcast-audio/` as `artwork.png`
   - Set `podcast.image_url` in `config.local.yaml` to
     `https://yourname.github.io/podcast-audio/artwork.png`
   - Commit and push it:
     ```bash
     cd ~/podcast-audio && git add artwork.png && git commit -m "add artwork" && git push
     ```

4. **Set your Joplin API token**

   Find the token in Joplin → Settings → Web Clipper. Add to your shell profile
   (`~/.zshrc` or `~/.bash_profile`):
   ```bash
   export JOPLIN_API_TOKEN=your_token_here
   ```

5. **Local testing before publishing**

   Before running `podcast publish` you can verify the audio and feed locally.

   **Check the audio** — open any `.mp3` in your output folder directly in Finder or
   QuickLook. No server needed.

   **Check the feed** — serve the output folder over HTTP:
   ```bash
   cd ~/podcast-audio && python3 -m http.server 8080
   ```
   Then open `http://localhost:8080/feed.xml` in a browser to inspect the XML.

   **Test in a real podcast app** — subscribe to `http://localhost:8080/feed.xml` in an
   app that accepts custom feed URLs:
   - [gPodder](https://gpodder.github.io) (macOS/Linux desktop, free)
   - [AntennaPod](https://antennapod.org) (Android, free)

   If testing on a phone or other device on the same Wi-Fi, replace `localhost` with
   your Mac's local IP address (System Settings → Wi-Fi → Details → IP Address).

6. **Daily use**
   ```bash
   podcast select              # pick articles from Joplin to queue
   podcast generate            # convert queued articles to audio
   podcast feed                # build feed.xml
   # optional: cd ~/podcast-audio && python3 -m http.server 8080
   podcast publish             # push to GitHub Pages
   podcast archive --older-than 90d   # remove old episodes
   podcast list                # show episode status
   podcast all                 # generate + feed + publish in one shot
   ```
   Or run the full pipeline: `podcast select && podcast all`

7. **Submit your feed to podcast directories** (one-time)
   - Your feed URL is `https://yourname.github.io/podcast-audio/feed.xml`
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

### Task 24e — Clean up `output/` tracking

The current repo tracks `output/.gitkeep` to keep the directory in git. Now that the
output directory is an arbitrary path set in `config.local.yaml` (and never inside the
source repo for end users), this no longer makes sense.

**Changes:**

1. Remove `output/.gitkeep` from git tracking:
   ```bash
   git rm output/.gitkeep
   ```

2. Replace the `output/` block in `.gitignore` with a single blanket ignore:
   ```
   # output/ is a standalone git repo elsewhere on disk; ignore everything here
   output/
   ```

3. The tool (`cmd/generate.go` or wherever the output dir is first used) should create
   the directory with `os.MkdirAll` if it does not exist, so the `.gitkeep` is not needed
   for that purpose either.

---

### Task 24f — Fix config loading in `cmd/root.go`

Currently `viper.SetConfigName("config")` only matches `config.yaml`, so the developer
convention of `config.local.yaml` silently does nothing. Fix `initConfig` to:

1. Load `config.yaml` (or `~/.podcast/config.yaml`) as the base
2. Then look for and merge `config.local.yaml` from the same directory if it exists

**Updated `initConfig` in `cmd/root.go`:**

```go
func initConfig() {
    if cfgFile != "" {
        viper.SetConfigFile(cfgFile)
        if err := viper.ReadInConfig(); err != nil {
            fmt.Fprintf(os.Stderr, "Error reading config: %v\n", err)
            os.Exit(1)
        }
        return
    }

    viper.SetConfigName("config")
    viper.SetConfigType("yaml")
    viper.AddConfigPath(".")
    viper.AddConfigPath("$HOME/.podcast")
    viper.AutomaticEnv()

    // base config — missing is fine (defaults or env vars may suffice)
    _ = viper.ReadInConfig()

    // local overrides — merge if present, ignore if absent
    viper.SetConfigName("config.local")
    _ = viper.MergeInConfig()
}
```

This means:
- **Users** put everything in `~/.podcast/config.yaml` and never need `config.local.yaml`
- **Developers** keep secrets/local paths in `config.local.yaml` (gitignored), which
  silently overrides the committed `config.yaml`
- `--config /path/to/file.yaml` still works as an explicit override for scripting
  multiple podcast repos

---

## Summary table

| Task | What | Output files |
|------|------|--------------|
| ~~24a~~  | ~~Slim README~~ | ~~`README.md`~~ |
| ~~24b~~  | ~~Developer guide~~ | ~~`docs/developer-guide.md`~~ |
| ~~24c~~  | ~~User guide~~ | ~~`docs/user-guide.md`~~ |
| ~~24d~~  | ~~GoReleaser config + Makefile `release` + `serve` targets~~ | ~~`.goreleaser.yaml`, `Makefile`~~ |
| ~~24e~~  | ~~Remove `output/.gitkeep`, update `.gitignore`~~ | ~~`.gitignore`~~ |
| ~~24f~~  | ~~Fix config loading: auto-merge `config.local.yaml`~~ | ~~`cmd/root.go`~~ |
| ~~24g~~  | ~~Automated release via GitHub Actions on `v*` tag~~ | ~~`.github/workflows/release.yml`~~ |
