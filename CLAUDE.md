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

The project is **one Go binary** with a clean internal split:

- **`cf-auto-tunnel`** is the binary. Internally:
  - `internal/marshal/dokku/` — platform-specific config gatherer.
    Reads Dokku app config and plugin-global config; returns a
    typed `payload.DesiredSet`. Uses a `Runner` interface for `dokku`
    CLI calls so tests inject a fake. Other platforms (Dokploy, raw
    Compose) would be sibling `marshal/<platform>/` packages.
  - `internal/sync/` — platform-neutral Cloudflare reconciler. Pure
    logic: takes a `DesiredSet`, computes the diff against
    ownership-filtered actual state, executes the three-phase plan
    (gate-before-door / door-before-gate) with the tunnel-ingress
    `PUT` between phases. Never reads env vars, never touches the
    filesystem.
  - `internal/cloudflare/`, `internal/payload/`, `internal/pluginconfig/`,
    `internal/lock/` — supporting primitives.
  - `cmd/cf-auto-tunnel/` — argv dispatch, `main()`.

- **`cf-auto-tunnel`** is the Dokku plugin directory at
  `/var/lib/dokku/plugins/available/cf-auto-tunnel/` (repository:
  `dokku-cf-auto-tunnel`). The
  `commands` file, `subcommands/*`, and `triggers/*` are all **2-line
  shell `exec` wrappers** that call the binary with the appropriate
  subcommand — no logic, nothing to test beyond `shellcheck`-clean.

Three exposure states per (app, hostname): `none` / `private` / `public`.
`private` is fronted by a Cloudflare **Access application** referencing a
reusable Access policy by UUID. **Narrowly-scoped Cloudflare token**
(Access Apps & Policies:Edit, DNS:Edit, Zone:Read, **Cloudflare
Tunnel:Edit** — nothing more) is the headline differentiator. Public on
GitHub (MIT), pull-mirrored to Forgejo.

**The full design lives in `docs/plans/00_main.md` — read it before any
non-trivial change; it is the spec, not aspirational notes.** This repo
is greenfield: at the time of writing only `LICENSE`, the plan, and this
file exist; everything else is stood up by the plan's earliest commits.
Until a given piece exists, the plan's description of it is authoritative.

## Commands (the quality gate)

The gate is `gofmt` + `go vet` + `golangci-lint` + `shellcheck` (on the
hook wrappers) + `go test`, wired into a pre-commit hook and both CI
workflows by the infra commits in the plan:

```bash
bin/lint                                       # gofmt -l . && go vet ./... && golangci-lint run && shellcheck plugin/.../{commands,subcommands/*,triggers/*}
go test ./...                                  # full Go unit suite
go test ./internal/sync -run Test_sync_where_a_new_private_host  # a single Go test by name filter
go test -coverprofile=cover.out ./... && go tool cover -func=cover.out  # coverage
```

Running `/cr`'s gate means: run `bin/lint` and `go test ./...`; a
failure is a **critical** finding even if the author claimed it passed.
There is **no automated integration test** (see the plan's
*Integration testing — feasibility* section) — the live
Cloudflare/Dokku-nginx surface is covered by a **manual** checklist in
the README, not CI.

## Code-review specifics (per `/cr` checklist category)

The generic `/cr` checklist names categories; here is what each means in *this*
repo:

