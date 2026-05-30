# 00 — dokku-remote-access: foundation and core feature

A tool that controls which apps are exposed to the internet through a Cloudflare
Tunnel, with optional Cloudflare Access gating, in three states — `none`,
`private`, `public`. A **generic Go reconciler binary** does all the work; a
**thin, platform-specific gatherer shim** (a Dokku plugin, initially) collects
the desired state and hands it to the binary. Narrowly-scoped Cloudflare token,
no Ruby, no Redis. Public on GitHub (MIT), mirrored to Forgejo.

> **Design note — this plan supersedes an earlier imperative-Bash draft.** An
> earlier version of this plan built the tool as a Bash Dokku plugin with
> per-state imperative orchestrators (`expose_private`/`expose_public`/`teardown`)
> and an undo-stack rollback. Two decisions changed the architecture wholesale:
> (1) the tool is a **Go binary** (it is a Cloudflare API client with ordered,
> transactional, security-relevant logic — the wrong job for Bash), driven by a
> thin platform shim; and (2) the binary is a **full-desired-set reconciler**,
> not a set of imperative per-app operations. Reconciliation dissolves several
> problems the Bash draft had to solve by hand — state transitions, rollback,
> mid-sequence partial state, and orphan cleanup all become consequences of
> "make actual match desired, idempotently." The sections below are written for
> the new architecture; where a concept carried over (the three states, the
> Cloudflare API facts and ordering, policy resolution, distribution, the
> testing *principles*, the review cadence), it is retained.

---

## Narrative

### Goal and scope

Dokku has no native way to selectively expose one app to the internet while
keeping the rest LAN-only. Existing options are a Ruby plugin that only syncs
service IPs (broken HTTPS-to-origin), a deploy-oriented GitHub Action, and
DockFlare — capable but heavyweight (Redis, multi-container, bundled email
suite, very broad Cloudflare token). This tool fills the gap with a small,
single-token reconciler.

**In scope:** per-app exposure state (`none|private|public`); Cloudflare Tunnel
ingress management; DNS route create/remove; Cloudflare Access application +
reusable-policy attachment; **idempotent reconciliation of the complete desired
set**, including removal of resources that should no longer exist.

**Out of scope (this plan):** managing the *membership* of reusable Access
policies (stable identity objects created once, by hand, in the Cloudflare
dashboard — the tool only references them by ID); installing or running
`cloudflared` (assumed present, set up by host provisioning); the
email/Workers/R2 surface DockFlare bundles.

### Architecture: gatherer shim + generic reconciler binary

Two artifacts, one boundary:

- **The gatherer shim** is platform-specific. As a Dokku plugin it is the file
  `plugn` invokes; its sole job is to **gather the complete desired state** — for
  every app, its exposure intent (`none|private|public`) and policy, plus the
  hostname Dokku serves it at — and the credentials, and pass them to the binary
  as a single structured payload (JSON on stdin). It contains **no exposure
  decisions, no Cloudflare calls, no ordering logic** — only gathering,
  resolving, and assembling inputs. A second platform (Dokploy, raw Compose)
  would get its own shim producing the same payload; the binary never changes.

- **The reconciler binary** is generic and platform-unaware. Its entire world is
  the input payload (desired state) and the Cloudflare API (actual state). It
  computes the diff and converges Cloudflare to match. It knows nothing about
  Dokku.

This split puts all platform coupling in the shim and all decision/transaction
logic in the binary. The contract between them — the desired-state JSON schema —
is the platform-agnostic interface and is itself test-fixturable.

### The reconciliation model (this is the core)

The binary takes the **complete desired set** of hostnames-and-exposure on every
run — not "expose this one app" but "here is everything that should exist." It
then:

1. **Reads actual state** live from Cloudflare — the Access apps, DNS routes, and
   tunnel ingress entries **that this tool owns** (see *Ownership markers*).
