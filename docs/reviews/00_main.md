# Review: `00_main` implementation plan (third revision)

**Reviews:** `docs/plans/00_main.md`
**Review date:** 2026-05-31

## Summary

The plan is unusually strong: the reconciliation model, three-phase ordering,
ownership-scoped delete-set, fail-closed phase-2 inclusion, and concrete Go
testing contract are spelled out with enumerated tests that match
`CLAUDE.md` invariants. Infrastructure-first ordering, integration-test
omission with reasoning, and labelled Claude/human checkpoints are all present.

The remaining issues are mostly **consistency and buildability at the edges** —
progress tracker vs task-list order, `shellcheck` before hook files exist, a few
README spec typos, and a handful of narrative invariants that lack named tests
(multi-account introspection, group-readable config refusal, policy drift on an
existing private host). None of these undermine the core safety design, but
they should be fixed in the plan before implementation starts so the first
dozen commits do not fight the documented gate.

## Critical

No findings.

## Major

### M1. Progress tracker order disagrees with the task list — *Progress / Task list*

**Issue:** After `feat: Dokku marshaller`, the **Progress** section lists
`cf-auto-tunnel:set` before `cf-auto-tunnel:report`, but the **Task list**
lists `report` before `set` (the dependency-sane order: `report` only needs
gather; `set` needs gather + lock + sync).

**Why it matters:** The progress tracker is the resumability index; a
half-finished run will follow the wrong commit sequence and may implement
`set` before `report` is available, or check off tasks in an order that does
not match the authoritative task list.

**Proposed change:** Make Progress mirror the task list exactly — swap the
`set` and `report` lines so both read: marshaller → report → set → config →
reconcile → lifecycle triggers.

### M2. `shellcheck` gate runs before plugin hook files exist — *ci: add gofmt + go vet + golangci-lint + shellcheck gate*

**Issue:** The lint commit runs `shellcheck` on
`plugin/dokku-cf-auto-tunnel/{commands,subcommands/*,triggers/*}`, but the
scaffold commit only creates the plugin **directory**; hook files are not
created until the final `lifecycle triggers` task. From the lint commit through
most of the plan, those paths are missing.

**Why it matters:** Violates the plan's own rule that every commit leaves the
repo in a working, gate-passing state. Depending on shell/glob behaviour,
`bin/lint` may fail immediately (unexpanded glob → shellcheck error) or
silently skip hooks until the end — either way the gate is not doing what the
narrative claims from commit 3 onward.

**Proposed change:** Pick one explicit strategy and document it in the plan:
(a) add minimal stub hook files (2-line `exec` placeholders) in the **scaffold**
commit so `shellcheck` always has real files; or (b) gate `shellcheck` behind
“files exist” in `bin/lint` until the lifecycle task, with a chore commit that
tightens the gate when hooks land; or (c) move the full `shellcheck` invocation
from the early `ci:` commit into the lifecycle task (keeping only Go linters in
the early gate). Option (a) matches “infrastructure complete before features”
best.

### M3. README docs task contradicts plugin-config narrative — *docs: README …*

**Issue:** The docs task's Install section references
`/var/lib/dokku/data/cf-auto-tunnel/env`, but the narrative and plugin-config
sections consistently specify
`/var/lib/dokku/data/cf-auto-tunnel/config` (a `KEY=value` file).

**Why it matters:** The README is the operator contract; a wrong path will
cause failed installs and leaked-secret confusion (people may create the wrong
file and wonder why the binary refuses to start).

**Proposed change:** Replace `env` with `config` in the docs task; list the
same keys as *Plugin config (global, dual-source)*.

### M4. README docs task omits `Cloudflare Tunnel:Edit` from the token list — *docs: README …*

**Issue:** The docs task bullet for “narrow token scope” lists only Access,
DNS, and Zone permissions. The narrative and third-revision design note require
**`Cloudflare Tunnel:Edit`** for the tunnel-configurations API.

**Why it matters:** Under-scoping the documented token is a security/ops trap —
operators will create tokens that pass the README but cannot reconcile.

**Proposed change:** Add `Cloudflare Tunnel:Edit` to the README task's required
permissions bullet (matching *Verified Cloudflare API facts* and `CLAUDE.md`).

### M5. No named test for multi-account `ACCOUNT_ID` introspection failure — *feat: Cloudflare API client … / sync*

**Issue:** The narrative requires that when `ACCOUNT_ID` is unset, sync
introspects via `GET /accounts` and **errors if the token can see more than one
account**. The client task tests `list_accounts` returning IDs but does not
name a test for the `>1 account` failure path.

**Why it matters:** `CLAUDE.md` treats missing fail-closed / safety-path tests
as critical at code-review time; catching the gap in the plan avoids a late
test addition during `/cr`.

**Proposed change:** Add to the Cloudflare client or a small sync-preflight
task, e.g.
`Test_list_accounts_where_more_than_one_account_visible_expect_clear_framework_error`.

### M6. No named test for group-readable config file refusal — *feat: plugin config loader …*

**Issue:** *Plugin config* narrative says the binary refuses to start if the
config file is world-readable **or group-readable by an unexpected group**.
Tests only cover `world_readable`.

**Why it matters:** Same as M5 — security stance is stated but not fully
enumerated in the TDD task list.

