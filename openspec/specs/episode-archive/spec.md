# episode-archive Specification

## Purpose

Lists the episodes in the output folder, and removes the old ones to save space.

## Requirements

### Requirement: Listing
`podcast list` SHALL print a line for each episode, the newest first, with its date, title, length in seconds and size in bytes.

#### Scenario: Episodes
- **WHEN** the output folder has episodes
- **THEN** each has a line

#### Scenario: Order
- **WHEN** episodes have different dates
- **THEN** the newest is first

### Requirement: Removing
`podcast archive` SHALL remove the MP3 and the metadata of the episodes older than `--older-than`, or of the one with the slug `--slug`.

#### Scenario: By age
- **WHEN** `--older-than` is given
- **THEN** older episodes are removed, and the others stay

#### Scenario: By slug
- **WHEN** `--slug` is given
- **THEN** only that episode is removed

#### Scenario: No episodes
- **WHEN** the output folder has none
- **THEN** nothing happens, and it is not an error

### Requirement: Trying it first
`podcast archive --dry-run` SHALL name the episodes that would be removed, and remove none.

#### Scenario: Dry run
- **WHEN** `--dry-run` is given
- **THEN** the files stay

### Requirement: Only in the output folder
A slug that would lead out of the output folder SHALL be refused.

#### Scenario: Slug with a path
- **WHEN** the metadata of an episode has a slug with a path in it
- **THEN** the command fails and nothing outside is removed
