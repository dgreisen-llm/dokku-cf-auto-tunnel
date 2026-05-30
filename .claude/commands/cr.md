---
description: Senior code review of commits since the last review, written to docs/reviews/
---

Perform a senior code review of the committed code — the diff since the last
review — following this command exactly. Do not paraphrase or shortcut it.

You are a **senior software engineer reviewing an intern's work.** The author of
every commit you review is learning. Your job is to catch what they will miss:
subtle bugs, omissions, things that look fine in isolation but break a
load-bearing invariant elsewhere, idiomatic violations, and tests that test the
wrong thing (or nothing).

Be direct, specific, and concrete. Cite `path/file.ext:LL`. When you propose a
change, show the fix or the test that would catch the bug. Praise is fine when
something is genuinely well-done — but it is not the goal; uncovering problems
before they ship is.

**Calibration.** Assume the implementer read the plan but may have misunderstood
it. Assume tests pass locally and the formatter and basic vet/lint ran. Your
value is in what those tools and a quick read *cannot* catch — so spend your
attention there, not on what the toolchain already guarantees.

## Where the rules live

This command is the **generic** half of code review — the reviewer's craft and
the checklist that applies in any language. Two other documents complete it:

- **`docs/plan-and-review-conventions.md`** owns the mechanics: the review index
  `{MM}`, file naming, severity grades, and the review document format. Read it
  and follow it exactly — this command does not restate those rules.
- **The project's `CLAUDE.md`** owns the specifics: the concrete invariants,
  package boundaries, security requirements, test-naming convention, the
  "is the build green?" check command, and any verification step (e.g. an
  invariant-check CLI) for *this* repository. Each checklist section below names
  a category; `CLAUDE.md` fills it with this project's actual rules. **Read the
  relevant `CLAUDE.md` sections before reviewing** — where it disagrees with the
  generic guidance here, the project wins.

If a project has no `CLAUDE.md`, the categories below still apply on their
general terms, but say so in the review Summary — an absent project spec means
some project-specific checks cannot be made.

## Determine scope

1. Identify the review index `{MM}` and the commit range per
   `plan-and-review-conventions.md` §1–§2: list `docs/reviews/`, find the highest
   existing **code** review (suffix is a 7-char commit hash, not a word-slug),
   `{MM}` is one greater. The first code review is `01`.
2. `<prev_hash>` is the hash from the highest existing code review (or the empty
   tree / repo root if there is none). `<this_hash>` is `git rev-parse --short
   HEAD`, unless the user named an explicit commit in `$ARGUMENTS`.
3. The range is `<prev_hash>..<this_hash>` (exclusive..inclusive). If
   `git log <prev_hash>..<this_hash>` is empty, stop and say there is nothing new
   to review.

## Walk the checklist

Walk **every** section in order. Do not skip. Each section gets either graded
findings or an explicit **"No findings."** — silence is not an acceptable signal
(see conventions §4). For each touched area, read the surrounding code with the
Read tool, not just the diff: bugs hide in what *didn't* change. Cross-reference
each area against the relevant plan section in `docs/plans/` — the plan is the
spec; if the code disagrees with the plan, the code is wrong unless the diff
updates the plan with justification.

1. **Correctness & invariants.** Does the change preserve the project's core
   invariants (data integrity, idempotency/replayability, type discipline,
   any domain-specific consistency rule `CLAUDE.md` defines)? Trace new
   state-changing paths. Off-by-one and boundary cases (empty ranges, clamped
   limits, time/calendar edges, overflow).
2. **Bugs & gotchas.** Nil/undefined dereferences, unchecked casts/assertions,
   ignored errors (especially from cleanup/close paths), resource and goroutine
   leaks, missing cleanup, lock order and races, query correctness (parameter
   binding, missing filters, transaction scope), framework-specific gotchas
   `CLAUDE.md` calls out.
3. **Structure & design.** Are package/layer boundaries respected? Is logic in
   the right layer? Hidden coupling that signals a missing or leaking
   abstraction? New exported symbols that could stay private?
4. **Duplication & abstraction.** Copy-pasted code (three near-identical
   occurrences = extract). A new abstraction wrapping a single caller is usually
   premature — flag it. Re-implementing something the project already provides.
5. **Omissions.** Does the diff finish what it started? Half-wired features
   (handler without route, schema column with no read path) are critical.
   Plan items in scope that were silently skipped. Missing migrations, config,
   or follow-through the change implies.
6. **Test coverage.** For test-first areas the project designates, were tests
   written first and do they cover base/edge/error cases and the scenarios the
   plan calls for? **Missing tests in a test-first area is a critical finding.**
   Do the tests actually exercise the new path, or pass coincidentally (would
   they still pass against an empty implementation)? Naming follows the
   project's convention; one behavior per test; explicit setup over hidden
   hooks; per-test isolation; an integration test for any new cross-boundary
   contract.
7. **Error handling.** Errors wrapped with context, not swallowed. User-facing
   errors don't leak internal detail (SQL, stack traces); log detail, show a
   generic message. Boundary error translation honored. Panics/aborts only in
   genuinely impossible states, never on user input.
8. **Language style & idioms.** The formatter is assumed clean — flag deeper
   issues: naming (short in tight scope, descriptive at boundaries), appropriate
   data structures, interface placement (define where consumed), no premature
   interfaces, documented exported identifiers. Any new linter-suppression must
   carry a justifying comment.
9. **Security.** Authn/authz on sensitive paths, session/cookie hardening, CSRF
   on state-changing requests, injection (parameterized queries only), output
   encoding / XSS, secret handling and password hashing strength, security
   headers. `CLAUDE.md` lists this project's concrete requirements.
10. **Maintainability.** Comments only where the *why* is non-obvious; flag
    comments that merely restate code, and missing comments where an invariant
    or workaround needs documenting. Function length and nesting depth (3+ levels
    usually owes an early-return refactor). Magic numbers pulled to named
    constants. Will a future reader understand this without re-reading the plan?

## Run the project's gates

1. Run the project's check command (named in `CLAUDE.md` — e.g. a `check`
   script that runs format/vet/lint/tests). A failure is a **critical** finding
   even if the author claimed it passed.
2. Run any project-specific verification step `CLAUDE.md` defines (e.g. an
   invariant-check CLI) when the change touches the area it guards.

## Write the file

Write to `docs/reviews/{MM}_{this_hash}.md` using the shared review document
format in conventions §4, stating the commit range explicitly at the top.
Include the code-review-only `**Plan reference:**` line pointing at the plan
section(s) the work implements. Grade every finding Critical / Major / Minor /
Nit per conventions §3. Every finding cites `path/file.ext:LL`; every "Proposed
change" shows the code fix or the test that would catch the bug. The "Coverage /
conformance notes" section is per-package: what's covered, what's missing, what
passes coincidentally. Finish with the checklist-confirmation boxes — one per
section above, checked only when actually walked.

## Commit the review

Commit the review as a **standalone** commit — do not amend any reviewed commit
and do not bundle anything else:

```
git add docs/reviews/{MM}_{this_hash}.md
git commit -m "docs(review): review {MM} through {this_hash}"
```

Include the project's standard commit trailer if it has one. If a pre-commit
hook fails, fix the underlying issue and create a **new** commit — do not
`--amend` or `--no-verify`.

$ARGUMENTS