1. **Correctness & invariants.** The load-bearing invariants:
   - **Ownership-scoped delete-set is the safety property.** Sync queries
     Cloudflare for **only resources it owns** (DNS records filtered
     server-side by `comment.startswith=managed-by:cf-auto-tunnel`;
     Access apps filtered client-side by `name` prefix
     `[cf-auto-tunnel]`; the tunnel's ingress config is owned wholesale)
     and computes the delete-set **only** over that owned set. A diff
     that lets sync consider deleting an unowned resource is a critical
     bug; a missing test of the "unowned-resource-not-desired stays
     untouched" property is critical.
   - **Three-phase reconcile ordering is safety-critical.** Phase 1
     (pre-PUT, gates up / DNS down): create Access apps for new private
     hosts; delete DNS records for removed hosts. Phase 2: one `PUT
     /accounts/{id}/cfd_tunnel/{id}/configurations` with the full
     desired ingress list. Phase 3 (post-PUT, DNS up / gates down):
     create DNS records for new hosts; delete Access apps for removed
     or now-public hosts. A diff that reorders these — or that includes
     a host in phase 2 whose phase-1 gate didn't go up — opens an
     ungated window. Tests must fail if the order is wrong, and must
     fail if phase 2's PUT body includes a host whose phase 1 failed.
   - **Tunnel-config catch-all stays last** in every PUT body; the
     binary owns the tunnel's ingress wholesale.
   - All operations are **"ensure"** (idempotent) — safe from any
     starting state, safe to resume after a partial prior run.
   - Policy-name resolution **fails loudly on ambiguity** — never
     silently picks the first of multiple matches.
   - **Foreign DNS collision fails the host loudly and never
     overwrites** an unowned record on a desired hostname.
   - **Failure handling is best-effort-and-report**, not fail-fast: one
     host's failure in phase 1 or 3 does not abort the run (phase 2 PUT
     failure does — it's the atomicity boundary). Per-host outcomes are
     reported; exit non-zero if any host failed.
   - **Concurrency: `flock(2)` on the lockfile** (PID written in for
     diagnostics) — a second invocation that finds a live lock exits
     immediately.
   - **Config sources are strictly separated.** Per-app config (state,
     policy, host) comes from `dokku config:get` only. Plugin-global
     config is dual-source (file + Dokku properties store); error if a
     key is set in both. Never silently pick one source.
2. **Bugs & gotchas (Go).** Unchecked errors, ignored `err` from
   `defer f.Close()` on writes, swallowed Cloudflare API errors
   (`success: false` not surfaced), nil-pointer dereference on
   `result` when `success` is false, integer/string type mixups in
   JSON decode of API responses, time-of-check-to-time-of-use around
   the lockfile, goroutine leaks from a `context.Context` not
   propagated to HTTP calls, request bodies not closed, missing
   `context.WithTimeout` on outbound HTTP, paginated list endpoints
   read as one page (silent truncation of the owned-set guard).
3. **Structure & design.** Real logic lives in `internal/` packages;
   `cmd/cf-auto-tunnel/` is a **thin entrypoint**. The Dokku plugin's
   `commands`, `subcommands/*`, and triggers (`post-create`,
   `post-domains-update`, `post-delete`) are **2-line shell `exec`
   wrappers**, no logic. If you find yourself adding logic to a hook
   file, move it to a binary subcommand instead.
4. **Omissions.** Half-wired exposure (a command path with no
   reconcile, a trigger that doesn't gather correctly, a state with
   no removal path) is critical. Removal must leave **nothing**
   dangling: a host dropped from desired must have its DNS record,
   tunnel ingress entry, and Access app all gone after reconcile.
5. **Test coverage.** Go: `testing` with table-driven cases; the
   Cloudflare client is an **interface** with a mock implementation
   that records calls and their order; tests against ordering-
   sensitive flows assert the call sequence and fail if reversed. No
   live Cloudflare API in unit tests. Fixtures contain only fields the
   code reads. Marshal tests inject a fake `Runner` for `dokku` calls.
   A missing test for an `internal/`-level behavior is a critical
   finding; missing pagination handling, missing inverse-drift
   coverage, missing fail-closed coverage (phase 1 fails → host
   omitted from phase 2), or missing ownership-scoping coverage is
   critical.
6. **Error handling.** Cloudflare API errors (`success: false`
   envelopes, HTTP non-2xx, rate limits) are **surfaced**, not
   swallowed; sync's best-effort-and-report model collects per-host
   failures (phases 1 and 3) and exits non-zero. Phase 2 PUT failures
   abort the run with a framework-level error. The **token never
   appears in stdout, stderr, or logs** — verify on every path that
   emits output. The plugin config file's permissions are checked (file
   must be 0600 root:root; not world-readable).
7. **Style & idioms.** `gofmt` and `golangci-lint` must be clean; any
   `//nolint:foo` carries a why-comment. `shellcheck` must be clean
   on the hook wrappers without any disables (the wrappers are
   trivial enough); if a disable is unavoidable, document why. Use
   Go's `errors.Is`/`errors.As` rather than string-matching error
   messages.
8. **Security.** The **narrow token scope is the headline
   differentiator** — Access Apps & Policies:Edit, DNS:Edit, Zone:Read,
   Cloudflare Tunnel:Edit, nothing more; the binary must never need a
   broader token. Access apps are **deny-by-default** (why
   create-before-route is safe). All Cloudflare calls **pin an explicit
   API version** (`https://api.cloudflare.com/client/v4`). The plugin
   config file is **root-owned, mode exactly 0600**; the binary
   refuses to start if mode is anything else (any read or write bits
   for group or world is a refusal). Credentials never leak into
   output, panics, or error messages.

## Architecture — what requires reading multiple files to understand

### The reconciliation model and ownership markers
The `sync` layer is a **full-desired-set reconciler**: it takes the
complete set of `payload.Entry` values on every run (built by the
`marshal/dokku` layer in the same binary), queries Cloudflare for the
**owned** subset of actual state, diffs, and applies in three phases.
Idempotency, self-healing, orphan removal, and state transitions all
fall out of this model — there is **no persisted tool state**. The
ownership marker keeps the delete-set safe: DNS records via a `comment`
prefix (`managed-by:cf-auto-tunnel`, server-side-filterable), Access
apps via a `name` prefix (`[cf-auto-tunnel]`, client-side-filtered),
the tunnel's ingress config owned wholesale. These are the binary's
stable namespace; they do not change if a second-platform marshaller is
added later.

