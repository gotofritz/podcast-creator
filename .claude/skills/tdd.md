---
name: test-driven-development
description: Use when implementing any feature or bugfix, before writing implementation code
---

# Test-Driven Development (TDD)

## Overview

Write test first. Watch it fail. Write minimal code to pass.

**Core principle:** Didn't watch test fail = don't know if it tests right thing.

**Violating the letter of the rules is violating the spirit of the rules.**

## When to Use

**Always:**
- New features
- Bug fixes
- Refactoring
- Behavior changes

**Exceptions (ask human partner):**
- Throwaway prototypes
- Generated code
- Configuration files

Thinking "skip TDD just this once"? Stop. That's rationalization.

## The Iron Law

```
NO PRODUCTION CODE WITHOUT A FAILING TEST FIRST
```

Wrote code before test? Delete it. Start over.

**No exceptions:**
- Don't keep as "reference"
- Don't "adapt" while writing tests
- Don't look at it
- Delete means delete

Implement fresh from tests. Period.

## Red-Green-Refactor

```dot
digraph tdd_cycle {
    rankdir=LR;
    red [label="RED\nWrite failing test", shape=box, style=filled, fillcolor="#ffcccc"];
    verify_red [label="Verify fails\ncorrectly", shape=diamond];
    green [label="GREEN\nMinimal code", shape=box, style=filled, fillcolor="#ccffcc"];
    verify_green [label="Verify passes\nAll green", shape=diamond];
    refactor [label="REFACTOR\nClean up", shape=box, style=filled, fillcolor="#ccccff"];
    next [label="Next", shape=ellipse];

    red -> verify_red;
    verify_red -> green [label="yes"];
    verify_red -> red [label="wrong\nfailure"];
    green -> verify_green;
    verify_green -> refactor [label="yes"];
    verify_green -> green [label="no"];
    refactor -> verify_green [label="stay\ngreen"];
    verify_green -> next;
    next -> red;
}
```

### RED - Write Failing Test

Write one minimal test showing what should happen.

<Good>
```go
func TestSlugFromTitle(t *testing.T) {
    slug := SlugFromTitle("Hello, World!")
    if slug != "hello-world" {
        t.Errorf("got %q, want %q", slug, "hello-world")
    }
}
```
Clear name, tests real behavior, one thing.
</Good>

<Bad>
```go
func TestSlug(t *testing.T) {
    mock := &fakeSlugger{}
    mock.On("Slug").Return("hello-world")
    result := mock.Slug("Hello, World!")
    mock.AssertCalled(t, "Slug")
}
```
Vague name, tests mock not code.
</Bad>

**Requirements:**
- One behavior per test
- Clear name describing expected behavior
- Real code (no mocks unless unavoidable — e.g., external HTTP calls)

### Verify RED - Watch It Fail

**MANDATORY. Never skip.**

```bash
go test ./internal/episode/... -run TestSlugFromTitle -v
```

Confirm:
- Test fails (not compile errors)
- Failure message is what you expect
- Fails because feature is missing, not due to typos

**Test passes?** Testing existing behavior. Fix the test.

**Test errors/won't compile?** Fix the error, re-run until it fails correctly.

### GREEN - Minimal Code

Write simplest code that makes test pass.

<Good>
```go
func SlugFromTitle(title string) string {
    return strings.ToLower(strings.NewReplacer(
        ", ", "-", "!", "",
    ).Replace(title))
}
```
Just enough to pass.
</Good>

<Bad>
```go
func SlugFromTitle(title string, opts ...SlugOption) string {
    // apply options, normalize unicode, handle RTL, truncate, ...
}
```
Over-engineered before tests exist for those cases.
</Bad>

Don't add features, refactor other code, or improve beyond what failing test needs.

### Verify GREEN - Watch It Pass

**MANDATORY.**

```bash
go test ./... -v
```

Confirm:
- Target test passes
- All other tests still pass
- No race conditions: `make test-race`
- Output pristine (no errors, warnings)

**Test fails?** Fix code, not test.

