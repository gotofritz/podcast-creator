# raw-backups Specification

## Purpose

Keeps a note's original text in Joplin before cleaning writes over it, and uses it to tell what a run that broke off had already done.

## Requirements

### Requirement: When a backup is made
A note's text SHALL be copied to a backup note before it is replaced, if `cleaner.raw_backup_tag` is set. It SHALL be required, and the note left alone without it, with `--backup` and whenever the text in Joplin was cleaned and not the page. With `--force`, a note whose backups all have another text SHALL get a new one only when it is required.

#### Scenario: Before replacing
- **WHEN** a note's text is about to be replaced and it has no backup
- **THEN** the backup is made first

#### Scenario: Text in Joplin was cleaned
- **WHEN** the page was not used
- **THEN** a backup is made without being asked for

#### Scenario: Tag not set
- **WHEN** a backup is required and `cleaner.raw_backup_tag` is empty
- **THEN** the note is not changed, and the command fails

#### Scenario: Backup fails
- **WHEN** the backup cannot be made
- **THEN** the note is not changed

#### Scenario: Already there
- **WHEN** a backup has the same text as the note
- **THEN** no other one is made

### Requirement: What a backup holds
A backup SHALL be a note with the original text and source address, the tags of the user, the raw backup tag, and none of the tags that this tool uses for its queue. Its title SHALL name the id of the original.

#### Scenario: Text and address
- **WHEN** a backup is made
- **THEN** it has the original's text and source address

#### Scenario: Tags
- **WHEN** the original has tags of the user and of this tool
- **THEN** the backup has the user's tags and the raw backup tag only

#### Scenario: Original is not tagged
- **WHEN** a backup is made
- **THEN** the original does not get the raw backup tag

### Requirement: No half backup
A backup that cannot be tagged SHALL be deleted. If that fails too, both errors SHALL be shown.

#### Scenario: Tagging fails
- **WHEN** a tag cannot be given to the new backup
- **THEN** the backup is deleted

#### Scenario: Deleting fails too
- **WHEN** the backup can be neither tagged nor deleted
- **THEN** both errors are shown

### Requirement: After a run that broke off
When a note has backups and none has its text, `podcast clean` SHALL clean the backups again and compare. If one gives the note's text, the note is cleaned already and SHALL only be tagged. If none does, the note SHALL NOT be changed and the command SHALL fail, unless `--force` is given.

#### Scenario: Was cleaned already
- **WHEN** the last run replaced the text and could not tag the note
- **THEN** the note is tagged, and its text stays

#### Scenario: Cannot tell
- **WHEN** no backup gives the note's text
- **THEN** the note is not changed, and the command fails

#### Scenario: Cannot tell and forced
- **WHEN** no backup gives the note's text and `--force` is given
- **THEN** the note is cleaned from its page

#### Scenario: Backup kept
- **WHEN** replacing the text or tagging the note fails
- **THEN** the backup stays
