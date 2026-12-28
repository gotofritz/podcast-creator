# feed Specification

## Purpose

`podcast feed` writes the RSS feed that podcast apps subscribe to, from the episodes in the output folder.

## Requirements

### Requirement: Building the feed
`podcast feed` SHALL write `feed.xml` in the output folder, with the podcast's own settings and an item for each metadata file.

#### Scenario: Episodes
- **WHEN** the output folder has episodes
- **THEN** each is an item, with the address, size and length of its MP3

#### Scenario: About the podcast
- **WHEN** the config describes the podcast
- **THEN** the feed has its title and the other settings

#### Scenario: No episodes
- **WHEN** the output folder has none
- **THEN** the feed has no items

#### Scenario: Special characters
- **WHEN** a title has characters that XML reserves
- **THEN** they are escaped

#### Scenario: Slash at the end
- **WHEN** `podcast.base_url` ends with a slash
- **THEN** the addresses have one slash

### Requirement: Order
Episodes SHALL be in order of publication, the newest first, and by slug when two have the same time.

#### Scenario: Newest first
- **WHEN** episodes have different dates
- **THEN** the newest is first

#### Scenario: Same time
- **WHEN** two episodes have the same time
- **THEN** they are in the order of their slugs

### Requirement: Never half a feed
`feed.xml` SHALL be replaced in one step, and be readable by a web server.

#### Scenario: Replaced
- **WHEN** a feed is there
- **THEN** the new one takes its place, and no other file is left

#### Scenario: Readable
- **WHEN** the feed is written
- **THEN** everyone can read the file
