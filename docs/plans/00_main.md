# 00 — dokku-remote-access: foundation and core feature

A Dokku plugin that flips an app's internet exposure between three states —
`none`, `private`, `public` — and manages exactly the Cloudflare Tunnel
ingress, DNS route, and Access application for it. Bash, narrowly-scoped
Cloudflare token, no Ruby, no Redis. Public on GitHub (MIT), mirrored to
Forgejo.

---

## Narrative

### Goal and scope

Dokku has no native way to selectively expose one app to the internet while
keeping the rest LAN-only. The existing options are a Ruby plugin that only
syncs service IPs (with broken HTTPS-to-origin), a deploy-oriented GitHub
Action, and DockFlare — a capable but heavyweight label-driven reconciliation
engine (Redis, multi-container, bundled email suite, very broad Cloudflare
token). This plugin fills the gap with a small, Dokku-native, single-token tool.

**In scope:** per-app exposure state; Cloudflare Tunnel ingress management; DNS
route creation/teardown; Cloudflare Access application + reusable-policy
attachment; clean teardown on app delete.

**Out of scope (this plan):** managing the *membership* of reusable Access
policies (those are stable identity objects created once, by hand, in the
Cloudflare dashboard — the plugin only references them by ID); installing or
running `cloudflared` itself (assumed present, set up by the host's
provisioning); the email/Workers/R2 surface DockFlare bundles.

### The three states

- **`none`** — not in the tunnel ingress, no DNS route, no Access app. LAN-only.
  This is the default and the safe baseline.
- **`private`** — exposed via the tunnel, with a Cloudflare Access application
  in front gated by a reusable policy (default: the `household` policy). Reaching
  it from the internet requires passing Access.
- **`public`** — exposed via the tunnel with **no** Access gate (or an explicit
  bypass). Open to anyone on the internet. A deliberately-chosen, valid state
  (e.g. a public website), not a footgun to hide — but the command surface makes
  choosing it explicit rather than easy to fall into.

**Transitions normalize through `none`.** The three orchestrators
(`expose_private`, `expose_public`, `teardown`) are each defined for a host that
starts at `none`. Moving directly between two *exposed* states is therefore
**not** a special case in the orchestrators: `set` first runs `teardown` to bring
the host to `none`, then runs the target orchestrator. This is what guarantees
`private → public` actually *removes* the Access gate (rather than leaving a
stale gate in place) and `public → private` actually *creates* one. `teardown`
is idempotent and safe from any state, so the normalize-then-expose path is safe
even if the stored state is stale.

### Architecture: how exposure works

One tunnel, many ingress entries. Each exposed host is one ingress entry
pointing at **Dokku's nginx** (`https://localhost:443`) with the hostname
carried so Dokku's vhost routing picks the right app — *not* at the app's
container port. Because Dokku already serves a real wildcard cert, the
`cloudflared`→`https://localhost:443` origin hop validates without TLS hacks.

The terminology trap to keep straight throughout: a Cloudflare **Access
Application** is "a protected hostname + its policy attachments," one per host.
A Cloudflare **Access Policy** is a reusable who-can-enter object referenced by
**UUID**, shared across many applications. The plugin creates/destroys Access
*Applications* per host; it only *references* Policies, never edits their
membership.

### Cloudflare API call ordering (the fiddly part)

Per Cloudflare's own guidance, when making a host private the Access application
**must be created before the DNS route exists**, or there's a window where the
host is reachable with no gate. So:

- **Expose as private:** create Access app (with policy) → add ingress entry →
  create DNS route. (Gate exists before the door opens.)
- **Expose as public:** add ingress entry → create DNS route (no Access app, or
  an explicit bypass app).
- **Teardown (to `none`, or on app delete):** remove DNS route → remove ingress
  entry → delete Access app. (Reverse order: close the door before removing the
  gate.)

All Cloudflare calls pin an explicit API version rather than implicit latest, to
survive Cloudflare API changes — a published plugin will outlive at least one.

### Rollback and partial-failure semantics

