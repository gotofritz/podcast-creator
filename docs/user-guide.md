# User Guide

This guide is for people who want to use `podcast` without writing any code.
For developer and contributor instructions see [developer-guide.md](developer-guide.md).

## What you need

- A Mac (Apple Silicon or Intel)
- [Joplin](https://joplinapp.org) desktop app with Web Clipper enabled
  (Joplin → Settings → Web Clipper → Enable Web Clipper Service)
- `ffmpeg` for audio conversion:
  ```bash
  brew install ffmpeg
  ```
  (If you don't have Homebrew: [brew.sh](https://brew.sh))
- `pocket-tts` for text-to-speech
  ([kyutai-labs/pocket-tts](https://github.com/kyutai-labs/pocket-tts)).
  The recommended way is via `uv` — no permanent install required:
  ```bash
  uvx pocket-tts serve        # starts TTS server at http://localhost:8000
  ```
  If you prefer a permanent install:
  ```bash
  uv tool install pocket-tts
  pocket-tts serve
  ```
  To install `uv` itself: [docs.astral.sh/uv](https://docs.astral.sh/uv/).
  Requires Python 3.10+ and PyTorch 2.5+. The server must be running
  whenever you use `podcast generate`.
- A free GitHub account

## Install

1. Go to the [Releases page](https://github.com/gotofritz/podcast-creator/releases)
   and download the latest archive for your Mac:
   - `podcast-creator-*-darwin-arm64.tar.gz` — Apple Silicon (M1/M2/M3/M4)
   - `podcast-creator-*-darwin-amd64.tar.gz` — Intel

2. Unpack, make executable, and move to your PATH:
   ```bash
   tar -xzf podcast-creator-*-darwin-*.tar.gz
   chmod +x podcast
   mv podcast /usr/local/bin/podcast
   ```

3. Verify it works:
   ```bash
   podcast --version
   ```

4. **macOS security prompt — expected, one-time only**

   The first time you run `podcast`, macOS will block it because the binary is not
   signed with an Apple Developer certificate. To allow it:

   - Open **System Settings → Privacy & Security**
   - Scroll down to the Security section — you will see a message saying
     `"podcast" was blocked from use because it is not from an identified developer`
   - Click **Open Anyway**, then confirm in the dialog that follows

   After that one-time step the binary runs normally with no further prompts.

   Alternatively, remove the quarantine flag from the terminal before first run:
   ```bash
   xattr -d com.apple.quarantine /usr/local/bin/podcast
   ```

## Set up the TTS server

`podcast generate` converts text to speech by talking to a small local server called
**pocket-tts** that runs entirely on your Mac. You start it in a terminal window,
leave it running in the background, and stop it when you are done for the day.

### Step 1 — Install uv

`uv` is a fast Python package manager. You only need it to run pocket-tts; you do not
need to know Python.

```bash
brew install uv
```

Or, without Homebrew:

```bash
curl -LsSf https://astral.sh/uv/install.sh | sh
```

### Step 2 — Start the server

Open a **new terminal window** (you will leave this one open while you work) and run:

```bash
uvx pocket-tts serve --voice alba
```

**First run only:** the model weights (~a few hundred MB) are downloaded automatically
from Hugging Face. This can take a couple of minutes depending on your connection.
Subsequent starts are instant.

When the server is ready you will see output like:

```
INFO:     Uvicorn running on http://0.0.0.0:8000 (Press CTRL+C to quit)
```

### Step 3 — Verify it is running

Open `http://localhost:8000` in your browser. You should see the pocket-tts web
interface where you can test voices interactively.

### Available voices

| Voice | Character |
|---|---|
| `alba` | Female |
| `anna` | Female |
| `jane` | Female |
| `mary` | Female |
| `eve` | Female |
| `vera` | Female |
| `marius` | Male |
| `jean` | Male |
| `paul` | Male |
| `george` | Male |
| `charles` | Male |
| `michael` | Male |

Pass any voice name with `--voice`:

```bash
uvx pocket-tts serve --voice jane
```

### Workflow: server + podcast tool

The server and the `podcast` command run in **separate terminal windows**:

| Window | What runs there |
|---|---|
| Terminal A | `uvx pocket-tts serve --voice alba` — leave open |
| Terminal B | `podcast generate`, `podcast all`, etc. |

Stop the server when you are done: switch to Terminal A and press **Ctrl+C**.

### Changing the server address

By default the server listens on `http://localhost:8000`, which matches the default
`tts.url` in `config.yaml`. If you need a different port:

```bash
# start on a different port
uvx pocket-tts serve --voice alba --port 9000

# update config.yaml to match
tts:
  url: http://localhost:9000
```

## First-time setup

### 1. Set up your GitHub Pages audio repository

This is where your MP3 files and RSS feed will be hosted. Do this once.

**Step 1 — Create a new GitHub repository**

Go to [github.com](https://github.com) → click the **+** → New repository.
Name it something like `podcast-audio`. Leave it completely empty (no README, no
.gitignore). Click Create repository.

**Step 2 — Enable GitHub Pages**

In your new repo: Settings → Pages → Source: "Deploy from a branch" →
Branch: `main`, folder: `/ (root)` → Save.

Your feed URL will be: `https://yourname.github.io/podcast-audio/feed.xml`

**Step 3 — Clone it to your Mac**

```bash
git clone https://github.com/yourname/podcast-audio.git ~/podcast-audio
```

The folder can be anywhere — `~/podcast-audio` is just a suggestion.
If you put `config.yaml` inside the cloned repo (`output.dir: .`), the path
is resolved automatically. If you use a global config, update `output.dir`
to match wherever you cloned it.

**Step 4 — Add your podcast artwork**

Podcast directories require a square image, at least 1400×1400 px.

```bash
cp /path/to/your/artwork.png ~/podcast-audio/artwork.png
cd ~/podcast-audio
git add artwork.png
git commit -m "add artwork"
git push
```

### 2. Set your Joplin API token

Find your token in Joplin → Settings → Web Clipper → "API Token".

Add this line to `~/.zshrc` (or `~/.bash_profile` if you use bash):

```bash
export JOPLIN_API_TOKEN=paste_your_token_here
```

Then reload your shell: `source ~/.zshrc`

### 3. Create your config file

The easiest way is to run the built-in scaffold command from inside the
repository you cloned in step 1:

```bash
cd ~/podcast-audio
podcast config init
```

This writes a `config.yaml` in the current directory — keeping the config
**local to your podcast repository**.  You can also answer every question
interactively:

```bash
podcast config init --interactive
```

Or, if you prefer a single shared config for all your podcasts, write it to
your home directory with:

```bash
podcast config init --global
```

Either way, open the resulting `config.yaml` in any text editor and fill in
your details.

**Local config** (inside `~/podcast-audio/`):

```yaml
podcast:
  title: "My Reading List"         # name shown in podcast apps
  description: "Articles I found interesting"
  author: "Your Name"
  email: "you@example.com"
  language: "en"
  base_url: "https://yourname.github.io/podcast-audio"
  image_url: "https://yourname.github.io/podcast-audio/artwork.png"

tts:
  provider: pocket-tts        # run: uvx pocket-tts serve
  url: http://localhost:8000  # pocket-tts default address

output:
  dir: .         # "." means the repo root — the directory containing config.yaml
```

**Global config** (`--global`, at `~/.podcast/config.yaml`):

```yaml
# ... same podcast/tts/publish/joplin sections ...
output:
  dir: /home/yourname/podcast-audio   # absolute path written by the scaffold
```

> **Tip:** keeping `config.yaml` inside `~/podcast-audio` (gitignored) means
> you can just `cd ~/podcast-audio && podcast generate` without any
> `--config` flag.  Add `config.yaml` to that repo's `.gitignore` so your
> personal settings are never accidentally committed.

## Clean the articles

Notes made with the web clipper often contain more than the article: menus, comments, sharing
buttons. `podcast clean` replaces the text of a note with the article alone, by rules that you
write for each website.

Every note has to go through `podcast clean` before `podcast generate` accepts it, also one with
nothing to clean. A note without a source address, or from a website you have no rule for, keeps
its text and is only marked as cleaned.

```bash
podcast clean --queued              # clean every queued note
podcast clean --queued --dry-run    # check first, change nothing
podcast clean <note-id>             # clean one note
```

> **This changes your note in Joplin.** The original text is first copied to a new note tagged
> `podcast:raw-backup`, unless you empty `cleaner.raw_backup_tag` in the config. When you clean a
> note again with `--force`, add `--backup` to be sure that its current text is copied too.

### Write a rule

A rule is a YAML file in `~/.podcast/rules/`, or in a `rules` folder beside your `config.yaml`:

```yaml
# ~/.podcast/rules/example.com.yaml
domain: example.com
match:
  hosts: [example.com, www.example.com]
  path_regex: ""            # only for addresses whose path matches
html:
  keep: ["article.post"]    # CSS selectors: the first that matches is the article
  strip: [".sidebar", nav]  # what to remove from it
markdown_post:              # after the conversion to Markdown
  strip_lines: ["^Subscribe to.*"]
  strip_blocks:
    - between: ["^## Related", "^## "]
```

- You need at least one rule before you can clean a note that has a source address.
- `markdown_only`, with the same settings as `markdown_post`, works on the text in Joplin. It is
  used when the page cannot be fetched, or when the rule has nothing else.
- When two folders have a rule for the same `domain`, the later one wins: `~/.podcast/rules`, then
  `rules` beside the config, then `cleaner.rules_dir` from the config, then `--rules-dir`.
- An empty file named `_example.com.yaml` in a later folder turns off the rule for `example.com`.

### When a note is not cleaned

- **A selector matched nothing:** the website has changed, or the rule is wrong. The note stays as
  it was. Correct the rule and run the command again.
- **The page could not be fetched:** the rule tried the text in Joplin and changed nothing. Check
  that `fetcher.enabled` is `true` in your config, and try again.
- **"current body cannot be confirmed":** the note has a backup, but its text is neither the
  original nor what the rule makes of it, for example because you edited it. `--force` cleans it
  from the web page again, and your edits are lost.

If you edit a note after it was cleaned, `podcast generate` refuses it until you clean it again.

### The language model settings

`cleaner.endpoint` and `cleaner.model` belonged to an earlier way of cleaning. Nothing uses them
now, except that `podcast config doctor` checks the address. `--noclean` does nothing either.

## How articles become episodes

The tool uses Joplin tags to track each article through the pipeline:

```
(untagged note in Joplin)
    ↓  podcast select      — you pick it
[podcast:queued]
    ↓  podcast clean       — only the article is left in the note
[podcast:queued] + [podcast:cleaned]
    ↓  podcast generate    — the text of the note is converted to MP3
[podcast:published]  +  episode.mp3  +  episode.meta.yaml
    ↓  podcast feed        — added to feed.xml
    ↓  podcast publish     — live on GitHub Pages
```

**Joplin must be running** whenever you use the tool — it talks to Joplin's local
Web Clipper service on port 41184.

### podcast select — picking articles

Running `podcast select` shows you up to 20 of your most recently created Joplin notes,
one at a time. Notes already tagged `podcast:queued` or `podcast:published` are
skipped automatically.

For each note you see the title and a prompt:

```
Why Rust is eating C++'s lunch
[a]dd to queue  [s]kip  [q]uit:
```

- **`a`** — adds the `podcast:queued` tag to the note in Joplin and moves to the next one
- **`s`** — skips this note (it will appear again next time you run `podcast select`)
- **`q`** — stops and exits immediately

After running `podcast select` you can open Joplin and see the `podcast:queued` tag
applied to the notes you chose.

### podcast generate — converting to audio

`podcast generate` finds all Joplin notes tagged `podcast:queued`, checks that each was cleaned, converts it
to MP3 by calling the pocket-tts server and `ffmpeg`, writes a `.meta.yaml` sidecar, and
tags the note `podcast:published` so it won't be picked up again.

`--save-artifacts` also writes the text of each note to `slug.body.md` beside its episode, to see
what was read aloud. `podcast publish` publishes these files with the rest.

> **pocket-tts must be running** before you call `podcast generate`:
> ```bash
> uvx pocket-tts serve        # keeps running in a separate terminal tab
> ```

## Daily use

```bash
podcast select              # pick articles from Joplin to queue
podcast clean --queued      # leave only the article in each note
podcast generate            # convert queued articles to MP3
podcast feed                # rebuild the RSS feed
podcast publish             # push everything to GitHub Pages
```

Or, once the articles are selected and cleaned, run the rest in one go:

```bash
podcast all                 # generate + feed + publish
```

Other commands:

```bash
podcast list                          # show all episodes and their status
podcast archive --older-than 2160h    # remove episodes older than 90 days
podcast archive --dry-run --older-than 2160h   # preview what would be removed
```

## Test locally before publishing

You can listen to the audio and check the feed before pushing to GitHub.

**Listen to the audio** — open any `.mp3` in `~/podcast-audio/` with Finder or
QuickLook (spacebar). No network needed.

**Check the feed** — open Terminal, run:

```bash
cd ~/podcast-audio && python3 -m http.server 8080
```

Then open `http://localhost:8080/feed.xml` in a browser to inspect the XML.

**Test in a podcast app** — subscribe to `http://localhost:8080/feed.xml` from:

- [gPodder](https://gpodder.github.io) — free, macOS and Linux desktop
- [AntennaPod](https://antennapod.org) — free, Android

If your phone and Mac are on the same Wi-Fi, replace `localhost` with your Mac's
local IP address (System Settings → Wi-Fi → Details → IP Address).

## Listen in a podcast app

Once you have at least one episode live on GitHub Pages, add your feed URL to
any podcast app that supports RSS. Good options:

- [Pocket Casts](https://pocketcasts.com) — iOS and Android
- [Podcast Addict](https://podcastaddict.com) — Android
- [AntennaPod](https://antennapod.org) — free, open-source, Android
- [Overcast](https://overcast.fm) — iOS
- Many more at [podcastindex.org/apps](https://podcastindex.org/apps?appTypes=app)

Your feed URL is: `https://yourname.github.io/podcast-audio/feed.xml`

In the app, look for "Add by URL", "Subscribe via RSS", or similar. You only
need to add it once — new episodes appear automatically after each
`podcast publish`.

## Multiple podcasts

The tool supports running multiple separate podcasts. Clone a separate GitHub Pages
repo for each one and run `podcast config init` in each repo — each gets its own
local `config.yaml`:

```bash
cd ~/my-tech-podcast && podcast config init
cd ~/my-book-club    && podcast config init
```

Then run each podcast from its own directory:

```bash
cd ~/my-tech-podcast && podcast all
cd ~/my-book-club    && podcast all
```

Alternatively, keep the configs anywhere and use the `--config` flag:

```bash
podcast --config ~/my-tech-podcast.yaml all
podcast --config ~/my-book-club.yaml all
```
