# article-cleaning Specification

## Purpose

`podcast clean` replaces the text of a Joplin note with the article alone, so that menus and comments are not read aloud. It writes over the user's note, so it is careful.

## Requirements

### Requirement: Which notes
`podcast clean` SHALL clean the notes whose ids it is given and, with `--queued`, every queued note, each of them once.

#### Scenario: Named twice
- **WHEN** a note is given by id and is also queued
- **THEN** it is cleaned once

#### Scenario: No notes
- **WHEN** no id is given, and `--queued` is not or finds nothing
- **THEN** the command fails and says what to give

### Requirement: Cleaning a note
A note with a source address that a rule applies to SHALL have its page fetched and cleaned by the rule. The result SHALL replace the note's text, and the note SHALL get the cleaned tag.

#### Scenario: Cleaned
- **WHEN** the page is fetched and the rule finds the article
- **THEN** the note has the cleaned text and the cleaned tag

#### Scenario: Nothing left
- **WHEN** the rule leaves no text
- **THEN** the note is not changed, and the command fails

#### Scenario: Article not found
- **WHEN** no selector of `html.keep` matches the page
- **THEN** the note is not changed, and the command fails

### Requirement: Notes with nothing to clean
A note without a source address, or from a site that no rule applies to, SHALL keep its text and get the cleaned tag. When there are no rules at all, a note with a source address SHALL be an error, because that is most likely a mistake.

#### Scenario: Written by hand
- **WHEN** a note has no source address
- **THEN** it gets the tag, and its text stays, even without any rules

#### Scenario: No rule for the site
- **WHEN** no rule applies to the note's address
- **THEN** it gets the tag, its text stays, and its page is not fetched

#### Scenario: No rules at all
- **WHEN** there are no rules, and the note has a source address
- **THEN** the note is not tagged, and the command fails

### Requirement: Page not fetched
When the page cannot be fetched, the rule SHALL work on the text in Joplin. If that changes nothing, the note SHALL NOT be tagged and the command SHALL fail. With `--force` a page that cannot be fetched SHALL be an error.

#### Scenario: Falls back
- **WHEN** the fetch fails and the rule changes the text in Joplin
- **THEN** the note gets that result

#### Scenario: Falls back in vain
- **WHEN** the fetch fails and the rule changes nothing
- **THEN** the note is not tagged, and the command fails

#### Scenario: Forced
- **WHEN** the fetch fails and `--force` is given
- **THEN** the note is not changed, and the command fails

#### Scenario: Fetching turned off
- **WHEN** `fetcher.enabled` is false and there are rules
- **THEN** it prints a warning

#### Scenario: Not a success
- **WHEN** the site answers with an error, or not in time
- **THEN** the fetch has failed

### Requirement: Cleaned once
A cleaned note's text and source address SHALL be remembered by their fingerprint in `~/.podcast/clean-hashes.yaml`. A note with the cleaned tag SHALL be skipped while both are the same, and cleaned again when one has changed, when there is no fingerprint, or with `--force`.

#### Scenario: Unchanged
- **WHEN** a cleaned note is as it was left
- **THEN** it is skipped

#### Scenario: Edited
- **WHEN** the text of a cleaned note was edited
- **THEN** it is cleaned again

#### Scenario: Another address
- **WHEN** the source address of a cleaned note has changed
- **THEN** it is cleaned again

#### Scenario: No fingerprint
- **WHEN** a note has the cleaned tag and no fingerprint
- **THEN** it is cleaned again

#### Scenario: Forced again
- **WHEN** a note is cleaned already and `--force` is given
- **THEN** it is cleaned again

#### Scenario: Fingerprint stored
- **WHEN** a note is cleaned or tagged
- **THEN** its fingerprint is stored, and is there in the next run

#### Scenario: Fingerprint not stored
- **WHEN** the file cannot be written
- **THEN** the command fails

### Requirement: Trying it first
`podcast clean --dry-run` SHALL report the same errors as a real run, and SHALL NOT change a note, a tag or a backup.

#### Scenario: Dry run
- **WHEN** `--dry-run` is given
- **THEN** nothing is written to Joplin

#### Scenario: Dry run finds a problem
- **WHEN** a real run would fail for a missing setting or backup
- **THEN** the dry run fails too

### Requirement: One note fails
A note that cannot be cleaned SHALL NOT stop the others, and the command SHALL fail at the end.

#### Scenario: Some fail
- **WHEN** one of several notes cannot be cleaned
- **THEN** the others are cleaned, and the command fails and names it

### Requirement: Cleaned tag must be set
`podcast clean` SHALL fail when `cleaner.cleaned_tag` is empty, and use `podcast:cleaned` when it is not in the config.

#### Scenario: Empty
- **WHEN** `cleaner.cleaned_tag` is empty
- **THEN** the command fails

#### Scenario: Not in the config
- **WHEN** the config does not have the setting
- **THEN** the tag is `podcast:cleaned`