2. **Computes the diff** against desired: create what's desired-but-absent,
   remove what's present-but-not-desired, fix what's drifted (e.g. a host that is
   `public` but should be `private`).
3. **Applies** the diff, per host in the correct order (see *Cloudflare API call
   ordering*).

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
  marker is a comment prefix, e.g. `managed-by:dokku-remote-access`. The
  actual-state query lists DNS records filtered by that prefix. **Consequence:**
  the DNS route must be created via the **DNS API directly** (so the comment is
  set atomically at creation), *not* via `cloudflared tunnel route dns` (the CLI
  does not set a comment). This is a change from the earlier draft, which used the
  CLI. Record tags exist too but are **paid-plan-only**, so `comment` is the
  plan-universal choice; tags are an optional paid enhancement.
- **Access applications — `name` convention.** Every Access app has a `name`; a
  reserved prefix (e.g. `[drx] <hostname>`) is the universal, all-plans marker,
  filtered client-side after listing. Access apps also support `tags`, but tags
  must be pre-registered as reusable components before assignment and are
  oriented at App-Launcher filtering, so the name-convention is the safe baseline;
  tags are an optional enhancement.
- **Tunnel ingress entries** live in the tunnel config the tool owns wholesale;
  ownership there is "is this hostname in my managed set," not a per-entry CF
  marker.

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

Within a single host's reconciliation the ordering is safety-critical. Per
Cloudflare's guidance, a private host's Access application **must exist before**
its DNS route, or there is a window where the host is reachable ungated. So:

- **Converging a host to `private`:** ensure Access app (with policy) → ensure
  ingress entry → ensure DNS route. (Gate before door.)
- **Converging a host to `public`:** ensure ingress entry → ensure DNS route (no
  Access app; remove one if present from a prior `private`).
- **Removing a host (present-but-not-desired, or desired `none`):** remove DNS
  route → remove ingress entry → delete Access app. (Door before gate.)

Each step is **"ensure"**, not "create" — idempotent and resumable: if a prior
run created the Access app but died before the route, the next reconcile sees
"app present, route absent" and completes it, never duplicating or erroring.
Deny-by-default Access means the gate denies all until the policy admits the
household, which is *why* gate-before-door is safe.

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

### Concurrency: PID-file lock (required)

Two reconciles running at once could race on the same Cloudflare resources and
the tunnel ingress file. The binary therefore takes a **PID-file lock** at
startup (a lockfile containing the running PID); a second invocation that finds a
live lock exits immediately with a clear "already running" message rather than
proceeding. Stale locks (PID no longer alive) are detected and reclaimed. This
serializes reconciles globally — required, not optional.

### Verified Cloudflare API facts (researched May 2026 — re-verify at build time)

The API moves; the `write failing tests` step must re-confirm each against live
docs and pin fixtures to current shapes before implementing.

- **Base/version.** REST API v4: `https://api.cloudflare.com/client/v4`. Bearer
  auth throughout.
- **Account-scoped vs zone-scoped.** Access apps and reusable policies:
  `/accounts/{account_id}/access/...`. DNS records: `/zones/{zone_id}/dns_records`.
  Credentials need **both** Account ID and Zone ID.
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
  `destinations`; filter client-side by the `[drx]` name prefix to get owned apps.
- **DNS create with comment** (actual-state query + ownership):
  `POST /zones/{zone_id}/dns_records` accepts a `comment`; `GET .../dns_records`
  filters by `comment.startswith`. This is why DNS routes go through the API, not
  the `cloudflared` CLI — to set and filter on the ownership comment.
- **Foreign DNS record collision.** If a desired hostname already has a DNS
  record **not** owned by this tool (no matching comment), the reconciler **fails
  that host loudly and never overwrites** the foreign record — surfaced in the
  per-host report.
- **Deny-by-default.** Access apps deny until an Allow policy matches.

### Policy resolution

