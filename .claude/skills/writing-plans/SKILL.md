---
name: writing-plans
description: >-
  Use when asked to write, draft, or update an implementation plan for a
  software project — including greenfield setup, a new feature spanning
  multiple commits, or a plan that supersedes an earlier one. Produces a
  checked-in plan under /docs/plans/ with a narrative followed by a
  commit-by-commit task list that enforces TDD, code-review checkpoints, and
  the project's testing principles. Trigger when the user says "write a plan",
  "plan this out", "how should we build this", or before beginning any
  multi-step implementation that warrants up-front structure. Do not trigger
  for single-line changes or quick questions.
---

# Writing Implementation Plans

A plan is a checked-in document that turns an agreed design into an ordered
sequence of self-contained commits, each safe to stop at, with testing and
review built into the structure rather than bolted on.

This skill governs **how a plan is structured and written**. It does not make
the design decisions for you — those come from the conversation and the
codebase. It ensures that once the design is settled, the plan that captures it
is consistent, resumable, test-first, and reviewable.

## When to use

- A greenfield project's first plan.
- A new feature or component that spans more than a couple of commits.
- A plan that supersedes or revises an earlier one (see *Superseding*).

If the task is a one-liner or a quick fix, don't write a plan.

## Before writing: read the testing principles

Read `testing-principles.md` (alongside this skill) before drafting any plan.
Those principles are **language-independent**. Every plan must translate them
into **concrete, language-specific requirements** for the languages the project
actually uses — naming the real tools (test runner, mocking library, static
analyzer, coverage tool), the real file paths, and the real commands. A plan
that just restates the principles abstractly has not done its job; a plan must
say, e.g., "tests in `test/*.bats` using bats-core + bats-assert; external
commands stubbed with bats-mock; `shellcheck` gates CI" — the principle made
concrete.

## File location and numbering

Plans live at:

```
/docs/plans/{NN}_{description}.md
```

where `{NN}` is a zero-padded two-digit index (`00`, `01`, `02`, …).

- The index **never resets**. It is a single linear sequence across the whole
  repository, in the order plans were implemented. `00_main.md` is the first.
- `{description}` is a short snake_case slug (`00_main`, `01_remote_access_api`).

### The first plan (`00_`)

For a greenfield project, the **first plan's earliest commits must stand up the
project's testing and quality infrastructure before any feature work**, in this
order:

1. Unit test infrastructure (runner, assertion/mocking libraries, directory
   layout, a trivial passing test proving the harness runs).
2. Integration test infrastructure — **if the project is amenable to it**. If
   meaningful integration tests aren't feasible (e.g. the only external
   dependency is a third-party API with no test instance), say so explicitly in
   the narrative and explain why, rather than silently omitting it.
3. Static analysis / linting (and type checking if the language supports it),
   wired to fail on error.
4. A **pre-commit hook** that runs the unit tests, the linter, and the static
   analysis/type checks, so the gate is enforced locally before every commit.

Only after that infrastructure is in place do feature commits begin.

## Superseding earlier plans

When a new plan supersedes or conflicts with part of an earlier plan (usually
because of new information):

- **Edit the earlier plan file in place** to mark the superseded section —
  clearly flagged (e.g. a `> **SUPERSEDED**` callout or strikethrough) — with a
  **forward link** to the specific section of the superseding plan that
  replaces it.
- **Do not delete the superseded content.** It stays in place, marked, so the
  history remains legible. The forward link points readers to the current
  truth.
