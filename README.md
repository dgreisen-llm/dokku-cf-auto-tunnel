# dokku-cf-auto-tunnel

Selectively expose Dokku apps through a **remotely-managed** Cloudflare Tunnel,
with optional Cloudflare Access gating, in three states: `none`, `private`, and
`public`. One Go binary (`cf-auto-tunnel`) reconciles the full desired set against
Cloudflare on every run — idempotent, self-healing, no persisted tool state.

## Narrow token scope (headline)

Create a Cloudflare API token with **only** these permissions:

| Permission | Why |
|------------|-----|
| Access: Apps and Policies — Edit | Create/delete Access apps; attach reusable policies by UUID |
| DNS — Edit | Create/delete CNAME routes with ownership comments |
| Zone — Read | Resolve zone IDs from hostnames |
| Cloudflare Tunnel — Edit | `PUT` tunnel ingress via the configurations API |

Nothing else. Credentials live in plugin-global config (file or Dokku store), never
in app env vars.

## Prerequisite: remotely-managed tunnel

This plugin manages tunnel **ingress through the Cloudflare API**, not a local
`/etc/cloudflared/config.yml`. Your tunnel must be **remotely managed** (default for
dashboard-created tunnels). Locally-managed tunnels must be migrated before install.

In Zero Trust → Networks → Tunnels, confirm the tunnel shows remote/configuration
management via the dashboard (not “locally configured” ingress only).

## Install

1. Clone or download this repository as the Dokku plugin:

   ```bash
   sudo mkdir -p /var/lib/dokku/plugins/available
   sudo git clone https://github.com/dgreisen-llm/dokku-cf-auto-tunnel.git \
     /var/lib/dokku/plugins/available/cf-auto-tunnel
   dokku plugin:install cf-auto-tunnel
   ```

2. Install the cross-compiled binary for your architecture into
   `/var/lib/dokku/plugins/available/cf-auto-tunnel/bin/cf-auto-tunnel`
   (from GitHub Releases when published, or `GOOS=linux GOARCH=amd64 go build -o … ./cmd/cf-auto-tunnel`).

3. Allow the `dokku` user to read root-only plugin config. Dokku runs hooks as
   `dokku`, but the config file must be mode `0600` root-owned, so the plugin
   wrapper escalates with passwordless sudo:

   ```bash
   sudo tee /etc/sudoers.d/dokku-cf-auto-tunnel <<'EOF'
   dokku ALL=(root) NOPASSWD: /var/lib/dokku/plugins/available/cf-auto-tunnel/bin/cf-auto-tunnel
   EOF
   sudo chmod 0440 /etc/sudoers.d/dokku-cf-auto-tunnel
   ```

   Without this, post-create / set / reconcile hooks exit non-zero and never run
   the reconciler (you will see `sudo: a password is required` in Dokku logs).

4. Configure plugin-global settings using **one** source per key (never both):

   **Option A — config file** (Ansible-friendly), mode **exactly `0600`**, root-owned:

   `/var/lib/dokku/data/cf-auto-tunnel/config`

   ```bash
   TUNNEL_ID=<uuid>
   API_TOKEN=<narrow token>
   ACCOUNT_ID=<optional; introspected if omitted>
   DEFAULT_POLICY_UUID=<required if any app is private without per-app policy>
   LOCK_PATH=/var/run/cf-auto-tunnel.lock
   ```

   The binary **refuses to start** if this file is readable by group or world.

   **Option B — Dokku plugin properties:**

   ```bash
   dokku cf-auto-tunnel:config:set TUNNEL_ID <uuid>
   dokku cf-auto-tunnel:config:set API_TOKEN <token>
   dokku cf-auto-tunnel:config:set DEFAULT_POLICY_UUID <policy-uuid>
   ```

5. Create reusable Access policies once in the Cloudflare dashboard (e.g. `household`).
   This tool **references** policies by name or UUID; it does not edit policy membership.

## The three states

| State | Meaning |
|-------|---------|
| `none` | LAN-only (default). Host absent from reconcile desired set. |
| `private` | Tunnel route + DNS + Cloudflare Access app (reusable policy). |
| `public` | Tunnel route + DNS, no Access gate. |

