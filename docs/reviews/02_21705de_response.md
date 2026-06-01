# Response: review 02 (21705de)

## Disagreement

### m4 — fatal `config:get` exit-1 for `CF_AUTO_TUNNEL_STATE`

Not implemented as proposed. On Dokku 0.38 (Pi field-testing), **unset** optional
and state keys both return exit code 1 from `config:get`. Treating exit-1 on
`CF_AUTO_TUNNEL_STATE` as fatal would fail gather for every app without an
explicit state key — the normal `none` default. Splitting “optional only”
without a reliable unset discriminator (`config:exists` or stderr) would regress
the Pi fix.

**What we did instead:** document the tradeoff in `ConfigGet` and README; keep
exit-1 → empty for state (required for unset detection). Optional keys use the
same helper (`configGetOptional` alias) for clarity.

## Resolved

| ID | Action |
|----|--------|
| C1 | `phase2Included`: fail-closed on `phase1CreateAccess`; keep on failed policy re-apply only. Regression test for `public→private` + failed create. |
| M1 | `ParseDomainsReport` uses `strings.Fields`; fakes emit space-separated vhosts; multi-vhost test. |
| M2 | Colon-token strip in Go `main()`; libexec is privilege-only 2-line exec. |
| M3 | README install step + sudoers snippet; plan install path updated; integration checklist item. |
| m1 | README Names, CLAUDE.md, plan paths: repo `dokku-cf-auto-tunnel`, plugin dir `cf-auto-tunnel`. |
| m2 | README self-healing limit for empty `policies` list. |
| m3 | `ExitError` → `internal/marshal/dokkutest`; `RequiresRootOwnershipForTest` → `export_test.go`. |
| nits | `isDokkuExitCode` simplified; libexec `-u` comment; shared `ParseDomainsReport` in report. |
