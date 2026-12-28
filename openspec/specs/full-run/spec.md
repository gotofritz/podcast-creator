# full-run Specification

## Purpose

`podcast all` generates, builds the feed and publishes in one go, and leaves things as they were when it cannot.

## Requirements

### Requirement: Order of the steps
`podcast all` SHALL generate the queued notes, build the feed, publish, and only then tag the notes published. It SHALL stop at the first step that fails, and no note SHALL be tagged after a failure. It SHALL NOT clean the notes.

#### Scenario: All goes well
- **WHEN** every step succeeds
- **THEN** the notes are tagged last

#### Scenario: Generating fails
- **WHEN** an episode cannot be made
- **THEN** nothing else is done

#### Scenario: Feed or publishing fails
- **WHEN** one of them fails
- **THEN** no note is tagged

### Requirement: Failure before the commit
When it fails before there is a commit, the new episodes SHALL be removed and the feed SHALL be as it was before.

#### Scenario: Feed fails
- **WHEN** the feed cannot be built
- **THEN** the new episodes are removed

#### Scenario: Publishing fails
- **WHEN** publishing fails before the commit
- **THEN** the new episodes are removed, and the earlier feed is back

#### Scenario: No earlier feed
- **WHEN** there was no feed before the run
- **THEN** the new one is removed

#### Scenario: Feed cannot be put back
- **WHEN** the earlier feed cannot be restored
- **THEN** the episodes and the copy of the feed stay, and both errors are shown

### Requirement: Failure after the commit
When it fails after the commit, the episodes and the feed SHALL stay, so that the next run can go on.

#### Scenario: Push fails
- **WHEN** the commit is made and the push fails
- **THEN** the files stay

#### Scenario: Tagging fails
- **WHEN** the site is published and a note cannot be tagged
- **THEN** the files stay

### Requirement: Copies are not published
The copies that a run keeps to undo itself SHALL be outside the output folder.

#### Scenario: Copy of the feed
- **WHEN** a run publishes
- **THEN** the copy of the earlier feed is not in the commit

#### Scenario: Copies of episodes
- **WHEN** an episode is made again
- **THEN** the copies of its old files are outside the output folder
