# speech Specification

## Purpose

Turns text into an MP3 with a pocket-tts server on this machine and `ffmpeg`.

## Requirements

### Requirement: Synthesis
The text SHALL be sent to the `/tts` address of the server at `tts.url`, and its answer converted to MP3. The length of the episode SHALL be measured from the MP3, in whole seconds.

#### Scenario: Speech made
- **WHEN** the server answers with sound
- **THEN** the MP3 is written, and its length is known

#### Scenario: Slash at the end
- **WHEN** `tts.url` ends with a slash
- **THEN** the address is the same

### Requirement: Failures
A failure of the server, `ffmpeg` or `ffprobe` SHALL be an error, and SHALL NOT leave an MP3.

#### Scenario: Server fails
- **WHEN** the server cannot be reached, or answers with an error
- **THEN** the error has what the server said

#### Scenario: Conversion fails
- **WHEN** `ffmpeg` fails
- **THEN** it is an error

#### Scenario: Length not measured
- **WHEN** `ffprobe` fails
- **THEN** it is an error, and the MP3 is removed

### Requirement: Following the work
`--verbose` SHALL print the requests to the server and its answers to standard error.

#### Scenario: Verbose
- **WHEN** `--verbose` is given
- **THEN** the address, the status and the size are printed
