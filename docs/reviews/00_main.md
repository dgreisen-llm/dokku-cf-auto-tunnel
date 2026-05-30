# Review: plan 00_main — dokku-remote-access foundation and core feature

**Reviews:** docs/plans/00_main.md
**Review date:** 2026-05-29

## Summary

This is a strong, buildable plan: the safety-critical Cloudflare call ordering is
correct and explicitly test-locked, the testing requirements are made genuinely
concrete (bats-core + bats-support/assert + bats-mock, real `jq` on minimal
fixtures, `shellcheck` gate), and it conforms cleanly to the `writing-plans`
structure with infrastructure stood up before any feature work. The biggest
concern is **state transitions between two *exposed* states** (private↔public),
which the orchestrators and their tests don't address — `expose_public` as
specified won't remove an existing Access gate. The second concern is that
**rollback semantics are named in tests but never designed**, and Bash rollback
is exactly where this class of tool tends to break. The biggest win is the
ordering discipline: gate-before-door on the way up, door-before-gate on the way
down, with a test that fails if reversed.

## Critical

No findings. Nothing in the plan is unbuildable or unsafe as written; the
exposure ordering — the one place an error would create an open window — is
specified correctly.

## Major

### M1. State transitions between two exposed states are unspecified — docs/plans/00_main.md §"The three states", §"orchestrate expose-as-public", §"remote-access:set command wrapper"
**Issue:** The three orchestrators (`expose_private`, `expose_public`, `teardown`)
and the `set` dispatcher implicitly assume the starting state is `none`.
`expose_public` adds ingress + DNS but **does not delete an existing Access
application**, so `private → public` would leave the host still gated while the
operator believes it is open. Symmetrically, `public → private` over an
already-exposed host adds a gate but the flow is described as a fresh exposure.
No test exercises a transition that does not start from `none`.
**Why it matters:** `set public` silently failing to remove the gate is a
correctness *and* expectation bug — the user asked for open and got gated (or
vice-versa). For a published plugin this is the most likely real-world misuse.
**Proposed change:** Define `set` to **normalize through `none` first** (call
`teardown` then the target orchestrator), or make each orchestrator idempotently
converge from any starting state. Add tests:
`set where app is currently private and target is public expects the access app removed`;
`set where app is currently public and target is private expects an access app created`.

