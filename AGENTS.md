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
  cleaner/          optional LLM cleaning before speech; a no-op without cleaner.endpoint
  markdown/         article text into what the voice reads
  tts/              the speech provider interface, and the pocket-tts client
  episode/          an episode's metadata and slug
  feed/             builds the RSS feed, scans the episodes
  git/              publishes to GitHub Pages
```

Commands, configuration and CI are in `docs/initial-context.md`. Read it when your change
touches them, and update it with them, and this section with the architecture.

## Only here

- `cmd/` registers its cobra commands in `init()`, the one exception to the shared rule.
- Comments on declarations end with a full stop (`godot`), and calls that can take a context
  do (`noctx`).
- `config.yaml` is committed and holds no secrets. Those go in `config.local.yaml`, which git
  ignores, or the environment.
- `docs/plans/` holds the plans from before OpenSpec. History only.
- frip manages `mk/`, `infra/` except `main.tf` and `imports.tf`, and the workflows
  `audit-go.yml`, `pr-title.yml` and `terraform.yml`: don't edit them here. This repository's
  own make targets go in `Makefile`.
- The repository's settings are in `infra/main.tf` (Terraform): change them there, not on
  GitHub. A PR that touches it gets a plan, and the merge to `main` applies it.
