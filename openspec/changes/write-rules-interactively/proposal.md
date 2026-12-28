> Not accepted yet. This was phase 7 of the plan for the article cleaner, from before OpenSpec.

## Why

A new website needs a rule, and to write one the user has to read the page's HTML and find
selectors by hand. The same work comes back whenever a website changes.

## What Changes

- `podcast clean --interactive` opens a note whose website has no rule, or whose rule no longer
  works. The user marks what is not the article, and the rule is derived from that.
- The rule is tried on the note and the difference is shown. It is saved only when the user accepts.
- `--ui` chooses how to mark: numbered lines, the user's editor, or a full-screen view.

Not included: rules written by a language model.

## Capabilities

### New Capabilities

- `rule-authoring`: making and repairing a cleaning rule from a note.

### Modified Capabilities

None. Without `--interactive`, `podcast clean` does what it did.

## Impact

`cmd/clean.go`, a new `internal/articlecleaner/interactive`, and perhaps Bubble Tea as a dependency.
