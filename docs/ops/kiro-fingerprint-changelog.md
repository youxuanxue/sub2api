# Kiro CLI fingerprint alignment — changelog

Single rolling log of Kiro CLI fingerprint alignments produced by
`/tokenkey-kiro-fingerprint-alignment`. **Append one row per alignment.**

Kiro is the only client whose evidence mode is `wire_tls_http`: the real,
logged-in `kiro-cli` plus a mitm collector is the sole ground truth, across four
evidence lanes (TLS / HTTP / protocol / auth). Release metadata and version
strings never substitute for a bundle.

Convention:

- **Version-only drift** (wire HTTP identity moved, TLS runtime projection
  unchanged) → bump the single compile owner
  `backend/internal/pkg/kiro/constants.go` `DefaultKiroCLIVersion`, refresh
  `deploy/stage0/tk_canonical_kiro_cli.json` via `emit-profile`, add **one
  row here** and stop. Record the runtime digest so the next reader can tell at a
  glance whether a `tls_fingerprint_profiles` migration was required.
- **TLS runtime field change** (digest differs) → additionally add a forward
  migration projecting onto the same-named DB row. Never edit a published
  migration.

Raw capture bundles, token caches, pcaps and mitm logs are never committed.

## Log

| kiro-cli version | date (UTC) | type | runtime digest | note |
|---|---|---|---|---|
| 3.8.1 | 2026-12-03 | wire HTTP, version-only | `f8e00beb…` unchanged | Real logged-in CLI mitm bundle `20261203T123717Z`, three chat samples and nine ClientHellos; TLS / HTTP / protocol / auth lanes all valid. Only `md/appVersion-` moved 3.4.0 → 3.8.1. Generation returned the existing temporarily suspended account error; streaming headers were observed. Canonical runtime projection unchanged; no migration. Cleared macOS Gatekeeper quarantine on the Homebrew cask binary before capture. |
| 3.4.0 | 2026-11-18 | wire HTTP, version-only | `f8e00beb…` unchanged | Real logged-in CLI mitm bundle `20261118T031334Z`, three chat samples and nine ClientHellos; TLS / HTTP / protocol / auth lanes all valid. Only `md/appVersion-` moved 3.3.0 → 3.4.0. Generation returned the existing temporarily suspended account error; streaming headers were observed. Canonical runtime projection unchanged; no migration. |
| 3.3.0 | 2026-11-14 | wire HTTP, version-only | `f8e00beb…` unchanged | client-release-watch 3.3.0 > pin 3.2.1. Logged-in `kiro-cli 3.3.0 chat --no-interactive --v2`, three samples (bundle `20261114T154103Z`). `GenerateAssistantResponse` User-Agent only moved `md/appVersion-` 3.2.1 → 3.3.0; `aws-sdk-rust/1.6.0`, `api/codewhispererstreaming/0.1.19636`, `lang/rust/1.94.1` and `x-amz-user-agent` `m/F` are unchanged. TLS runtime digest matches the 3.2.1 profile, so no migration. Generation responses were suspended (`User ID is temporarily suspended`); streaming headers were still observed. |
| 3.2.1 | 2026-11-12 | wire HTTP, version-only | `f8e00beb…` unchanged | Issue #3167. Logged-in `kiro-cli 3.2.1 chat --no-interactive --v2`, nine ClientHellos across `runtime.us-east-1.kiro.dev`, `management.us-east-1.kiro.dev` and `q.us-east-1.amazonaws.com` (bundle `20261112T110352Z`). `GenerateAssistantResponse` User-Agent only moved `md/appVersion-` 3.1.0 → 3.2.1; `aws-sdk-rust/1.6.0`, `api/codewhispererstreaming/0.1.19636`, `lang/rust/1.94.1` and `x-amz-user-agent` `m/F` are unchanged. TLS runtime digest matches the 3.1.0 profile, so no migration. Generation responses were 403 `TEMPORARILY_SUSPENDED`; streaming headers were still observed. Management (`api/kirocontrolplanebearer`) and telemetry (`api/codewhispererruntime`) are not the compile owner. Closes #3167. |
| 3.1.0 | 2026-11-06 | wire HTTP, version-only | `f8e00beb…` unchanged | Issue #3079. Logged-in `kiro-cli 3.1.0 chat --no-interactive --v2`, nine ClientHellos across `runtime.us-east-1.kiro.dev`, `management.us-east-1.kiro.dev` and `q.us-east-1.amazonaws.com`. `GenerateAssistantResponse` User-Agent only moved `md/appVersion-` 3.0.0 → 3.1.0; `aws-sdk-rust/1.6.0`, `api/codewhispererstreaming/0.1.19636`, `lang/rust/1.94.1` and `x-amz-user-agent` `m/F` are unchanged. TLS runtime digest matches the 3.0.0 profile, so no migration. Generation responses were 403 because the local user is temporarily suspended; the streaming headers were still observed. A 200 on the management control plane uses `api/kirocontrolplanebearer` and is not the compile owner. |
| 3.0.0 | 2026-11-04 | wire HTTP + TLS | `f8e00beb…` | Issue #3042. Logged-in `kiro-cli 3.0.0 chat --v2`, three ClientHellos to `runtime.us-east-1.kiro.dev`. `GenerateAssistantResponse` User-Agent is `aws-sdk-rust/1.6.0 ua/2.1 api/codewhispererstreaming/0.1.19636 os/macos lang/rust/1.94.1 md/appVersion-3.0.0 app/AmazonQ-For-CLI`; `x-amz-user-agent` keeps `m/F`. TLS runtime projection changed: curves and key share now include group 4588, and the signature set grew. Generation responses were 403 `TEMPORARILY_SUSPENDED`, so the stock four-lane success gate did not pass; request headers and ClientHello were observed. Forward migration `tk_108`. |
| 2.37.0 | 2026-10-31 | wire HTTP, version-only | `97340b4d…` unchanged | Issue #2998; real logged-in CLI mitm bundle stamp `20261031T025750Z` (`capture --samples 3`), all four evidence lanes valid. Only `md/appVersion-` moved from 2.36.0; `aws-sdk-rust/1.3.10`, `api/codewhispererruntime/0.1.10231`, `lang/rust/1.94.1` and the TLS runtime projection are unchanged. No migration is required. |
| 2.36.0 | 2026-10-30 | wire HTTP, version-only | `97340b4d…` unchanged | Issue #2987; real logged-in CLI mitm bundle stamp `20261030T060715Z` (`capture --samples 3`), all four evidence lanes valid. Only `md/appVersion-` moved from 2.35.1; `aws-sdk-rust/1.3.10`, `api/codewhispererruntime/0.1.10231`, `lang/rust/1.94.1` and the TLS runtime projection are unchanged. No migration is required. |
| 2.35.1 | 2026-10-28 | wire HTTP, version-only | `97340b4d…` unchanged | Issue #2954 signaled upstream 2.35.0 over pin 2.34.2; live Mac already on **2.35.1** (`kiro-cli --version`). Real mitm bundle stamp `20261028T054907Z` (`capture --samples 3`); all four evidence lanes valid. Only `md/appVersion-` moved — `aws-sdk-rust/1.3.10`, `api/codewhispererruntime/0.1.10231`, `lang/rust/1.94.1` unchanged. TLS runtime projection digest identical before/after (observed ClientHello extension-order/JA3 churn is rustls `shuffle_extensions`, not semantic drift), so **no migration was needed**. Closes #2954. |
| 2.34.2 | 2026-10-27 | wire HTTP, version-only | `97340b4d…` unchanged | Issue #2937 signaled upstream 2.34.1 over pin 2.34.0; live `kiro-cli update` on a logged-in Mac Builder ID install landed **2.34.2**. Real mitm bundle stamp `20261027T080349Z` (`capture --samples 3`); all four evidence lanes valid. Only `md/appVersion-` moved — `aws-sdk-rust/1.3.10`, `api/codewhispererruntime/0.1.10231`, `lang/rust/1.94.1` unchanged. TLS runtime projection digest identical before/after (observed ClientHello extension-order/JA3 churn is rustls `shuffle_extensions`, not semantic drift), so **no migration was needed**. Closes #2937. |
| 2.34.0 | 2026-10-25 | wire HTTP, version-only | `97340b4d…` unchanged | 2.33.1 → 2.34.0 from a real logged-in `kiro-cli` + mitm bundle; all four evidence lanes valid. Only `md/appVersion-` moved — `aws-sdk-rust/1.3.10`, `api/codewhispererruntime/0.1.10231`, `lang/rust/1.94.1` unchanged. TLS runtime projection digest identical before/after (the `observed` churn is rustls per-ClientHello extension permutation, not semantic drift), so **no migration was needed**. Also closed a gate blind spot: `check` validated four lanes but computed its exit code from the TLS projection alone, so this very bundle's `md/appVersion-2.34.0` against pin `2.33.1` reported `aligned`/0; `http_identity_drift` now reconciles wire HTTP identity against the compile owner (drift → 1, unparsable UA or missing owner → 3, never `aligned`). Closes #2883. |