Reconciliation is always **full-set**: gather every app’s desired hostnames, diff against
owned Cloudflare state, apply in three phases around one tunnel ingress `PUT` (gates
before routes before DNS on the way up; reverse on the way down). Re-run safe anytime.

## Usage

```bash
# Expose an app (does not rebuild the app — uses config:set --no-restart)
dokku cf-auto-tunnel:set myapp private
dokku cf-auto-tunnel:set myapp private --policy household
dokku cf-auto-tunnel:set myapp public
dokku cf-auto-tunnel:set myapp none

# Read state
dokku cf-auto-tunnel:report myapp
dokku cf-auto-tunnel:report

# Plugin-global config
dokku cf-auto-tunnel:config:set TUNNEL_ID <uuid>
dokku cf-auto-tunnel:config:get API_TOKEN
dokku cf-auto-tunnel:config

# Manual full reconcile
dokku cf-auto-tunnel:reconcile
```

**Multi-host** — one app, several hostnames:

```bash
dokku config:set --no-restart myapp CF_AUTO_TUNNEL_HOST=a.example.com,b.example.com
dokku cf-auto-tunnel:set myapp private
```

Per-app keys (via `dokku config`, not plugin config):

- `CF_AUTO_TUNNEL_STATE` — `none|private|public`
- `CF_AUTO_TUNNEL_POLICY` — optional policy name or UUID (`private` only)
- `CF_AUTO_TUNNEL_HOST` — optional comma-separated hostnames (default: first `dokku domains` entry)

## Ownership warning

On every reconcile, `cf-auto-tunnel` owns:

- DNS records it created (`comment` prefix `managed-by:cf-auto-tunnel`)
- Access apps (`name` prefix `[cf-auto-tunnel] `)
- **The tunnel’s entire ingress list** (dashboard or CLI edits are overwritten)

Present-but-not-desired **owned** resources are removed. Foreign DNS on a desired
hostname causes a **loud per-host failure** — never overwrite.

**Self-healing limits:** if an Access app’s policy was manually detached and the
list API returns an empty `policies` array, reconcile treats policy attachment as
unknown and does not re-attach (availability gap, not exposure). Policy drift is
re-applied only when the list response includes policy IDs that differ from desired.

## What this tool does not do

- Install or run `cloudflared` (assumed already connected to your tunnel)
- Provision the tunnel or edit Access **policy membership**
- DockFlare-style email, Workers, R2, or broad account administration

## Manual integration-test checklist

Run against a real test zone and Dokku host (not CI):

- [ ] `private` app: Access challenge before origin; origin reachable after policy
- [ ] `public` app: reachable without Access
- [ ] `none` / removed app: DNS, Access app, and ingress entry pruned after reconcile
- [ ] Unowned DNS on desired hostname: reconcile fails that host; record untouched
- [ ] `CF_AUTO_TUNNEL_HOST` with two hostnames: two Access apps + two DNS records
- [ ] Origin serves via Dokku nginx (`http://localhost:80` hop)
- [ ] Second concurrent `dokku cf-auto-tunnel:reconcile`: exits busy naming holding PID
- [ ] Tunnel configurations `PUT` round-trip visible in dashboard ingress list
- [ ] Config file mode not `0600`: binary refuses with clear error
- [ ] After `dokku apps:create`, post-create trigger runs reconcile (sudoers installed)

## Development

```bash
./bin/install-git-hooks   # optional: pre-commit runs bin/lint + go test ./...
./bin/lint
go test ./...
```

## Names

- **`dokku-cf-auto-tunnel`** — Git repository (`github.com/dgreisen-llm/dokku-cf-auto-tunnel`).
- **`cf-auto-tunnel`** — Dokku plugin directory on disk (`plugins/available/cf-auto-tunnel`),
  binary name, and Cloudflare ownership namespace.

## Community plugin list

We intend to submit this plugin to the [Dokku community plugin list](https://github.com/dokku/dokku/wiki/Plugins).

## License

MIT — see [LICENSE](LICENSE).