The shim/commands accept a friendly policy **name** (`--policy friends-and-family`);
resolution to UUID is via `GET /accounts/{account_id}/access/policies` (returns
`id` + `name`). Names are **not guaranteed unique** — resolve **fails loudly** on
more than one match, never silently picks the first. The default policy is stored
as a **UUID** in the env file (resolved once at setup) to avoid a list call on the
common path; friendly-name overrides resolve on demand. If the stored UUID was
deleted in Cloudflare, the Access-app create referencing it fails and the binary
surfaces that clearly rather than creating an ungated app.

### State source (no persisted tool state)

Desired state is **gathered fresh each run** by the shim from the platform's own
state — on Dokku, each app's `REMOTE_ACCESS` config value (+ policy) and its
`dokku domains` hostname. The binary persists **nothing**; actual state is
Cloudflare. `report` is the shim reading platform config. This is what makes the
binary stateless and the reconcile self-healing.

### Credentials

A root-owned env file holds: **tunnel ID**, **Account ID**, **Zone ID**,
**default policy UUID**, and a **narrowly-scoped Cloudflare API token** —
`Access: Apps and Policies:Edit`, `DNS:Edit`, `Zone:Read`, and nothing else.
(DNS routes now go through the API, so `DNS:Edit` is required; the `cloudflared`
CLI is no longer the DNS path.) The narrow scope is a deliberate, advertised
differentiator. Credentials never appear in logs or error output.

### Distribution

GitHub canonical (issues, PRs, stars, discovery). Forgejo holds a **pull-mirror**.
CI runs in **both**: GitHub Actions (external PRs get CI without the private
runner) and Forgejo Actions on the self-hosted runner. MIT license. The Go binary
**cross-compiles** (`GOOS`/`GOARCH`) to arm64 (Pi/`ouroboros`) and amd64; releases
ship both. Name `dokku-remote-access` for the Dokku shim + plugin; the binary
itself is platform-neutral and could be reused by other shims later.

### Concrete testing requirements (derived from testing-principles.md)

The Go architecture *simplifies* testing versus the Bash draft — no
bats/bats-mock/fixtures apparatus for the core; Go-native tests feed the binary a
desired-state payload + a mocked Cloudflare client and assert the diff, the
ordering, and the calls.

- **Unit runner:** Go's `testing`, table-driven. Tests live beside the code
  (`*_test.go`).
- **Cloudflare client is an interface** with a mock implementation in tests
  (record calls + their order; return canned responses/errors). The
  Access-app-before-DNS-route ordering is an explicit assertion that fails if
  reversed. No live API in unit tests.
- **Reconcile-diff tests:** given desired + mocked-actual, assert the computed
  create/remove/fix set and that the delete-set contains **only owned**
  resources (the safety property gets direct tests:
  `reconcile where an unowned dns record matches a desired host expects a loud per-host failure and no overwrite`;
  `reconcile where an unowned access app shares a name-ish value expects it untouched`).
- **Idempotency tests:** `reconcile where actual already matches desired expects
  no api write calls`; `reconcile run twice expects the second run to be a no-op`.
- **Best-effort tests:** `reconcile where host 2 of 3 fails expects hosts 1 and 3
  still converged and a non-zero exit naming host 2`.
- **PID-lock tests:** `run where a live lock exists expects immediate exit with
  already-running`; `run where a stale lock exists expects the lock reclaimed and
  the run proceeds`.
- **JSON contract:** the desired-state payload is decoded from fixtures
  containing only the fields the binary reads (minimal-fixture principle).
- **Test naming:** `Test_<unit>_where_<conditions>_expect_<result>` (Go
  identifier form of the convention; story ordering — base, then edge, then
  error). One logical assertion per test.
- **Setup discipline:** table-driven cases keep setup visible in the test; no
  hidden global fixtures beyond trivial harness scaffolding.
