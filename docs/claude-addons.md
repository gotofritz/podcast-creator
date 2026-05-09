# Claude Code Addons

This document describes the Claude Code-specific tooling that lives under `.claude/`.
None of it is required to build, test, or run the `podcast` binary — it only
shapes how Claude Code behaves when working in this repo.

## Layout

```
.claude/
├── settings.json                    # hook + statusline registration
├── hooks/
│   ├── caveman-activate.sh          # SessionStart: write flag, inject ruleset
│   ├── caveman-mode-tracker.sh      # UserPromptSubmit: parse commands, reinforce
│   ├── caveman-statusline.sh        # statusline badge
│   └── caveman-config.sh            # shared bash helpers (sourced, not run)
└── skills/
    ├── tdd.md                       # red/green/refactor workflow
    ├── caveman/SKILL.md             # base ultra-compressed mode + intensities
    ├── caveman-commit/SKILL.md      # commit message generation
    ├── caveman-review/SKILL.md      # PR review formatting
    └── caveman-compress/SKILL.md    # compress memory files (CLAUDE.md, etc.)
```

## Skills

Skills are plain Markdown modules. Claude Code surfaces them automatically; nothing
needs to be wired up in `settings.json`. Each `SKILL.md` has a YAML frontmatter
block (`name`, `description`) that controls when the model picks it up.

| Skill | Trigger |
|-------|---------|
| `tdd` | implementing a feature or bugfix |
| `caveman` | "caveman mode", "talk like caveman", `/caveman`, or token-efficiency requests |
| `caveman-commit` | "write a commit", "commit message", `/caveman-commit` |
| `caveman-review` | "review this PR", "code review", `/caveman-review` |
| `caveman-compress` | `/caveman:compress <file>` or "compress memory file" |

Edits to `SKILL.md` are picked up on the next session.

## Caveman hooks (bash port)

The caveman behavior is enforced by two hooks, both pure bash so the integration
has no Node.js or Python dependency. They share helpers in `caveman-config.sh`.

### SessionStart — `caveman-activate.sh`

Runs once per session. Writes the active mode to a flag file and injects the
intensity-filtered ruleset as hidden context so the model anchors on it before
the first user turn.

### UserPromptSubmit — `caveman-mode-tracker.sh`

Runs on every user prompt. Reads the prompt JSON from stdin and:

- Switches modes on `/caveman <level>`, `/caveman-commit`, `/caveman-review`,
  `/caveman-compress`, or natural-language activation ("activate caveman",
  "talk like caveman", …).
- Clears the flag on `/caveman off`, `stop caveman`, `disable caveman`,
  `normal mode`, etc.
- Emits a per-turn reminder via `hookSpecificOutput.additionalContext` so
  caveman stays anchored across long sessions even when other hooks inject
  competing style instructions.

### Statusline — `caveman-statusline.sh`

Renders `[CAVEMAN]`, `[CAVEMAN:ULTRA]`, `[CAVEMAN:COMMIT]`, etc., from the flag
file. Wired up via `statusLine` in `.claude/settings.json`.

## Modes

| Mode | Effect |
|------|--------|
| `lite` | Drop filler/hedging, keep articles + full sentences |
| `full` | Default. Drop articles, fragments OK, short synonyms |
| `ultra` | Abbreviate prose words, arrows for causality, one-word answers |
| `wenyan-lite` / `wenyan` / `wenyan-full` / `wenyan-ultra` | Classical Chinese register, escalating compression |
| `commit` / `review` / `compress` | Independent skills — base caveman rules suspended |
| `off` | Activation skipped, flag cleared |

Code, commit messages, PR descriptions, and security warnings are always written
in normal English — see the `## Boundaries` section of each `SKILL.md`.

## Switching modes

| Trigger | Result |
|---------|--------|
| `/caveman` | activate at default mode |
| `/caveman ultra` | switch to ultra |
| `/caveman off` (or `stop caveman`, `normal mode`) | deactivate |
| `/caveman-commit` / `/caveman-review` / `/caveman-compress` | switch to that independent skill |
| "activate caveman", "talk like caveman", … | activate at default mode |

Mode persists for the session via the flag file at
`${CLAUDE_CONFIG_DIR:-$HOME/.claude}/.caveman-active`.

## Configuration

The default mode is resolved in this order:

1. `CAVEMAN_DEFAULT_MODE` environment variable
2. `defaultMode` field in `${XDG_CONFIG_HOME:-$HOME/.config}/caveman/config.json`
3. `full`

Setting `CAVEMAN_DEFAULT_MODE=off` skips activation entirely — useful if you
want the skills available on demand but no automatic SessionStart injection.

| Variable | Effect |
|----------|--------|
| `CAVEMAN_DEFAULT_MODE` | Mode on session start (`off` disables auto-activation) |
| `CLAUDE_CONFIG_DIR` | Directory holding `settings.json` and the flag file (default `~/.claude`) |
| `CAVEMAN_STATUSLINE_SAVINGS` | Set to `0` to suppress the savings suffix in the statusline |

## settings.json

`.claude/settings.json` registers the hooks and statusline:

```json
{
  "hooks": {
    "SessionStart":      [{ "matcher": "*", "hooks": [{ "type": "command", "command": "bash .claude/hooks/caveman-activate.sh" }] }],
    "UserPromptSubmit":  [{ "matcher": "*", "hooks": [{ "type": "command", "command": "bash .claude/hooks/caveman-mode-tracker.sh" }] }]
  },
  "statusLine": { "type": "command", "command": "bash .claude/hooks/caveman-statusline.sh" }
}
```

Drop the `hooks` block to keep the skills available but stop the per-session
ruleset injection. Drop the `statusLine` block to hide the badge.

## Disabling

- One session: `/caveman off` or `stop caveman`.
- All future sessions: `export CAVEMAN_DEFAULT_MODE=off` (or remove the
  `SessionStart` and `UserPromptSubmit` blocks from `settings.json`).
- Remove entirely: delete `.claude/hooks/caveman-*.sh` and
  `.claude/skills/caveman*/`. The TDD skill and the rest of the project are
  unaffected.

## Dependencies

- `bash`, `awk`, `grep`, `sed`, `tr`, `head`, `wc`, `mv`, `mkdir` — all standard.
- `jq` — optional but recommended. Without it the hooks fall back to plain
  string matching for the prompt and emit hand-built JSON for the per-turn
  reminder (the mode is whitelist-validated, so injection is not a concern).

## Upstream

The skills and the original Node.js hooks come from
[JuliusBrussee/caveman](https://github.com/JuliusBrussee/caveman). Only the
Claude execution surface was imported — no installer scripts, no CI workflows,
no multi-agent distribution logic. The hooks were rewritten in bash to drop the
Node.js dependency. See [#32](https://github.com/gotofritz/podcast-creator/issues/32)
for the import scope.