The ordered exposure flows perform several side-effecting steps in sequence, so a
mid-sequence failure must not leave a half-exposed host. Each orchestrator pushes
every completed step onto an **undo stack** (a list of compensating actions —
delete-access-app, remove-ingress-entry, remove-dns-route); on any step failure
it **unwinds the stack in reverse**, running each compensating action, then
surfaces the original error. This keeps rollback explicit and ordered rather than
relying on `set -e` alone.

Rollback is **best-effort but loud**: if a compensating action *itself* fails,
the plugin does **not** silently continue. It stops unwinding and exits non-zero
with a clear, specific message naming the resources that may still exist
(`access app <id>`, `ingress entry for <host>`, `dns route <host>`) so the
operator can finish cleanup by hand. The defined end state of a failed-rollback
is therefore "reported partial state," never "silent dangling resource."
`teardown` follows the same discipline in reverse order.

### Verified Cloudflare API facts (researched May 2026 — re-verify at build time)

These are the concrete endpoint/payload facts the API-wrapper task depends on.
The API moves; the `write failing tests` step must re-confirm each against the
live docs and pin fixtures to the *current* shapes before implementing.

- **API base / version.** Cloudflare REST API v4:
  `https://api.cloudflare.com/client/v4`. All calls Bearer-authenticated.
- **Account-scoped, not just zone-scoped.** Access applications and reusable
  policies live under `/accounts/{account_id}/access/...`. This means the
  credentials need the **Account ID**, not only a Zone ID — a correction to the
  credential requirements below. DNS records are zone-scoped
  (`/zones/{zone_id}/dns_records`), so both IDs are needed.
- **Access Application create:**
  `POST /accounts/{account_id}/access/apps`, `type: "self_hosted"`.
- **`destinations`, not `self_hosted_domains`.** The `self_hosted_domains`
  field is **deprecated** (support ended 2025-11-21). The current shape is a
  `destinations` array. For a host fronted by Dokku's nginx the destination is
  the **public hostname**:
  `"destinations": [{ "type": "public", "uri": "app1.yourdomain.com" }]`.
  (Cloudflare also now supports `type: "private"` hostnames on 443 with TLS
  inspection — noted, but our model fronts via the public hostname through the
  tunnel, so `public` is correct here. Re-confirm this choice at build time.)
- **Reusable policies are a first-class object** under
  `/accounts/{account_id}/access/policies` (create/list/get/delete). They are
  referenced from an application by **UUID**. The per-application endpoint
  `/access/apps/{app_id}/policies` creates *legacy, application-scoped* policies
  — **not** what we want; we attach the **reusable** policy by its UUID when
  creating/updating the app (the app carries a `policies` array of references).
  The build-time test step must confirm the exact reference shape (array of
  UUID strings vs array of `{id, precedence}` objects) against the current API,
  as this is the single most likely thing to have drifted.
- **List policies** (for name→UUID resolution):
  `GET /accounts/{account_id}/access/policies` — returns objects with both `id`
  (UUID) and `name`. Fixtures contain only those two fields.
- **DNS route for the tunnel.** Because `cloudflared` is assumed present on the
  host, the cleanest way to create the hostname→tunnel CNAME is the CLI:
  `cloudflared tunnel route dns <tunnel> <hostname>` (idempotent-ish; errors if
  the record exists pointing elsewhere). This is stubbed as `cloudflared` in
  tests. The plugin owns the ingress file separately (next section); routing DNS
  and editing ingress are two distinct steps, consistent with the locally-
  managed tunnel model. When `cloudflared` reports the record already exists
  pointing **elsewhere**, the plugin **fails loudly and never overwrites** a
  foreign record — overwriting someone else's DNS is exactly the kind of
  destructive surprise the narrow-scope stance rejects.
- **Deny-by-default.** Access applications are deny-by-default: a user must match
  an Allow policy to enter. This is *why* the create-app-before-route ordering is
  safe for `private` — the gate denies all until the policy admits the household.

### Policy resolution

