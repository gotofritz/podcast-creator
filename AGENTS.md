# podcast-creator — Agent Standards

@.agents/rules/common.md
@.agents/rules/tdd.md
@.agents/rules/openspec.md
@.agents/rules/go.md
@.agents/rules/cli.md

For repo structure, purpose, and commands see [docs/initial-context.md](docs/initial-context.md).

## Workflow

Use TDD (red/green/refactor). The skill at `.claude/skills/tdd.md` describes the process.

1. Write a failing test
2. Watch it fail for the right reason
3. Write minimal code to pass
4. Refactor while keeping green
5. Run `make qa` before committing

## Testing

```
make test       # run all tests
make test-cov   # run all tests, fail under 85% coverage
make test-race  # run with race detector
```

Minimum 85% coverage, in total and in each package under `internal/`. Test files live next to source (`foo_test.go` beside `foo.go`).

## Linting & Formatting

```
make fmt    # gofmt -w .
make vet    # go vet ./...
make lint   # golangci-lint run ./...
```

All comments must end with a period (godot linter). Every error must be checked (errcheck). Context must be threaded through where applicable (noctx).

## Pre-commit

```
make fmt     # format first: qa checks the format but changes no file
make qa      # lint + build + test-cov — always run before committing
```

## Commit Messages

- Imperative mood, present tense: "Add X", "Fix Y", "Refactor Z"
- First line ≤ 72 characters
- Reference issue numbers where applicable: `(fixes #N)`

## Branch Convention

Feature branches: `feature/<short-description>` or `fix/<short-description>`
