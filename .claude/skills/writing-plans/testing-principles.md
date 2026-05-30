# Testing Principles (language-independent)

These principles are the *why* and the *shape* of good tests, independent of
language. A plan must translate each into **concrete, language-specific
requirements** — naming the actual runner, assertion library, mocking tool,
static analyzer, and file conventions for the languages in use. The principle
is the constant; the tooling is the variable.

## Goals

Tests should be:

1. Easy to write.
2. Easy to read.
3. Easy to maintain.
4. Easy to understand when they go wrong.
5. Of sufficient depth and breadth to rely on for deployment (aspirational).

## Core conventions

### One thing per test
Each unit test tests **exactly one thing** — usually one assertion. A second
assertion is acceptable only to establish a before/after contrast (something is
true before the code under test runs and false after). If you're showing that
an exception to the base case differs from the base case, that's **two tests**:
one for the base case, one for the exception — never folded into one.

### Tests tell a story
Order tests from **general to specific**: base cases and core functionality
first, then special cases, then edge cases, then error states. Reading a test
file top to bottom should read like an explanation of how the unit behaves.

### The test name *is* the description
Name the test after **what, exactly, is being tested** — not a docstring or
comment. Rationale: over time, more contributors update a name when the test
changes than update prose, so the name stays accurate where prose rots. Use:

```
<unit/code under test> where <conditions/inputs/state> expect <result>
```

Examples: `multiplication where both numbers positive expect positive number`;
`division where divisor is zero expect divide-by-zero error`. Render this in
whatever form the language's runner uses — an identifier
(`test_division_where_divisor_is_zero_expect_error`) or a free-text string
(`@test "division where divisor is zero expects error"`). The discipline is
identical regardless of surface syntax.

### Explicit over implicit setup
Minimize reliance on framework setup/teardown hooks. When setup lives **in the
test**, the test can be understood in total isolation. If setup is complex and
unavoidable, extract it into a **descriptively named function called at the top
of each test** — not hidden in an implicit hook. The narrow exception: pure
harness scaffolding that doesn't help you understand the test (loading the
assertion library, sourcing/importing the code under test, resetting a database
between tests) may live in the framework's setup hook. Anything that helps a
reader understand *this specific test* belongs in the test.

### Test structure
Within a test, follow a consistent skeleton (adapt the names to the domain):

- **setup** — inputs, fixtures, stubs/mocks of external dependencies.
- **(subject under test)** — the specific element/node/object being exercised,
  when there's a particular one worth naming. *(Domain-specific — e.g. an XML
  node, an API-response fixture. Omit when not applicable.)*
- **cut** — the code under test (the single function/method this test targets).
- **actual** — the result of invoking the cut.
- **expected** — the expected value.
- **assertions** — compare actual to expected.

### Fixtures contain only what the test needs
A fixture (input data, mock response, sample document) should include
**exactly** the fields/attributes/nodes the test exercises — no more, no less.
A captured real-world API response with forty fields, when the code reads two,
should be trimmed to those two in the fixture. Minimal fixtures make a test's
intent legible and stop it breaking for irrelevant reasons. (If the domain has
a cheap way to tag the element under test for easy lookup, use it — e.g. a
dedicated marker attribute not otherwise used by the code.)

## Mocking and stubbing

Code under test usually calls other functions or external commands/services and
behaves according to their output or exit status. To test it in isolation:

- **Stub** external dependencies to return controlled output/status for a given
  test (e.g. make a network call return canned data, or simulate its failure).
- **Mock/spy** to assert the code called a dependency the right way — the right
  command/method, the right arguments, in the right order.

Never let unit tests hit real external services. Stub the boundary; assert on
how the boundary was called. Where call **ordering** matters (e.g. "create the
protected resource before exposing it"), use a mechanism that verifies the
sequence, and write a test that fails if the order is wrong.

Stub **narrowly**: replacing commands the test harness itself relies on
(its equivalents of `cat`/`sed`, or its assertion internals) breaks the harness.
Stub only the external boundary the code under test talks to.

## Static analysis as a merge gate

A static-analysis tool appropriate to the language (type checker, linter, or
both) runs in CI **and must pass for changes to merge**. It plays the same role
regardless of language: catch a class of bugs before tests even run.

### Incremental adoption
When introducing static analysis to an existing codebase, adopt it
incrementally rather than all at once:

- **Scope-level suppression** — check only the modules/packages that have been
  reviewed and pass; skip the rest until they're brought up to standard.
- **Unit-level suppression** — within a checked scope, suppress a stubborn
  file's errors explicitly (checked in, visible) and burn the suppression list
  down over time.
- **Strictness ramp** — start with relaxed strictness flags and flip them on
  one at a time, fixing the resulting errors as you go.
- Make the **active suppressions visible** (ideally the tooling lists them on
  each run) so the remaining debt is never hidden.

### Guidelines for new code
- Add the relevant annotations/types/checks to **new** functions.
- When modifying an existing function, bring it up to standard if
  straightforward.
- Keep diffs focused — don't annotate unrelated code in the same file.
- Use inline suppressions (`# type: ignore[code]`, `# shellcheck disable=SCxxxx`,
  etc.) **sparingly, with a comment explaining why.**

## The honest limit: manual / integration testing

Unit tests verify logic and how the code orchestrates its dependencies. They
**cannot** verify that your assumptions about a real external system match
reality — that the live API actually returns what your fixtures claim, that the
real environment behaves as mocked. That gap closes only with integration tests
against a real (test) instance, and sometimes only with manual testing.

A plan should: stand up integration tests when the project is amenable to them;
state plainly when it isn't and why; and name the irreducible manual-testing
surface honestly rather than implying unit coverage makes deployment safe on its
own.