- **The shim** (thin, Bash on Dokku) gets a small separate test surface — does it
  gather and assemble the payload correctly — kept thin enough to verify with a
  handful of bats tests, or by inspection. The shim contains no decision logic to
  test.
- **Static analysis (merge gate):** `gofmt` (formatting), `go vet`, and
  `golangci-lint` must pass to merge — the type-check/lint gate. `shellcheck`
  still gates the thin shim script.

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

Last completed commit: `<none yet>`

- [ ] chore: scaffold repo, go module, license, readme skeleton
- [ ] test: stand up Go test harness + mock Cloudflare client interface [tdd]
- [ ] ci: add gofmt + go vet + golangci-lint gate (and shellcheck for the shim)
- [ ] ci: add GitHub + Forgejo test workflows (with cross-compile build)
- [ ] chore: add pre-commit hook running go test + linters
- [ ] **— CLAUDE REVIEW checkpoint (infrastructure) —**
- [ ] feat: desired-state payload schema + decode [tdd]
- [ ] feat: credential + env-file loading [tdd]
- [ ] feat: PID-file lock (acquire / stale-reclaim / busy-exit) [tdd]
- [ ] feat: Cloudflare API client + mock (Access apps, policies, DNS) [tdd]
- [ ] feat: resolve policy name to UUID [tdd]
- [ ] feat: ownership-scoped actual-state query (owned resources only) [tdd]
- [ ] feat: tunnel ingress read/write (owned set, catch-all preserved) [tdd]
- [ ] **— CLAUDE REVIEW checkpoint (primitives) —**
- [ ] feat: per-host converge (ordered ensure: private / public / removed) [tdd]
- [ ] feat: reconcile loop (diff desired vs actual, best-effort, report) [tdd]
- [ ] feat: Dokku gatherer shim (gather desired set + creds, emit payload) [tdd]
- [ ] feat: report command (read platform state) [tdd]
- [ ] feat: post-delete integration (deleted app drops from desired set) [tdd]
- [ ] **— CLAUDE REVIEW checkpoint (feature complete) —**
- [ ] docs: README, manual integration-test checklist, plugin-list note
- [ ] **— CLAUDE REVIEW checkpoint (release docs) —**
- [ ] **— HUMAN REVIEW checkpoint (release readiness) —**

---

## Task list

### chore: scaffold repo, go module, license, readme skeleton

Initialise the repo: `go.mod`, MIT `LICENSE`, `README.md` skeleton (name,
one-line purpose, the narrow-token promise as a placeholder), `.gitignore`, the
directory layout (`cmd/` for the binary entrypoint, `internal/` for the reconciler
/ cloudflare-client / lock packages, `plugin/` for the Dokku shim + `plugin.toml`),
and a `.gitattributes` enforcing `* text eol=lf` (so the shim script never gets
CRLF and breaks on Linux). *Untestable chore.*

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

### ci: add gofmt + go vet + golangci-lint gate (and shellcheck for the shim)

Add a lint script and config running `gofmt -l` (fail on unformatted), `go vet`,
and `golangci-lint`, plus `shellcheck` on the shim script. *Untestable chore.*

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

### feat: desired-state payload schema + decode `[tdd]`

*(First task after a review checkpoint — begin with the review-handling
instructions below.)*

> **Handle the prior review first.** The review is at
> `/docs/reviews/{MM}_{commit_hash}.md` (last reviewed commit). Read it
> carefully. If you disagree with **anything**, write
> `/docs/reviews/{MM}_{commit_hash}_response.md` with your push-back. For
> everything you agree with, resolve it and commit with a conventional-commit
> message before starting this task.

Define and decode the desired-state payload (the shim→binary contract): a set of
`{hostname, state (none|private|public), policy (optional)}` entries. Decode from
stdin JSON; validate states; reject malformed input clearly.

