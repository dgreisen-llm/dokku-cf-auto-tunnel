# Response to code review `01_d0a01e6`

## Agreed and fixed

| ID | Fix |
|----|-----|
| **C1** | `ListAccessApps` decodes `policies` into `PolicyIDs` (`access_decode.go` + HTTP test). `policyDrift` no longer treats missing attachments as drift. |
| **M1** | `phase2Included` keeps already-in-ingress private hosts in the phase-2 PUT when only a policy re-apply failed; new private hosts still require phase-1 success. Regression test added. |
| **m1** | `readStoreSource` enforces mode `0600` on `API_TOKEN` store files. |
| **m2** | Root ownership enforced on **production** paths only (`/var/lib/dokku/...`); temp dirs in unit tests skip the uid check so CI/dev users are not blocked. |
| **m3** | `ListAccounts` uses `paginate`. |
| **m4** | Removed duplicate busy message from `runReconcile`; callers print once via `%v`. |
| **nits** | Reject `--policy` on `none`; `config get` annotates store source; `dnsRecordHost` lowercases. |

## Push-back / deferred

| Item | Position |
|------|----------|
| **nit: drop `Name` from `CreateAccessAppRequest`** | **Deferred.** The field is redundant with `Hostname` today but documents intent at call sites (`FormatAccessAppName` at marshaller). Removing it is a cosmetic API churn with no runtime benefit; can do in a dedicated cleanup if desired. |
| **Per-app GET when list omits `policies`** | **Deferred for v1.** We decode policies from the list response (Cloudflare’s usual shape) and treat omitted attachments as “unknown, not drift” to avoid C1. If production tokens see list responses without `policies`, we can add a targeted GET in `QueryActual` in a follow-up. |
