# episode-text Specification

## Purpose

Turns the Markdown of a note into the title, the description and the words that are read aloud.

## Requirements

### Requirement: Title
The title SHALL be the first heading of the note's text, or the note's title in Joplin when the text does not start with one. The heading SHALL NOT be read again as part of the text.

#### Scenario: Heading
- **WHEN** the text starts with a heading
- **THEN** it is the title

#### Scenario: No heading
- **WHEN** the text does not start with a heading
- **THEN** the title is left to the note's

### Requirement: Plain words
Front matter, code blocks, images, tables and the marks of Markdown SHALL be left out. The text of links, bold, italics and inline code SHALL stay.

#### Scenario: Marked text
- **WHEN** the text has links, emphasis and code
- **THEN** only their words are left, and the code blocks are gone

#### Scenario: Plain text
- **WHEN** the text has no marks
- **THEN** it is left as it is

#### Scenario: Front matter
- **WHEN** the text starts with front matter
- **THEN** it is left out

### Requirement: Length
At most 4000 words SHALL be read.

#### Scenario: Long article
- **WHEN** the text has more than 4000 words
- **THEN** it ends after 4000

### Requirement: Description
The description SHALL be the first sentences of the text, up to three and 300 characters.

#### Scenario: Several sentences
- **WHEN** the text has more than three sentences
- **THEN** the description has the first three

#### Scenario: Long sentences
- **WHEN** three sentences are longer than 300 characters
- **THEN** the description has only those that fit

### Requirement: Spoken introduction
An episode SHALL start by saying the title of the article.

#### Scenario: Introduction
- **WHEN** the text is made ready for the voice
- **THEN** it starts with a sentence that has the title