1. `write failing tests`:
   - `Test_decode_where_payload_is_well_formed_expect_all_entries`
   - `Test_decode_where_state_is_invalid_expect_a_named_error`
   - `Test_decode_where_a_hostname_is_missing_expect_rejection`
   - `Test_decode_where_policy_omitted_on_private_expect_default_policy_marker`
   - `Test_decode_where_policy_given_on_public_expect_rejection`
   - `Test_decode_where_input_is_empty_expect_an_empty_desired_set_not_an_error`
2. `review` the *Architecture* and *The three states* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: credential + env-file loading `[tdd]`

Load the root-owned env file (tunnel ID, Account ID, Zone ID, default policy
UUID, scoped token); fail clearly if missing/unreadable; never echo the token.

1. `write failing tests`:
   - `Test_load_creds_where_file_complete_expect_all_values`
   - `Test_load_creds_where_file_missing_expect_clear_error`
   - `Test_load_creds_where_file_unreadable_expect_clear_error`
   - `Test_load_creds_where_token_set_expect_token_absent_from_any_output`
   - `Test_load_creds_where_account_id_missing_expect_named_error`
   - `Test_load_creds_where_zone_id_missing_expect_named_error`
   - `Test_load_creds_where_a_required_key_missing_expect_named_error`
2. `review` the *Credentials* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: PID-file lock (acquire / stale-reclaim / busy-exit) `[tdd]`

Acquire a PID-file lock at startup; a live lock → exit immediately with
"already running"; a stale lock (PID dead) → reclaim and proceed; release on exit.
Serializes all reconciles.

1. `write failing tests`:
   - `Test_lock_where_no_lock_exists_expect_acquired`
   - `Test_lock_where_a_live_lock_exists_expect_busy_exit_without_proceeding`
   - `Test_lock_where_a_stale_lock_exists_expect_reclaimed_and_acquired`
   - `Test_lock_where_held_then_released_expect_a_later_acquire_succeeds`
2. `review` the *Concurrency: PID-file lock* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: Cloudflare API client + mock (Access apps, policies, DNS) `[tdd]`

Implement the real client behind the interface: create/delete Access app
(`destinations` array, reusable policy by UUID), list Access apps, create DNS
record (with ownership `comment`) / delete / list-filtered-by-comment, list
policies. Pin the API version; surface API errors; keep the token out of output.

> **Build-time re-verification (per *Verified Cloudflare API facts*):** before
> writing fixtures, re-confirm against current docs: the `destinations` shape,
> the reusable-policy reference shape on the app, the account-scoped endpoints,
> and the DNS `comment` create+filter behavior. Pin fixtures to today's API.

1. `write failing tests`:
   - `Test_create_access_app_where_success_expect_new_app_id`
   - `Test_create_access_app_where_called_expect_destinations_public_hostname`
   - `Test_create_access_app_where_policy_given_expect_attached_by_uuid`
   - `Test_create_access_app_where_name_set_expect_drx_ownership_prefix`
   - `Test_create_access_app_where_api_errors_expect_clear_surfaced_error`
   - `Test_create_dns_record_where_called_expect_ownership_comment_set`
   - `Test_list_dns_where_called_expect_filtered_by_ownership_comment`
   - `Test_api_where_any_call_runs_expect_account_scoped_v4_path`
   - `Test_api_where_any_call_runs_expect_pinned_api_version`
   - `Test_api_where_a_call_runs_expect_token_absent_from_stdout_and_stderr`
2. `review` the *Verified Cloudflare API facts*, *Ownership markers*, and
   *Credentials* narrative sections.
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

### feat: ownership-scoped actual-state query (owned resources only) `[tdd]`

Build the "actual state" view by querying Cloudflare for **only owned** resources:
DNS records filtered by ownership comment, Access apps filtered by `[drx]` name
prefix. This is the input to the diff and the guard on the delete-set.

1. `write failing tests`:
   - `Test_actual_where_owned_and_unowned_dns_exist_expect_only_owned_returned`
   - `Test_actual_where_owned_and_unowned_access_apps_exist_expect_only_owned_returned`
   - `Test_actual_where_nothing_owned_expect_empty_actual_set`
   - `Test_actual_where_api_list_fails_expect_clear_error`