**Other tests fail?** Fix them now.

### REFACTOR - Clean Up

After green only:
- Remove duplication
- Improve names
- Extract helpers

Keep tests green throughout. Don't add new behavior.

### Repeat

Next failing test for next behavior.

## Good Tests

| Quality | Good | Bad |
|---------|------|-----|
| **Minimal** | One behavior. "and" in name? Split it. | `TestParseArticleAndStripMarkdownAndCapitalize` |
| **Clear** | Name describes expected behavior | `TestFoo`, `Test1` |
| **Real** | Tests production code paths | Tests mock return values |

## Why Order Matters

**"I'll write tests after to verify it works"**

Tests written after code pass immediately — proves nothing:
- Might test wrong thing
- Might test implementation, not behavior
- Might miss edge cases
- Never saw it catch bug

Test-first forces you to see test fail, proving it tests something.

**"Deleting X hours of work is wasteful"**

Sunk cost. Time already gone:
- Delete and rewrite with TDD (X more hours, high confidence)
- Keep and add tests after (30 min, low confidence, likely bugs)

"Waste" is keeping code you can't trust.

## Common Rationalizations

| Excuse | Reality |
|--------|---------|
| "Too simple to test" | Simple code breaks. Test takes 30 seconds. |
| "I'll test after" | Tests passing immediately prove nothing. |
| "Already manually tested" | Ad-hoc ≠ systematic. No record, can't re-run. |
| "Deleting X hours is wasteful" | Sunk cost. Keeping unverified code is tech debt. |
| "Need to explore first" | Fine. Throw away exploration, start with TDD. |
| "Test is hard to write" | Listen. Hard to test = hard to use. Simplify design. |
| "TDD will slow me down" | TDD is faster than debugging. Pragmatic = test-first. |
| "Existing code has no tests" | You're improving it. Add tests for what you touch. |

## Red Flags — STOP and Start Over

- Code written before test
- Test added after implementation
- Test passes immediately without implementation
- Can't explain why test failed
- "I'll add tests later"
- Rationalizing "just this once"

**All mean: delete the code, start over with TDD.**

## Example: Bug Fix

**Bug:** Empty title produces non-empty slug.

**RED**
```go
func TestSlugFromTitle_EmptyInput(t *testing.T) {
    slug := SlugFromTitle("")
    if slug != "" {
        t.Errorf("got %q, want empty string", slug)
    }
}
```

**Verify RED**
```bash
$ go test ./internal/episode/... -run TestSlugFromTitle_EmptyInput -v
--- FAIL: TestSlugFromTitle_EmptyInput (0.00s)
    slug_test.go:12: got "-", want empty string
```

**GREEN**
```go
func SlugFromTitle(title string) string {
    title = strings.TrimSpace(title)
    if title == "" {
        return ""
    }
    // existing logic...
}
```

**Verify GREEN**
```bash
$ go test ./... -v
--- PASS: TestSlugFromTitle_EmptyInput (0.00s)
```

**REFACTOR** — extract trim to shared helper if needed.

## Verification Checklist

Before marking work complete:

- [ ] Every new function/method has test
- [ ] Watched each test fail before implementing
- [ ] Each test failed for expected reason (feature missing, not compile error)
- [ ] Wrote minimal code to pass each test
- [ ] All tests pass: `make test`
- [ ] No race conditions: `make test-race`
- [ ] Coverage still ≥ 85%: `make coverage`
- [ ] `make check` passes (fmt + vet + lint + test)

Can't check all boxes? Skipped TDD. Start over.

## When Stuck

| Problem | Solution |
|---------|----------|
| Don't know how to test | Write wished-for API call first. Write assertion. Ask human partner. |
| Test too complicated | Design too complicated. Simplify interface. |
| Must mock everything | Code too coupled. Use interface + dependency injection. |
| Test setup is huge | Extract table-driven subtests. Still complex? Simplify design. |

## Final Rule

```
Production code → a test exists that failed before this code was written
Otherwise → not TDD
```

No exceptions without human partner's permission.