Commands accept a friendly policy **name** (`--policy friends-and-family`); the
plugin resolves it to a UUID via the list-policies endpoint
(`GET /accounts/{account_id}/access/policies`, which returns `id` + `name` per
entry). Names are **not guaranteed unique** in Cloudflare — the resolver must
**fail loudly** on more than one match, never silently pick the first. The
default policy is stored in the plugin's env file as a **UUID directly**
(resolved once, by the operator, at setup) to avoid a list call on every
common-case invocation; friendly-name overrides are resolved on demand. If that
stored UUID has since been deleted in Cloudflare, the Access-app create call
referencing it fails — the API-wrapper surfaces that error clearly rather than
creating an app with no policy.

### State storage

An app's exposure state lives in **Dokku app config** (`REMOTE_ACCESS`,
plus the resolved policy UUID and the Access app ID when applicable). `report`
is then just reading config. This is idiomatic Dokku and survives redeploys.

### Credentials

A root-owned env file holds the **tunnel ID**, the **Cloudflare Account ID** and
**Zone ID**, a **default policy UUID**, and a **narrowly-scoped Cloudflare API
token**: Access Apps and Policies:Write, DNS:Write, Zone:Read — and nothing
else. (Tunnel routing goes through the local `cloudflared` CLI, so a
Tunnel:Write API scope is only needed if a future version creates DNS routes via
API instead of the CLI; keep the token to the minimum the chosen mechanism
requires.) The narrow scope is a deliberate, advertised differentiator; the
plugin must never need a broader token. Credentials never appear in logs or
error output.

### Ingress-file ownership

The plugin is the **sole owner** of the tunnel ingress file at runtime. (This is
the deliberate split agreed for the host: Ansible does one-time server
provisioning and knows nothing about apps; the plugin owns all per-app exposure
state imperatively.) Nothing else writes that file.

"Sole owner" rules out *other* programs, but two concurrent
`dokku remote-access:set` invocations could still race on the same
read-modify-write. The plugin therefore serializes every ingress edit behind an
**`flock`** on the ingress file, so add/remove are mutually exclusive even under
concurrent commands.

### Plugin structure (idiomatic Dokku, testable)

Logic lives in sourced **functions** so it can be unit-tested in isolation; the
Dokku command and trigger files are thin wrappers that source the functions and
dispatch. Tentative layout:

```
dokku-remote-access/
├── plugin.toml
├── commands                      # thin dispatch -> functions
├── subcommands/{set,report}      # thin wrappers
├── post-delete                   # trigger: teardown on app delete
├── functions                     # all real logic (unit-tested)
├── test/*.bats + fixtures/ + test_helper/ (submodules)
├── .github/workflows/test.yml    # CI for public PRs
├── .forgejo/workflows/test.yml   # CI on the self-hosted runner
├── LICENSE (MIT) · README.md
```

### Concrete testing requirements (derived from testing-principles.md)

- **Unit runner:** `bats-core`. Tests in `test/*.bats`, one `@test` per case.
- **Assertions:** `bats-support` + `bats-assert` (`assert_success`,
  `assert_failure`, `assert_output --partial`). One logical assertion per test.
- **Mocking:** `bats-mock` (buildkite-plugins fork) for the external boundary —
  `curl`, `cloudflared`. Stub **narrowly**; never stub harness internals
  (`cat`, `jq` against fixtures runs real). Use stub plans to **verify call
  arguments and ordering** — the private-exposure "Access-app-before-DNS-route"
  sequence is an explicit ordering test that fails if reversed.
- **JSON:** real `jq` against **minimal** fixtures in `test/fixtures/` —
  containing only the fields the code reads (e.g. a policies-list fixture is
  just `id` + `name` per entry), per the minimal-fixture principle.
- **Test naming:** free-text strings,
  `@test "<unit> where <conditions> expects <result>"`; base case first, then
  exceptions, edge cases, error states (story ordering).
- **Setup discipline:** bats `setup()` only for harness scaffolding (load libs,
  source `functions`); anything that helps understand a specific test is
  explicit in that test.
- **Static analysis (merge gate):** `shellcheck` on all scripts, must pass to
  merge — the bash analog of the type-check gate. Inline
  `# shellcheck disable=SCxxxx` only sparingly, each with a why-comment.
- **bats deps** vendored as git submodules under `test/test_helper/`.

### Integration testing — feasibility

