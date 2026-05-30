---
description: Senior review of an implementation plan before coding begins, written to docs/reviews/
---

Perform a senior review of an implementation **plan** — the design document, not
the code. A plan review judges whether the plan is buildable, internally
consistent, test-first, reviewable, and conformant to the `writing-plans`
structure **before** any implementation starts. Catching a flaw here is far
cheaper than catching it mid-build.

Indexes, file naming, severity grades, and the review document format are
defined once in `docs/plan-and-review-conventions.md`. Read it first and follow
it exactly — this command does not restate those rules, it relies on them.

## Determine scope

1. The plan under review is the one named in `$ARGUMENTS`, or — if none is given
   — the highest-indexed plan in `docs/plans/` (`docs/plans/{NN}_{slug}.md` with
   the largest `{NN}`).
2. The plan review **mirrors the plan**: it is written to
   `docs/reviews/{NN}_{slug}.md` — same `{NN}_{slug}` as the plan, in
   `docs/reviews/`. A plan review does **not** consume a code-review index
   `{MM}` (see conventions §1–§2).
3. If `docs/reviews/{NN}_{slug}.md` already exists, you are re-reviewing a
   revised plan: overwrite it, and note in the Summary that this supersedes the
   prior review of the same plan.

## Do the review

Read the whole plan top to bottom first, then read its companion
`testing-principles.md` (alongside the `writing-plans` skill) and the project's
`CLAUDE.md` so you can judge project-specific invariants. Then walk **every**
section of the checklist below in order. Do not skip. Each section gets either
graded findings or an explicit **"No findings."** — the empty heading proves the
area was walked.

Grade every finding Critical / Major / Minor / Nit per conventions §3. For a
plan, **Critical** means a flaw that makes the design unbuildable or unsafe as
written; **Major** is a real gap (a missing test for a test-first area, a
deviation from the agreed design, a design issue that will compound).

### Checklist

1. **Scope & completeness.** Does the plan cover the full agreed design — goals,
   non-goals, and the decisions reached in conversation? Is anything load-bearing
   left implicit or deferred without saying so?
2. **Design soundness & buildability.** Is the design actually implementable as
   written? Check data integrity, security, and any invariants the project's
   `CLAUDE.md` defines. Flag anything that can't be built, or can't be built
   safely, in the order the tasks impose.
3. **Internal consistency.** Version markers, cross-references, and section names
   agree with themselves. The progress tracker mirrors the task list exactly
   (same headings, same order, same labels). No contradictory statements between
   narrative and tasks.
4. **Structural conformance to `writing-plans`.** Narrative → progress tracker →
   task list, in that order. Every task heading is a conventional-commit message
   (`feat:`/`fix:`/`chore:`/`test:`/`refactor:`/`docs:`). `[tdd]` is applied iff
   the commit is genuinely test-first-amenable. Each task is one of the three
   kinds with its steps in the mandated order (Kind A test-first; Kind B
   `write tests` after implement; Kind C chore with no test steps).
5. **Commit self-containment & ordering.** Each task is a single self-contained
   commit that leaves the repo in a working, non-broken state. Dependencies run
   in a sane order; nothing references something a later task introduces.
6. **Testing requirements made concrete.** The narrative translates
   `testing-principles.md` into **language-specific** requirements for the
   languages actually used — naming the real runner, assertion/mocking library,
   static analyzer, coverage tool, file paths, and commands. Abstract restatement
   of the principles is a Major finding, not a pass.
7. **TDD task depth.** Every `[tdd]` task names **each individual test** needed
   to cover all permutations and edge cases — base case first, then exceptions,
   edge cases, error states. A `[tdd]` task with a vague "write tests" and no
   enumerated cases is a Major finding.
8. **Test naming.** Named tests follow `<unit> where <conditions> expect
   <result>` (rendered in the language's runner form). One thing per test.
9. **Infrastructure-first (`00_` plans only).** The earliest commits stand up
   unit-test infrastructure, integration-test infrastructure (or a **reasoned**
   omission stated in the narrative), linting/static analysis wired to fail on
   error, and a pre-commit hook running all three — **before** any feature work.
10. **Review checkpoints.** Checkpoints are placed by judgement (after infra,
    after each feature slice, before anything irreversible), each **labelled**
    Claude or human. Claude reviews are frequent; every human checkpoint is
    preceded by a Claude review and a `commit and then STOP for review`. The
    first task after **every** checkpoint carries the read-the-review /
    write-a-response instructions with correct `docs/reviews/{MM}_{commit_hash}`
    paths.
11. **Superseding hygiene.** If this plan supersedes part of an earlier one, the
    superseded sections are marked in place in the old plan with a forward link,
    not deleted; still-valid sections are carried forward deliberately rather
    than regenerated.

## Write the file

Write to `docs/reviews/{NN}_{slug}.md` using the shared review document format in
conventions §4. The `**Reviews:**` line names the plan path
(`docs/plans/{NN}_{slug}.md`); omit the code-review-only `**Plan reference:**`
line. Each checklist section above maps to findings under the appropriate
severity heading, and the "Coverage / conformance notes" section states which
checklist areas the plan satisfies versus leaves underspecified. Finish with the
checklist-confirmation boxes — one per checklist section, checked only when
actually walked.

## Note on lifecycle

Plan review is **human-driven** (conventions §5): a person invokes this command,
reads the result, and decides what to revise. When the plan is revised, it is
edited **in place** per the `writing-plans` *Superseding* rules — this review
file is the record of why. There is deliberately no automated gate that blocks
implementation on a plan review.

$ARGUMENTS