**Proposed change:** Add
`Test_load_plugin_config_where_file_is_group_readable_expect_refusal_with_clear_error`
(or document deliberately deferring group checks to a follow-up, if that is
the intent).

### M7. Policy drift on an existing `private` host is not covered by sync tests — *feat: sync three-phase reconcile …*

**Issue:** *The reconciliation model* says sync fixes drift (e.g. policy
changes). State-transition tests cover `public ↔ private`, but no test names
the case where a host stays `private` while the desired policy UUID changes
(expect Access app updated or recreated, never an ungated window).

**Why it matters:** Self-healing is a headline property; without a named test,
implementers may treat Access apps as create-only and leave stale policy
attachments.

**Proposed change:** Add e.g.
`Test_sync_where_private_host_policy_uuid_changes_expect_access_app_converged_to_new_policy`
with ordering assertions appropriate to the ensure model.

## Minor

### m1. Narrative uses `marshal.Gather(...)` instead of `marshal/dokku.Gather` — *Reconcile invocation points*

**Issue:** Line ~211 says `marshal.Gather(...)` while the architecture section
defines `internal/marshal/dokku.Gather`.

**Proposed change:** Use `marshal/dokku.Gather` (or “the platform marshaller’s
`Gather`”) for consistency with the package layout.

### m2. Hostname change (domains update) lacks a sync-level drift test — *feat: sync … / lifecycle triggers*

**Issue:** `post-domains-update` narrative explains old hostnames prune as
not-desired; trigger tests assert sync is invoked but not that **old hostname
resources are removed and new ones created** in one reconcile.

**Proposed change:** Add one sync test, e.g.
`Test_sync_where_desired_hostname_changes_expect_old_host_resources_removed_and_new_created`,
or cross-reference it explicitly under the domains-update trigger tests.

### m3. DNS record shape (CNAME to tunnel) not asserted in client tests — *feat: Cloudflare API client …*

**Issue:** Narrative and research doc say DNS points at the tunnel CNAME; client
tests assert ownership `comment` but not record `type`/`content`.

**Proposed change:** Optional assertion in
`Test_create_dns_record_where_called_expect_…` once the tunnel target shape is
pinned in fixtures (low priority if deferred to build-time re-verification).

### m4. Wrapper smoke tests listed as a single pattern — *lifecycle triggers*

**Issue:** “one smoke test per wrapper” appears in prose but only one
`Test_wrapper_where_…` is named.

**Proposed change:** Enumerate one test per wrapper file
(`commands`, `set`, `report`, `reconcile`, `config`, three triggers) or state
table-driven subtests explicitly in the task sublist.

## Nits

- Progress line for `config` subcommand says “via properties store” only; the
  task covers dual-source read/write — align wording with the task heading.
- Third-revision header references a prior `docs/reviews/00_main.md` from the
  second revision; fine historically — no action unless that file should be
  archived for clarity (this review is the first checked-in plan review).

## Coverage / conformance notes

| Checklist area | Assessment |
|----------------|------------|
| **1. Scope & completeness** | Strong: goals, non-goals, three states, marshal/sync split, triggers, commands, distribution, and third-revision deltas (API ingress, dual-source config, single binary) are covered. Companion `cloudflare-api-research.md` supports API facts. |
| **2. Design soundness & buildability** | Core reconcile design is buildable and matches `CLAUDE.md` safety properties. Edge buildability issue: early `shellcheck` without hook files (M2). |
| **3. Internal consistency** | Mostly tight; M1 (progress vs tasks), M3/M4 (README task vs narrative), m1 (`Gather` naming) need fixes. |
| **4. Structural conformance** | Narrative → Progress → Task list; conventional-commit headings; `[tdd]` only on test-first commits; Kind A/B/C step order respected. |
| **5. Commit self-containment & ordering** | Sane dependency order in task list; progress tracker drift (M1) and lint gate (M2) are the exceptions. |
| **6. Testing requirements concrete** | Excellent: names `testing`, interfaces/mocks, `bin/lint`, `go test`, coverage, `shellcheck`, paths — not abstract principle restatement. |
| **7. TDD task depth** | Sync, client, marshal, and config tasks enumerate extensive cases; gaps at M5–M7. |
| **8. Test naming** | Consistent `Test_<unit>_where_<conditions>_expect_<result>` throughout. |
| **9. Infrastructure-first (`00_`)** | Harness → lint → CI → pre-commit before features; integration omission reasoned in narrative. |
| **10. Review checkpoints** | Three Claude checkpoints + release-docs Claude + human; `STOP for review` and post-checkpoint read/response blocks on first tasks after checkpoints. |
| **11. Superseding hygiene** | In-plan revision history documents superseded Bash/imperative design; no orphan old plan file requiring strikethrough. |

## Checklist confirmation

- [x] 1. Scope & completeness
- [x] 2. Design soundness & buildability
- [x] 3. Internal consistency
- [x] 4. Structural conformance to `writing-plans`
- [x] 5. Commit self-containment & ordering
- [x] 6. Testing requirements made concrete
- [x] 7. TDD task depth
- [x] 8. Test naming
- [x] 9. Infrastructure-first (`00_` plans only)
- [x] 10. Review checkpoints
- [x] 11. Superseding hygiene
