# cleaning-rules Specification

## Purpose

YAML files that say, for one website each, which part of a page is the article. They are the user's own, so that a site can be added without a new version.

## Requirements

### Requirement: Finding rules
Rules SHALL be read from these folders, each one winning over those before it: `~/.podcast/rules`, `rules` beside the config file, `cleaner.rules_dir`, and `--rules-dir`. A folder that is not there SHALL be skipped, except the one of `--rules-dir`.

#### Scenario: Beside the config
- **WHEN** there is a `rules` folder beside the config file
- **THEN** its rules are used

#### Scenario: From a setting
- **WHEN** `cleaner.rules_dir` is set
- **THEN** the rules in it are used

#### Scenario: Same site twice
- **WHEN** two folders have a rule for the same site
- **THEN** the later folder's rule replaces the other one whole

#### Scenario: Folder not there
- **WHEN** one of the usual folders does not exist
- **THEN** it is skipped

#### Scenario: Named folder not there
- **WHEN** the folder of `--rules-dir` does not exist
- **THEN** the command fails

### Requirement: Invalid rules
A rule that is not valid YAML, or has an invalid or empty pattern or an invalid selector, SHALL be skipped with a warning. In the folder of `--rules-dir` it SHALL make the command fail.

#### Scenario: Usual folder
- **WHEN** a rule in one of the usual folders is invalid
- **THEN** it is skipped with a warning, and the others are used

#### Scenario: Named folder
- **WHEN** a rule in the folder of `--rules-dir` is invalid
- **THEN** the command fails and names the file

### Requirement: Which rule applies
A rule SHALL apply to the hosts it lists, whatever the case of their letters, and to nothing else. One with a pattern for the path SHALL win over one without.

#### Scenario: Listed host
- **WHEN** the host of the article is in a rule's list
- **THEN** the rule applies

#### Scenario: Capital letters
- **WHEN** the address or the rule has capitals in the host
- **THEN** the rule applies

#### Scenario: Part of a site
- **WHEN** a rule has a pattern for the path
- **THEN** it applies only where the path matches

#### Scenario: Two rules for a host
- **WHEN** one has a pattern that matches and the other has none
- **THEN** the one with the pattern applies

### Requirement: Turning a rule off
A file whose name starts with `_` SHALL turn off the rule for its domain in the folders before it. A later folder SHALL be able to give a rule for that domain again.

#### Scenario: Turned off
- **WHEN** a folder has `_<domain>.yaml` and an earlier one has a rule for the domain
- **THEN** no rule applies to it

#### Scenario: Given again
- **WHEN** a later folder has a rule for a domain that was turned off
- **THEN** that rule applies

#### Scenario: Domain in the file
- **WHEN** the file has a `domain` field
- **THEN** that is the domain which is turned off, not the file's name

### Requirement: What a rule keeps
On a page, the first `html.keep` selector that matches SHALL give the article, or the whole page when the rule has none. What `html.strip` selects SHALL be removed. The rest SHALL be converted to Markdown, and `markdown_post` SHALL then remove lines and blocks.

#### Scenario: Article found
- **WHEN** a selector of `html.keep` matches
- **THEN** only that part of the page is kept, without what `html.strip` selects

#### Scenario: Nothing to keep is named
- **WHEN** the rule has no `html.keep`
- **THEN** the whole page is kept

#### Scenario: Lines and blocks
- **WHEN** the rule has `markdown_post`
- **THEN** the lines and blocks it matches are removed

### Requirement: Rules for the note's text only
A rule with nothing but `markdown_only` SHALL work on the text in Joplin, and the page SHALL NOT be fetched.

#### Scenario: Not fetched
- **WHEN** such a rule applies
- **THEN** the text in the note is cleaned, even when a page is at hand
