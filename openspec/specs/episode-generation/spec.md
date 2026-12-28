# episode-generation Specification

## Purpose

`podcast generate` makes an MP3 and a metadata file from each queued note, all of them or none, and never replaces an episode by accident.

## Requirements

### Requirement: One episode for each queued note
`podcast generate` SHALL write `<slug>.mp3` and `<slug>.meta.yaml` to the output folder for each queued note, from its text in Joplin, and then tag the note published. It SHALL NOT fetch a page.

#### Scenario: Generated
- **WHEN** there are queued notes
- **THEN** each has an MP3 and a metadata file

#### Scenario: Tagged
- **WHEN** the episode of a note is made
- **THEN** the note gets the published tag

#### Scenario: Text from Joplin
- **WHEN** a note has a source address
- **THEN** its text in Joplin is read aloud

### Requirement: File names
The slug SHALL be the title in lower case, with one hyphen for every run of other characters than letters without accents and digits. A title that leaves nothing, and a slug that would leave the output folder, SHALL be refused.

#### Scenario: Title to slug
- **WHEN** the title is `Why Rust is eating C++'s lunch`
- **THEN** the slug is `why-rust-is-eating-cpps-lunch`

#### Scenario: Nothing left
- **WHEN** the title has no such letter or digit
- **THEN** the command fails

#### Scenario: Unsafe slug
- **WHEN** a slug has a path in it
- **THEN** nothing is written

### Requirement: Only cleaned notes
Every note SHALL have the cleaned tag and a stored fingerprint that matches its text and source address. If one does not, nothing SHALL be generated, and the error SHALL name the notes and `podcast clean`.

#### Scenario: Not cleaned
- **WHEN** a queued note does not have the cleaned tag
- **THEN** nothing is generated, and the note is named

#### Scenario: Edited since
- **WHEN** the text was edited after the note was cleaned
- **THEN** nothing is generated

#### Scenario: No fingerprint
- **WHEN** a note has the cleaned tag and no fingerprint
- **THEN** nothing is generated

#### Scenario: Another address since
- **WHEN** the source address changed after the note was cleaned
- **THEN** nothing is generated

#### Scenario: All cleaned
- **WHEN** every queued note is cleaned
- **THEN** they are generated

#### Scenario: Cleaned tag empty
- **WHEN** `cleaner.cleaned_tag` is set and empty
- **THEN** nothing is generated, and the error names the setting

### Requirement: Checked before anything is written
All the queued notes SHALL be checked before the first one is generated. Two notes with the same slug, and a slug whose files belong to another note, SHALL stop the command.

#### Scenario: Same title twice
- **WHEN** two queued notes have the same slug
- **THEN** nothing is written

#### Scenario: Files of another note
- **WHEN** the files of the slug are another note's
- **THEN** they are not replaced, and the command fails

#### Scenario: Only one of the files
- **WHEN** there is an MP3 without its metadata, or the other way round
- **THEN** the command fails

#### Scenario: Broken metadata
- **WHEN** a metadata file in the output folder cannot be read
- **THEN** the command fails

### Requirement: A note that has an episode
When a queued note has an episode with the same text and title, its files SHALL be used again and nothing SHALL be synthesised. When the text or title has changed, the command SHALL stop and name the files to delete.

#### Scenario: Unchanged
- **WHEN** the note and its episode agree
- **THEN** the files stay as they are, and the note is tagged

#### Scenario: Text changed
- **WHEN** the text of the note is not that of the episode
- **THEN** the command fails and names the files

#### Scenario: Title changed
- **WHEN** the title of the note is not that of the episode
- **THEN** the command fails, also when the slug is another one

#### Scenario: Address changed
- **WHEN** only the source address changed, and the note was cleaned again
- **THEN** the episode is made again

### Requirement: Episodes of older versions
An episode whose metadata has no `hash_version` SHALL be made again once when its note is queued and cleaned, and keep its publication date.

#### Scenario: Made again
- **WHEN** such a note is queued
- **THEN** its episode is made again, with the date it had

#### Scenario: Not cleaned
- **WHEN** such a note is not cleaned
- **THEN** nothing is generated

### Requirement: All or nothing
When an episode cannot be made, every file of this run SHALL be removed, and files that the run replaced SHALL be put back.

#### Scenario: Later note fails
- **WHEN** the second note of a run fails
- **THEN** the files of the first are removed, and no note is tagged

#### Scenario: Partly written
- **WHEN** the synthesis fails after it wrote a part of the MP3
- **THEN** the part is removed

#### Scenario: Replaced episode
- **WHEN** an episode is being made again and the run fails
- **THEN** the old files are back

### Requirement: Tagging fails
When a note cannot be tagged published, the files of the notes tagged before it and its own SHALL stay, and those of the notes after it SHALL be removed.

#### Scenario: One tag fails
- **WHEN** the second of three notes cannot be tagged
- **THEN** the files of the first two stay, and those of the third are removed

### Requirement: Keeping the text
`--save-artifacts`, or `cleaner.save_artifacts`, SHALL write the text of each note to `<slug>.body.md` beside its episode.

#### Scenario: Asked for
- **WHEN** `--save-artifacts` is given
- **THEN** the file is written

#### Scenario: Not asked for
- **WHEN** neither is set
- **THEN** there is no such file

#### Scenario: Run fails
- **WHEN** the run fails
- **THEN** the file is removed with the others

### Requirement: Old option
`--noclean` SHALL be accepted by `generate` and `all`, do nothing, and be reported as deprecated.

#### Scenario: Still given
- **WHEN** `--noclean` is given
- **THEN** a message says that it does nothing
