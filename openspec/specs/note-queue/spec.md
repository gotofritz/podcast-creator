# note-queue Specification

## Purpose

Chooses the Joplin notes that become episodes. A tag in Joplin is the only record of where a note is on its way.

## Requirements

### Requirement: Notes on offer
`podcast select` SHALL offer up to 20 notes, the newest first. Notes tagged queued or published, and raw backups, SHALL NOT be offered.

#### Scenario: Queued or published
- **WHEN** a note has the queued or the published tag
- **THEN** it is not offered

#### Scenario: Raw backup
- **WHEN** a note has the raw backup tag
- **THEN** it is not offered

#### Scenario: Title of a backup only
- **WHEN** a note has a title like that of a backup, but not the tag
- **THEN** it is offered

#### Scenario: Many excluded notes
- **WHEN** the first page of notes has fewer than 20 to offer
- **THEN** it reads more pages, until it has 20 or there are no more

### Requirement: Choosing
`podcast select` SHALL show the title of one note at a time, and take `a` to queue it, `s` to skip it and `q` to stop.

#### Scenario: Queue
- **WHEN** the user types `a`
- **THEN** the note gets the queued tag, and the next one is shown

#### Scenario: Skip
- **WHEN** the user types `s`
- **THEN** the note is not tagged, and the next one is shown

#### Scenario: Stop
- **WHEN** the user types `q`
- **THEN** no more notes are shown

#### Scenario: Anything else
- **WHEN** the user types another key
- **THEN** it asks again about the same note

### Requirement: Queued notes
A command that works on the queue SHALL take every note with the queued tag, on however many pages Joplin lists them, and no other.

#### Scenario: Only queued notes
- **WHEN** some notes have the queued tag
- **THEN** only those are taken

#### Scenario: Several pages
- **WHEN** the queued notes are on several pages
- **THEN** they are all taken

#### Scenario: Same tag twice
- **WHEN** Joplin has two tags with the queued tag's name
- **THEN** the notes of both are taken

#### Scenario: No such tag
- **WHEN** Joplin has no queued tag yet
- **THEN** the queue is empty

### Requirement: Tagging
Tagging a note SHALL create the tag in Joplin when it is not there, and use it when it is.

#### Scenario: New tag
- **WHEN** the tag does not exist
- **THEN** it is created and given to the note

#### Scenario: Existing tag
- **WHEN** the tag exists, on any page of the list
- **THEN** it is given to the note and no other is created

### Requirement: Joplin fails
An error from Joplin SHALL end the command with that error, and SHALL NOT be taken for an empty list.

#### Scenario: Refused or broken
- **WHEN** Joplin answers with an error
- **THEN** the command fails

#### Scenario: Tag not given
- **WHEN** Joplin fails while a note is tagged
- **THEN** the command fails
