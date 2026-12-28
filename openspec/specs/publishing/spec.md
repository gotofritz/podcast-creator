# publishing Specification

## Purpose

`podcast publish` puts the output folder on GitHub Pages, by a commit and a push in the git repository that it is.

## Requirements

### Requirement: Commit and push
`podcast publish` SHALL commit everything in the output folder and push it to `publish.branch` of `publish.remote`, by default `main` of `origin`, whatever branch is checked out.

#### Scenario: Published
- **WHEN** the output folder has changes
- **THEN** they are committed and pushed

#### Scenario: Another branch
- **WHEN** `publish.remote` and `publish.branch` are set
- **THEN** it pushes there

### Requirement: Nothing new
Without changes there SHALL be no commit, and earlier commits SHALL still be pushed. A repository without any commit SHALL NOT be pushed.

#### Scenario: No changes
- **WHEN** nothing has changed
- **THEN** there is no commit

#### Scenario: Last push failed
- **WHEN** the last commit was not pushed
- **THEN** it is pushed now

#### Scenario: Empty repository
- **WHEN** the repository has no commit and nothing to commit
- **THEN** nothing is pushed, and it is not an error

### Requirement: Only a repository of its own
The output folder SHALL be set and be the root of a git repository, or nothing SHALL be published.

#### Scenario: Not a repository
- **WHEN** the output folder has no `.git`
- **THEN** the command fails

#### Scenario: Not set
- **WHEN** `output.dir` is empty
- **THEN** the command fails

### Requirement: Failure before the commit
When it fails before the commit, what was staged SHALL be as it was before. The error SHALL have what git said.

#### Scenario: Commit fails
- **WHEN** git refuses the commit
- **THEN** what the user had staged is staged, and nothing else

#### Scenario: Reason shown
- **WHEN** a git command fails
- **THEN** the error has its message
