# Cloudflare API research — dokku-cf-auto-tunnel

Supporting research for the `dokku-cf-auto-tunnel` reconciler. Every fact the
plan's design rests on, with sources. **Researched May 2026.** The Cloudflare API
moves; treat this as a snapshot and re-verify the load-bearing items (flagged
**⚠ re-verify**) against live docs at build time, before pinning test fixtures.

Confidence is marked per fact:
- **[confirmed]** — read directly from Cloudflare's own docs (linked).
- **[confirmed-3p]** — corroborated by a reliable third party (e.g. a mature tool's
  docs) but worth a glance at the primary source.
- **[inferred]** — reasoned from adjacent facts, not directly stated; treat as a
  hypothesis to confirm.

---

## 1. API basics

- **[confirmed]** REST API v4, base `https://api.cloudflare.com/client/v4`, Bearer
  token auth. Pin the version explicitly in calls.
  Source: [Cloudflare API docs](https://developers.cloudflare.com/api/) ·
  [Fundamentals: make API calls](https://developers.cloudflare.com/fundamentals/api/how-to/make-api-calls/)

- **[confirmed]** Access applications and reusable policies are **account-scoped**
  (`/accounts/{account_id}/access/...`); DNS records are **zone-scoped**
  (`/zones/{zone_id}/dns_records`). The tool needs **both** an Account ID and a
  Zone ID.
  Sources: [List DNS records (zone-scoped)](https://developers.cloudflare.com/api/python/resources/dns/subresources/records/methods/list) ·
  [Access policies API (account-scoped)](https://developers.cloudflare.com/cloudflare-one/access-controls/policies/policy-management/)

---

## 2. Cloudflare Access — applications

- **[confirmed]** Create a self-hosted Access application:
  `POST /accounts/{account_id}/access/apps`, `type: "self_hosted"`.
  Source: [Access applications API reference](https://developers.cloudflare.com/api/resources/zero_trust/subresources/access/subresources/applications/) ·
  [Add web applications](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/)

- **[confirmed] ⚠ re-verify** Application domains use the **`destinations`** array,
  **not** the deprecated `self_hosted_domains`. For a tunnel-fronted public
  hostname:
  `"destinations": [{ "type": "public", "uri": "app1.example.com" }]`.
  `self_hosted_domains` support **ended 2025-11-21**; if provided it's interpreted
  as public destinations, and if `destinations` is provided `self_hosted_domains`
  is ignored.
  Source: [API deprecations — self_hosted_domains → destinations](https://developers.cloudflare.com/fundamentals/api/reference/deprecations/) ·
  [AccessApplication resource (destinations, app types)](https://www.pulumi.com/registry/packages/cloudflare/api-docs/accessapplication/)
  *(Re-verify the exact `destinations` object shape and whether `type: "public"` vs
  `"private"` is right for the tunnel+nginx model.)*

- **[confirmed]** Access is **deny-by-default**: a user must match an Allow policy
  to enter. (This is why gate-before-route ordering is safe — the gate denies all
  until a policy admits.)
  Source: [Access policies overview](https://developers.cloudflare.com/cloudflare-one/access-controls/policies/) ·
  [Create an Access application (deny-by-default note)](https://developers.cloudflare.com/learning-paths/clientless-access/access-application/create-access-app/)

### Ownership marker for Access apps

- **[confirmed]** Access apps have a **`name`** (set at create) and support
  **`tags`** (up to 25), but tags must be **pre-registered** as reusable components
  (`Zero Trust > Reusable components > Tags`, ≤35 alphanumeric chars) before they
  can be assigned, and are oriented at **App Launcher filtering**.
  Source: [Access application tags](https://developers.cloudflare.com/cloudflare-one/reusable-components/tags/)

- **[inferred]** Because tags need pre-registration and their **server-side
  list-filter** support is unconfirmed, the **safe, universal ownership marker is a
  reserved `name` prefix** (`[cf-auto-tunnel] <hostname>`, the binary's stable
  namespace), filtered **client-side** after listing all apps. Tags are an
  optional paid/Zero-Trust enhancement, not the baseline. *(Confirm at build
  time whether the List Access apps endpoint can filter by tag server-side; if
  it can, tags become a nicer option.)*

---

## 3. Cloudflare Access — reusable policies

- **[confirmed]** Reusable policies are a **first-class object** under
  `/accounts/{account_id}/access/policies` (create/list/get/delete). The
  per-application endpoint `/access/apps/{app_id}/policies` creates **legacy,
  application-scoped** policies — *not* what we want.
  Source: [Manage Access policies (reusable vs legacy; make_reusable)](https://developers.cloudflare.com/cloudflare-one/access-controls/policies/policy-management/) ·
  [Access policies API](https://developers.cloudflare.com/api/resources/zero_trust/subresources/access/subresources/policies/)

- **[confirmed]** Policies are referenced from an application **by UUID**, and a
  reusable policy can be attached to **multiple** applications (change once,
  propagates everywhere) — this is what makes "one `household` policy across all
  private hosts" work.
  Source: [Reusable policies announcement](https://blog.cloudflare.com/improved-support-for-private-applications-and-reusable-access-policies-with-cloudflare-access/) ·
  [Manage Access policies](https://developers.cloudflare.com/cloudflare-one/access-controls/policies/policy-management/)

- **[confirmed]** The policy **`id` is a UUID**; the `name` is a human label and is
  **not guaranteed unique**. Name→UUID resolution must fail loudly on >1 match.
  Source: [Access policies API (policy_id is a UUID, maxLength 36)](https://developers.cloudflare.com/api/resources/zero_trust/subresources/access/subresources/policies/)

- **[confirmed]** List policies for name→UUID:
  `GET /accounts/{account_id}/access/policies` returns objects with `id` + `name`.
  Source: [Access policies API](https://developers.cloudflare.com/api/resources/zero_trust/subresources/access/subresources/policies/)

- **[inferred] ⚠ re-verify** The exact **reference shape** by which an app carries
  its reusable policies (array of bare UUID strings vs array of
  `{id, precedence}` objects) on the create/update payload. **This is the single
  most likely thing to have drifted** — confirm against the live API before
  fixtures.

---

## 4. DNS records

### Ownership marker for DNS — the `comment` field

- **[confirmed]** DNS record **comments are available on ALL plans** (Free
  included). Character limit: **100 on Free**, 500 on Pro/Business/Enterprise. One
  comment per record.
  Source: [DNS features and plans (comments: Free Yes, limit 100)](https://developers.cloudflare.com/dns/reference/all-features/) ·
  [Record attributes reference](https://developers.cloudflare.com/dns/manage-dns-records/reference/record-attributes) ·
  [Comments & tags announcement (comments on all zone plans)](https://blog.cloudflare.com/dns-record-comments)

- **[confirmed]** DNS record **tags require a PAID plan** (Pro/Business/Enterprise;
  **not** Free). Name ≤32 chars, value ≤100, up to 20 per record.
  Source: [DNS features and plans (tags: Free No)](https://developers.cloudflare.com/dns/reference/all-features/) ·
  [DNSControl Cloudflare provider (tags require a paid plan)](https://docs.dnscontrol.org/provider/cloudflareapi)

- **[confirmed]** The **List DNS records** endpoint **filters by comment
  server-side**: `comment.startswith`, `comment.exact`, `comment.contains`,
  `comment.endswith`, `comment.present`, `comment.absent` (case-insensitive). A
  `match=all|any` parameter controls AND/OR across filters.
  Source: [List DNS records — comment filter params](https://developers.cloudflare.com/api/python/resources/dns/subresources/records/methods/list) ·
  [List DNS records (Go params)](https://developers.cloudflare.com/api/go/resources/dns/subresources/records/methods/list)

- **[confirmed]** DNS records can be **created with a `comment`** via
  `POST /zones/{zone_id}/dns_records`.
  Source: [Create DNS record (comment field)](https://developers.cloudflare.com/api/go/resources/dns/subresources/records/methods/create/) ·
  [Record attributes — add/edit via API](https://developers.cloudflare.com/dns/manage-dns-records/reference/record-attributes)

**Design consequence (recorded in the plan):** the ownership marker for DNS
is the **comment prefix** `managed-by:cf-auto-tunnel` (the binary's stable
namespace), set at create and used to filter the actual-state query. Because
the comment must be set atomically at creation and filtered server-side,
**the DNS route is created via the DNS API, not via `cloudflared tunnel
route dns`** (the CLI does not set a comment). This is why the token needs
`DNS:Edit`.

### Caveats

- **[confirmed]** Comments/tags only on **primary (full) zones** and **partial
  (CNAME) zones**.
  Source: [Record attributes — availability](https://developers.cloudflare.com/dns/manage-dns-records/reference/record-attributes)

- **[confirmed]** Comments are case-sensitive graphic Unicode; **no newline/CR**.
  Keep the ownership marker simple ASCII.
  Source: [Record attributes — comments reference](https://developers.cloudflare.com/dns/manage-dns-records/reference/record-attributes)

- **[inferred]** Foreign-record collision: if a desired hostname already has a DNS
  record **without** our ownership comment, the reconciler must fail that host and
  never overwrite. (This is a design decision, not a Cloudflare-imposed fact —
  there's no API safeguard; the tool enforces it by checking ownership before
  writing.)

---

## 5. Cloudflare Tunnel (cloudflared)

- **[confirmed]** A tunnel routes by an **ingress list** mapping public hostnames
  to local services, with a **mandatory catch-all `- service: http_status:404`**
  as the final entry, or `cloudflared` refuses to start.
  Source: [Tunnel ingress rules](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/configure-tunnels/local-management/configuration-file/) ·
  [Cloudflare Tunnel public hostnames](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/routing-to-tunnel/)

- **[confirmed]** Creating a hostname→tunnel route via CLI is
  `cloudflared tunnel route dns <tunnel> <hostname>`, which auto-creates the CNAME
  to `<tunnel-uuid>.cfargotunnel.com`. **We are NOT using this path** (it can't set
  the ownership comment); noted for completeness and because the tunnel itself is
  assumed pre-provisioned.
  Source: [cloudflared tunnel routing](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/routing-to-tunnel/dns/)

- **[confirmed]** Access **application must exist before** the public hostname is
  routable, or there's a window where the host is reachable ungated — Cloudflare's
  own guidance. (Drives the gate-before-door ordering.)
  Source: [Publish a self-hosted application (create Access app before route)](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/self-hosted-public-app/)

---

## 6. API token scope (minimum)

- **[confirmed]** The narrow token needs: **Access: Apps and Policies — Edit**
  (create/delete apps, attach policies, list policies), **DNS — Edit** (create/
  delete/list records with comments), **Zone — Read**. Nothing else. No
  `Tunnel:Write` (tunnel is pre-provisioned; routes go via DNS API).
  Source: [API token permissions reference](https://developers.cloudflare.com/fundamentals/api/reference/permissions/) ·
  [Access service tokens — required permissions examples](https://developers.cloudflare.com/cloudflare-one/access-controls/service-credentials/service-tokens/)

---

## 7. Response envelope (for the Go client)

- **[confirmed]** v4 responses wrap results as
  `{ "success": bool, "errors": [...], "messages": [...], "result": {...} }`.
  The Go client decodes this envelope and checks `success` / `errors` before using
  `result`.
  Source: [Create DNS record (response shape)](https://developers.cloudflare.com/api/go/resources/dns/subresources/records/methods/create/) ·
  [Cloudflare API conventions](https://developers.cloudflare.com/fundamentals/api/)

---

## 8. Build-time re-verification checklist (the ⚠ items)

Before pinning fixtures in the API-client and converge tasks, re-confirm against
live docs:

1. **Reusable-policy reference shape** on the Access-app create/update payload
   (UUID-string array vs `{id, precedence}` objects). *Most likely to have drifted.*
2. **`destinations` object shape** and the `public` vs `private` type choice for a
   tunnel+nginx-fronted hostname.
3. **DNS `comment` create + server-side filter** round-trip (create sets it; list
   `comment.startswith` returns it).
4. **Access apps list filtering** — whether tag-based server-side filtering exists
   (would beat the name-prefix convention) or the name-prefix client-side filter
   remains the safe marker.
5. **Account-scoped endpoint paths** for apps and policies unchanged.

---

## Source index

- Cloudflare API home — https://developers.cloudflare.com/api/
- Fundamentals / API conventions — https://developers.cloudflare.com/fundamentals/api/
- API token permissions — https://developers.cloudflare.com/fundamentals/api/reference/permissions/
- API deprecations (self_hosted_domains → destinations) — https://developers.cloudflare.com/fundamentals/api/reference/deprecations/
- Access applications API — https://developers.cloudflare.com/api/resources/zero_trust/subresources/access/subresources/applications/
- Access policies API — https://developers.cloudflare.com/api/resources/zero_trust/subresources/access/subresources/policies/
- Manage Access policies (reusable/legacy) — https://developers.cloudflare.com/cloudflare-one/access-controls/policies/policy-management/
- Reusable policies announcement — https://blog.cloudflare.com/improved-support-for-private-applications-and-reusable-access-policies-with-cloudflare-access/
- Access application tags — https://developers.cloudflare.com/cloudflare-one/reusable-components/tags/
- Publish self-hosted app (ordering) — https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/self-hosted-public-app/
- DNS record attributes (comments/tags) — https://developers.cloudflare.com/dns/manage-dns-records/reference/record-attributes
- DNS features & plans (availability matrix) — https://developers.cloudflare.com/dns/reference/all-features/
- DNS comments/tags announcement — https://blog.cloudflare.com/dns-record-comments
- List DNS records (comment filters) — https://developers.cloudflare.com/api/python/resources/dns/subresources/records/methods/list
- Create DNS record — https://developers.cloudflare.com/api/go/resources/dns/subresources/records/methods/create/
- Tunnel routing to DNS — https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/routing-to-tunnel/dns/
- DNSControl Cloudflare provider (tags paid-only corroboration) — https://docs.dnscontrol.org/provider/cloudflareapi