### M2. Rollback mechanism is named in tests but never designed — docs/plans/00_main.md §"orchestrate expose-as-private", §"orchestrate expose-as-public"
**Issue:** Tests require `expose_private where dns route creation fails expects
rollback of ingress and access app` and `expose_public where dns route creation
fails expects ingress rolled back`, but the narrative never says *how* rollback
is structured (explicit compensating calls vs. an `ERR`/`EXIT` trap), nor what
happens when a rollback step **itself** fails — leaving a half-exposed host with
no defined end state.
**Why it matters:** Compensating-action rollback in Bash under `set -e` is
notoriously where these tools leave dangling Cloudflare resources. An
undesigned rollback is likely to be implemented inconsistently across the two
orchestrators.
**Proposed change:** Specify the rollback structure in the narrative (e.g. push
each completed step onto an undo stack; on failure unwind it in reverse) and
define the partial-rollback-failure outcome (surface a clear "left in state X,
manual cleanup needed" error). Add a test:
`expose_private where dns fails and ingress rollback also fails expects a clear partial-state error`.

### M3. Missing mid-sequence failure tests — docs/plans/00_main.md §"orchestrate expose-as-private", §"teardown to none"
**Issue:** The failure tests cover the *first* and *last* step failing but skip
the middle. `expose_private` tests Access-app-create failure and DNS failure but
**not ingress-add failure** (after the Access app exists). `teardown` tests
DNS-removal failure but **not ingress-removal failure after the DNS route is
already gone**.
**Why it matters:** The middle-step failure is the case that produces the
trickiest partial state, and it is exactly what M2's rollback design must handle;
without a test it will be implemented by guesswork.
**Proposed change:** Add
`expose_private where ingress add fails expects the access app rolled back and no dns route` and
`teardown where ingress removal fails after dns removed expects a clear partial-state error and the access app left intact`.

### M4. The final human checkpoint is not immediately preceded by a Claude review — docs/plans/00_main.md §"docs: README…", §"HUMAN REVIEW checkpoint"
**Issue:** `writing-plans` requires every human review to be preceded by a Claude
review of the work being reviewed. The feature-complete Claude review happens
*before* the `docs:` task; the `docs:` task then ends `commit and then STOP for
review` and hands straight to the human checkpoint. The docs commit (which is the
substance the human is asked to judge — token-scope claims, the manual-test
checklist, the safety stance) is never Claude-reviewed.
**Why it matters:** It is a deviation from the `writing-plans` checkpoint
contract that the plan-review checklist explicitly guards (§10).
**Proposed change:** Either insert a Claude review checkpoint after the `docs:`
commit and before the human checkpoint, or state explicitly in the human
checkpoint that it subsumes review of the docs commit and why the contract is
intentionally relaxed here.

## Minor

### m1. Progress-tracker checkpoint labels don't match the task-body labels — docs/plans/00_main.md §"Progress" vs §"Task list"
**Issue:** The progress tracker reads `CLAUDE REVIEW checkpoint (infra)` and
`(feature)`; the corresponding task-list callouts read `(infrastructure)` and
`(feature complete)`. The plan-review consistency check requires the tracker to
mirror the task list exactly.
**Proposed change:** Make the labels identical in both places (pick one wording
per checkpoint).

### m2. No concurrency guard on ingress-file edits despite the "sole owner" claim — docs/plans/00_main.md §"Ingress-file ownership", §"tunnel ingress add/remove"
**Issue:** "Sole owner" rules out *other programs* writing the file, but two
concurrent `dokku remote-access:set` invocations would both read-modify-write the
same ingress file and race. Nothing in the plan serializes ingress edits.
**Proposed change:** Note a file lock (e.g. `flock` on the ingress file) around
add/remove, and add `ingress_add where invoked concurrently expects edits serialized`
if you choose to test it.

### m3. "DNS record exists pointing elsewhere" is acknowledged but not handled — docs/plans/00_main.md §"Verified Cloudflare API facts" (DNS route), §"orchestrate…"
**Issue:** The plan notes `cloudflared tunnel route dns` "errors if the record
exists pointing elsewhere" but no orchestrator test or narrative says what the
plugin does in that case (surface? overwrite? refuse?).
**Proposed change:** Decide the policy (recommend: fail loudly, never overwrite a
foreign record) and add `cf_create_dns_route where record exists pointing elsewhere expects a clear refusal`.

## Nits

- §"Concrete testing requirements" / §9 — the plan standardizes test names on
  `expects` while `testing-principles.md` uses `expect`. Harmless (the plan
  declares its own convention), noted only for cross-doc awareness.
- The default policy is stored as a UUID to avoid a list call on every
  invocation — good. Consider one line on what happens if that stored UUID has
  since been deleted in Cloudflare (stale-default handling), though it can fairly
  be deferred.

## Coverage / conformance notes

**Satisfied well:**
- §6 Testing requirements made concrete — exemplary; names the real runner,
  assertion/mock libs, `jq`, `shellcheck`, paths, and the naming convention.
- §9 Infrastructure-first — scaffold → bats harness → shellcheck → CI → pre-commit
  hook, all before feature work; integration testing is omitted with an explicit,
  sound rationale (no shared Cloudflare test org) and replaced by a named manual
  checklist.
- §4 Structural conformance — Narrative → Progress → Task list; conventional-commit
  headings; `[tdd]` applied to test-first tasks (Kind A) and withheld from the
  genuine chores (Kind C); per-step "add the test the moment you think of it"
  forcing function present.
- §7/§8 TDD depth & naming — most tasks enumerate base/edge/error cases and the
  ordering assertions are called out explicitly; naming convention is consistent.
- §10 Review checkpoints — three Claude checkpoints + one human, each labelled;
  the first task after every checkpoint carries the read-the-review / write-a-
  response block with correct `{MM}_{commit_hash}` paths; `/cr` is invoked
  argument-free (self-discovering), consistent with the conventions.

**Underspecified (see findings):**
- Transition handling between exposed states (M1) and rollback design (M2) are the
  two areas the task list assumes rather than specifies.
- Failure-mode test coverage has first/last-step bias (M3).

§11 Superseding hygiene — **Not applicable.** This is the first plan (`00_`); it
supersedes nothing.

## Checklist confirmation

- [x] 1. Scope & completeness
- [x] 2. Design soundness & buildability
- [x] 3. Internal consistency
- [x] 4. Structural conformance to writing-plans
- [x] 5. Commit self-containment & ordering
- [x] 6. Testing requirements made concrete
- [x] 7. TDD task depth
- [x] 8. Test naming
- [x] 9. Infrastructure-first (00_ plan)
- [x] 10. Review checkpoints
- [x] 11. Superseding hygiene (N/A — first plan)
