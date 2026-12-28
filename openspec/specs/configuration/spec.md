# configuration Specification

## Purpose

Settings in one YAML file beside the podcast, or in the home folder, with the environment on top, and a command that says what is wrong with them.

## Requirements

### Requirement: Creating a config
`podcast config init` SHALL write a commented `config.yaml` in the current folder, with `.` as the output folder. `--global` SHALL write `~/.podcast/config.yaml`, with an absolute output folder. The folders it needs SHALL be created.

#### Scenario: In the podcast's folder
- **WHEN** `podcast config init` runs
- **THEN** `config.yaml` is written, and its output folder is `.`

#### Scenario: For every podcast
- **WHEN** `podcast config init --global` runs
- **THEN** `~/.podcast/config.yaml` is written, and its output folder is an absolute path

#### Scenario: Folder not there
- **WHEN** the folder for the config does not exist
- **THEN** it is created

#### Scenario: Fetching is on
- **WHEN** a config is created
- **THEN** it turns on the fetching of articles

### Requirement: Existing config
`podcast config init` SHALL NOT replace a config that is there, unless `--force` or `--interactive` is given.

#### Scenario: Already there
- **WHEN** `config.yaml` exists
- **THEN** the command fails and the file stays as it was

#### Scenario: With force
- **WHEN** `config.yaml` exists and `--force` is given
- **THEN** it is replaced

### Requirement: Asking for the settings
`podcast config init --interactive` SHALL ask for the common settings, and offer the value in the existing config, or else the default, for each. The Joplin settings, the tags and limits of the cleaner, and the settings of the fetcher SHALL keep the values they had.

#### Scenario: Answers
- **WHEN** every question is answered
- **THEN** the answers are in the config

#### Scenario: Blank answer
- **WHEN** a question is answered with Enter
- **THEN** the offered value is kept

#### Scenario: Updating a config
- **WHEN** a config exists
- **THEN** its values are offered, and can be changed one by one

#### Scenario: Settings not asked for
- **WHEN** the existing config has other limits for the cleaner or the fetcher
- **THEN** they are kept

#### Scenario: Invalid address
- **WHEN** an answer is not an `http` or `https` address
- **THEN** it asks again

#### Scenario: Input ends early
- **WHEN** the input ends before the last question
- **THEN** the command fails

#### Scenario: Fetching declined
- **WHEN** the user declines the fetching of articles
- **THEN** the config turns it off

### Requirement: Paths in the config
A leading `~` SHALL be the home folder. A relative `output.dir` or `cleaner.rules_dir` SHALL be relative to the folder of the config file, or to the current folder when it comes from the environment.

#### Scenario: Home folder
- **WHEN** a path starts with `~`
- **THEN** it is in the home folder

#### Scenario: Relative to the config
- **WHEN** the config has a relative path and the command runs from another folder
- **THEN** the path is in the folder of the config

#### Scenario: From the environment
- **WHEN** `OUTPUT_DIR` or `CLEANER_RULES_DIR` holds a relative path
- **THEN** the path is in the current folder

#### Scenario: Empty variable
- **WHEN** `OUTPUT_DIR` is set and empty
- **THEN** the config's value is used

#### Scenario: Absolute path
- **WHEN** a path is absolute
- **THEN** it is used as it is

### Requirement: Checking the config
`podcast config doctor` SHALL show the settings in use, name every problem, and fail when there is one. Required are the Joplin address, token and tags, the address of the speech server, and an output folder that is the root of a git repository.

#### Scenario: All in order
- **WHEN** every required setting is valid
- **THEN** it succeeds

#### Scenario: No token
- **WHEN** the Joplin token is not set
- **THEN** it says so and fails

#### Scenario: Wrong address
- **WHEN** the address of Joplin or of the speech server is missing or malformed
- **THEN** it names the setting and fails

#### Scenario: Tag not set
- **WHEN** the queued or the published tag is empty
- **THEN** it names the setting and fails

#### Scenario: Unusable output folder
- **WHEN** the output folder is not set, does not exist, is a file, or is not a git repository
- **THEN** it says which and fails

#### Scenario: Language model does not answer
- **WHEN** `cleaner.endpoint` is set and nothing answers there
- **THEN** it prints a warning and does not fail for it

### Requirement: Token never shown
`podcast config doctor` SHALL show that the Joplin token is set, and SHALL NOT print any part of it.

#### Scenario: Token set
- **WHEN** the token is set
- **THEN** it is shown as redacted

### Requirement: Commands name what is missing
A command that needs Joplin or the speech server SHALL fail before it does anything when its setting is missing or invalid, and say how to set it.

#### Scenario: Command without a token
- **WHEN** a command that needs Joplin runs without a token
- **THEN** it fails and names `JOPLIN_API_TOKEN`

#### Scenario: Old speech settings
- **WHEN** the config has `tts.voice` or `tts.rate` and no `tts.url`
- **THEN** the error says what to replace them with

#### Scenario: Address of the speech server with a path
- **WHEN** `tts.url` has a path after the host
- **THEN** it is refused

#### Scenario: Malformed address of the speech server
- **WHEN** `tts.url` is not an address
- **THEN** it is refused