True integration tests would require a live Cloudflare account with a real
tunnel + Access org, plus a running Dokku. That's **not feasible as automated
CI** for a public plugin (no shared test Cloudflare org, real DNS/Access side
effects, secrets in public CI). So this plan stands up **unit tests only** in
CI, and names the irreducible manual/integration surface honestly: the plugin's
assumptions about real Cloudflare API responses, and the real
`cloudflared`/Dokku-nginx origin hop, can only be validated by **manual testing
against a real (test) Cloudflare zone** — documented as a manual test checklist,
not automated. Unit coverage verifies logic and call orchestration; it does not
make deployment safe on its own.

### Distribution

GitHub canonical (issues, PRs, stars, discoverability). Forgejo holds a
**pull-mirror**. CI runs in **both** places: GitHub Actions (so external PRs get
CI without touching the private runner) and Forgejo Actions on the self-hosted
runner. MIT license (Dokku-ecosystem norm; maximizes adoption; no copyleft
friction). Name `dokku-remote-access` — descriptive; can PR onto Dokku's
community plugin list once real.

---

## Progress

Last completed commit: `<none yet>`

- [ ] chore: scaffold repo, license, readme skeleton
- [ ] test: stand up bats unit-test harness with vendored helpers [tdd]
- [ ] ci: add shellcheck static-analysis gate
- [ ] ci: add GitHub + Forgejo test workflows
- [ ] chore: add pre-commit hook running bats + shellcheck
- [ ] **— CLAUDE REVIEW checkpoint (infrastructure) —**
- [ ] feat: credential + env-file loading [tdd]
- [ ] feat: app-config state read/write helpers [tdd]
- [ ] feat: resolve policy name to UUID [tdd]
- [ ] feat: Cloudflare API client wrappers (curl + jq) [tdd]
- [ ] feat: tunnel ingress add/remove [tdd]
- [ ] **— CLAUDE REVIEW checkpoint (primitives) —**
- [ ] feat: orchestrate expose-as-private (ordered) [tdd]
- [ ] feat: orchestrate expose-as-public (ordered) [tdd]
- [ ] feat: teardown to none (reverse-ordered) [tdd]
- [ ] feat: remote-access:set command wrapper [tdd]
- [ ] feat: remote-access:report command wrapper [tdd]
- [ ] feat: post-delete teardown trigger [tdd]
- [ ] **— CLAUDE REVIEW checkpoint (feature complete) —**
- [ ] docs: README, manual integration-test checklist, plugin-list note
- [ ] **— CLAUDE REVIEW checkpoint (release docs) —**
- [ ] **— HUMAN REVIEW checkpoint (release readiness) —**

---

## Task list

### chore: scaffold repo, license, readme skeleton

Initialise the repository: `plugin.toml`, MIT `LICENSE`, a `README.md`
skeleton (name, one-line purpose, the narrow-token promise as a placeholder
section), `.gitignore`, and the empty directory structure. *Untestable chore.*

1. `review` the *Plugin structure* and *Distribution* narrative sections.
2. `implement the change` — create the files and directory skeleton.
3. `commit and then` proceed.

### test: stand up bats unit-test harness with vendored helpers `[tdd]`

Vendor `bats-support`, `bats-assert`, `bats-mock` as submodules under
`test/test_helper/`; add a `test/test_helper.bash` that loads them and sources
`functions`; prove the harness runs with one trivial passing test. This is the
unit-test infrastructure that must exist before feature work.

1. `write failing tests`:
   - `harness where a trivial truth is asserted expects success`
   - `harness where a stubbed command is planned and called expects the stub output`
   - `harness where a stubbed command is not called expects unstub to fail`
     *(proves call-verification actually works before we rely on it)*
