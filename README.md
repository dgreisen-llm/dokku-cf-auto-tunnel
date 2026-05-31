# dokku-cf-auto-tunnel

Selectively expose Dokku apps through a Cloudflare Tunnel, with optional
Cloudflare Access gating, in three states: `none`, `private`, and `public`.

## Narrow token scope

This tool is designed to work with a **narrowly-scoped** Cloudflare API token
(Access Apps & Policies:Edit, DNS:Edit, Zone:Read, Cloudflare Tunnel:Edit —
nothing more). Full setup and usage documentation will follow as the project
is implemented.

## Names

- **`dokku-cf-auto-tunnel`** — this repository and the Dokku plugin directory
  installed at `/var/lib/dokku/plugins/available/dokku-cf-auto-tunnel/`.
- **`cf-auto-tunnel`** — the Go binary (`bin/cf-auto-tunnel` at install time)
  that owns Cloudflare resources under the `[cf-auto-tunnel]` and
  `managed-by:cf-auto-tunnel` namespaces.

## Development

Install the pre-commit hook (runs `bin/lint` and `go test ./...` before each commit):

```bash
./bin/install-git-hooks
```

## Status

Under active development. See `docs/plans/00_main.md` for the implementation plan.
