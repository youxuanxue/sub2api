---
title: Kiro Content Filter Outcome Contract
status: approved
approved_by: "user (implementation directive after root-cause review, 2026-07-21)"
approved_at: 2026-07-21
authors: [agent]
created: 2026-07-21
related_prs: [1398, 1407, 3448]
related_commits: []
---

# Kiro Content Filter Outcome Contract

## Root Cause

Kiro can return HTTP 200 AWS EventStream with
`metadataEvent.stopReason=CONTENT_FILTERED`, followed by usage events, but no
`assistantResponseEvent`. The gateway ignored `metadataEvent`, classified the
result as an opaque empty response, returned 502, and triggered account/edge
failover. PR #1398 only adds a fallback for a metered empty response; it does
not consume Kiro's authoritative terminal outcome.

## Approved Behavior

When Kiro reports `CONTENT_FILTERED` and no assistant text, reasoning, or tool
output was produced, the request is a non-retryable, client-owned content-filter
rejection:

| Client API | HTTP status | Error type/code |
| --- | --- | --- |
| `/v1/messages` | 400 | `invalid_request_error` |
| `/v1/chat/completions` | 400 | `content_filter_error` |
| `/v1/responses` | 400 | `content_filter` |

All three surfaces use the client message `Request was blocked by upstream
content filtering`. The outcome must not trigger account failover, account
cooldown, token refresh, or other account-health penalties.

The same outcome drops that session's sticky account binding and records a
one-shot exclusion of the account that was filtered, but only when the sticky
binding is missing or still points at the filtered account. If another turn
already rebound the session elsewhere, sticky state is left alone. Only the
next request in the session skips that account; the current request still
returns 400 and does not select again. The exclusion is session state, not an
account-health penalty.

If Kiro emits assistant text, reasoning, or tool output before the same stop
reason, the gateway preserves that output as a normal successful response. An
ordinary empty response without `CONTENT_FILTERED` retains the existing 502
failover behavior.

## Mirror Contract

The edge `/v1/messages` response carries the internal header
`X-TokenKey-Kiro-Outcome: content_filtered`. Prod trusts this header only for a
configured Kiro mirror stub, then maps it to the client-facing Chat Completions
or Responses error shape before failover and rate-limit handling. Relay logic
must not infer this outcome from mutable error text.

## Risk Boundaries

- No route, request schema, authentication, billing, quota, or persistent data
  shape changes.
- The change intentionally alters public error status and body only for the
  previously misclassified Kiro content-filter terminal outcome.
- Ops records the final 400 as P3 with `phase=request`, `error_owner=client`,
  and `error_source=client_request`, even if an earlier account attempt left
  upstream failover evidence. The content-filter outcome itself does not
  populate upstream error events or upstream status context.

## Verification

- Protocol parser callback receives `metadataEvent.stopReason`.
- Native non-streaming and streaming Kiro paths return the typed policy error
  without response bytes or failover wrapping.
- A filtered outcome with assistant output remains successful.
- A content-filter outcome clears a matching (or empty) session sticky binding and excludes that account for the next request only; a sticky binding already rebound to another account is preserved. The filtered request itself does not select another account.
- Native Chat Completions maps the typed error to 400.
- Kiro mirror Chat Completions and Responses map the trusted header to 400
  without retrying or penalizing the account.
- Messages, Chat Completions, and Responses error envelopes all classify as a
  client request error rather than a provider/platform fault.
- A prior failed account attempt does not override the final client ownership;
  its upstream evidence remains available for diagnosis.
- Ordinary empty EventStreams retain the existing 502 failover behavior.