- Pertinent still-valid sections from a prior plan (for example, testing
  conventions that haven't changed) should be **carried forward into the new
  plan** rather than regenerated from scratch — regenerating risks drift and
  conflict. Reference or copy them deliberately.

## Plan structure

Every plan has two parts: a **narrative**, then a **task list**.

### 1. Narrative

The prose you'd normally write: the goal, the design, the architecture, the
key decisions and their rationale, the tradeoffs considered, and anything a
future reader (or a future Claude instance resuming the work) needs to
understand *why* the plan is shaped as it is. Use clear section headings — the
task list links back into these sections by name, so they must be linkable and
stable.

Include in the narrative:
- The concrete, language-specific testing requirements derived from
  `testing-principles.md`.
- The integration-test feasibility judgement (and reasoning if not feasible).
- Anything the task list's `review {section}` steps will point at.

### 2. Status / progress

Immediately after the narrative, include a **progress tracker** so a plan
spanning many commits and review checkpoints is resumable — an instance picking
up half-finished work must be able to tell where it is. A simple checklist of
the task headings, plus a "last completed commit:" marker, is enough:

```markdown
## Progress

Last completed commit: `<none yet>`

- [ ] feat: set up bats unit-test harness [tdd]
- [ ] chore: configure shellcheck + CI
- [ ] ... (one line per task, mirroring the task list below)
```

Whoever completes a task checks its box and updates the marker in the same
commit.

### 3. Task list

Each task is a **single self-contained commit** — the repo is in a working,
non-broken state after each one. Each task has:

- **A heading written as a conventional-commit message**
  (`feat: …`, `fix: …`, `chore: …`, `test: …`, `refactor: …`, `docs: …`).
- A **`[tdd]` tag** appended to the heading **if and only if** the commit is
  amenable to test-driven development.
- A brief description of what the commit does and why (one or two sentences).

Then the task's steps depend on which of **three kinds** it is.

#### Kind A — TDD-able commit (`[tdd]`)

Steps, in this exact order and stated explicitly:

1. `write failing tests` — followed by a **sublist naming each individual test**
   needed to cover every permutation and edge case for this commit. Name them
   using the project's test-naming convention (see `testing-principles.md`):
   `<unit> where <conditions> expect <result>`. One named test per case; base
   case first, then exceptions, edge cases, and error states.
2. `review {links to the pertinent narrative section(s) above}` — link by
   section name to the design the implementation must honour.
3. `implement the feature`
   - *(per-step forcing function — include this exact reminder on every
     implement step:)* **As you implement, the moment you think of an untested
     case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases` — enumerate the edge cases of the implementation and
   confirm each has a test; add any that are missing.
5. `commit and then` — proceed to the next task. **Except** the last task
   before a review checkpoint, where this becomes `commit and then STOP for
   review`.

#### Kind B — Testable but not test-first (non-`[tdd]`, has tests)

Same as Kind A, but **the `write tests` step moves to after `implement`**:

1. `review {links to pertinent narrative section(s)}`
2. `implement the feature`
   - **As you implement, the moment you think of an untested case, add the test
     before continuing.**
3. `write tests` — sublist naming each test, same naming convention.
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`
5. `commit and then` (or `commit and then STOP for review` before a checkpoint).

#### Kind C — Untestable chore (non-`[tdd]`, no tests)

For commits with nothing meaningful to test (adding a LICENSE, configuring a
tool, writing docs). **Do not include any testing or test steps.**

1. `review {links to pertinent narrative section(s)}` (if any apply)
2. `implement the change`
3. `commit and then` (or `commit and then STOP for review` before a checkpoint).

## Review checkpoints

Place review checkpoints using **judgement, not a fixed cadence** — good spots
are: after the testing/quality infrastructure is stood up, after each
self-contained feature slice, and before anything destructive or hard to
reverse. Reviews come in two kinds, and the plan must be **explicit about which
kind each checkpoint is**.

### Claude code review — frequent

The default. Insert these **relatively frequently** — after most feature
slices. At a Claude review checkpoint, the plan instructs the implementer to
trigger a code review by invoking the separate `/cr` (code-review) skill in a
fresh non-interactive instance, then waiting for the review file to appear:

```
Run:  claude -p "/cr"
Then WAIT for the review to be written to
/docs/reviews/{MM}_{commit_hash}.md before proceeding.
```

`/cr` discovers its own scope — the last reviewed commit and `HEAD` — so it
takes no arguments in the normal case. (`{MM}` is the review index — see *Review
numbering*. The `/cr` command owns the review's content and format; this plan
only relies on the output path contract.)

> This `claude -p` self-invocation is **experimental**. If it proves unreliable
> in practice, fall back to a human-authored review at the same path. Keep the
> mechanism in plans for now.

### Human review — at major milestones

Less frequent, reserved for significant milestones (end of infrastructure
setup, completion of a major component, anything high-stakes or irreversible).
**A human review checkpoint is always preceded by a Claude review first**: the
sequence is *Claude reviews → issues resolved → then STOP for human review*.
So the task before a human checkpoint ends with `commit and then STOP for
review`, and the plan states plainly that this stop is for a **human** reviewer.

### Review numbering

Review files use their **own** linear index, separate from the plan index:

```
/docs/reviews/{MM}_{commit_hash}.md            # the review
/docs/reviews/{MM}_{commit_hash}_response.md   # the implementer's response (if any)
```

`{MM}` is zero-padded, never resets, shared between a review and its response.
`{commit_hash}` is the hash of the last commit the reviewer reviewed.

### First task after every review checkpoint

The first task following **any** review checkpoint must begin with these
instructions, verbatim in intent:

1. The review is checked in at `/docs/reviews/{MM}_{commit_hash}.md`, where
   `{commit_hash}` is the last commit reviewed.
2. Carefully read the review. **If you disagree with _anything_,** write a
   `/docs/reviews/{MM}_{commit_hash}_response.md` document setting out your
   push-back. For everything you agree with, resolve it, then commit the
   resolution with a conventional-commit message before moving on to the next
   task.

## Final checklist before delivering a plan

- [ ] Filed at `/docs/plans/{NN}_{description}.md` with the correct
      non-resetting index.
- [ ] If `00_`: earliest commits stand up unit tests, integration tests (or a
      reasoned omission), linting/static analysis, and a pre-commit hook —
      before any feature work.
- [ ] Narrative includes concrete, language-specific testing requirements
      derived from `testing-principles.md`.
- [ ] Progress tracker present and mirrors the task list.
- [ ] Every task heading is a conventional-commit message; `[tdd]` applied iff
      appropriate.
- [ ] TDD tasks list every test by name (all permutations/edge cases), with
      steps in the mandated order; test-after tasks move `write tests` after
      implement; chores have no test steps.
- [ ] Every implement step carries the per-step "add the test the moment you
      think of it" forcing function.
- [ ] Review checkpoints placed by judgement, each labelled Claude or human;
      Claude reviews frequent; human reviews preceded by a Claude review and a
      `STOP for review`.
- [ ] First task after each checkpoint carries the read-the-review / write-a-
      response instructions with the correct paths.
- [ ] Superseded prior-plan sections (if any) marked in place with forward
      links; still-valid sections carried forward, not regenerated.