2. `review` the *Concrete testing requirements* narrative section.
3. `implement the feature` — add submodules, `test_helper.bash`, an empty
   `functions` file. **As you implement, the moment you think of an untested
   case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases` — enumerate harness edge cases (stub fulfilled / not
   fulfilled / wrong args) and confirm each has a test.
5. `commit and then` proceed.

### ci: add shellcheck static-analysis gate

Add `shellcheck` configuration (`.shellcheckrc` if needed) and a script
(`bin/lint` or similar) that runs shellcheck over all scripts. *Untestable
chore* (it configures a tool; the tool's own behaviour isn't ours to test).

1. `review` the *Concrete testing requirements* (static-analysis) narrative.
2. `implement the change` — config + lint script; ensure current scripts pass.
3. `commit and then` proceed.

### ci: add GitHub + Forgejo test workflows

Add `.github/workflows/test.yml` and `.forgejo/workflows/test.yml`, each
checking out submodules, then running shellcheck and `bats test/`. *Untestable
chore.*

1. `review` the *Distribution* narrative section.
2. `implement the change`.
3. `commit and then` proceed.

### chore: add pre-commit hook running bats + shellcheck

Add a pre-commit hook (and a one-line installer note in the README) that runs
shellcheck and the bats suite, blocking the commit on failure. Completes the
quality gate locally. *Untestable chore.*

1. `review` the *Concrete testing requirements* narrative section.
2. `implement the change`.
3. `commit and then STOP for review`.

> **— CLAUDE REVIEW checkpoint (infrastructure) —**
> The testing/quality infrastructure is now in place; review before any feature
> work. Run `claude -p "/cr"` — the `/cr` skill self-discovers the current
> commit, the next review index, and the last reviewed commit from
> `/docs/reviews/`, so it needs no arguments. It runs until a review is checked
> in. WAIT for that review at `/docs/reviews/{MM}_{commit_hash}.md` before
> proceeding.

### feat: credential + env-file loading `[tdd]`

*(First task after a review checkpoint — begin with the review-handling
instructions below.)*

> **Handle the prior review first.** The review is at
> `/docs/reviews/{MM}_{commit_hash}.md` (last reviewed commit). Read it
> carefully. If you disagree with **anything**, write
> `/docs/reviews/{MM}_{commit_hash}_response.md` with your push-back. For
> everything you agree with, resolve it and commit with a conventional-commit
> message before starting this task.

Load the root-owned env file (tunnel ID, Account ID, Zone ID, default policy
UUID, scoped token); fail clearly if missing or unreadable; never echo the
token.

1. `write failing tests`:
   - `load_credentials where env file present and complete expects all values loaded`
   - `load_credentials where env file missing expects clear error`
   - `load_credentials where env file unreadable expects clear error`
   - `load_credentials where token is set expects token absent from any emitted output`
   - `load_credentials where the account id is missing expects a named error`
   - `load_credentials where the zone id is missing expects a named error`
   - `load_credentials where a required key is missing expects a named error for that key`
2. `review` the *Credentials* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: app-config state read/write helpers `[tdd]`

Read and write `REMOTE_ACCESS` and associated values via `dokku config`
(stubbed in tests). Single source of truth for an app's state.

1. `write failing tests`:
   - `get_state where app has no remote-access config expects none`
   - `get_state where app config is private expects private`
   - `get_state where app config is public expects public`
   - `set_state where given a valid state expects dokku config set called with that state`
   - `set_state where given an invalid state expects rejection before any config write`
2. `review` the *State storage* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: resolve policy name to UUID `[tdd]`

Resolve a friendly policy name to its UUID via list-policies; fail loudly on
ambiguity; pass UUIDs through untouched.

1. `write failing tests`:
   - `resolve_policy where name matches exactly one policy expects its uuid`
   - `resolve_policy where input is already a uuid expects it returned unchanged`
   - `resolve_policy where name matches no policy expects a not-found error`
   - `resolve_policy where name matches multiple policies expects a loud ambiguity error`
   - `resolve_policy where the api call fails expects a clear error`
2. `review` the *Policy resolution* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: Cloudflare API client wrappers (curl + jq) `[tdd]`

Thin wrappers for the Cloudflare calls, each pinning the API version, parsing
responses with `jq`, surfacing API errors, and keeping the token out of output.
Account-scoped Access endpoints; zone-scoped DNS. The Access-app create payload
uses the **`destinations`** array (`type: "public"`, the hostname) — **not** the
deprecated `self_hosted_domains` — and attaches the reusable policy **by UUID**
(confirm the exact reference shape against the live API in the failing-tests
step). DNS routing is via the `cloudflared` CLI, not the API. Tested with stubbed
`curl` / `cloudflared` + minimal fixtures.

> **Build-time re-verification (per the *Verified Cloudflare API facts*
> section):** before writing fixtures, re-confirm against current docs: the
> `destinations` payload shape, the reusable-policy reference shape on the app
> (UUID-string array vs object array), and the account-scoped endpoint paths.
> Pin fixtures to what the live API returns today.

1. `write failing tests`:
   - `cf_create_access_app where api returns success expects the new app id`
   - `cf_create_access_app where called expects a destinations array with the public hostname`
   - `cf_create_access_app where a policy uuid is given expects it attached by reference`
   - `cf_create_access_app where api returns error expects a clear surfaced error`
   - `cf_delete_access_app where app id valid expects delete call with that id`
   - `cf_create_dns_route where hostname given expects cloudflared route dns called with tunnel + hostname`
   - `cf_create_dns_route where the record already exists pointing elsewhere expects a loud refusal and no overwrite`
   - `cf_delete_dns_route where route exists expects the route removed`
   - `cf_api where any call runs expects the account-scoped v4 path`
   - `cf_api where any call runs expects the pinned api version in the url`
   - `cf_api where a call runs expects the token never present in stdout or stderr`
2. `review` the *Verified Cloudflare API facts*, *Cloudflare API call ordering*,
   and *Credentials* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: tunnel ingress add/remove `[tdd]`

Add and remove a host's ingress entry in the tunnel config file (the plugin is
sole owner), pointing at Dokku's nginx with the hostname; preserve the mandatory
catch-all `404` last entry; idempotent.

1. `write failing tests`:
   - `ingress_add where host not present expects entry added pointing at nginx with hostname`
   - `ingress_add where host already present expects no duplicate entry`
   - `ingress_add where entries exist expects the catch-all 404 remains last`
   - `ingress_remove where host present expects only that entry removed`
   - `ingress_remove where host absent expects file unchanged`
   - `ingress_remove where removing the last app host expects the catch-all 404 still present`
2. `review` the *Architecture* and *Ingress-file ownership* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then STOP for review`.

