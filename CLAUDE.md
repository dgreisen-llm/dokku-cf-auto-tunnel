# CLAUDE.md

This file provides guidance to Claude Code when working in this repository. It
is the **project-specific** layer that the generic review tools point at:

- `docs/plan-and-review-conventions.md` owns the shared mechanics (plan/review
  indexes, file naming, severity grades, the review document format).
- `.claude/skills/writing-plans/` (skill) authors plans;
  `.claude/commands/plan-review.md` reviews a plan;
  `.claude/commands/cr.md` (`/cr`) reviews committed code. Each of those defers
  its *project specifics* to **this file** — the concrete invariants, the check
  command, the test-naming convention, and the security stance below.

## What this is

`dokku-remote-access` is a Dokku plugin that flips one app's internet exposure
between three states — `none` / `private` / `public` — and manages exactly the
Cloudflare Tunnel ingress, DNS route, and Access application for it. Pure Bash,
a **narrowly-scoped** Cloudflare token, no Ruby, no Redis. Public on GitHub
(MIT), pull-mirrored to Forgejo.

**The full design lives in `docs/plans/00_main.md` — read it before any
non-trivial change; it is the spec, not aspirational notes.** This repo is
greenfield: at the time of writing only `LICENSE` and the plan exist, and the
plugin/tests/gate scripts below are stood up by the plan's earliest commits.
Until a given piece exists, the plan's description of it is authoritative.

## Commands (the quality gate)

The gate is `shellcheck` (static analysis) + `bats` (unit tests), wired into a
pre-commit hook and both CI workflows by the infra commits in the plan:

```bash
shellcheck $(find . -name '*.bash' -o -name 'functions' -o -name 'commands' ...)  # or: bin/lint
bats test/                       # full unit suite
bats test/some_file.bats         # a single file
bats test/some_file.bats -f "expose_private where"   # a single test by name filter
```

Running `/cr`'s gate means: run the lint script and the bats suite; a failure is
a **critical** finding even if the author claimed it passed. There is **no
automated integration test** (see the plan's *Integration testing — feasibility*
section) — the Cloudflare/Dokku-nginx surface is covered by a **manual**
checklist in the README, not CI.

## Code-review specifics (per `/cr` checklist category)

The generic `/cr` checklist names categories; here is what each means in *this*
repo:

1. **Correctness & invariants.** The load-bearing invariants:
   - **Cloudflare API call ordering is the whole point.** Private exposure:
     create Access app (gate) → add ingress → create DNS route (door). Teardown:
     **reverse** — remove DNS route → remove ingress → delete Access app. A diff
     that reorders these opens an ungated window; there must be a test that fails
     if the order is reversed.
   - The tunnel ingress file's **catch-all `404` entry stays last** after any
     add/remove.
   - All exposure operations are **idempotent** and safe from any starting state.
   - Policy-name resolution **fails loudly on ambiguity** — never silently picks
     the first of multiple matches.
   - The plugin is the **sole owner** of the ingress file; nothing else writes it.
2. **Bugs & gotchas (Bash).** Unquoted expansions, missing `set -euo pipefail`,
   word-splitting, `[[ ]]` vs `[ ]`, ignored non-zero exits in pipelines, `jq`
   parse failures on unexpected shapes, `curl` errors not checked, subshell vs
   current-shell state loss.
3. **Structure & design.** Real logic lives in the sourced `functions` file so it
   is unit-testable; `commands`, `subcommands/*`, and triggers (`post-delete`)
   are **thin** wrappers that source and dispatch. Flag logic that leaks into the
   wrappers.
4. **Omissions.** Half-wired exposure (a command path with no function, a state
   with no teardown path) is critical. Teardown must leave **nothing** dangling
   (no orphan DNS route, ingress entry, or Access app).
