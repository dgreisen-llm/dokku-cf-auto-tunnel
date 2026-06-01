# 00 — dokku-cf-auto-tunnel: foundation and core feature

A tool that controls which apps are exposed to the internet through a Cloudflare
Tunnel, with optional Cloudflare Access gating, in three states — `none`,
`private`, `public`. **One Go binary** (`cf-auto-tunnel`) with a clean internal
split between a **marshal layer** (platform-specific config gathering — initially
Dokku) and a **sync layer** (pure, platform-neutral Cloudflare reconciliation).
A thin Dokku plugin directory of `exec` wrappers makes the binary discoverable
to Dokku's hook system. Narrowly-scoped Cloudflare token. No Ruby, no Redis, no
local cloudflared config file. Public on GitHub (MIT), mirrored to Forgejo.

> **Design note — this plan has been revised three times.**
>
> **First revision** superseded an earlier imperative-Bash draft (Bash plugin
> with per-state imperative orchestrators and undo-stack rollback). Two
> decisions changed the architecture wholesale: (1) the tool is **Go** (a
> Cloudflare API client with ordered, transactional, security-relevant logic —
> the wrong job for Bash); and (2) it is a **full-desired-set reconciler**, not
> a set of imperative per-app operations. Reconciliation dissolves several
> problems the Bash draft had to solve by hand — state transitions, rollback,
> mid-sequence partial state, and orphan cleanup all become consequences of
> "make actual match desired, idempotently."
>
> **Second revision** (2026-05-30, in response to `docs/reviews/00_main.md`)
> filled in load-bearing gaps the first left open: user-facing command surface
> (`set`, `reconcile`), the full set of Dokku lifecycle triggers, per-app
> multi-hostname support, `flock(2)`-based concurrency, edge-case tests
> (pagination, inverse drift, fail-closed at the Access-create step), name
> unification (binary `cf-auto-tunnel`, plugin & repo `dokku-cf-auto-tunnel`,
> ownership prefix `[cf-auto-tunnel]`, DNS comment `managed-by:cf-auto-tunnel`),
> and a `CLAUDE.md` rewrite to match the Go architecture.
>
> **Third revision** (this one) addresses two design issues that came up while
> implementing the second revision's contracts:
>
> 1. **Drop the Bash shim; one Go binary instead.** The second revision still
>    had a Bash gatherer shim invoking a separate Go reconciler binary over a
>    serialized payload. Every non-trivial thing the shim had to do
>    (multi-host expansion, validation, payload assembly) was harder in Bash
>    than in Go, and the shim↔binary contract required choosing a
>    serialization format (JSON-from-Bash needed `jq` and had policy-name
>    escape problems; TSV had separator collisions; argv had quoting
>    foot-guns). Collapsing to one Go binary with an internal **`marshal`
>    package** (Dokku-side gather, platform-specific, behind a `Runner`
>    interface for tests) and an internal **`sync` package** (Cloudflare-side
>    reconcile, platform-neutral) eliminates the contract entirely — typed
>    Go function calls replace serialization. The Dokku plugin directory
>    still exists (Dokku discovers hooks by filesystem path), but its
>    files are 2-line `exec` wrappers with no logic. Other platforms get
>    their own `marshal/<platform>` package and stay in the same binary.
> 2. **Drop the local cloudflared config file; manage tunnel ingress via
>    the Cloudflare API instead.** The second revision had the binary owning
>    `/etc/cloudflared/config.yml` wholesale, which required filesystem
>    ownership, atomic-write logic, catch-all preservation, and the
>    architecturally awkward exception that sync had to touch the
>    filesystem. Cloudflare's **`PUT /accounts/{id}/cfd_tunnel/{id}/configurations`**
>    endpoint replaces the entire ingress list in one call — a natural fit
>    for the reconciler (we already compute the complete desired list). This
>    eliminates the `IngressWriter` interface, the `INGRESS_CONFIG_PATH`
>    config, the "sole writer" README warning, and the atomic-write tests.
>    Cost: requires a **remotely-managed tunnel** (the default for tunnels
>    created via the dashboard since ~2022; older locally-managed tunnels
>    can be migrated) and adds **Cloudflare Tunnel:Edit** to the token
>    scope. Locally-managed configs are flagged for deprecation in
>    Cloudflare's own docs, so this is also future-proofing.
>
> Same revision also nails down **config sources**:
> - **Plugin-global config** (token, account ID, tunnel ID, default policy
>   UUID, lock path) — dual-source: either a `KEY=value` file at
>   `/var/lib/dokku/data/cf-auto-tunnel/config` (Ansible-templatable,
>   0600 root:root for secret hygiene) **or** Dokku's plugin-properties
>   store at `/var/lib/dokku/config/cf-auto-tunnel/<key>` (via
>   `dokku cf-auto-tunnel:config:set <key> <value>`). Set in both → error;
>   required and neither → error; exactly one → use it. The error-on-both
>   rule prevents silent precedence.
> - **App-specific config** (`CF_AUTO_TUNNEL_STATE`, `CF_AUTO_TUNNEL_POLICY`,
>   `CF_AUTO_TUNNEL_HOST`) — single source, always `dokku config:get <app>`.
>   Writes use `dokku config:set --no-restart <app>` so state changes don't
>   trigger an app rebuild.
> - The per-app state key is renamed from `CF_AUTO_TUNNEL` to the more
>   explicit **`CF_AUTO_TUNNEL_STATE`**.
>
> Where a concept carried over across revisions (the three states, the
> Cloudflare API facts and ordering, policy resolution, distribution
> properties, the testing *principles*, the review cadence), it is retained.

---

## Narrative

### Goal and scope

Dokku has no native way to selectively expose one app to the internet while
keeping the rest LAN-only. Existing options are a Ruby plugin that only syncs
service IPs (broken HTTPS-to-origin), a deploy-oriented GitHub Action, and
DockFlare — capable but heavyweight (Redis, multi-container, bundled email
suite, very broad Cloudflare token). This tool fills the gap with a small,
single-token reconciler.

**In scope:** per-app exposure state (`none|private|public`); Cloudflare
Tunnel ingress management (via the tunnel-configurations API, not a local
config file); DNS route create/remove; Cloudflare Access application +
reusable-policy attachment; **idempotent reconciliation of the complete
desired set**, including removal of resources that should no longer exist.

**Out of scope (this plan):** managing the *membership* of reusable Access
policies (stable identity objects created once, by hand, in the Cloudflare
dashboard — the tool only references them by ID); installing, running, or
provisioning `cloudflared` (assumed present and connected to a
**remotely-managed** tunnel); the email/Workers/R2 surface DockFlare
bundles.

### Architecture: one binary, internal marshal↔sync split

**One Go binary** — `cf-auto-tunnel` — does everything. Internally it splits
cleanly into two layers, but they're Go packages in the same binary, not
separate processes with a serialization contract:

- **`internal/marshal/`** — platform-specific config gathering. The Dokku
  marshaller (`internal/marshal/dokku/`) walks every app, reads its
  exposure state from `dokku config:get`, expands `CF_AUTO_TUNNEL_HOST` into
  per-hostname entries, validates everything, and returns a
  `payload.DesiredSet`. It also reads plugin-global config (token, account
  ID, tunnel ID, default policy) from its dual-source rule (see *Plugin
  config sources and resolution*). It calls `dokku` via a `Runner` interface
  for testability — production wraps `os/exec`, tests inject a fake. **No
  Cloudflare calls live here.** A future Dokploy or raw-Compose marshaller
  would be a sibling package — `internal/marshal/dokploy/`,
  `internal/marshal/compose/` — implementing the same return shape.
- **`internal/sync/`** — platform-neutral Cloudflare reconciliation. Takes
  a `payload.DesiredSet`, queries Cloudflare for the ownership-filtered
  actual state, diffs, and converges. **Never touches the filesystem,
  never reads env vars, never knows about Dokku or any other platform.**
  Anything sync needs that isn't introspectable from the Cloudflare API is
  passed in via the `DesiredSet`.

The contract between the two layers is **a typed Go struct** (`payload.Entry`
and `payload.DesiredSet`) — no serialization, no `jq`, no escape rules, no
shell-quoting concerns. Tests on each side operate on the struct directly;
only an optional end-to-end smoke test exercises the two together.

**The Dokku plugin directory** still exists because Dokku discovers
commands and hook events by filesystem path — but every file in it is a
**2-line shell `exec` wrapper** that calls the binary with the appropriate
subcommand. There is **no logic in Bash anywhere in the project**:

```bash
#!/usr/bin/env bash
exec /var/lib/dokku/plugins/available/cf-auto-tunnel/bin/cf-auto-tunnel \
    internal-trigger post-create "$@"
```

If you find yourself adding logic to one of these files, the right move is
to add a subcommand to the Go binary and call that instead.

**Names and namespaces.**

- **`cf-auto-tunnel`** is the binary's name and its **stable ownership
  namespace** in Cloudflare: the Access-app `name` prefix is
  `[cf-auto-tunnel]`, the DNS-record `comment` prefix is
  `managed-by:cf-auto-tunnel`. These do not change if a second-platform
  marshaller is added later — the binary remains the sole owner of
  resources it created across all platforms.
- **`dokku-cf-auto-tunnel`** is the Git repository name; the Dokku plugin
  directory on disk is **`cf-auto-tunnel`**
  (`/var/lib/dokku/plugins/available/cf-auto-tunnel/`). Plugin-global data
  uses the `cf-auto-tunnel` stem
  (`/var/lib/dokku/data/cf-auto-tunnel/`,
  `/var/lib/dokku/config/cf-auto-tunnel/`).

### The reconciliation model (this is the core)

The `sync` layer takes the **complete desired set** of
hostnames-and-exposure on every run — not "expose this one app" but "here
is everything that should exist." It then:

1. **Reads actual state** live from Cloudflare — the Access apps, DNS records,
   and tunnel ingress rules **that this tool owns** (see *Ownership markers*).
2. **Computes the diff** against desired: create what's desired-but-absent,
   remove what's present-but-not-desired, fix what's drifted (e.g. a host
   that is `public` but should be `private`).
3. **Applies** the diff: per-host operations on Access apps and DNS records
   in the correct order (see *Cloudflare API call ordering*), and **one
   final `PUT` to the tunnel-configurations endpoint** that replaces the
   entire ingress list with the converged set.

