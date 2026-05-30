# Plan & Review Conventions

Single source of truth for how plans and reviews are numbered, named, graded,
and formatted in this repository. The three skills point here instead of each
restating (and drifting on) these rules:

- **`writing-plans`** (skill) — authors plans.
- **`plan-review`** (command) — reviews a plan before implementation.
- **`code-review` / `/cr`** (command) — reviews committed code during implementation.

Each skill owns its own *checklist*; this document owns the *contracts they share*.
Project-specific specialization (e.g. ledger invariants, the check command) lives
in the project's `CLAUDE.md` and is referenced by the skills, never hardcoded into
them.

---

## 0. Why this exists

This document and the three skills around it encode one core belief: **structure
applied early is cheaper than chaos cleaned up late.** A plan caught to be
unbuildable before any code is written costs an afternoon; the same flaw found
mid-implementation costs a week of unwinding. So the workflow front-loads
rigour — a written plan, a review of that plan, test-first commits, and code
review at checkpoints — rather than discovering problems by running into them.

**Why a separate conventions file at all.** The three tools (`writing-plans`,
`plan-review`, `code-review`) all need to agree on the same handful of mechanical
facts: how things are numbered, where files go, how findings are graded, what a
review looks like. If each skill stated those rules itself, they would drift —
one would say `_review.md`, another would forget the second index, a third would
grade on a different scale — and the drift would be silent until it bit someone.
Centralising the shared contracts in one file means there is exactly one place to
change a rule and exactly one place to check what the rule is. The skills carry
the *judgement* (what makes a good plan, what makes a dangerous diff); this file
carries the *bookkeeping* they must not disagree on.

**Why skills + a project `CLAUDE.md`.** The skills are meant to be portable —
dropped into any repository unchanged. But every repository has its own test
runner, its own "is the build green?" command, its own invariants. Putting those
specifics in the skills would weld them to one project. So the split is
deliberate: the skills and this file are the *generic* layer (reusable across
projects), and the project's `CLAUDE.md` is the *specific* layer (this repo's
tools and rules) that the generic layer points at. Change projects, keep the
skills, swap the `CLAUDE.md`.

---

## 1. Two independent indexes

There are two monotonically-increasing counters. They are **completely
separate** — they do not share a sequence and never reset.

| Index | Scope | Lives in |
|-------|-------|----------|
| `{NN}` | **Plan** index | `docs/plans/` |
| `{MM}` | **Code-review** index | `docs/reviews/` |

- `{NN}` increments once per plan, in implementation order. `00_main` is the first.
- `{MM}` increments once per **code** review. It is unrelated to `{NN}` — a code
  review's number says nothing about which plan is in flight.
- Both are zero-padded to two digits and never reset.

**Why two separate counters, not one.** Plans and code reviews happen at
different rhythms. One plan may sit behind a dozen code reviews as it is built
out commit by commit; another may need none. If they shared a counter, the
numbers would interleave unpredictably and neither sequence would be readable on
its own — you couldn't glance at `docs/plans/` and see "we're on plan 3" without
mentally subtracting all the reviews. Keeping them independent means each
sequence reads as a clean, gap-free history of *its own kind of thing*: plans in
the order they were implemented, code reviews in the order they happened.

**Why never reset.** A monotonic, never-reused index gives every plan and every
review a stable, permanent name. A link to `docs/reviews/04_a1b2c3d.md` means the
same thing forever; nothing is ever renumbered out from under a reference.

---

## 2. File locations and naming

```
docs/plans/{NN}_{slug}.md                  # a plan
docs/reviews/{NN}_{slug}.md                # a PLAN review  (mirrors the plan it reviews)
docs/reviews/{MM}_{commit_hash}.md         # a CODE review
docs/reviews/{MM}_{commit_hash}_response.md# the implementer's response to a code review (optional)
```

- `{slug}` is a short snake_case description (`main`, `remote_access_api`).
- `{commit_hash}` is the **7-char short SHA** of the last commit the code review
  covers (`git rev-parse --short HEAD`, or the explicit commit named).

### Plan reviews mirror the plan

A plan review is named after the plan it reviews — **same `{NN}_{slug}`**, placed
in `docs/reviews/`. Reviewing `docs/plans/00_main.md` produces
`docs/reviews/00_main.md`. A plan review does **not** consume a code-review
index `{MM}`.

### Why the two kinds coexist cleanly

Both kinds live in `docs/reviews/`, distinguished by their suffix: a plan review
ends in a word-slug (`00_main.md`), a code review ends in a 7-hex-char commit
hash (`01_af19391.md`). The numeric prefixes come from different counters, so a
prefix may repeat across the two kinds (e.g. a future `01_remote_access.md` plan
review alongside an `01_af19391.md` code review) — the suffix disambiguates, and
the two indexes remain independent by design.

