# AGENTS.md

Read these first. They apply here, and frip manages them: don't edit them in this
repository.

@.agents/rules/common.md
@.agents/rules/tdd.md
@.agents/rules/openspec.md
@.agents/rules/go.md
@.agents/rules/cli.md

## Architecture

A command-line tool that turns Joplin notes into a self-hosted podcast: it reads
articles from the Joplin API, has pocket-tts and `ffmpeg` turn them into sound, builds
an RSS feed, and publishes it to GitHub Pages.

```
main.go, cmd/       one file for each cobra command: parse input, call, print
internal/
  joplin/           Joplin REST client: search, bodies, tags, backup notes
  fetcher/          fetches an article's HTML
  articlecleaner/   cleans an article by rules for its domain (rules/)
  cleanhash/        remembers which notes were cleaned, by hash
  cleaner/          the LLM cleaner from before the rules; no command calls it
  markdown/         article text into what the voice reads
  tts/              the speech provider interface, and the pocket-tts client
  episode/          an episode's metadata and slug
  feed/             builds the RSS feed, scans the episodes
  git/              publishes to GitHub Pages
  scenarios/        a check of this repository: every scenario has a test
```

Easy to break, and not obvious from any one file:

- **Joplin holds the user's own notes, and `clean` writes over them.** The backup comes first, and
  when it is not clear what a run that broke off has done, the note is left alone.
- **Joplin's tags are the only record of the queue.** The published tag is given last, once
  everything before it has worked.
- **Whether a note is cleaned is its tag and its fingerprint** (text and source address, in
  `~/.podcast/clean-hashes.yaml`). `clean` and `generate` must agree on both.
- **`generate` never fetches**: it reads aloud what is in Joplin.
- **`generate` checks every note before it writes a file**, and removes what it wrote when one fails.
- **After a commit, no file is removed**; before it, all of them are. `git.Publish` says which.
- **Copies kept for undoing stay outside the output folder**, because `publish` runs `git add -A`.
- **An episode's metadata decides its reuse**: change what `body_hash` covers only with
  `hash_version`.
- **Files are written beside their place and renamed**, never in place.

Before merging a change to the architecture, boundaries or core patterns, update this section.

## Scenarios and tests

What `podcast` does is in `openspec/specs/<area>/spec.md`: read only the areas you change. A test
names the scenario it covers in a comment above it:

```go
// @openspec full-run#push-fails
func TestAllCmd_PreservesFilesWhenPublishFailsAfterCommit(t *testing.T) {
```

- The reference is `<area>#<scenario>`, in lower case, every run of other characters one hyphen.
  Use `<area>#<requirement>#<scenario>` when two requirements of an area share a scenario name.
- `make scenarios` (part of `make qa`) fails on a scenario with no test, and on a reference to no
  scenario. It needs `npm install -g @fission-ai/openspec@2.4.1`.
- It does not check `openspec/changes/`: add the references in the PR that archives the change.

## Only here

- `cmd/` registers its cobra commands in `init()`, the one exception to the shared rule.
- Comments on declarations end with a full stop (`godot`), and calls that can take a context
  do (`noctx`).
- `config.yaml` is committed and holds no secrets. Those go in `config.local.yaml`, which git
  ignores, or the environment.
- A change to a command, an option or a setting updates `docs/user-guide.md`.
- frip manages `mk/`, `infra/` except `main.tf` and `imports.tf`, and the workflows
  `audit-go.yml`, `pr-title.yml` and `terraform.yml`: don't edit them here. This repository's
  own make targets go in `Makefile`.
- The repository's settings are in `infra/main.tf` (Terraform): change them there, not on
  GitHub. A PR that touches it gets a plan, and the merge to `main` applies it.