2. `review` the *Ownership markers* and *The reconciliation model* narrative
   sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: tunnel ingress read/write (owned set, catch-all preserved) `[tdd]`

Read and write the tunnel ingress file: add/remove a host entry pointing at
Dokku's nginx with the hostname; always preserve the mandatory catch-all `404` as
the last entry; idempotent. (The PID lock already serializes invocations, so the
earlier `flock` concern is subsumed — note it, don't double-lock.)

1. `write failing tests`:
   - `Test_ingress_add_where_host_absent_expect_entry_pointing_at_nginx`
   - `Test_ingress_add_where_host_present_expect_no_duplicate`
   - `Test_ingress_add_where_entries_exist_expect_catchall_404_remains_last`
   - `Test_ingress_remove_where_host_present_expect_only_that_entry_removed`
   - `Test_ingress_remove_where_host_absent_expect_file_unchanged`
   - `Test_ingress_remove_where_last_app_host_expect_catchall_404_still_present`
2. `review` the *Architecture*, *Ownership markers*, and *Concurrency* narrative
   sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then STOP for review`.

> **— CLAUDE REVIEW checkpoint (primitives) —**
> All building blocks (payload, creds, lock, API client, policy resolution,
> ownership-scoped actual state, ingress I/O) are done but not yet composed into
> the reconcile loop. Review the primitives — especially the ownership-scoping
> safety property — before composing. Run `claude -p "/cr"` (it self-discovers
> commit and review index; no arguments needed), then WAIT for
> `/docs/reviews/{MM}_{commit_hash}.md`.

### feat: per-host converge (ordered ensure: private / public / removed) `[tdd]`

*(First task after a review checkpoint — handle the review first.)*

> **Handle the prior review first.** Review at
> `/docs/reviews/{MM}_{commit_hash}.md`. Read carefully; disagreements →
> `/docs/reviews/{MM}_{commit_hash}_response.md`; agreements → resolve and commit
> before starting this task.

Converge a **single** host to its desired state with idempotent "ensure" steps in
the safety-critical order: private = ensure Access app → ingress → DNS; public =
ensure ingress → DNS (and remove any stale Access app); removed = remove DNS →
ingress → Access app. The ordering is the whole point — tests must fail if
reversed. Foreign (unowned) DNS on a desired hostname → fail this host loudly,
never overwrite.

1. `write failing tests`:
   - `Test_converge_private_where_nothing_exists_expect_access_app_ensured_before_dns_route`
     *(ordering assertion via mock call order)*
   - `Test_converge_private_where_app_exists_but_route_absent_expect_route_completed_no_duplicate_app`
     *(idempotent resume)*
   - `Test_converge_private_where_no_policy_override_expect_default_policy_attached`
   - `Test_converge_public_where_a_stale_access_app_exists_expect_it_removed`
   - `Test_converge_public_where_nothing_exists_expect_ingress_then_dns_no_access_app`
   - `Test_converge_removed_where_host_was_private_expect_dns_then_ingress_then_access_app_in_reverse`
   - `Test_converge_where_actual_already_matches_desired_expect_no_write_calls`
     *(per-host idempotency)*
   - `Test_converge_where_an_unowned_dns_record_exists_for_the_host_expect_loud_failure_and_no_overwrite`
   - `Test_converge_private_where_dns_step_fails_expect_host_left_unreachable_not_open`
     *(fail-closed)*
2. `review` the *Cloudflare API call ordering*, *The reconciliation model*,
   *Ownership markers*, and *The three states* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: reconcile loop (diff desired vs actual, best-effort, report) `[tdd]`

Compose the whole run: take lock → load creds → decode desired → query owned
actual → diff → converge each host (create/fix desired-but-absent or drifted;
remove present-but-not-desired) **best-effort** (continue past a per-host failure)
→ emit a per-host report → exit non-zero if any host failed → release lock. The
delete-set is computed **only** over owned resources.

1. `write failing tests`:
   - `Test_reconcile_where_desired_has_a_new_host_expect_it_created`
   - `Test_reconcile_where_an_owned_host_is_no_longer_desired_expect_it_removed`
   - `Test_reconcile_where_an_unowned_resource_is_not_desired_expect_it_left_untouched`
     *(the safety property: never delete what we don't own)*
   - `Test_reconcile_where_a_host_drifted_public_to_private_expect_access_app_added`
   - `Test_reconcile_where_actual_already_matches_desired_expect_no_write_calls`
   - `Test_reconcile_run_twice_expect_the_second_run_is_a_noop`
     *(idempotency)*
   - `Test_reconcile_where_host_2_of_3_fails_expect_hosts_1_and_3_converged_and_nonzero_exit_naming_host_2`
     *(best-effort-and-report)*
   - `Test_reconcile_where_lock_is_held_expect_immediate_busy_exit`
2. `review` the *The reconciliation model*, *Failure handling*, *Concurrency*,
   and *Ownership markers* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: Dokku gatherer shim (gather desired set + creds, emit payload) `[tdd]`

The thin Dokku-side shim: enumerate apps, read each app's `REMOTE_ACCESS` config
(+ policy) and its `dokku domains` hostname, assemble the **complete** desired-set
payload, and invoke the binary with it on stdin. **No exposure decisions, no
Cloudflare calls** — gather and hand off only. (Small bats surface for the shim;
the binary is Go-tested.)

1. `write failing tests` (bats, stubbing `dokku`):
   - `shim where three apps have states expects all three in the payload`
   - `shim where an app has no remote-access config expects it emitted as none`
   - `shim where an app is private expects its hostname and policy in the payload`
   - `shim where dokku domains is empty for an app expects a clear gather error`
   - `shim where invoked expects the binary called with the payload on stdin`
2. `review` the *Architecture* and *State source* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: report command (read platform state) `[tdd]`

`dokku remote-access:report <app>`: print the app's current desired state and,
when exposed, its hostname/policy — a pure read of platform config (the shim's
gather for one app). No Cloudflare calls.

1. `write failing tests` (bats):
   - `report where app is none expects none reported`
   - `report where app is private expects private and the attached policy reported`
   - `report where app is public expects public reported`
   - `report where app does not exist expects a clear error`
2. `review` the *State source* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: post-delete integration (deleted app drops from desired set) `[tdd]`

Wire the Dokku `post-delete` trigger to run a reconcile. Because the deleted app
is no longer enumerated, it is **absent from the desired set**, so the reconcile
removes its Cloudflare resources as present-but-not-desired — no special teardown
path, no remembered state. (This is the payoff of the reconciliation model: delete
is just "gather no longer includes it → reconcile removes it.")

1. `write failing tests`:
   - `post_delete where a previously-private app is gone expects a reconcile that removes its resources`
   - `post_delete where the deleted app was never exposed expects a no-op reconcile`
   - `post_delete where the reconcile fails for that host expects the failure surfaced not swallowed`
2. `review` the *The reconciliation model* and *Failure handling* narrative
   sections.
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

Write the public README (install incl. the cross-compiled binary + the Dokku
shim, the exact narrow token scopes as a headline, the three states, the
reconciliation model and its self-healing/idempotency properties, the manual
setup of reusable policies, usage, and the explicit scope boundary). Add a
**manual integration-test checklist** for what unit tests can't (real Cloudflare
zone: private host gated, public host open, a removed host's resources pruned, an
unowned record left untouched, the nginx origin hop). Note the intent to PR onto
Dokku's community plugin list. *Untestable chore.*

1. `review` the *Distribution*, *Credentials*, *Ownership markers*, and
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