The first **code** review is `01`; `00` is conventionally left to the main plan
review (`00_main.md`) for visual clarity. This is a presentation convention only
— the counters are otherwise independent.

---

## 3. Severity grades (shared by both review kinds)

Every finding in a plan review or a code review is graded. A grade is a triage
signal: it tells the author what *must* change before proceeding versus what they
may weigh and reasonably decline. Without grades, every finding reads as equally
urgent, and either everything blocks or nothing does. The same four levels are
used for both review kinds so a reader who knows one knows the other — a
"Critical" means the same severity of thing whether it's a flaw in a plan or a
bug in a diff:

- **Critical** — correctness, data integrity, security, or invariant-breaking;
  for plans, a flaw that makes the design unbuildable or unsafe as written.
  Must be resolved before proceeding.
- **Major** — a bug, a missing test for a test-first area, a deviation from the
  spec/plan, or a design issue that will compound.
- **Minor** — style, naming, dead code, small refactors, local clarity.
- **Nit** — preference-level; clearly labeled so the author can ignore it.

---

## 4. Review document format (shared template)

Both review kinds use this skeleton. A section with nothing to report says
**"No findings."** rather than being omitted — the empty heading proves it was
walked. This matters because the most dangerous review is one that *looks*
thorough but quietly skipped a section: an omitted heading is indistinguishable
from "I didn't check this." Forcing an explicit "No findings." turns silence into
a positive claim the reviewer is accountable for. The shared skeleton also means
any two reviews are comparable at a glance — a reader always knows where to look
for the critical items, where the coverage notes live, and that the checklist at
the bottom was actually completed.

```markdown
# Review: <one-line scope>

**Reviews:** <what — a plan path, or a commit range `<prev>..<this>` inclusive>
**Plan reference:** docs/plans/{NN}_{slug}.md §<sections>   (code reviews only)
**Review date:** YYYY-MM-DD

## Summary
2–4 sentences: overall impression, biggest concern, biggest win.

## Critical
### C1. <Title> — <location>
**Issue:** ...
**Why it matters:** ...
**Proposed change:** the fix, or the test/clause that would catch it.

## Major
### M1. ...

## Minor
### m1. ...

## Nits
- <location> — ...

## Coverage / conformance notes
Code review: per-package, what's covered / missing / passing coincidentally.
Plan review: which checklist areas the plan satisfies vs leaves underspecified.

## Checklist confirmation
- [x] <one box per checklist section the skill defines; check only when walked>
```

- **Location** in a code review is `path/file.ext:LL`. In a plan review it is the
  plan's section/heading (and line if useful).

---

## 5. Lifecycle (informational)

```
writing-plans  →  plan-review  →  revise plan in place  →  implement  →  /cr checkpoints
   (skill)        (command)        (writing-plans rules)    per plan      (command)
```

Plan creation and plan review are **human-driven** — a person invokes the
`plan-review` command, reads the result, and decides what to revise. There is
deliberately **no** automated plan-review gate baked into `writing-plans`; the
code-review (`/cr`) checkpoints inside a plan are the automated part.

The asymmetry is intentional. A plan is where the expensive, hard-to-reverse
decisions are made — architecture, scope, what to build and in what order — and
those decisions want a human's judgement and a human's accountability before
anyone commits to them. Code review, by contrast, is high-volume and
pattern-heavy: it happens at every checkpoint, on every slice, and most of what
it catches is mechanical enough to automate as a first pass. So the workflow
spends human attention where it is scarce and most valuable (the plan) and lets
automation handle the repetitive checkpoint reviews (the code), with humans
still stepping in at the major milestones.

When a plan is revised after review, edit the plan **in place** (per
`writing-plans` → *Superseding*); the plan review at `docs/reviews/{NN}_{slug}.md`
is the record of why.

---

## 6. Ownership map

| Concern | Owned by |
|---------|----------|
| Plan structure (narrative, progress tracker, task kinds, `[tdd]`, checkpoints) | `writing-plans` skill |
| Plan-review checklist (scope, consistency, soundness, testability, conformance) | `plan-review` command |
| Code-review checklist (correctness, bugs, design, tests, security, …) | `code-review` / `/cr` command |
| Index rules, file naming, severity grades, review doc format | **this document** |
| Project specifics (invariants, package boundaries, check command, test naming) | the project's `CLAUDE.md` |

Each skill links here for §1–§4 rather than restating them.
