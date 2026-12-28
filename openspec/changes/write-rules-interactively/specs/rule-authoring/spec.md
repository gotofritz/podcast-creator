## Purpose

Makes and repairs a cleaning rule by marking, on a real note, what does not belong to the article.

## ADDED Requirements

### Requirement: When it opens
`podcast clean --interactive` SHALL open a note when no rule applies to its website, when no selector of the rule matches the page, or when the rule leaves no text. Other notes SHALL be cleaned as usual.

#### Scenario: No rule yet
- **WHEN** no rule applies to the note's website
- **THEN** the note is opened, with an empty rule

#### Scenario: Rule out of date
- **WHEN** no selector of `html.keep` matches the page
- **THEN** the note is opened with the present rule, and the selectors that match nothing are named

#### Scenario: Rule works
- **WHEN** the rule cleans the note
- **THEN** the note is cleaned and not opened

#### Scenario: No source address
- **WHEN** a note has no source address
- **THEN** it is not opened, and a message says that it cannot have a rule

### Requirement: From marks to a rule
The parts that the user marks SHALL become selectors, or patterns for the first and last line when there is no page. The user SHALL be able to change them, and the hosts and paths they are for.

#### Scenario: Marked on a page
- **WHEN** the user marks a part of the page
- **THEN** the rule removes it with the smallest selector that covers it

#### Scenario: Marked in the text
- **WHEN** there is no page and the user marks lines
- **THEN** the rule removes the block between them

#### Scenario: Which addresses
- **WHEN** the rule is about to be saved
- **THEN** the user is asked for its hosts, by default the note's with and without `www.`, and for a pattern for the path

### Requirement: Trying before saving
The rule SHALL be tried on the note and the difference shown. It SHALL be saved, and the note cleaned, only when the user accepts. A rule that does not work SHALL be opened again, at most three times.

#### Scenario: Accepted
- **WHEN** the user accepts the result
- **THEN** the rule is saved and the note is cleaned

#### Scenario: Refused
- **WHEN** the user does not accept it
- **THEN** neither the rules nor the note change

#### Scenario: Still not working
- **WHEN** the new rule leaves no text three times
- **THEN** the note is left as it was, and the next one follows

### Requirement: Where the rule goes
The rule SHALL be saved in the folder with the highest precedence: that of `--rules-dir`, or of `cleaner.rules_dir`, or `rules` beside the config file, or `~/.podcast/rules`. It SHALL hold everything the present rule for the domain has, with the user's changes.

#### Scenario: Rule from another folder
- **WHEN** the present rule is in `~/.podcast/rules` and `cleaner.rules_dir` is set
- **THEN** the new file is in `cleaner.rules_dir`, and has what the old one had too

#### Scenario: Comments
- **WHEN** the file exists and has comments
- **THEN** they are kept

#### Scenario: Folder cannot be written
- **WHEN** the chosen folder cannot be written
- **THEN** the command fails, and no other folder is used