Consequences that fall out of this model, each replacing something the imperative
draft engineered by hand:

- **Idempotent by construction.** A no-diff run is a no-op. Running twice changes
  nothing the second time. (Required.)
- **No persisted state.** Desired comes from the input; actual comes from
  querying Cloudflare. The binary never needs to remember what it created — which
  is the explicitly-rejected approach. Teardown of a host is simply *its absence
  from the desired set*: the next reconcile sees present-but-not-desired and
  removes it. There is no separate "teardown" operation and no
  gather-at-delete-time-from-a-vanished-source problem.
- **Self-healing / no orphans.** Drift from any cause (a missed event, a failed
  prior run, manual dashboard fiddling) is corrected on the next reconcile,
  because actual is always re-derived from Cloudflare. Dangling resources are
  removed because they are present-but-not-desired.
- **State transitions are not special.** `private → public` is just "desired
  changed; reconcile" — the binary removes the now-undesired Access app and
  leaves the route. No transition matrix, no normalize-through-none dance.

### Reconcile invocation points

The reconcile-and-self-heal claim is only true if something *runs* the
binary when the desired set might have changed. The Dokku plugin wires
four trigger paths plus two user-facing commands, **all** of which take
the same in-process path: the binary's main loop calls
`marshal/dokku.Gather(...)` (or another platform marshaller's `Gather`)
to collect the complete desired set from every app, then `sync.Sync(...)`
to reconcile. There is no per-event delta and
no "do just this one thing" operation — everything is full
reconciliation.

The invocation points:

- **`post-create`** — a new app appeared. Reconciles. For the default `none`
  state this is a cheap no-op; if config raced in before the trigger fired,
  the reconcile catches up.
- **`post-domains-update`** — an app's `dokku domains` list changed. Reconciles
  so the DNS record and Access app move to the new hostname (and any
  vacated hostname's resources are pruned as present-but-not-desired).
- **`post-delete`** — an app was deleted. Reconciles; because the deleted
  app is no longer enumerated, *all* of its hostnames are absent from the
  desired set and pruned. No special teardown path; no remembered state.
- **after `cf-auto-tunnel:set` succeeds** — the user changed the exposure
  state of an app. The `set` command runs the reconcile inline before
  returning, so `set` actually exposes (or unexposes) the app rather than
  just updating config.
- **`cf-auto-tunnel:reconcile`** — a manual command for the operator; runs
  the same full reconcile on demand. Useful after out-of-band Cloudflare
  dashboard fiddling, or to bounce-converge after fixing a credential.

Deliberately **not** wired: `post-deploy`. Deploys don't change desired
state (no app config changes, no domain changes), so a post-deploy
reconcile would be pure cost. If a deploy was preceded by a domain or
config change, the corresponding trigger already fired.

### Ownership markers (safety-critical)

The reconciler **deletes** present-but-not-desired resources, so it MUST
distinguish resources it owns from everything else in the account, or a reconcile
could delete foreign Access apps or DNS records. Every resource the binary
creates carries an unambiguous ownership marker, and the "actual state" query
filters to **only** marked resources. The delete-set is computed **only** over
owned resources — this is the single most important correctness property in the
tool.

Per-resource markers (verified against the Cloudflare API, May 2026; re-verify at
build time):

- **DNS records — `comment` field.** Available on **all plans** (Free included;
  100-char limit on Free, 500 on paid), and the List API filters by comment
  server-side (`comment.startswith`, `comment.exact`, `comment.present`). The
  marker is the comment prefix `managed-by:cf-auto-tunnel` (the **binary's**
  namespace, not specific to any one platform marshaller, so the same
  prefix carries forward if a future `marshal/dokploy/` or
  `marshal/compose/` package is added). The actual-state query lists DNS
  records filtered by that prefix. **Consequence:** the DNS route must be
  created via the **DNS API directly** (so the comment is set atomically at
  creation), *not* via `cloudflared tunnel route dns` (the CLI does not set a
  comment). This is a change from the earlier draft, which used the CLI.
  Record tags exist too but are **paid-plan-only**, so `comment` is the
  plan-universal choice; tags are an optional paid enhancement.
- **Access applications — `name` convention.** Every Access app has a `name`;
  the reserved prefix `[cf-auto-tunnel] <hostname>` is the universal,
  all-plans marker, filtered client-side after listing. Access apps also
  support `tags`, but tags must be pre-registered as reusable components
  before assignment and are oriented at App-Launcher filtering, so the
  name-convention is the safe baseline; tags are an optional enhancement.
- **Tunnel ingress rules** are managed via the Cloudflare
  **tunnel-configurations API** (`PUT
  /accounts/{account_id}/cfd_tunnel/{tunnel_id}/configurations`), not via
  a local config file. The PUT **replaces the entire ingress list** in one
  call — which is a natural fit because the reconciler already computes
  the complete desired list each run. Ownership is implicit: the binary
  owns the tunnel's ingress wholesale; everything in the tunnel
  configuration belongs to it. (This implies one tunnel per binary
  installation; sharing a tunnel with another tool that also writes
  ingress would conflict and is not supported.) Hand-edits to the
  ingress configuration via the dashboard or other tools are clobbered on
  the next reconcile — by design, and the README must warn about it.

### The three states

- **`none`** — not in tunnel ingress, no DNS route, no Access app. LAN-only. The
  default and safe baseline. In the reconciler, `none` means *absent from the
  desired set* (or present with state `none`, which reconciles to removal).
- **`private`** — exposed via the tunnel with a Cloudflare Access application in
  front, gated by a reusable policy (default: the `household` policy). Internet
  access requires passing Access.
- **`public`** — exposed via the tunnel with **no** Access gate. Open to the
  internet. A deliberately-chosen, valid state (e.g. a public website); the
  command surface makes choosing it explicit.

### Cloudflare API call ordering (the fiddly part)

Ordering is safety-critical. Per Cloudflare's guidance, a private host's
**Access application must exist before** its host becomes routable via the
tunnel, and its host must be **un-routable before** its Access application
is deleted — otherwise there is a window where the host is reachable
ungated. The tunnel-configurations API replaces the entire ingress list in
one `PUT`, so the reconcile is organized into **three phases** around that
single `PUT`:

**Phase 1 — pre-ingress (gates open, doors close).**
For every host in the diff, *before* updating tunnel ingress:
- **New `private` host** → ensure Access app (with policy attached).
- **Host being removed (or transitioning to absent)** → ensure DNS record
  is deleted.
- **Host transitioning `public` → `private`** → ensure Access app created
  (the gate goes up before the route exists in the ingress for the new
  state).

**Phase 2 — single `PUT` of the tunnel-configurations endpoint.**
The body is the complete desired ingress list — every hostname that
should be routable after this reconcile, plus the mandatory catch-all
`http_status:404` as the last entry. Each entry includes its
`LocalService` target (`http://localhost:80` for Dokku-nginx). This is
**one** API call regardless of how many hosts changed.

**Phase 3 — post-ingress (doors open, gates close).**
For every host in the diff, *after* the ingress PUT:
- **New host** (private or public) → ensure DNS record exists (pointing
  the hostname at the tunnel CNAME, with the
  `managed-by:cf-auto-tunnel` comment set atomically).
- **Host being removed** → delete its Access app (now that nothing points
  at it).
- **Host transitioning `private` → `public`** → delete the stale Access app.

**Why this is safe.** Every invariant holds across phase boundaries:
- New private host: Access app exists (phase 1) → ingress added (phase 2)
  → DNS created (phase 3). At no point is the host internet-routable
  without its gate.
- Removed host: DNS gone (phase 1) → ingress removed (phase 2) → Access
  app deleted (phase 3). Internet-traffic is shut off before the gate
  goes away.
- Public host added: phase 1 no-op → ingress added (phase 2) → DNS
  created (phase 3). No gate needed.
- A reconcile that aborts mid-phase leaves things in a safe intermediate
  state: phase 1 partial → some Access apps created (harmless,
  deny-by-default) and some DNS records deleted (host not yet routable
  for new entries); phase 2 partial → can't be partial, the PUT is
  atomic on Cloudflare's side; phase 3 partial → some new DNS missing
  (host not yet reachable) and some old Access apps lingering (harmless).

Within each phase the per-host operations are independent and can run
concurrently *in principle*; v1 runs them sequentially for simpler
reporting. Each operation is **"ensure"**, not "create" — idempotent and
resumable: if a prior run created the Access app but died before the
PUT, the next reconcile sees "app present, ingress missing host" and
completes it. Deny-by-default Access means the gate denies all until
the policy admits, which is *why* gate-before-door is safe.

All Cloudflare calls pin an explicit API version, to survive API changes.

### Failure handling: best-effort-and-report (not fail-fast)

When reconciling many hosts, a failure on one host **does not abort the run**.
The binary does **as much as it safely can**, then reports. It:

- continues to the next host after a per-host failure;
- collects per-host outcomes (converged / failed-with-reason);
- exits non-zero if any host failed, with a clear per-host report naming what
  failed and any resources left in an indeterminate state;
- relies on the next reconcile to retry the failed hosts (safe because every
  action is idempotent "ensure").

This replaces the earlier draft's undo-stack rollback. Reconciliation does not
roll back — a partially-applied host is simply not-yet-converged, and the next
run finishes it. The *ordering* guarantee still holds within each host's apply
(gate-before-door), so a partial private apply that got as far as the Access app
but not the route leaves the host **unreachable** (route absent) — fail-closed,
never an open window. The fail-closed property is the safety guarantee;
best-effort-and-report is the liveness behavior.

### Concurrency: advisory lock via `flock(2)` (required)

Two reconciles running at once could race on the same Cloudflare
resources — most importantly, the tunnel-configurations `PUT` (where one
race can clobber the other's ingress list, briefly producing an
inconsistent routable set). The binary therefore takes a **kernel
advisory lock** on a lockfile at startup using `flock(2)` (via Go's
`golang.org/x/sys/unix.Flock` or a small CGO-free wrapper); the running PID
is written **into** the lockfile for `ps`/`lsof`-style diagnostics only —
the locking itself is the kernel's job, the PID is just a breadcrumb. A
second invocation that finds the lock held exits immediately with a clear
"already running (pid N)" message rather than proceeding. Because `flock` is
released by the kernel when the process dies (or its fd closes), there is
**no stale-lock-reclaim path to engineer** — a crashed prior run leaves no
lingering lock to clean up. This serializes reconciles globally — required,
not optional.

(`flock(2)` was chosen over a PID-file with `O_CREAT|O_EXCL` because the
contended-acquire case is race-free at the syscall level, and crash recovery
needs no logic at all. The PID-file alternative would require a
verify-then-unlink-then-re-create dance with its own race window.)

### Verified Cloudflare API facts (researched May 2026 — re-verify at build time)

The API moves; the `write failing tests` step must re-confirm each against live
docs and pin fixtures to current shapes before implementing.

- **Base/version.** REST API v4: `https://api.cloudflare.com/client/v4`. Bearer
  auth throughout.
- **Account-scoped vs zone-scoped.** Access apps, reusable policies, and
  tunnel configurations: `/accounts/{account_id}/...`. DNS records:
  `/zones/{zone_id}/dns_records`. The binary needs **Account ID** (or
  introspects it from the token via `GET /accounts` when the marshaller
  doesn't supply it; errors if the token has access to >1 account) and a
  **Zone ID per hostname** (or introspects per-hostname by matching the
  host's suffix against the zones the token can list — different
  hostnames may live on different zones).
- **Access Application create:** `POST /accounts/{account_id}/access/apps`,
  `type: "self_hosted"`.
- **`destinations`, not `self_hosted_domains`.** `self_hosted_domains` is
  **deprecated** (ended 2025-11-21). Current shape:
  `"destinations": [{ "type": "public", "uri": "app1.example.com" }]`.
  (`type: "private"` on 443 with TLS inspection also exists; our model fronts via
  the public hostname through the tunnel, so `public` is correct. Re-confirm.)
- **Reusable policies** are first-class under
  `/accounts/{account_id}/access/policies` (create/list/get/delete), referenced
  from an app by **UUID**. The per-app `/access/apps/{app_id}/policies` endpoint
  creates *legacy, app-scoped* policies — **not** what we want. Confirm the
  reference shape on the app (UUID-string array vs `{id, precedence}` objects) at
  build time — the most likely thing to have drifted.
- **List policies** (name→UUID): `GET /accounts/{account_id}/access/policies`,
  returns `id` + `name`. Fixtures contain only those two fields.
- **List Access apps** (actual-state query): returns apps with `name` and
  `destinations`; filter client-side by the `[cf-auto-tunnel]` name prefix to
  get owned apps. **Both List endpoints (DNS and Access apps) paginate** —
  the client must iterate pages until exhausted; a one-page-only client
  silently truncates the owned set and the next reconcile would re-create or
  mis-delete resources beyond page 1.
- **DNS create with comment** (actual-state query + ownership):
  `POST /zones/{zone_id}/dns_records` accepts a `comment`; `GET .../dns_records`
  filters by `comment.startswith`. This is why DNS routes go through the API, not
  the `cloudflared` CLI — to set and filter on the ownership comment.
- **Foreign DNS record collision.** If a desired hostname already has a DNS
  record **not** owned by this tool (no matching comment), the reconciler **fails
  that host loudly and never overwrites** the foreign record — surfaced in the
  per-host report.
- **Deny-by-default.** Access apps deny until an Allow policy matches.
- **Tunnel configuration via API** (new in this revision):
  `PUT /accounts/{account_id}/cfd_tunnel/{tunnel_id}/configurations` replaces
  the entire ingress list. Body shape:
  `{ "config": { "ingress": [ {hostname, service}, ..., {service:
  "http_status:404"} ] } }`. The mandatory catch-all is the final entry.
  The corresponding `GET .../configurations` returns the current
  configuration — useful for the actual-state read of "what's in the
  tunnel today." Requires the tunnel to be **remotely-managed**
  (default for tunnels created via the dashboard since ~2022; locally-
  managed tunnels can be migrated). Locally-managed configurations are
  flagged for deprecation in Cloudflare's docs; this path is also
  future-proofing.
- **Token scopes (final).** `Access: Apps and Policies — Edit`, `DNS —
  Edit`, `Zone — Read`, **`Cloudflare Tunnel — Edit`** (new in this
  revision, required for the tunnel-configurations API). Nothing else.

### Policy resolution

The `:set` command and per-app `CF_AUTO_TUNNEL_POLICY` config accept a
friendly policy **name** (or a UUID, used as-is); resolution to UUID is
via `GET /accounts/{account_id}/access/policies` (returns `id` +
`name`). Names are **not guaranteed unique** — resolution **fails
loudly** on more than one match, never silently picks the first. The
default policy is stored as a **UUID** in plugin config (resolved once
at setup) to avoid a list call on the common path; friendly-name
overrides on a per-app `CF_AUTO_TUNNEL_POLICY` resolve on demand. If
the stored default UUID was deleted in Cloudflare, the Access-app
create referencing it fails and sync surfaces that clearly rather than
creating an ungated app.

### App config (per-app, single-source)

Per-app exposure state lives in standard Dokku app config and is read by
the Dokku marshaller via `dokku config:get <app>`. Three keys, **always
read from `dokku config` only** — there is no file-source alternative for
per-app values:

- **`CF_AUTO_TUNNEL_STATE`** — `none|private|public` (default `none` if
  unset). Renamed from the second revision's `CF_AUTO_TUNNEL` for clarity.
- **`CF_AUTO_TUNNEL_POLICY`** — optional policy *name* or UUID; unset
  means "use the default policy from plugin config"; required (after
  default fallback) when state is `private`; rejected by the marshaller
  if set while state is `public`.
- **`CF_AUTO_TUNNEL_HOST`** — optional, **comma-separated list of
  hostnames** to expose. Unset means "the first entry of `dokku
  domains:report <app> --domains-app`," which is the conventional
  default-host on Dokku. When set, every listed hostname becomes its own
  `payload.Entry` (sharing the app's state and policy) — so a single
  app can expose multiple subdomains, each as its own Access app + DNS
  record + tunnel ingress entry.

Writes to these keys (via `cf-auto-tunnel:set`) use **`dokku config:set
--no-restart <app> KEY=VALUE`** so toggling exposure state does not
trigger an app rebuild.

The marshaller's output is a flat list of `payload.Entry` values
(`{Hostname, State, Policy, ZoneID, LocalService, Note}`); multi-host
apps simply expand into multiple entries at gather time, and the `sync`
layer never sees the concept of "an app." The binary persists
**nothing**; actual state is Cloudflare. `cf-auto-tunnel:report` is the
marshaller reading platform config for one app (or all apps); no
Cloudflare calls.

### Plugin config (global, dual-source)

Plugin-global config — credentials, tunnel ID, defaults, lock path —
lives in one of **two** sources, **never both** (set in both → error;
required and neither set → error; exactly one set → use it; the
error-on-both rule prevents silent precedence):

- **Source A: a `KEY=value` config file** at
  `/var/lib/dokku/data/cf-auto-tunnel/config`, root-owned, mode 0600.
  Designed for Ansible/Chef-templated installs and for keeping secrets
  out of any process environment.
- **Source B: Dokku's plugin-properties store**, set via `dokku
  cf-auto-tunnel:config:set <key> <value>` (which writes a small file
  per key under `/var/lib/dokku/config/cf-auto-tunnel/<key>`). Keyed
  under the plugin's namespace, not leaked into running apps'
  environments. The plugin's own `:config` subcommand is the
  interactive UX surface.

Keys:

- `TUNNEL_ID` — the pre-provisioned Cloudflare Tunnel UUID. Required.
- `ACCOUNT_ID` — Cloudflare account. Optional; if unset, sync
  introspects via `GET /accounts` (errors if the token can see >1).
- `DEFAULT_POLICY_UUID` — the reusable Access policy attached when an
  app sets `private` without overriding `CF_AUTO_TUNNEL_POLICY`. Stored
  as a UUID (resolved once at setup) to avoid a list call on the common
  path. Required if **any** app is `private` without a per-app policy.
- `API_TOKEN` — a **narrowly-scoped** Cloudflare API token:
  `Access: Apps and Policies:Edit`, `DNS:Edit`, `Zone:Read`,
  `Cloudflare Tunnel:Edit`, and **nothing else**. The narrow scope is a
  deliberate, advertised differentiator. Required.
- `LOCK_PATH` — path to the `flock(2)` lockfile. Optional; defaults to
  `/var/run/cf-auto-tunnel.lock`.

The file source check is permissions-aware: the binary **refuses to
start if the config file's mode is not exactly `0600`** (no read or
write bits for group or world). Crisp check, severe failure mode if
leaked. Credentials never appear in logs, error messages, panics, or
the per-host report — verified per-path on every output emitter.

### Distribution

GitHub canonical (issues, PRs, stars, discovery) at
`github.com/<org>/dokku-cf-auto-tunnel`. Forgejo holds a **pull-mirror**.
CI runs in **both**: GitHub Actions (external PRs get CI without the private
runner) and Forgejo Actions on the self-hosted runner. MIT license.

**Two names, two roles:**

- **`dokku-cf-auto-tunnel`** — the **repository** on GitHub
  (`github.com/<org>/dokku-cf-auto-tunnel`). The **Dokku plugin directory** is
  **`cf-auto-tunnel`**, installed to
  `/var/lib/dokku/plugins/available/cf-auto-tunnel/` (containing
  `plugin.toml`, the `commands` file, `subcommands/*` and `triggers/*`
  exec wrappers, and the binary in `bin/`). The user-facing command
  surface is `dokku cf-auto-tunnel:set <app> private`, etc.
- **`cf-auto-tunnel`** — the **binary** name. One binary, with internal
  `marshal/<platform>` packages for platform-specific gathering and a
  platform-neutral `sync` package for Cloudflare reconciliation. Its
  name doubles as the ownership namespace in Cloudflare
  (`[cf-auto-tunnel]` Access-app prefix; `managed-by:cf-auto-tunnel` DNS
  comment) — so adding a future `marshal/dokploy/` or `marshal/compose/`
  package reuses the same prefix without conflict and the binary
  remains the sole owner of resources it created.

The Go binary **cross-compiles** (`GOOS`/`GOARCH`) to arm64 (Pi/`ouroboros`)
and amd64; releases ship both via GitHub Releases. The Dokku plugin
installer pulls the right architecture's binary into
`/var/lib/dokku/plugins/available/cf-auto-tunnel/bin/cf-auto-tunnel`.

### Concrete testing requirements (derived from testing-principles.md)

Everything that's testable is in Go. There is **no Bash logic anywhere**;
the plugin hook files are 2-line `exec` wrappers, not a test surface
beyond a single `shellcheck`-clean smoke check.

- **Unit runner:** Go's `testing`, table-driven. Tests live beside the
  code as `*_test.go`. Mocks via small interfaces (no third-party
  mocking library).
- **`marshal` tests** use a `Runner` interface to stand in for `os/exec`
  — production wraps `os/exec.Command`; tests inject a fake that returns
  canned stdout / exit codes for given `dokku` argv. Assertions are on
  the constructed `payload.DesiredSet` struct. No real `dokku` ever
  runs in unit tests.
- **`sync` tests** use a Cloudflare-client interface — production
  implementation in `internal/cloudflare/`, tests inject a mock that
  records call sequence and returns canned responses/errors. Pure logic
  layer: no live API, no filesystem, no env reads.
- **Ordering tests** are explicit assertions on mock call order: the
  three-phase reconcile (Phase 1 pre-PUT → Phase 2 single PUT → Phase 3
  post-PUT) is verified with tests that fail if any operation appears
  in the wrong phase or before its required predecessor. E.g.,
  `Test_sync_where_a_new_private_host_is_added_expect_access_app_create_before_ingress_PUT_before_dns_record_create`.
- **Ownership-scoping tests** (the safety property): `sync where an
  unowned DNS record matches a desired host expects loud per-host
  failure and no overwrite`; `sync where an unowned access app name is
  prefix-like-but-not-equal expects it left untouched`; `sync where
  owned resources span multiple list-API pages expects all retrieved`.
- **Idempotency tests:** `sync where actual already matches desired
  expects no API writes`; `sync run twice expects the second is a no-op`.
- **Best-effort tests:** `sync where host 2 of 3 fails phase 1 expects
  it omitted from the phase 2 PUT, hosts 1 and 3 converged, and a
  non-zero overall outcome naming host 2`.
- **Lock tests:** `lock where no lock exists expects acquired and pid
  written`; `lock where lock is held expects busy exit naming holding
  pid`; `lock where two acquires race expects exactly one succeeds`.
- **Marshal contract tests** assert that `payload.Entry` round-trips
  through the validator and that invalid combinations (private without
  a resolved policy; public with a policy; non-DNS hostname; duplicate
  hostname across apps) error at gather time, not at sync time. No JSON
  serialization in the contract — the boundary is in-process Go values.
- **Test naming:** `Test_<unit>_where_<conditions>_expect_<result>` (Go
  identifier form; story ordering — base, then edge, then error). One
  logical assertion per test.
- **Setup discipline:** table-driven cases keep setup visible in the
  test row; no hidden global fixtures beyond trivial harness
  scaffolding (loading interfaces, building default `payload.DesiredSet`
  fixtures).
- **Plugin hook wrappers** are 2-line shell `exec` files; the test
  surface is a single `shellcheck`-clean check plus a smoke test that
  invokes each wrapper and asserts it `exec`s the binary with the
  expected subcommand argv. No `bats-mock`, no `bats-assert`, no
  scaffolding — the wrappers are too thin to merit it.
- **Coverage:** `go test -coverprofile=cover.out ./...` reported in CI;
  `go tool cover -func=cover.out` printed to the run log. No hard
  threshold (reviewers judge), but uncovered `internal/` lines must be
  visible.
- **Static analysis (merge gate):** `gofmt -l .` (fails on any
  unformatted output), `go vet ./...`, and `golangci-lint run` must
  pass to merge. `shellcheck` runs against the plugin hook wrappers
  (which should be trivial enough to pass cleanly without disables).

### Integration testing — feasibility

True integration tests need a live Cloudflare account with a tunnel + Access org
plus a running Dokku — **not feasible as automated public CI** (no shared test
org, real side effects, secrets). CI is **unit-only**; the irreducible surface
(real Cloudflare API response shapes, the `cloudflared`/nginx origin hop, the
real reconcile against a live account) is covered by a **manual integration-test
checklist** against a real test zone, documented not automated. Unit coverage
verifies diff/ordering/idempotency/ownership logic; it does not make deployment
safe on its own.

---

## Progress

Last completed commit: `be31976`

- [x] chore: scaffold repo, go module, license, readme skeleton
- [x] test: stand up Go test harness + mock Cloudflare client interface [tdd]
- [x] ci: add gofmt + go vet + golangci-lint + shellcheck gate
- [x] ci: add GitHub + Forgejo test workflows (with cross-compile build)
- [x] chore: add pre-commit hook running go test + linters
- [x] **— CLAUDE REVIEW checkpoint (infrastructure) —**
- [x] feat: payload types + validation (Entry, DesiredSet, State enum) [tdd]
- [x] feat: plugin config loader (dual-source: file + dokku properties store) [tdd]
- [x] feat: flock(2) advisory lock (acquire / busy-exit / crash-clean) [tdd]
- [x] feat: Cloudflare API client + mock (Access apps, policies, DNS, tunnel configurations) [tdd]
- [x] feat: resolve policy name to UUID [tdd]
- [x] feat: resolve zone-id from hostname suffix [tdd]
- [x] feat: ownership-scoped actual-state query (owned resources only) [tdd]
- [x] **— CLAUDE REVIEW checkpoint (primitives) —**
- [x] feat: sync three-phase reconcile (diff, phases, best-effort, report) [tdd]
- [x] feat: Dokku marshaller (gather DesiredSet from dokku config) [tdd]
- [x] feat: cf-auto-tunnel:report subcommand (read platform state) [tdd]
- [x] feat: cf-auto-tunnel:set subcommand (validate, --no-restart config write, reconcile) [tdd]
- [x] feat: cf-auto-tunnel:config subcommand (manage plugin-global config) [tdd]
- [x] feat: cf-auto-tunnel:reconcile subcommand (manual full-set reconcile) [tdd]
- [x] feat: lifecycle triggers + plugin hook wrappers (post-create, post-domains-update, post-delete) [tdd]
- [x] **— CLAUDE REVIEW checkpoint (feature complete) —**
- [x] docs: README, manual integration-test checklist, plugin-list note
- [x] **— CLAUDE REVIEW checkpoint (release docs) —**
- [ ] **— HUMAN REVIEW checkpoint (release readiness) —**

---

## Task list

### chore: scaffold repo, go module, license, readme skeleton

Initialise the repo:

- `go.mod` (module path `github.com/<org>/dokku-cf-auto-tunnel`).
- MIT `LICENSE`.
- `README.md` skeleton (name, one-line purpose, the narrow-token promise as
  a placeholder, the three-names note from *Distribution*).
- `.gitignore` (Go binaries, coverage profiles, editor cruft).
- Directory layout:
  - `cmd/cf-auto-tunnel/` — the binary entrypoint (`main.go`, thin).
  - `internal/payload/` — the marshal↔sync types (`Entry`, `DesiredSet`,
    `State`, validation).
  - `internal/marshal/dokku/` — the Dokku-specific config-gatherer
    (`Runner` interface, `Gather()` function).
  - `internal/sync/` — the platform-neutral Cloudflare reconciler
    (three-phase `Sync()` function, `Report` type).
  - `internal/cloudflare/` — the Cloudflare API client (interface plus
    real implementation; mock lives in `*_test.go`).
  - `internal/pluginconfig/` — the dual-source plugin-global config
    loader (file + Dokku properties store).
  - `internal/lock/` — the `flock(2)` advisory lock wrapper.
  - `plugin/cf-auto-tunnel/` — the Dokku plugin's installable
    directory. Contains `plugin.toml` (Dokku plugin metadata), and the
    full set of hook wrappers in their **final form** (2-line `exec`
    scripts; written here, not later, so `shellcheck` has real files
    from the first lint commit onward): `commands`,
    `subcommands/{set,report,reconcile,config}`,
    `triggers/{post-create,post-domains-update,post-delete}`. The
    binary lands at `bin/cf-auto-tunnel` at install time (the
    directory exists in the repo; the binary itself is built by CI).
    The hook wrappers *reference* the binary, but their text is fully
    valid Bash whether the binary exists at lint time or not — they
    pass `shellcheck` cleanly regardless.
- `.gitattributes` enforcing `* text eol=lf` (so the plugin hook scripts
  never get CRLF and break on Linux).

`CLAUDE.md` already matches the Go architecture (rewritten as part of
this plan revision) — no edit needed in this commit.

> **Note on hook wrappers:** the *lifecycle triggers + plugin hook
> wrappers* task at the end of the plan implements the binary-side
> `internal-trigger` subcommand and adds the smoke tests for the
> wrappers. The wrapper *files themselves* live here in scaffold
> because the lint gate needs them to exist from commit 1.

*Untestable chore.*

1. `review` the *Architecture* and *Distribution* narrative sections.
2. `implement the change` — files and directory skeleton.
3. `commit and then` proceed.

### test: stand up Go test harness + mock Cloudflare client interface `[tdd]`

Define the Cloudflare-client **interface** the reconciler depends on, plus a mock
implementation that records calls (and their order) and returns canned
responses/errors. Prove the harness runs with one trivial passing test and one
ordering-recording test. This is the unit-test infrastructure that must exist
before feature work.

1. `write failing tests`:
   - `Test_harness_where_a_trivial_truth_is_asserted_expect_pass`
   - `Test_mock_client_where_calls_are_made_expect_them_recorded_in_order`
   - `Test_mock_client_where_an_error_is_programmed_expect_it_returned`
2. `review` the *Concrete testing requirements* narrative section.
3. `implement the feature` — client interface, mock, harness. **As you implement,
   the moment you think of an untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases` — enumerate harness cases (call recording, ordering,
   programmed errors) and confirm each is tested.
5. `commit and then` proceed.

### ci: add gofmt + go vet + golangci-lint + shellcheck gate

Add a lint script (`bin/lint`) and config running `gofmt -l .` (fail on
unformatted), `go vet ./...`, and `golangci-lint run`, plus `shellcheck` on
the plugin hook wrappers (`plugin/cf-auto-tunnel/commands`,
`subcommands/*`, `triggers/*`). The wrappers should be trivial enough to
pass `shellcheck` cleanly without disables. *Untestable chore.*

1. `review` the *Concrete testing requirements* (static-analysis) narrative.
2. `implement the change` — configs + script; ensure current code passes.
3. `commit and then` proceed.

### ci: add GitHub + Forgejo test workflows (with cross-compile build)

Add `.github/workflows/test.yml` and `.forgejo/workflows/test.yml`, each running
the linters, `go test ./...`, and a **cross-compile build** for `arm64` + `amd64`
(proving the binary builds for both `ouroboros` and a typical server).
*Untestable chore.*

1. `review` the *Distribution* narrative section.
2. `implement the change`.
3. `commit and then` proceed.

### chore: add pre-commit hook running go test + linters

Add a pre-commit hook (and a README installer note) running the linters and
`go test ./...`, blocking the commit on failure. Completes the local quality
gate. *Untestable chore.*

1. `review` the *Concrete testing requirements* narrative section.
2. `implement the change`.
3. `commit and then STOP for review`.

> **— CLAUDE REVIEW checkpoint (infrastructure) —**
> The testing/quality infrastructure is in place; review before any feature work.
> Run `claude -p "/cr"` — the `/cr` skill self-discovers the current commit, the
> next review index, and the last reviewed commit from `/docs/reviews/`, so it
> needs no arguments. It runs until a review is checked in. WAIT for that review
> at `/docs/reviews/{MM}_{commit_hash}.md` before proceeding.

### feat: payload types + validation (Entry, DesiredSet, State enum) `[tdd]`

*(First task after a review checkpoint — begin with the review-handling
instructions below.)*

> **Handle the prior review first.** The review is at
> `/docs/reviews/{MM}_{commit_hash}.md` (last reviewed commit). Read it
> carefully. If you disagree with **anything**, write
> `/docs/reviews/{MM}_{commit_hash}_response.md` with your push-back. For
> everything you agree with, resolve it and commit with a conventional-commit
> message before starting this task.

Define the in-process Go types that travel from the marshal layer to the
sync layer: `payload.Entry`, `payload.DesiredSet`, `payload.State` enum
(`Private | Public` — `None` is filtered out at marshal time, never
reaches sync). Add a `Validate()` method on `DesiredSet` that enforces
the invariants (DNS-shaped hostname; State in enum; Private ⇒ Policy
non-empty; Public ⇒ Policy empty; no duplicate hostnames across the set).
**No JSON, no serialization** — this is an in-process contract.

1. `write failing tests`:
   - `Test_Entry_Validate_where_well_formed_private_expect_ok`
   - `Test_Entry_Validate_where_well_formed_public_expect_ok`
   - `Test_Entry_Validate_where_state_is_unknown_expect_named_error`
   - `Test_Entry_Validate_where_hostname_is_empty_expect_named_error`
   - `Test_Entry_Validate_where_hostname_is_not_dns_shaped_expect_named_error`
   - `Test_Entry_Validate_where_state_private_and_policy_empty_expect_named_error`
     *(marshal is supposed to fill in the default; reaching sync with
     this invariant broken is a marshal bug)*
   - `Test_Entry_Validate_where_state_public_and_policy_set_expect_named_error`
   - `Test_Entry_Validate_where_local_service_is_empty_expect_named_error`
   - `Test_DesiredSet_Validate_where_two_entries_share_a_hostname_expect_named_error_listing_both_sources`
     *(safety property: duplicate hosts mask intent; reject at the boundary)*
   - `Test_DesiredSet_Validate_where_empty_expect_ok`
   - `Test_State_String_where_each_value_expect_lowercase_word`
2. `review` the *Architecture* and *The three states* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: plugin config loader (dual-source: file + dokku properties store) `[tdd]`

Load plugin-global config from the **dual-source** rule defined in
*Plugin config (global, dual-source)*: each key may come from either the
`KEY=value` file at `/var/lib/dokku/data/cf-auto-tunnel/config` (mode
0600, root-owned) **or** the Dokku properties store (one small file per
key under `/var/lib/dokku/config/cf-auto-tunnel/<key>`). Set in both →
error naming the key and both sources. Required and neither set → error.
Exactly one set → use it. The token is never echoed.

The Dokku properties side has both a read path (consumed here) and a
write path (consumed by the `cf-auto-tunnel:config` subcommand task);
the write path is built in that task, this task only reads.

1. `write failing tests`:
   - `Test_load_plugin_config_where_all_in_file_expect_all_values`
   - `Test_load_plugin_config_where_all_in_dokku_store_expect_all_values`
   - `Test_load_plugin_config_where_mix_of_sources_per_key_expect_all_values`
     *(per-key dual-source rule applies independently; mixing is fine)*
   - `Test_load_plugin_config_where_a_key_set_in_both_sources_expect_named_error_listing_both`
     *(the error-on-both rule — the central safety property)*
   - `Test_load_plugin_config_where_required_key_in_neither_source_expect_named_error`
   - `Test_load_plugin_config_where_optional_key_in_neither_expect_default_or_empty`
   - `Test_load_plugin_config_where_token_set_expect_token_absent_from_any_output`
   - `Test_load_plugin_config_where_file_mode_is_0600_expect_ok`
   - `Test_load_plugin_config_where_file_is_world_readable_expect_refusal_with_clear_error`
   - `Test_load_plugin_config_where_file_is_group_readable_expect_refusal_with_clear_error`
   - `Test_load_plugin_config_where_file_has_extra_write_bits_expect_refusal_with_clear_error`
     *(security: file holds the token; anything stricter-than-0600 is
     refuse-to-start; one test per loose-bit class)*
   - `Test_load_plugin_config_where_file_is_missing_but_store_has_everything_expect_ok`
     *(file-absent is fine if the store covers everything; only error if both missing required key)*
   - `Test_load_plugin_config_where_lock_path_unset_expect_default_var_run_cf_auto_tunnel_lock`
   - `Test_load_plugin_config_where_file_is_malformed_expect_clear_parse_error`
2. `review` the *Plugin config (global, dual-source)* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: flock(2) advisory lock (acquire / busy-exit / crash-clean) `[tdd]`

Acquire a kernel advisory lock on the lockfile via `flock(2)` at startup
(non-blocking — `LOCK_EX | LOCK_NB`); write the running PID into the file
for diagnostics; release implicitly when the process exits or the file
descriptor closes. A second invocation that finds the lock held → exit
immediately with `"already running (pid N)"`. No stale-lock-reclaim path:
the kernel releases on process death. Serializes all reconciles globally.

1. `write failing tests`:
   - `Test_lock_where_no_lock_exists_expect_acquired_and_pid_written`
   - `Test_lock_where_lock_is_held_by_a_live_process_expect_busy_exit_naming_the_holding_pid`
   - `Test_lock_where_held_then_released_expect_a_later_acquire_succeeds`
   - `Test_lock_where_two_acquires_race_expect_exactly_one_succeeds_and_the_other_reports_busy`
     *(the contended-acquire case — spawn two goroutines / subprocesses,
     assert exactly one gets through; this is the case `flock` exists to
     handle race-free)*
   - `Test_lock_where_lockfile_directory_is_missing_expect_clear_error`
   - `Test_lock_where_lockfile_is_unwritable_expect_clear_error`
2. `review` the *Concurrency: advisory lock via `flock(2)`* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: Cloudflare API client + mock (Access apps, policies, DNS, tunnel configurations) `[tdd]`

Implement the real client behind the interface for **every** Cloudflare
API surface sync uses: create/delete Access app (`destinations` array,
reusable policy by UUID), list Access apps (with pagination); list
reusable policies; create DNS record (with ownership `comment`) / delete
/ list-filtered-by-`comment.startswith` (with pagination); **GET and PUT
tunnel configurations** (the new, replaces-the-whole-ingress endpoint);
list accounts; list zones. Pin the API version; surface API errors
(including `success:false` envelopes and HTTP 429 rate-limits); keep the
token out of every output path.

> **Build-time re-verification (per *Verified Cloudflare API facts*):**
> before writing fixtures, re-confirm against current docs: the
> `destinations` shape, the reusable-policy reference shape on the app,
> the account-scoped endpoints, the DNS `comment` create+filter behavior,
> and the `cfd_tunnel/{id}/configurations` GET/PUT body shape (especially
> the `config.ingress` array). Pin fixtures to today's API.

1. `write failing tests`:
   - `Test_create_access_app_where_success_expect_new_app_id`
   - `Test_create_access_app_where_called_expect_destinations_public_hostname`
   - `Test_create_access_app_where_policy_given_expect_attached_by_uuid`
   - `Test_create_access_app_where_name_set_expect_cf_auto_tunnel_ownership_prefix`
   - `Test_create_access_app_where_api_errors_expect_clear_surfaced_error`
   - `Test_delete_access_app_where_id_known_expect_success_and_correct_endpoint`
   - `Test_delete_access_app_where_api_errors_expect_clear_surfaced_error`
   - `Test_list_access_apps_where_called_expect_iterated_through_all_pages`
     *(pagination — two-page fixture proves the loop)*
   - `Test_create_dns_record_where_called_expect_ownership_comment_set`
   - `Test_create_dns_record_where_called_expect_CNAME_record_type_pointing_at_tunnel_uuid_cfargotunnel_com`
     *(shape check: the record must be a CNAME with `content =
     <TunnelID>.cfargotunnel.com` — the routing-to-tunnel mechanism;
     fixtures pinned at build time per the re-verification checklist)*
   - `Test_list_dns_where_called_expect_filtered_by_comment_startswith`
   - `Test_list_dns_where_results_span_pages_expect_all_pages_returned`
   - `Test_delete_dns_record_where_id_known_expect_success_and_correct_endpoint`
   - `Test_list_policies_where_called_expect_id_and_name_pairs_returned`
   - `Test_get_tunnel_configuration_where_called_expect_current_ingress_returned`
     *(the read side of the new endpoint — sync needs this to compute
     drift in the ingress list)*
   - `Test_put_tunnel_configuration_where_called_expect_full_ingress_list_sent`
     *(PUT replaces the entire list; verify body shape)*
   - `Test_put_tunnel_configuration_where_called_expect_catchall_404_is_the_last_entry`
     *(non-negotiable; cloudflared rejects configs without it)*
   - `Test_put_tunnel_configuration_where_ingress_is_empty_expect_only_the_catchall_in_body`
     *(boundary case: no exposed hosts; still needs the catch-all)*
   - `Test_list_accounts_where_called_expect_account_ids_returned`
     *(used for AccountID introspection when the marshaller doesn't supply one)*
   - `Test_list_zones_where_called_expect_zone_names_and_ids_returned`
     *(used for ZoneID-from-hostname resolution)*
   - `Test_api_where_response_envelope_success_is_false_expect_errors_surfaced_not_swallowed`
     *(the `success:false / errors:[…]` envelope is the failure shape best-effort-and-report depends on; suite must verify it bubbles up)*
   - `Test_api_where_http_status_is_429_expect_clear_rate_limit_error_surfaced`
   - `Test_api_where_any_call_runs_expect_account_or_zone_scoped_v4_path`
   - `Test_api_where_any_call_runs_expect_pinned_api_version`
   - `Test_api_where_a_call_runs_expect_token_absent_from_stdout_and_stderr`
   - `Test_api_where_a_call_panics_or_errors_expect_token_absent_from_the_error_text`
2. `review` the *Verified Cloudflare API facts*, *Ownership markers*, and
   *Plugin config (global, dual-source)* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: resolve policy name to UUID `[tdd]`

Resolve a friendly policy name to its UUID via list-policies; fail loudly on
ambiguity; pass UUIDs through untouched; surface a deleted-default clearly.

1. `write failing tests`:
   - `Test_resolve_policy_where_one_match_expect_its_uuid`
   - `Test_resolve_policy_where_input_is_a_uuid_expect_unchanged`
   - `Test_resolve_policy_where_no_match_expect_not_found_error`
   - `Test_resolve_policy_where_multiple_matches_expect_loud_ambiguity_error`
   - `Test_resolve_policy_where_api_fails_expect_clear_error`
2. `review` the *Policy resolution* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: resolve zone-id from hostname suffix `[tdd]`

When an `Entry` arrives with `ZoneID == ""`, sync must figure out which
zone the hostname belongs to so DNS calls go to the right place. List
the zones the token can see (cached for the run), and for each
unresolved Entry pick the zone whose name is the **longest matching
suffix** of the hostname. Per-Entry resolution (not global) because
different hosts may live on different zones — `app.example.com` and
`api.example.org` can coexist in one DesiredSet.

1. `write failing tests`:
   - `Test_resolve_zone_where_exact_zone_match_expect_its_id`
   - `Test_resolve_zone_where_subdomain_of_zone_expect_zone_id`
     *(e.g. `foo.example.com` resolves to the `example.com` zone)*
   - `Test_resolve_zone_where_multiple_zones_match_expect_longest_suffix_chosen`
     *(if the token sees both `example.com` and `staging.example.com`,
     `foo.staging.example.com` resolves to the more-specific one)*
   - `Test_resolve_zone_where_no_zone_matches_hostname_expect_clear_per_host_error`
     *(safety: fail this host, don't pick wrong zone)*
   - `Test_resolve_zone_where_entry_already_has_zone_id_expect_passed_through_unchanged`
   - `Test_resolve_zone_where_zones_list_fails_expect_clear_framework_error`
     *(this is a framework-level failure; whole reconcile bails)*
   - `Test_resolve_zone_where_called_twice_in_one_run_expect_zones_list_cached`
2. `review` the *Verified Cloudflare API facts* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: ownership-scoped actual-state query (owned resources only) `[tdd]`

Build the "actual state" view by querying Cloudflare for **only owned**
resources, across three axes: DNS records filtered server-side by
`comment.startswith=managed-by:cf-auto-tunnel`; Access apps filtered
client-side by `[cf-auto-tunnel]` name prefix; **the tunnel's current
ingress configuration** via `GET /accounts/{id}/cfd_tunnel/{id}/configurations`
(the whole tunnel is owned, so no filtering — every ingress entry there
is ours). This is the input to the diff and the guard on the delete-set
— the single most important safety property.

1. `write failing tests`:
   - `Test_actual_where_owned_and_unowned_dns_exist_expect_only_owned_returned`
   - `Test_actual_where_owned_and_unowned_access_apps_exist_expect_only_owned_returned`
   - `Test_actual_where_nothing_owned_expect_empty_actual_set`
   - `Test_actual_where_tunnel_configuration_is_empty_expect_no_ingress_in_actual`
   - `Test_actual_where_tunnel_configuration_has_hosts_expect_all_returned_in_actual_ingress`
   - `Test_actual_where_api_list_fails_expect_clear_error`
   - `Test_actual_where_owned_dns_records_span_multiple_pages_expect_all_returned`
     *(pagination correctness — the most critical edge case; a one-page-only
     client would silently truncate the delete-set guard and corrupt
     reconcile)*
   - `Test_actual_where_owned_access_apps_span_multiple_pages_expect_all_returned`
   - `Test_actual_where_an_access_app_name_starts_with_a_lookalike_prefix_expect_it_treated_as_unowned`
     *(`[cf-auto-tunnel-foo]` and `[cf-auto-tunnel ]` must not match
     `[cf-auto-tunnel]`; this is a defense against prefix-confusion bugs)*
   - `Test_actual_where_a_dns_comment_startswith_filter_returns_unexpected_extras_expect_client_double_checks_prefix`
     *(server-side filter is the fast path; client-side belt-and-braces
     check on the returned comments guards against Cloudflare changing
     filter semantics)*
2. `review` the *Ownership markers* and *The reconciliation model* narrative
   sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then STOP for review`.

*(The "tunnel ingress read/write" task from the previous revision is
gone — ingress management is now an API call (`PUT
cfd_tunnel/{id}/configurations`) covered by the Cloudflare API client
task above. No local file to read or write.)*

> **— CLAUDE REVIEW checkpoint (primitives) —**
> All building blocks (payload, plugin config, lock, API client, policy
> resolution, zone resolution, ownership-scoped actual state) are done
> but not yet composed into marshal/sync. Review the primitives —
> especially the ownership-scoping safety property — before composing.
> Run `claude -p "/cr"` (it self-discovers commit and review index; no
> arguments needed), then WAIT for `/docs/reviews/{MM}_{commit_hash}.md`.

### feat: sync three-phase reconcile (diff, phases, best-effort, report) `[tdd]`

*(First task after a review checkpoint — handle the review first.)*

> **Handle the prior review first.** Review at
> `/docs/reviews/{MM}_{commit_hash}.md`. Read carefully; disagreements →
> `/docs/reviews/{MM}_{commit_hash}_response.md`; agreements → resolve and commit
> before starting this task.

Implement `sync.Sync(ctx, desired, cf)` — the whole reconciliation. Read
owned actual state from Cloudflare (using the actual-state query
primitive); compute the diff; execute the **three-phase plan** from
*Cloudflare API call ordering*:

- **Phase 1 (pre-PUT, gates up and doors close):** for every host
  needing one, create the Access app; for every host being removed,
  delete the DNS record. Best-effort: collect per-host failures, don't
  abort the run.
- **Phase 2 (single PUT):** build the desired ingress list — every host
  that should be routable *as of after this reconcile* (i.e., new hosts
  whose phase-1 prerequisite succeeded; existing hosts that should
  remain; **not** removed hosts; **not** new hosts whose phase 1
  failed). Append the catch-all. PUT once.
- **Phase 3 (post-PUT, doors open and gates close):** for every new
  host (whose phase 1 succeeded *and* phase 2 included it), create the
  DNS record; for every removed host (whose phase 2 excluded it),
  delete the Access app; for every drift `private → public`, delete
  the now-stale Access app; for every drift `public → private` whose
  phase 1 created the gate, the gate already exists, nothing to do
  in phase 3.

The delete-set is computed **only** over owned resources — the central
safety property. Foreign (unowned) DNS on a desired hostname → fail
that host loudly, never overwrite. Build a `Report` with per-host
`HostOutcome`s. Exit non-zero if any host failed.

1. `write failing tests`:
   - **Per-phase ordering and inclusion:**
     - `Test_sync_where_a_new_private_host_is_added_expect_access_app_create_in_phase1_ingress_PUT_in_phase2_dns_create_in_phase3`
       *(the canonical happy path; ordering assertion via mock call sequence)*
     - `Test_sync_where_a_new_public_host_is_added_expect_no_phase1_access_create_ingress_in_phase2_dns_create_in_phase3`
     - `Test_sync_where_a_host_is_removed_expect_dns_delete_in_phase1_ingress_excludes_in_phase2_access_app_delete_in_phase3`
     - `Test_sync_where_host_drifts_public_to_private_expect_access_app_created_phase1_ingress_unchanged_phase2_no_phase3_for_this_host`
       *(the inverse-drift case; gate goes up, route already exists)*
     - `Test_sync_where_host_drifts_private_to_public_expect_no_phase1_for_this_host_ingress_unchanged_phase2_access_app_deleted_phase3`
   - **Phase 2 PUT body composition:**
     - `Test_sync_where_phase1_succeeds_for_all_new_hosts_expect_phase2_PUT_includes_all_new_and_existing_kept_hosts_with_catchall_last`
     - `Test_sync_where_phase1_fails_for_one_new_private_host_expect_phase2_PUT_omits_that_host_so_no_ungated_route_window`
       *(the central fail-closed property: phase 1 failure means the host
       does not become routable in phase 2; corollary: orphan Access apps
       from successful-phase-1-but-failed-phase-2-overall are harmless,
       deny-by-default)*
     - `Test_sync_where_no_hosts_are_desired_and_owned_resources_exist_expect_phase2_PUT_contains_only_catchall_and_phase3_deletes_all_access_apps`
   - **Best-effort + report:**
     - `Test_sync_where_host_2_of_3_fails_phase1_expect_hosts_1_and_3_converged_and_report_names_host_2`
     - `Test_sync_where_host_2_of_3_fails_phase3_expect_hosts_1_and_3_converged_phase2_PUT_already_done_and_report_names_host_2`
     - `Test_sync_where_phase2_PUT_fails_expect_framework_level_error_and_no_phase3_attempted`
       *(phase 2 failure aborts the run — it's the load-bearing atomicity
       boundary, can't safely continue)*
   - **Safety / ownership:**
     - `Test_sync_where_an_unowned_dns_record_exists_for_a_desired_host_expect_per_host_failure_and_no_overwrite`
     - `Test_sync_where_an_unowned_access_app_with_a_lookalike_name_exists_expect_it_left_untouched_and_a_new_owned_one_created`
     - `Test_sync_where_the_referenced_policy_uuid_was_deleted_in_cloudflare_expect_clear_per_host_failure_and_no_access_app_created`
   - **Idempotency / no-op:**
     - `Test_sync_where_actual_already_matches_desired_expect_no_API_writes_at_all`
       *(includes: no phase 2 PUT if the ingress list is identical)*
     - `Test_sync_run_twice_expect_second_run_is_a_noop`
   - **Resume / partial state:**
     - `Test_sync_where_previous_run_left_orphan_access_apps_for_desired_hosts_expect_phase1_skips_create_phase3_uses_existing`
       *(the idempotent-resume case)*
     - `Test_sync_where_previous_run_left_orphan_dns_records_for_desired_hosts_expect_no_duplicate_create_in_phase3`
   - **Policy drift on an existing private host** (self-healing
     headline property; without this test, implementers may treat
     Access apps as create-only and leave stale policy attachments):
     - `Test_sync_where_existing_private_host_has_policy_uuid_drift_expect_access_app_policy_attachment_updated_to_new_uuid_without_ungated_window`
       *(assert via mock call order that the attachment update happens
       before any DNS-record touch — the gate must remain valid at
       every instant)*
   - **Hostname change (one app's domain changed; add+remove in one
     reconcile):**
     - `Test_sync_where_one_desired_hostname_replaces_another_for_the_same_app_expect_old_resources_removed_and_new_created_in_one_reconcile`
       *(the post-domains-update payoff: the diff has one add and one
       remove; phase 2's PUT replaces ingress with the new list)*
   - **Preflight / framework-level failures:**
     - `Test_sync_where_account_id_unset_and_token_has_multiple_accounts_expect_clear_framework_error_before_any_write`
       *(multi-account introspection guard; sync refuses to pick
       silently)*
     - `Test_sync_where_account_id_unset_and_token_has_exactly_one_account_expect_that_account_used`
     - `Test_sync_where_account_id_unset_and_list_accounts_call_fails_expect_framework_error`
2. `review` the *Cloudflare API call ordering*, *The reconciliation model*,
   *Failure handling*, *Ownership markers*, and *The three states*
   narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: Dokku marshaller (gather DesiredSet from dokku config) `[tdd]`

Implement `marshal/dokku.Gather(ctx, runner) (payload.DesiredSet, error)` —
the Dokku-specific config gatherer, in Go. Walks every app via
`dokku apps:list`; for each app reads `CF_AUTO_TUNNEL_STATE`,
`CF_AUTO_TUNNEL_POLICY`, and `CF_AUTO_TUNNEL_HOST` via
`dokku config:get`; resolves hostnames (default = first entry of
`dokku domains:report <app> --domains-app`; override = the
comma-separated `CF_AUTO_TUNNEL_HOST` list); expands multi-host apps
into one `payload.Entry` per hostname; substitutes the default policy
from plugin config when a private app has no override; fills `Note`
with `"from app <name>"` for diagnostic output; validates each Entry
and the DesiredSet as a whole. Filters out apps with `none` state (or
missing state config). **No Cloudflare calls.**

External calls go through the `Runner` interface — production wraps
`os/exec`; tests inject a fake that returns canned stdout for known
`dokku` argv.

1. `write failing tests`:
   - `Test_Gather_where_three_apps_have_states_expect_all_three_in_the_DesiredSet`
   - `Test_Gather_where_an_app_has_no_state_config_expect_it_filtered_out_as_none`
   - `Test_Gather_where_an_app_is_private_expect_its_hostname_and_policy_in_the_entry`
   - `Test_Gather_where_an_app_is_private_with_no_policy_override_expect_default_policy_substituted`
   - `Test_Gather_where_an_app_is_private_with_no_policy_and_no_default_expect_named_error`
   - `Test_Gather_where_an_app_is_public_with_a_policy_set_expect_named_error`
   - `Test_Gather_where_dokku_domains_is_empty_and_no_host_override_expect_named_gather_error`
   - `Test_Gather_where_an_app_has_multiple_dokku_domains_and_no_host_override_expect_only_the_first_domain_emitted`
     *(the documented default rule)*
   - `Test_Gather_where_an_app_sets_host_override_to_a_single_hostname_expect_that_hostname_only`
   - `Test_Gather_where_an_app_sets_host_override_to_comma_separated_list_expect_one_entry_per_host_sharing_state_and_policy`
     *(the multi-host expansion — and the test should assert that all
     resulting entries carry the same Policy and `Note`)*
   - `Test_Gather_where_host_override_has_surrounding_whitespace_expect_hostnames_trimmed`
   - `Test_Gather_where_two_apps_claim_the_same_hostname_expect_named_error_listing_both_sources`
     *(per `Validate()` on `DesiredSet`)*
   - `Test_Gather_where_no_apps_exist_expect_empty_DesiredSet`
   - `Test_Gather_where_state_has_an_invalid_value_expect_named_error_naming_the_offending_app`
   - `Test_Gather_where_dokku_apps_list_fails_expect_framework_error`
   - `Test_Gather_where_LocalService_is_set_to_dokku_nginx_default_expect_http_localhost_80_on_each_entry`
2. `review` the *Architecture*, *App config (per-app, single-source)*,
   and *The three states* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: cf-auto-tunnel:report subcommand (read platform state) `[tdd]`

`dokku cf-auto-tunnel:report <app>` — print one app's exposure state and,
when exposed, its hostname(s) and policy. `dokku cf-auto-tunnel:report`
(no app) — list every app's state in a compact table. A pure read of
platform config via the Dokku marshaller. **No Cloudflare calls, no
lock acquisition.**

1. `write failing tests`:
   - `Test_report_where_app_is_none_expect_none_reported`
   - `Test_report_where_app_is_private_expect_private_and_attached_policy_reported`
   - `Test_report_where_app_is_public_expect_public_reported`
   - `Test_report_where_app_has_multiple_hosts_expect_all_hosts_listed`
   - `Test_report_where_app_does_not_exist_expect_clear_error`
   - `Test_report_where_no_app_argument_expect_table_listing_every_app`
   - `Test_report_where_no_apps_exist_expect_friendly_empty_message`
   - `Test_report_where_format_json_flag_set_expect_machine_readable_output`
2. `review` the *App config (per-app, single-source)* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: cf-auto-tunnel:set subcommand (validate, --no-restart config write, reconcile) `[tdd]`

The user-facing command surface for changing exposure state:
`dokku cf-auto-tunnel:set <app> none|private|public [--policy <name>]`.
Validates the arguments; writes `CF_AUTO_TUNNEL_STATE` (and optionally
`CF_AUTO_TUNNEL_POLICY`) into the app's Dokku config using
**`dokku config:set --no-restart <app> KEY=VALUE`** (so toggling
exposure does not trigger an app rebuild); then **runs the reconcile
inline** (gathering across all apps, taking the `flock(2)` lock,
calling `sync.Sync`) so the exposure change actually takes effect
before `set` returns. Exits non-zero if the reconcile fails, with the
per-host outcome surfaced.

1. `write failing tests`:
   - `Test_set_where_state_is_none_expect_config_set_to_none_with_no_restart_and_reconcile_invoked`
   - `Test_set_where_state_is_private_with_no_policy_flag_expect_config_set_no_policy_override_and_reconcile_invoked`
   - `Test_set_where_state_is_private_with_policy_flag_expect_policy_stored_in_CF_AUTO_TUNNEL_POLICY`
   - `Test_set_where_state_is_public_with_no_policy_flag_expect_CF_AUTO_TUNNEL_POLICY_unset_in_config`
   - `Test_set_where_state_is_public_with_a_policy_flag_expect_rejection_before_any_config_write`
     *(fail-fast at the CLI; do not silently accept and let the
     payload validator catch it later)*
   - `Test_set_where_state_is_an_unknown_value_expect_rejection_before_any_config_write`
   - `Test_set_where_app_does_not_exist_expect_clear_error_and_no_config_write`
   - `Test_set_where_config_writes_use_no_restart_flag_expect_no_app_rebuild_triggered`
     *(assertion on the constructed `dokku config:set` argv)*
   - `Test_set_where_called_expect_reconcile_runs_before_the_command_returns`
   - `Test_set_where_the_reconcile_fails_expect_command_exits_nonzero_and_failure_is_surfaced`
   - `Test_set_where_the_reconcile_succeeds_expect_command_exits_zero_with_brief_success_message`
2. `review` the *The three states*, *App config (per-app, single-source)*,
   and *Reconcile invocation points* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: cf-auto-tunnel:config subcommand (manage plugin-global config) `[tdd]`

The user-facing surface for plugin-global config:
- `dokku cf-auto-tunnel:config:set <key> <value>` — writes a key to the
  Dokku plugin-properties store at
  `/var/lib/dokku/config/cf-auto-tunnel/<key>` (one file per key,
  0600 root:root). Errors if the same key is already set in the
  config-file source (the dual-source error-on-both rule, surfaced at
  write time too, not just at read time).
- `dokku cf-auto-tunnel:config:get <key>` — reads with the dual-source
  rule and prints the resolved value (or "not set").
- `dokku cf-auto-tunnel:config:unset <key>` — removes from the
  properties store (no-op if absent there; does not touch the
  config-file source).
- `dokku cf-auto-tunnel:config` — list every known plugin-global key,
  its source (`file` or `store`), and value (redacting the token).

This is the **write side** of the dual-source plugin-config loader
built in the *plugin config loader* primitive task; that task built
the read side.

1. `write failing tests`:
   - `Test_config_set_where_key_is_unset_in_both_sources_expect_value_written_to_store`
   - `Test_config_set_where_key_already_in_file_source_expect_rejection_naming_the_conflicting_source`
     *(the error-on-both rule applies on write too)*
   - `Test_config_set_where_key_already_in_store_expect_overwrite_with_clear_confirmation`
   - `Test_config_set_where_key_is_unknown_expect_named_error_listing_known_keys`
     *(strict allow-list — typos are caught immediately)*
   - `Test_config_set_where_value_is_empty_expect_rejection`
   - `Test_config_get_where_set_in_store_expect_value_printed`
   - `Test_config_get_where_set_in_file_expect_value_printed_with_source_indication`
   - `Test_config_get_where_token_key_expect_value_redacted_in_output`
   - `Test_config_get_where_unset_expect_friendly_not_set_message`
   - `Test_config_unset_where_set_in_store_expect_removed`
   - `Test_config_unset_where_set_in_file_only_expect_friendly_message_naming_file_source`
     *(unset on the store side doesn't touch the file — that would be
     surprising; tell the user where the value actually lives)*
   - `Test_config_list_where_called_expect_every_key_listed_with_source_and_redacted_token`
   - `Test_config_list_where_file_mode_is_not_0600_expect_loud_refusal_naming_the_offending_mode`
     *(the same permissions check the loader does — fail loudly)*
2. `review` the *Plugin config (global, dual-source)* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: cf-auto-tunnel:reconcile subcommand (manual full-set reconcile) `[tdd]`

A standalone command for the operator: `dokku cf-auto-tunnel:reconcile`
runs the gather-and-sync code path on demand. Useful for re-converging
after out-of-band Cloudflare changes or after fixing a credential.
Identical in-process call path to the lifecycle triggers, without the
trigger context.

1. `write failing tests`:
   - `Test_reconcile_subcommand_where_called_expect_gather_then_sync_invoked_in_order`
   - `Test_reconcile_subcommand_where_sync_returns_zero_failures_expect_exit_zero_and_report_printed`
   - `Test_reconcile_subcommand_where_sync_returns_per_host_failures_expect_exit_nonzero_and_report_lists_failures`
   - `Test_reconcile_subcommand_where_lock_is_held_expect_busy_exit_message_with_holding_pid`
   - `Test_reconcile_subcommand_where_format_json_flag_set_expect_machine_readable_report`
2. `review` the *The reconciliation model* and *Reconcile invocation points*
   narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: lifecycle triggers + plugin hook wrappers (post-create, post-domains-update, post-delete) `[tdd]`

Implement the binary-side `internal-trigger <event-name> [<app>]`
subcommand that the plugin's hook wrappers exec into. The wrapper
*files* already exist in `plugin/cf-auto-tunnel/` (created in
the scaffold commit so `shellcheck` had real files from the start).
This task is where the wrappers actually do something: the binary's
`internal-trigger` handler runs the same gather-and-sync path the
`reconcile` subcommand uses. A deleted app is no longer enumerated,
so its resources fall out of desired and are pruned — no special
teardown path, no remembered state.

Verify (don't recreate) that the plugin directory still has its full
set of wrappers (from scaffold):
- `commands` — top-level dispatcher
- `subcommands/{set,report,reconcile,config}` — user-command wrappers
- `triggers/{post-create,post-domains-update,post-delete}` — lifecycle
  wrappers (each exec's `cf-auto-tunnel internal-trigger <event> "$@"`)
- `plugin.toml` — Dokku plugin metadata

All wrappers run through `shellcheck` clean (no disables) — already
enforced by the lint gate.

1. `write failing tests`:
   - **Go-side (the internal-trigger subcommand):**
     - `Test_internal_trigger_post_create_where_a_new_app_with_default_config_expect_gather_and_sync_runs_to_noop_for_that_app`
     - `Test_internal_trigger_post_create_where_a_new_app_with_private_config_expect_sync_exposes_it`
     - `Test_internal_trigger_post_domains_update_where_domains_changed_expect_sync_invoked`
     - `Test_internal_trigger_post_delete_where_previously_private_app_is_gone_expect_sync_removes_its_resources`
     - `Test_internal_trigger_post_delete_where_app_was_never_exposed_expect_noop_sync`
     - `Test_internal_trigger_where_sync_fails_expect_failure_surfaced_not_swallowed`
     - `Test_internal_trigger_where_lock_is_held_expect_busy_exit_clean_no_retry`
       *(Dokku triggers must not block the host event; report and move
       on — the next event reconciles)*
     - `Test_internal_trigger_where_event_name_is_unknown_expect_named_usage_error`
   - **Shell-side (the wrappers, as table-driven Go subtests with a fake
     binary on `PATH` recording argv):**
     - `Test_wrappers_where_shellcheck_run_expect_no_warnings_on_all_files`
     - `Test_wrapper_commands_where_invoked_with_args_expect_binary_called_with_those_args_appended`
     - `Test_wrapper_subcommand_set_where_invoked_expect_binary_called_with_cf_auto_tunnel_set_subcommand_and_args`
     - `Test_wrapper_subcommand_report_where_invoked_expect_binary_called_with_cf_auto_tunnel_report_subcommand_and_args`
     - `Test_wrapper_subcommand_reconcile_where_invoked_expect_binary_called_with_cf_auto_tunnel_reconcile_subcommand_and_args`
     - `Test_wrapper_subcommand_config_where_invoked_expect_binary_called_with_cf_auto_tunnel_config_subcommand_and_args`
     - `Test_wrapper_trigger_post_create_where_invoked_expect_binary_called_with_internal_trigger_post_create_and_args`
     - `Test_wrapper_trigger_post_domains_update_where_invoked_expect_binary_called_with_internal_trigger_post_domains_update_and_args`
     - `Test_wrapper_trigger_post_delete_where_invoked_expect_binary_called_with_internal_trigger_post_delete_and_args`
2. `review` the *Architecture*, *The reconciliation model*, *Reconcile
   invocation points*, and *Failure handling* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then STOP for review`.

> **— CLAUDE REVIEW checkpoint (feature complete) —**
> The full feature is implemented. Run `claude -p "/cr"` (self-discovers commit
> and review index; no arguments needed), then WAIT for
> `/docs/reviews/{MM}_{commit_hash}.md`.

### docs: README, manual integration-test checklist, plugin-list note

*(First task after a review checkpoint — handle the review first.)*

> **Handle the prior review first.** Review at
> `/docs/reviews/{MM}_{commit_hash}.md`. Read carefully; disagreements →
> `/docs/reviews/{MM}_{commit_hash}_response.md`; agreements → resolve and commit
> before starting this task.

Write the public README. Required sections:

- **Install** — installing the Dokku plugin, getting the right
  cross-compiled `cf-auto-tunnel` binary into
  `/var/lib/dokku/plugins/available/cf-auto-tunnel/bin/`, a passwordless
  `sudoers.d` entry so the `dokku` user can exec the binary as root (0600
  config), and setting
  up the plugin-global config — either the `KEY=value` file at
  `/var/lib/dokku/data/cf-auto-tunnel/config` (mode 0600 root:root,
  Ansible-templatable) **or** via `dokku cf-auto-tunnel:config:set`
  (the dual-source rule, with the same keys listed in *Plugin config
  (global, dual-source)*). Document the mode-0600 refusal explicitly.
- **The narrow token scope** as a headline, with the exact permissions:
  `Access: Apps and Policies:Edit`, `DNS:Edit`, `Zone:Read`,
  **`Cloudflare Tunnel:Edit`** (required for the tunnel-configurations
  API used to manage ingress). Nothing else.
- **The three states** (`none` / `private` / `public`) and the
  reconciliation model with its self-healing/idempotency properties.
- **Manual setup of reusable Access policies** (created once in the
  Cloudflare dashboard; the binary only references them by name/UUID,
  never edits membership).
- **Usage** — `dokku cf-auto-tunnel:set <app> private`,
  `dokku cf-auto-tunnel:report <app>`,
  `dokku cf-auto-tunnel:reconcile`,
  `dokku cf-auto-tunnel:config:set <key> <value>` (plugin-global
  config), multi-host via `dokku config:set <app>
  CF_AUTO_TUNNEL_HOST=a.example.com,b.example.com`. Document the
  `--no-restart` behavior (`:set` toggles exposure without rebuilding
  the app).
- **Prerequisite: remotely-managed tunnel.** The binary requires the
  tunnel to be in **remote-management mode**; explain how to check (or
  migrate from locally-managed) before installing.
- **Ownership and the "we are the sole writer" warning** — the binary
  owns its DNS records (comment `managed-by:cf-auto-tunnel`), its
  Access apps (name prefix `[cf-auto-tunnel]`), and the tunnel's
  ingress configuration **wholesale** (any ingress rules added via the
  Cloudflare dashboard or other tools will be clobbered by the next
  reconcile).
- **Explicit scope boundary** — what this tool doesn't do (membership
  of Access policies, tunnel provisioning, the bundle of features
  DockFlare ships).
- **Manual integration-test checklist** for what unit tests can't
  (real Cloudflare zone: private host gated by Access, public host
  open, a removed host's resources pruned, an unowned DNS record left
  untouched and the host's reconcile failed loudly, multi-host
  expansion, the nginx origin hop, a `flock`-contended second
  invocation reports busy, the tunnel-configurations PUT round-trip).
- Note the intent to PR onto Dokku's community plugin list.

*Untestable chore.*

1. `review` the *Distribution*, *Plugin config (global, dual-source)*,
   *Ownership markers*, *Reconcile invocation points*, and
   *Integration testing — feasibility* narrative sections.
2. `implement the change`.
3. `commit and then STOP for review`.

> **— CLAUDE REVIEW checkpoint (release docs) —**
> Review the README, the manual integration-test checklist, and the token-scope
> claims before release. Run `claude -p "/cr"` (it self-discovers the current
> commit and review index; no arguments needed), then WAIT for the review at
> `/docs/reviews/{MM}_{commit_hash}.md`.
>
> **Resolve this review before the human checkpoint** (a human review is always
> preceded by a resolved Claude review): read it carefully; if you disagree with
> anything, write `/docs/reviews/{MM}_{commit_hash}_response.md`; for everything
> you agree with, resolve it and commit with a conventional-commit message.

> **— HUMAN REVIEW checkpoint (release readiness) —**
> With the release-docs Claude review resolved, STOP for a human review of overall
> release readiness — token-scope claims, the ownership-marker safety property,
> the manual-test checklist, and the public-facing posture — before any public
> release or tagging.
