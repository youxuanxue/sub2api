# Antigravity fingerprint changelog

One line per alignment. The canonical truth is the Go constants in
`backend/internal/pkg/antigravity/` (oauth.go / client.go / request_transformer.go) —
this file is just the human-readable history of when each value moved and why.

Capture tool: `ops/antigravity/capture-antigravity-fingerprint.sh` — default path reads
locally installed `agy --version` (static owner, like Codex). Optional mitmproxy of
`agy --print` for HTTP body/ideType regression. Antigravity's load-bearing fingerprint
is HTTP (UA version and structured identity, body `userAgent`, ideType metadata); JA3 is non-load-bearing.

Drift-fix recipe (see the `tokenkey-antigravity-fingerprint-alignment` skill):
- UA version bump (most common): edit `DefaultUserAgentVersion` in `oauth.go` +
  the `GetUserAgent()` assertion in `oauth_test.go`, add a row below. Hot-push
  without release via the admin setting `antigravity_user_agent_version`.
- gl-node / ideType / metadata drift: edit the constant in `client.go` + its test.

| date (UTC) | UA version | type | change | note |
|---|---|---|---|---|
| 2026-12-03 | **1.5.23** | pure UA | `DefaultUserAgentVersion` 1.5.12 → 1.5.23 | `brew upgrade --cask antigravity-cli` 后本机 `agy --version` reports 1.5.23; static check confirms UA version alignment. HTTP format and non-version fields unchanged; no wire capture. |
| 2026-11-18 | **1.5.11** | pure UA | `DefaultUserAgentVersion` 1.5.10 → 1.5.11 | `brew upgrade --cask antigravity-cli` 后本机 `agy --version` reports 1.5.11; static check confirms UA version alignment. HTTP format and non-version fields unchanged; no wire capture. |
| 2026-11-20 | **1.5.12** | pure UA | `DefaultUserAgentVersion` 1.5.11 → 1.5.12 | 本机 `agy --version` reports 1.5.12; static check confirms UA version alignment. HTTP format and non-version fields unchanged; no wire capture. |
| 2026-11-18 | **1.5.10** | version + CLI wire alignment | `DefaultUserAgentVersion` 1.5.6 → 1.5.10; replace simple UA with structured `aidev_client` / `cl=1023297289` / `auth_method=consumer` identity | Official Linux x64 agy wire at 07:44 UTC (account 233) established `antigravity/cli/1.5.10 (aidev_client; os_type=linux; arch=amd64; cl=1023297289; auth_method=consumer)`. Local macOS 1.5.10 binary corroborates the structured UA builder and build CL. Runtime keeps the intentional darwin/arm64 pin. Parser now reads structured OS/arch correctly and gates same-version identity/CL/auth drift, with historical-UA compatibility. Retried official CLI on prod app-cand using recently serving accounts 291 (09:47:51 UTC, proxy 19) and 244 (09:48:29 UTC, proxy 21): respectively 10/9 requests, 7/9 completed responses, all 403 `PERMISSION_DENIED` for `serviceusage.services.use` on `aicode-consumers`. These credentials were healthy for gateway serving; that does not establish CLI project eligibility. No generation request was emitted; stopped account retries after the same rejection across three accounts. `loadCodeAssist` ideType=`ANTIGRAVITY` and UA confirmed; observed requests omit `X-Goog-Api-Client` and send `X-Goog-User-Project: aicode-consumers` (not copied into runtime). Body `userAgent`, ideName, platform, pluginType and generation/privacy-settings coverage remain unverified; bundle check remains incomplete. Temporary credentials and isolated CLI state removed; no production configuration changes. |
| 2026-11-12 | **1.5.6** | pure UA | `DefaultUserAgentVersion` 1.5.1 → 1.5.6 | `brew upgrade --cask antigravity-cli` 后本机 `agy --version` reports 1.5.6; static check confirms UA version alignment. HTTP format and non-version fields unchanged; no wire capture or production hot-push. Resolves #3166 on merge. |
| 2026-11-06 | **1.5.1** | pure UA | `DefaultUserAgentVersion` 1.4.12 → 1.5.1 | `brew install --cask antigravity-cli` 后本机 `agy --version` reports 1.5.1; static check confirms UA version alignment. HTTP format and non-version fields unchanged; no wire capture or production hot-push. Resolves #3078 on merge. |
| 2026-10-30 | **1.4.10** | pure UA | `DefaultUserAgentVersion` 1.4.9 → 1.4.10 | Installed `agy --version` reports 1.4.10; static check confirms UA version alignment. HTTP format and non-version fields unchanged; no wire capture or production hot-push. Resolves #2986 on merge. |
| 2026-10-31 | **1.4.12** | pure UA | `DefaultUserAgentVersion` 1.4.10 → 1.4.12 | `brew upgrade --cask antigravity-cli` 后本机 `agy --version` reports 1.4.12; static check confirms UA version alignment. HTTP format and non-version fields unchanged; no wire capture or production hot-push. Resolves #2997 on merge. |
| 2026-10-19 | **1.4.2** | pure UA | `DefaultUserAgentVersion` 1.4.0 → 1.4.2 | Local `agy --version` ground truth; HTTP UA format unchanged. Closes #2711. |
| 2026-10-17 | **1.4.0** | pure UA | `DefaultUserAgentVersion` 1.3.6 → 1.4.0 | Local `agy --version` ground truth; HTTP UA format unchanged. Closes #2684. |
| 2026-10-16 | **1.3.6** | pure UA | `DefaultUserAgentVersion` 1.3.5 → 1.3.6 | Local `agy --version` ground truth; HTTP UA format unchanged. Closes #2661. |
| 2026-10-15 | **1.3.5** | pure UA | `DefaultUserAgentVersion` 1.3.4 → 1.3.5 | Local `agy --version` ground truth; HTTP UA format unchanged. Closes #2639. |
| 2026-09-18 | **1.2.2** | **tls seed** | seed `tk_canonical_antigravity_cli` from real `agy` ClientHello via mitm `tls_clienthello` (5 identical samples; ja3_hash=`03117a8ed39ef02427ebbc39f121275c`; X25519MLKEM768 key_share). Wiring resolves by name for Antigravity OAuth egress. | Local capture; agy not logged in — SNI was unleash/playwright hosts (TLS identity host-independent). |
| 2026-09-10 | **1.2.0** | pure UA | `DefaultUserAgentVersion` 1.1.27 → 1.2.0 | Local `agy --version` ground truth; HTTP UA format unchanged. Closes #2086. |
| 2026-09-06 | **1.1.27** | pure UA | `DefaultUserAgentVersion` 1.1.26 → 1.1.27 | Local `agy --version` ground truth; HTTP UA format unchanged. Closes #2014. |
| 2026-09-04 | **1.1.26** | pure UA | `DefaultUserAgentVersion` 1.1.19 → 1.1.26 | Local `agy --version` ground truth; HTTP UA format unchanged. |
| 2026-06-10 | 1.23.2 | baseline | — | capture toolchain added; `DefaultUserAgentVersion=1.23.2`, body `userAgent="antigravity"`, ideType=`ANTIGRAVITY`, `X-Goog-Api-Client=gl-node/22.21.1`. No real-IDE capture yet (IDE not installed locally). |
| 2026-06-11 | 1.23.2 | toolchain-verify | — | First real-client capture via the **Antigravity CLI** (`agy` 1.0.7, Go) through mitmproxy→gost, not the IDE. Confirms body `userAgent="antigravity"` ✓ and ideType=`ANTIGRAVITY` ✓. CLI is a distinct client from the IDE the baseline mirrors: UA `antigravity/cli/1.0.7 darwin/arm64`, no `gl-node` header (Go, not Node), endpoint `daily-cloudcode-pa.googleapis.com`. No baseline change — IDE remains the mimic target; see skill § "用 Antigravity CLI（`agy`）采集" for the Go-CLI login-keychain trust path. |
| 2026-06-12 | 1.23.2 | ide-validate | — | Installed the real **Antigravity IDE 2.0.11** and validated the IDE-targeted constants **without an on-wire capture** (its Go `language_server` direct-dials Google, bypassing every HTTP proxy — proxy-env mitm cannot intercept it; only a system TUN can, which is heavy). The IDE's own spawn command is authoritative: `language_server --override_user_agent_name antigravity --subclient_type hub --override_ide_version 2.0.11 --cloud_code_endpoint https://daily-cloudcode-pa.googleapis.com`. Validation: TK's UA *format* `antigravity/%s windows/amd64` is **correct** (no `/cli/` segment, unlike the CLI); `gl-node/22.21.1`, ideType/ideName, `PLATFORM_UNSPECIFIED`, pluginType all confirmed present in the real `language_server` binary. **Only drift = the version**: TK's `1.23.2` is the binary's un-overridden default; the shipping IDE puts `2.0.11` on the wire via `--override_ide_version` (= app version, changes every IDE auto-update). **No constant bump** — operators track the shipping version via the admin hot-push `antigravity_user_agent_version`, not a compiled change that would diverge from upstream for a moving target. |
| 2026-06-13 | **2.0.11** | **align (on-wire)** | UA `antigravity/%s windows/amd64` → `antigravity/hub/%s windows/amd64`; `DefaultUserAgentVersion` 1.23.2 → 2.0.11; **remove** `gl-node/22.21.1` from `setUserSettings`/`fetchUserInfo` | **First real on-wire IDE capture** (IDE 2.0.11 → mitmproxy → sing-box → SG-trojan → Google, via ClashX TUN to catch `language_server`'s direct dial). **36 byte-identical requests across 7 endpoints incl. 13 `streamGenerateContent`**, all `antigravity/hub/2.0.11 darwin/arm64`. This **corrects the 2026-06-12 spawn-args guess**: the UA *does* carry a `/hub/` subclient segment (spawn `--subclient_type hub`), which the baseline format was missing — only on-wire revealed it. And the real IDE sends **no** `X-Goog-Api-Client` on `setUserSettings`/`fetchUserInfo` @ daily-cloudcode-pa, so TK's pinned `gl-node/22.21.1` there was fingerprint noise → removed. Confirmed unchanged: body `userAgent="antigravity"`, ideType=`ANTIGRAVITY`. Not changed (open): `platform` (real IDE sends real host `DARWIN_ARM64`; TK keeps `PLATFORM_UNSPECIFIED` consistent with the pinned `windows/amd64` story — needs a Windows-host capture to pick the right enum); `pluginType` not observed on captured endpoints. os/arch stays pinned `windows/amd64` (host-independent). |
| 2026-06-29 | **2.2.1** | **align (release-watch)** | `DefaultUserAgentVersion` 2.0.11 → 2.2.1 | Homebrew cask antigravity 2.2.1 per client-release-watch #1060; version-only bump (HTTP UA format unchanged). Prefer admin hot-push for future IDE auto-updates. Layer 2 on-wire capture pending. |
| 2026-06-29 | **2.2.1** | **spawn-validate** | — | `validate-antigravity-spawn.sh capture` on live IDE: `language_server --override_ide_version 2.2.1 --subclient_type hub --override_user_agent_name antigravity` matches TK constants (no mitm). Bundle: `docs/evidence/fingerprint/antigravity-spawn-20260629.json`. |
| 2026-07-15 | **2.3.0** | **package-validate** | `DefaultUserAgentVersion` 2.2.1 → 2.3.0 | Official macOS release package reports `CFBundleShortVersionString=2.3.0`; its `language_server` retains the `override_ide_version`, `subclient_type`, and `override_user_agent_name` identity flags. Version-only bump; no non-version constant changed. |
| 2026-07-20 | **2.3.1** | **package-validate** | `DefaultUserAgentVersion` 2.3.0 → 2.3.1 | Official Google-notarized macOS package (`sha256:841714173d20026d1865ea3efbe04406dfeccdda44b3eb1f2c465216bc0786b8`) reports `CFBundleShortVersionString=2.3.1`; `app.asar` still passes `app.getVersion()` through `--override_ide_version` and retains the `hub` subclient and `antigravity` name flags. Version-only bump; no non-version constant changed. |
| 2026-07-27 | **2.4.2** | **package-validate** | `DefaultUserAgentVersion` 2.3.1 → 2.4.2 | Homebrew cask antigravity 2.4.2 per client-release-watch; Antigravity IDE not installed locally — version-only bump from official cask metadata. HTTP UA format unchanged (`antigravity/hub/%s windows/amd64`). Layer 2 on-wire capture pending. |
| 2026-07-29 | **2.4.3** | **package-validate** | `DefaultUserAgentVersion` 2.4.2 → 2.4.3 | Homebrew cask antigravity 2.4.3 per client-release-watch; version-only bump from official cask metadata. HTTP UA format unchanged. Layer 2 on-wire capture pending. |
| 2026-08-09 | **2.6.0** | **package-validate** | `DefaultUserAgentVersion` 2.4.3 → 2.6.0 | Homebrew cask antigravity 2.6.0 per client-release-watch #1591; version-only bump from official cask metadata. HTTP UA format unchanged. Layer 2 on-wire capture pending. |
| 2026-08-12 | **2.7.1** | **package-validate** | `DefaultUserAgentVersion` 2.6.0 → 2.7.1 | Homebrew cask antigravity 2.7.1 per client-release-watch #1624; version-only bump from official cask metadata. HTTP UA format unchanged. Layer 2 on-wire capture pending. Closes #1624. |
| 2026-08-13 | **2.8.0** | **spawn-validate** | `DefaultUserAgentVersion` 2.7.1 → 2.8.0 | Real Antigravity IDE 2.8.0 launched `language_server` with `--override_ide_version 2.8.0`, `--subclient_type hub`, and `--override_user_agent_name antigravity`. Version-only bump; established on-wire HTTP format and constants remain unchanged. |
| 2026-08-19 | **2.8.1** | **spawn-validate** | `DefaultUserAgentVersion` 2.8.0 → 2.8.1 | Real Antigravity IDE 2.8.1 launched `language_server` with `--override_ide_version 2.8.1`, `--subclient_type hub`, and `--override_user_agent_name antigravity`. Version-only bump; established on-wire HTTP format and constants remain unchanged. Closes #1664. |
| 2026-08-23 | **1.1.19** | **align (cli-only)** | UA `antigravity/hub/%s windows/amd64` → `antigravity/cli/%s darwin/arm64`; `DefaultUserAgentVersion` 2.8.1 → 1.1.19; remove IDE spawn-validate tooling | **Mimic target switched to Antigravity CLI (`agy`) only.** Release watch tracks `brew install --cask antigravity-cli`. Version owner = `agy --version`. IDE `language_server` / `validate-antigravity-spawn.sh` removed from alignment path. Closes #1772. |
| 2026-09-13 | **1.2.2** | pure UA | `DefaultUserAgentVersion` 1.2.0 → 1.2.2 | 本机 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2149。 |
| 2026-09-19 | **1.2.7** | pure UA | `DefaultUserAgentVersion` 1.2.2 → 1.2.7 | 本机升级后的 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2235。 |
| 2026-09-23 | **1.2.9** | pure UA | `DefaultUserAgentVersion` 1.2.7 → 1.2.9 | 本机升级后的 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2282。 |
| 2026-09-25 | **1.2.11** | pure UA | `DefaultUserAgentVersion` 1.2.9 → 1.2.11 | 本机升级后的 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2320。 |
| 2026-09-28 | **1.2.12** | pure UA | `DefaultUserAgentVersion` 1.2.11 → 1.2.12 | 本机升级后的 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2359。 |
| 2026-09-30 | **1.2.13** | pure UA | `DefaultUserAgentVersion` 1.2.12 → 1.2.13 | 本机升级后的 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2395。 |
| 2026-10-01 | **1.2.14** | pure UA | `DefaultUserAgentVersion` 1.2.13 → 1.2.14 | 本机升级后的 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2416。 |
| 2026-10-03 | **1.2.15** | pure UA | `DefaultUserAgentVersion` 1.2.14 → 1.2.15 | 本机升级后的 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。 |
| 2026-10-06 | **1.2.17** | pure UA | `DefaultUserAgentVersion` 1.2.15 → 1.2.17 | 官方 cask tarball `1.2.17-6683332533157888` sha256 与 Homebrew formula 一致；本机 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2441。 |
| 2026-10-07 | **1.3.0** | pure UA | `DefaultUserAgentVersion` 1.2.17 → 1.3.0 | 本机升级后的 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据。关联 #2457。 |

- 2026-10-08: bump DefaultUserAgentVersion 1.3.0 → 1.3.1 (agy --version ground truth; issue #2478).

- 2026-10-09: bump DefaultUserAgentVersion 1.3.1 → 1.3.2（本机 Homebrew 升级后 `agy --version` 静态验证；关联 #2502；本次未采集 wire 证据）。

- 2026-10-11: bump DefaultUserAgentVersion 1.3.2 → 1.3.3（本机 Homebrew 升级后 `agy --version` 静态验证；关联 #2544；本次未采集 wire 证据）。

- 2026-10-13: bump DefaultUserAgentVersion 1.3.3 → 1.3.4（本机 Homebrew 升级后 `agy --version` 静态验证；本次未采集 wire 证据）。

- 2026-10-21: bump DefaultUserAgentVersion 1.4.2 → 1.4.3（本机 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据；关联 #2756）。

- 2026-10-22: bump DefaultUserAgentVersion 1.4.3 → 1.4.4（本机 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据；关联 #2774）。

- 2026-10-23: bump DefaultUserAgentVersion 1.4.4 → 1.4.6（本机 Homebrew 升级后 `agy --version` 静态验证；中间未观察到本机 1.4.5；UA 格式不变，本次未采集 wire 证据；关联 #2848）。

- 2026-10-25: bump DefaultUserAgentVersion 1.4.6 → 1.4.7（`brew upgrade --cask antigravity-cli` 后本机 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据；关联 #2882）。

- 2026-10-28: bump DefaultUserAgentVersion 1.4.7 → 1.4.8（`brew upgrade --cask antigravity-cli` 后本机 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据；关联 #2953）。

- 2026-10-29: bump DefaultUserAgentVersion 1.4.8 → 1.4.9（`brew upgrade --cask antigravity-cli` 后本机 `agy --version` 静态验证；UA 格式不变，本次未采集 wire 证据；关联 #2969）。

- no-web-impact: fingerprint version pins only; no WebUI/API contract change.

- 2026-12-05: bump `DefaultUserAgentVersion` 1.5.23 → 1.5.24 after `agy --version` reported 1.5.24. The static UA owner changed only its version; the MITM run captured no `v1internal` request, so HTTP body and non-version fields remain unverified.

- 2026-12-07: bump `DefaultUserAgentVersion` 1.5.24 → 1.5.25 after `agy --version` reported 1.5.25. Version-only static alignment; MITM again captured no `v1internal`, so HTTP body and non-version fields remain unverified.

- 2026-12-12: bump `DefaultUserAgentVersion` 1.5.25 → 1.5.29 after `agy --version` reported 1.5.29. Version-only static alignment; MITM wire capture not run this round, so HTTP body and non-version fields remain unverified.