> **— CLAUDE REVIEW checkpoint (primitives) —**
> All the building blocks (credentials, state, policy resolution, API wrappers,
> ingress editing) are done but not yet orchestrated. Review the primitives
> before composing them. Run `claude -p "/cr"` (it self-discovers commit and
> review index; no arguments needed), then WAIT for
> `/docs/reviews/{MM}_{commit_hash}.md`.

### feat: orchestrate expose-as-private (ordered) `[tdd]`

*(First task after a review checkpoint — handle the review first.)*

> **Handle the prior review first.** Review at
> `/docs/reviews/{MM}_{commit_hash}.md`. Read carefully; disagreements →
> `/docs/reviews/{MM}_{commit_hash}_response.md`; agreements → resolve and
> commit before starting this task.

Compose the primitives into the private flow with the **mandatory ordering**:
create Access app (with resolved policy) → add ingress → create DNS route; store
state. The ordering is the whole point — the test must fail if reversed.

1. `write failing tests`:
   - `expose_private where app valid expects access app created before dns route`
     *(ordering assertion via stub plan)*
   - `expose_private where no policy override given expects the default policy attached`
   - `expose_private where policy override given expects that policy resolved and attached`
   - `expose_private where access-app creation fails expects no ingress entry and no dns route created`
   - `expose_private where ingress add fails expects the access app rolled back and no dns route`
   - `expose_private where dns route creation fails expects rollback of ingress and access app`
   - `expose_private where dns fails and a rollback step also fails expects a clear partial-state error naming the leftover resources`
   - `expose_private where it succeeds expects state stored as private`
2. `review` the *Cloudflare API call ordering*, *Rollback and partial-failure
   semantics*, and *The three states* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: orchestrate expose-as-public (ordered) `[tdd]`

Public flow: add ingress → create DNS route, no Access gate; store state.