5. **Test coverage.** `bats-core` with `bats-support`/`bats-assert`; external
   boundary (`curl`, `cloudflared`) stubbed via `bats-mock`, **narrowly** — never
   stub harness internals; real `jq` runs against **minimal** fixtures (only the
   fields the code reads). Ordering-sensitive flows use a stub plan that
   **verifies call sequence**. Missing tests for a `functions`-level behavior is a
   critical finding.
6. **Error handling.** Cloudflare API errors are **surfaced**, not swallowed;
   failures roll back partial exposure where the plan specifies. The **token
   never appears in stdout, stderr, or logs** — verify on every path that emits
   output.
7. **Style & idioms.** `shellcheck` must be clean; any `# shellcheck
   disable=SCxxxx` carries a why-comment. Quote defensively; prefer explicit
   local variables.
8. **Security.** The **narrow token scope is the headline differentiator** — Access
   Apps & Policies:Write, DNS:Write, Zone:Read, nothing more; the plugin must
   never need a broader token. Access apps are **deny-by-default** (why
   create-before-route is safe). All Cloudflare calls **pin an explicit API
   version**. The env file is **root-owned**; credentials never leak into output.

## Architecture — what requires reading multiple files to understand

### The three states and the ordering trap
`none` (LAN-only, default/safe), `private` (tunnel + Access gate via a reusable
policy), `public` (tunnel, no gate). The ordering in *Cloudflare API call
ordering* in the plan is mandatory and asymmetric (gate-before-door on the way
up, door-before-gate on the way down).

### Access **Application** vs Access **Policy** (terminology trap)
An Access **Application** is "a protected hostname + its policy attachments,"
one per host — the plugin **creates and destroys** these. An Access **Policy** is
a reusable who-can-enter object referenced by **UUID**, shared across apps — the
plugin only **references** these, never edits their membership. Conflating the
two (e.g. using the per-app `/access/apps/{id}/policies` legacy endpoint instead
of attaching a reusable policy by UUID) is a correctness bug. The Access-app
create payload uses the **`destinations`** array (`type: "public"`, the
hostname), **not** the deprecated `self_hosted_domains`.

### State storage and credentials
An app's exposure state lives in **Dokku app config** (`REMOTE_ACCESS` plus the
resolved policy UUID and Access app ID); `report` is just reading config. The
root-owned env file holds the tunnel ID, Cloudflare **Account ID** and **Zone
ID**, default policy UUID, and the scoped token. Account ID is required because
Access endpoints are account-scoped (`/accounts/{id}/access/...`); DNS is
zone-scoped.

### DNS routing via the CLI
Hostname→tunnel CNAMEs are created with the local `cloudflared tunnel route dns`
CLI (assumed present), not the API — stubbed as `cloudflared` in tests. The
plugin owns the ingress file separately.

## TDD-first rule

`functions`-level logic is **test-first** with `bats`. Test naming is the
free-text form:

```
@test "<unit> where <conditions> expects <result>"
```

Base case first, then exceptions, edge cases, error states (story ordering). One
logical assertion per test; explicit setup inside the test (bats `setup()` only
for harness scaffolding — loading libs, sourcing `functions`). For bug fixes,
write the failing regression test first (red → fix → confirm).

## Commit / repo conventions

- **Conventional commits**, one *why* per commit; subject = what, body = why.
  Follow the task list in `docs/plans/00_main.md` — one commit per plan step.
- A **pre-commit hook** runs `shellcheck` + `bats`; do not bypass with
  `--no-verify`. If it fails, fix the cause and make a **new** commit.
- MIT license. **GitHub is canonical** (issues, PRs, discoverability); **Forgejo**
  holds a pull-mirror. CI runs in both (`.github/workflows/test.yml` and
  `.forgejo/workflows/test.yml`) so external PRs get CI without the private
  runner.
- `bats` helpers (`bats-support`, `bats-assert`, `bats-mock`) are vendored as git
  **submodules** under `test/test_helper/` — clone/CI must check out submodules.