### The three states and the three-phase ordering trap
`none` (LAN-only, default/safe — modelled as absence from the desired
set), `private` (tunnel + Access gate via a reusable policy referenced
by UUID), `public` (tunnel, no gate). Tunnel ingress is updated via a
single `PUT /accounts/{id}/cfd_tunnel/{id}/configurations` per
reconcile that replaces the whole list — so the per-host gate-before-
door / door-before-gate rule becomes a **three-phase plan** around that
one PUT: Phase 1 (pre-PUT) opens gates and closes doors; Phase 2 is the
PUT; Phase 3 (post-PUT) opens doors and closes gates. The rule and the
phase mapping live in *Cloudflare API call ordering* in the plan.

### Access **Application** vs Access **Policy** (terminology trap)
An Access **Application** is "a protected hostname + its policy attachments,"
one per host — the binary **creates and destroys** these. An Access **Policy**
is a reusable who-can-enter object referenced by **UUID**, shared across apps
— the binary only **references** these, never edits their membership.
Conflating the two (e.g. using the per-app `/access/apps/{id}/policies`
legacy endpoint instead of attaching a reusable policy by UUID) is a
correctness bug. The Access-app create payload uses the **`destinations`**
array (`type: "public"`, the hostname), **not** the deprecated
`self_hosted_domains`.

### App config and plugin config (two sources, different rules)
**Per-app exposure state** lives in standard Dokku app config:
`CF_AUTO_TUNNEL_STATE` (`none|private|public`), optional
`CF_AUTO_TUNNEL_POLICY`, optional `CF_AUTO_TUNNEL_HOST` (comma-separated
list overriding the default first `dokku domains` entry). Single source:
`dokku config:get`/`set --no-restart` only. `cf-auto-tunnel:report` is
just reading this; the marshaller reads it across all apps to build the
`DesiredSet`.

**Plugin-global config** (token, account ID, tunnel ID, default policy
UUID, lock path) is **dual-source**: a `KEY=value` file at
`/var/lib/dokku/data/cf-auto-tunnel/config` (0600 root:root, for
Ansible-templated installs and secret hygiene) **or** Dokku's
plugin-properties store at `/var/lib/dokku/config/cf-auto-tunnel/<key>`
(via `dokku cf-auto-tunnel:config:set`). Per-key: set in both → error;
required and neither → error; exactly one → use it. The error-on-both
rule prevents silent precedence — never silently pick one source.

### Tunnel ingress via API, not a local config file
Tunnel ingress is managed entirely through Cloudflare's
**`PUT /accounts/{id}/cfd_tunnel/{id}/configurations`** endpoint, which
replaces the entire ingress list in one call. No local
`/etc/cloudflared/config.yml` ownership, no atomic-write logic, no
catch-all preservation in our code (the API rejects configs without it,
and we always emit it as the last entry). Requires the tunnel to be
**remotely-managed** (default for tunnels created via the dashboard).
DNS records still go via the DNS API directly (so the ownership
`comment` can be set atomically and filtered server-side); the
`cloudflared` CLI is not used for routing.

### Reconcile invocation points
The binary is invoked from four Dokku trigger paths plus two
user-facing commands: `post-create`, `post-domains-update`,
`post-delete`, after every successful `cf-auto-tunnel:set`, and the
manual `cf-auto-tunnel:reconcile`. Each path is the **same**: the
binary's main loop calls `marshal/dokku.Gather()` to build the
`DesiredSet` in-process, then `sync.Sync()` to reconcile against
Cloudflare. There is no serialization, no separate gatherer process,
no per-event delta — every event reduces to "gather → sync."

## TDD-first rule

All `internal/`-level Go logic is **test-first**. There is **no Bash
logic anywhere** in the project — the plugin hook files are 2-line `exec`
wrappers, not a test surface. If you find yourself adding logic to a
hook file, the right move is to add a subcommand to the Go binary and
call that instead. Test naming follows the project convention in Go
identifier form:

```go
func Test_<unit>_where_<conditions>_expect_<result>(t *testing.T) { ... }
```

Base case first, then exceptions, edge cases, error states (story
ordering). One logical assertion per test; explicit setup inside the
test (Go's table-driven cases keep setup visible per row). For bug
fixes, write the failing regression test first (red → fix → confirm).

## Commit / repo conventions

- **Conventional commits**, one *why* per commit; subject = what, body = why.
  Follow the task list in `docs/plans/00_main.md` — one commit per plan step.
- A **pre-commit hook** runs `bin/lint` + `go test ./...`; do not bypass
  with `--no-verify`. If it fails, fix the cause and make a **new** commit.
- MIT license. **GitHub is canonical** (issues, PRs, discoverability);
  **Forgejo** holds a pull-mirror. CI runs in both
  (`.github/workflows/test.yml` and `.forgejo/workflows/test.yml`) so
  external PRs get CI without the private runner. Both workflows
  cross-compile the binary for `arm64` and `amd64`.
- The project uses Go modules and has **no git submodule dependencies**.
  Previous revisions vendored `bats-*` helpers under `test/shim/`; this
  revision has no shim test surface (no Bash logic) so the submodules
  are gone.