1. `write failing tests`:
   - `expose_public where app valid expects ingress added then dns route created`
   - `expose_public where it succeeds expects no access application created`
   - `expose_public where dns route creation fails expects ingress rolled back`
   - `expose_public where it succeeds expects state stored as public`
2. `review` the *The three states*, *Cloudflare API call ordering*, and
   *Rollback and partial-failure semantics* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: teardown to none (reverse-ordered) `[tdd]`

Return a host to `none` with the **reverse** ordering: remove DNS route → remove
ingress → delete Access app (if any); clear state. Idempotent and safe from any
starting state.

1. `write failing tests`:
   - `teardown where app is private expects dns route removed before access app deleted`
     *(reverse-ordering assertion)*
   - `teardown where app is public expects dns route and ingress removed and no access-app delete attempted`
   - `teardown where app is already none expects a no-op success`
   - `teardown where dns route removal fails expects ingress and access app left intact`
   - `teardown where ingress removal fails after the dns route is removed expects a clear partial-state error and the access app left intact`
   - `teardown where it succeeds expects state cleared to none`
2. `review` the *Cloudflare API call ordering* and *Rollback and partial-failure
   semantics* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: remote-access:set command wrapper `[tdd]`

The user-facing `dokku remote-access:set <app> <none|private|public>
[--policy <name>]`: validate args, dispatch to the right orchestrator, report
result. When the app is already in an *exposed* state and the target is a
*different* exposed state, `set` **normalizes through `none` first** (runs
`teardown`, then the target orchestrator) so a gate is never left stale — see
*The three states* → transitions. Thin wrapper over tested functions.

1. `write failing tests`:
   - `set where state is private expects the private orchestrator invoked`
   - `set where state is public expects the public orchestrator invoked`
   - `set where state is none expects teardown invoked`
   - `set where app is currently private and target is public expects teardown run before the public orchestrator`
   - `set where app is currently public and target is private expects teardown run before the private orchestrator`
   - `set where state is unrecognised expects a usage error and no orchestration`
   - `set where app does not exist expects a clear error`
   - `set where --policy given with private expects that override passed through`
   - `set where --policy given with public expects rejection (policy is meaningless without a gate)`
2. `review` the *The three states* and *Policy resolution* narrative sections.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: remote-access:report command wrapper `[tdd]`

`dokku remote-access:report <app>`: print current state and, when exposed, the
hostname / policy. Pure read of stored state.

1. `write failing tests`:
   - `report where app is none expects none reported`
   - `report where app is private expects private and the attached policy reported`
   - `report where app is public expects public reported`
   - `report where app does not exist expects a clear error`
2. `review` the *State storage* narrative section.
3. `implement the feature`. **As you implement, the moment you think of an
   untested case, add the test before continuing.**
4. `confirm all tests pass and that the test suite _completely_ covers all
   possible edge cases`.
5. `commit and then` proceed.

### feat: post-delete teardown trigger `[tdd]`

The `post-delete` trigger runs full teardown when a Dokku app is deleted, so
deleting an exposed app never leaves dangling Cloudflare DNS/Access/ingress.

1. `write failing tests`:
   - `post_delete where app was private expects full teardown invoked`
   - `post_delete where app was public expects full teardown invoked`
   - `post_delete where app was none expects a no-op`
   - `post_delete where teardown fails expects the failure surfaced, not swallowed`
2. `review` the *Cloudflare API call ordering* and *State storage* narrative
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
> `/docs/reviews/{MM}_{commit_hash}_response.md`; agreements → resolve and
> commit before starting this task.

Write the public README (install, the exact narrow token scopes as a headline,
the three states, the manual setup of reusable policies, usage examples, the
explicit scope boundary of what the plugin does and does not do). Add a
**manual integration-test checklist** covering what unit tests can't (real
Cloudflare zone: private host gated, public host open, teardown leaves nothing
dangling, the nginx origin hop). Note the intent to PR onto Dokku's community
plugin list. *Untestable chore.*

1. `review` the *Distribution*, *Credentials*, and *Integration testing —
   feasibility* narrative sections.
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
> With the release-docs Claude review resolved, STOP for a human review of
> overall release readiness — token-scope claims, the manual-test checklist, and
> the public-facing safety stance — before any public release/tagging.