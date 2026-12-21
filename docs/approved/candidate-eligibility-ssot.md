---
title: Candidate Eligibility SSOT
status: approved
approved_by: "feng (conversation approvals, 2026-09-07, 2026-09-08, 2026-09-09, 2026-09-10, 2026-09-22, 2026-10-09 stream/nonstream first-output split, 2026-10-09 universal stream first-output, 2026-10-10 retune 15s/30s cap 60, 2026-10-12 OpenAI-only first-output 30s/60s after 24h openai-only evidence, 2026-10-12 raise universal stream SSOT to 30s/60s after further review, 2026-10-12 OpenAI first-output 60s / high-effort 300s for large gpt-6.* compaction stalls, 2026-10-12 OpenAI standard 120s + compact/large-body force high-effort 300s after medium compact mis-kills, 2026-10-13 universal ordinary/complex first-output budgets approved as 120s/600s; Kiro fixed ordinary/high-latency request budgets approved by feng in the #2621 conversation; 2026-10-19 NewAPI Chat nonstream first-output default/host inject raised to 600, config max 900; 2026-10-19 OpenAI capacity-shed soft effective-priority demotion; 2026-10-20 all-platform load-aware fallback only after retaining usable affinity; user broadened #2749 beyond VolcEngine; 2026-10-26 NewAPI Chat first-output promotion classes aligned with OpenAI compact/large-body/high-reasoning strategy, numeric knobs remain platform-owned; 2026-10-28 attributable failures add 1000 effective priority each in a fixed 90-second window, capped at 10000; 2026-10-29 a route miss or unknown capability with no supported account is HTTP 400 unsupported_request, not the busy 429; 2026-10-29 an HTTP previous_response_id with no binding for this user is dropped and not pinned; 2026-10-29 the unbound pointer is also dropped on the first WebSocket frame, while later WebSocket delta turns stay fail-closed; 2026-11-06 replayable NewAPI Chat attempt budget raised to five attempts/four switches; 2026-11-06 NewAPI Chat streaming first-output override caps (standard and high-effort) raised from 60 to 600 to match the universal stream cap; 2026-11-06 OpenAI OAuth account-pressure 429 short model cooldown and storm failover budget approved as the high-priority fix in the issue-triage conversation (#3088); 2026-11-17 Antigravity OAuth missing project_id admission+status quarantine after hollow-active ops)"
created: 2026-09-07
revised_at: 2026-11-17
---

# Candidate Eligibility SSOT

## Approval and scope

The user approved converging on four existing owners in the 2026-09-07
conversation, with the instruction to implement this SSOT principle.
That approval authorized implementation only; merge and deployment were separate
decisions. Release evidence and acceptance status are maintained in US-050.
The Chinese collaboration name is recorded in project AGENTS.md. Use
`candidate-eligibility-ssot` as the stable search term.

This contract owns evaluated-request candidate selection;
[universal-key-routing.md](universal-key-routing.md) owns key authorization and
billing binding. It does not
replace the protocol-routing SSOT, endpoint authorization, or billing owners.

## Thinking and tool compatibility (2026-09-10 approval)

The user approved shared capability evaluation for admission and scheduling,
with priority: satisfy client requirements, then preserve thinking, then honor
forced tool invocation. The gateway returns tool calls; clients execute them.

`protocolrouter.Plan` evaluates each target protocol against the resolved model.
`internal/pkg/anthropicpolicy` owns the thinking/tool conflict decision. Messages
uses its native conflict rule, including Fable 5 always-on thinking already
recorded in `docs/spec-delta/cc-fable-5.md`; this is not applied to Chat targets.
Endpoint-specific evidence may override that baseline in the existing JSON
`probe_evidence.model_capabilities[resolved_model][target_protocol]`, using the
complete `always_thinking` / `adaptive_only_thinking` /
`forced_tools_with_thinking` capability record.
Endpoint identity and exact resolved model scope this evidence. Account IDs,
supplier names, billing groups and public aliases are not capability evidence.

Within each admitted payment tier, available unadjusted Plans precede adjusted
Plans, then existing account priority/stickiness apply. Capacity races and
failed-account exclusions may select an adjusted peer. Authorization, hard
continuation affinity, subscription preference and window-reserve rules retain
their existing ownership. Within an account, an unadjusted legal route precedes
an adjusted route; equivalent routes retain registry/native preference.
Endpoint conversion permission constrains Plan before that comparison: disabling
Messages dispatch retains a legal native Messages fallback even when an exact
conversion exists. The request-local Plan cache is isolated by this permission,
and authoritative pre-send planning consumes the same restriction.
For one account reached through multiple authorized origins in the same payment
tier, compare billing origins only among its best-compatible legal Plans. A
lower multiplier must not replace an available exact request with an adjusted one.

Only conflicting forced choice (`required`, named function, Messages `any` or
`tool`) becomes `auto`. Thinking, tools, cache placement, tool history, parallel
tool restrictions and `none` remain intact. Explicit thinking-off remains intact
on models that support it. A confirmed always-on model omits unsupported explicit
disabled; an adaptive-only model converts manual thinking to adaptive and omits
its unsupported budget. Both count as adjusted Plans. Chat-to-Messages additionally preserves the validated
Messages `thinking` extension; unsupported reasoning formats remain excluded by
converter admission. Native Chat `reasoning_effort` and Responses
`reasoning.effort` participate in the same endpoint capability decision; an
explicit `none` does not enable thinking. These fields are preserved verbatim.
This change does not claim universal reasoning conversion.

Plan binds the original digest and an immutable effective request. Admission,
selection and authoritative pre-send rechecks share that Plan. Execution uses
its effective body without mutating retry input. Changes are audited by account,
resolved model, target protocol and adjustment reason, without logging bodies.
Legacy Messages normalization reuses the same policy and cannot undo a selected
Plan. Endpoint evidence changes that alter the effective request invalidate the
selected Plan before transport. This 2026-09-10 approval covered implementation
and tests only; subsequent release evidence belongs to US-050.
The supplier's exact
`[preflight:R3.forced_tool_choice_incompatible]` 400 is eligible for another
account without credential penalties; unrelated client 400s remain terminal.

## Approved policy: authorization-scoped account scheduling

On 2026-09-08 the user approved the policy below and its ownership in this
contract. The shared candidate handoff and account pool implement this policy.
The follow-up conversation also approved the balance-origin rule in
[universal-key-routing.md](universal-key-routing.md#已确认的余额计费归属),
group-independent session affinity with a one-time soft-cache cold start, and
the common account ordering below. A conversation approval is never by itself
deployment evidence; US-050 records what shipped and what was verified.

The subsequent review accepts multiplier-read fallback to 1 for admission and
estimation. The 2026-10-20 billing fix requires confirmed settlement rates and
reuses response-preview settlement snapshots; billing details
remain in the Universal contract. The user subsequently approved retaining
Direct group model mappings while Universal ignores them, as defined in
[candidate-request-policy-convergence.md](candidate-request-policy-convergence.md).
That supplement also assesses continuation-order migration impacts. Direct
compatibility does not require client migration or deletion of group fields.
Implementation, release and live acceptance are separate facts. Their evidence
and remaining work are maintained in
[US-050](../../.testing/user-stories/stories/US-050-candidate-eligibility-ssot.md#coverage-boundaries).

### All-platform soft-affinity fallback (2026-10-20 approval)

The user approved implementation and a PR for the reviewed minimal policy, then
explicitly broadened its scope from VolcEngine to all platforms: retain an
eligible soft-affinity account whenever it can acquire a slot; when it cannot,
prefer less occupied equivalent alternatives. This approval does not authorize
merge or deployment. The separately applied cn-prod VolcEngine concurrency
setting is not a scheduler constant.

The shared candidate selector applies this policy to direct and universal keys
across suppliers and request protocols. After resolving the existing effective
session/prefix binding, it sorts ready, non-sticky alternatives by occupied
capacity (`CurrentConcurrency / Concurrency`). Only peers tied on compatibility,
endpoint preference, routing preference and effective priority within the
admitted payment tier exchange positions. Full candidates retain their positions.
Equal ratios retain the existing randomized order. The sticky candidate stays
ahead within its equivalent tier, including at 9/10 occupancy; if its atomic
acquisition loses a race, selection continues through the ordered alternatives.
Excluded, unschedulable or deleted bound accounts never become eligible through
this rule; their existing binding still permits fallback load ordering.

Initial placement without an existing effective affinity and required execution
ownership retain their existing behavior. A `previous_response_id` bound to
this user, and subsequent WebSocket turns, remain pinned by the existing
continuation owner. On HTTP and on the first WebSocket frame, a
`previous_response_id` with no binding for this user, a failed binding lookup,
or a message id in that field is removed before selection and is not forwarded
or pinned; the first WebSocket frame forwards the authorized body returned by
candidate admission, so the actual upstream payload also loses the pointer.
Later WebSocket turns are deltas that depend on the upstream holding the
earlier conversation, so stripping their pointer would silently start over;
they stay fail-closed when the pointer is unreadable or belongs to another
account, and a verified pointer to a different execution account still
requires reconnecting. A message id on a later turn remains a policy close
instead of a strip. Initial WebSocket selection can use soft fallback.
Load-read errors disable the ordering pass. Missing/negative load or nonpositive capacity for a non-sticky
candidate leaves that equivalent band unchanged. The policy consumes the existing
fresh batch load read and uses the existing atomic acquisition, fresh recheck,
binding and waiting owners. Failed acquisition or recheck cannot publish a new
session binding. Successful acquisition and recheck update the existing binding
with its existing TTL.

There is no early 8/2 migration threshold, additional cache pool, network read or
cooldown state. Occupancy ranks fallback alternatives only; it is not a quality
or latency score. Compare live performance to the concurrency-10 baseline,
including pre-output retries, end-to-end first output and cache cost. Local tests
and PR checks are not deployment or TTFT improvement evidence.

### Scope and decision order

1. Direct keys contribute only their authorized bound-group scope. Universal
   keys contribute the authenticated user's effective authorized-group scope.
   Both then consume the same candidate and scheduling policy. Active status,
   endpoint opt-ins, forced platform and reserved probe isolation remain gates.
   Direct retains its configured group model preprocessing; Universal does not
   consume group substitutions or their defaults, even after billing binds a
   group. Shared eligibility/Plan comparisons use the same effective model and
   request policy, not necessarily the same raw model string. Account mappings
   and protocol conversion remain available to both modes.
2. A candidate must have a complete valid authorization path for the actual
   account, requested model, endpoint and request policy. Union these paths;
   never form the Cartesian product of separately unioned accounts and models.
   Request/model legality still belongs to `protocolrouter.Plan` and the
   existing native/media capability owners.
   The follow-up approval intentionally broadens platform pools: group platform
   and name do not restrict the models of an authorized member account. Old
   group/account platform-equality and mixed-pool opt-in filters are superseded
   in the target. Account adaptor validity, actual request capability, explicit
   endpoint permissions and forced-account-platform constraints remain gates.
   Handler/adaptor dispatch must consume the actual account and request Plan;
   the billing group's platform label is not an execution-routing input.
   Endpoint permission must distinguish native requests from protocol conversion
   using the actual Plan, including existing native/media capability owners.
   A legacy `allow_messages_dispatch=false` is not a blanket denial of native
   Messages. Neither a billing-platform exemption nor handler choice may silently
   grant conversion permission. The migration must cover account 115 through
   group 1 and preserve Direct/Universal parity.
3. Apply the explicit payment policy: usable subscription capacity first;
   otherwise use eligible balance capacity under the existing fallback rules.
   A soft saturation penalty alone cannot displace a usable subscription with
   a balance route. This is a payment constraint on the candidate set.
   Subscription reads, window maintenance or candidate evaluation may fail;
   record the failure and try other verified authorized candidates, including
   balance routes. Fallback must pass normal wallet, key quota and billing
   admission checks before execution. Without a verified alternative, propagate
   the infrastructure error instead of asserting missing entitlement. Failure
   to establish the authorization scope itself does not permit unverified access.
   For a required continuation, the user agrees in principle that validated
   ownership and the actual execution account restrict the legal paths before
   this payment-tier filter. Migration must satisfy the impact constraints in
   the supplement; unrelated subscription capacity cannot continue an
   execution it does not own.
4. Within that payment tier, all eligible accounts compete across authorized
   groups using one account scheduling policy. Group `sort_order`, ID, name,
   enumeration order and number of memberships supply no scheduling weight.
   `sort_order` remains a display field. Choosing a group winner first, even
   randomly or by group ID, does not implement this policy.
5. Equivalent execution candidates reached through multiple authorized groups
   are represented once, retaining their valid authorization and billing
   origins. Additional memberships do not multiply selection probability,
   concurrency capacity or retry allowance. Different effective request
   policies are not equivalent candidates and must not be silently merged.
6. Account priority, scoped failure feedback, session affinity and live load remain
   scheduling inputs. Compare them over the admitted candidate set, not by
   comparing separately normalized scores from individual group pools. Legal
   converters carry no group/platform-hint penalty. Existing quota, credential,
   capability and cooldown owners continue to decide hard eligibility.
   Preserve required execution affinity. Among accounts able to accept work now,
   compare lower effective priority first, then ordinary session affinity,
   randomly breaking equivalent ties. Effective priority is configured priority
   plus the existing temporary penalty (each attributable failure in a fixed
   90-second window adds 1000, capped at 10000; later failures in that window
   do not extend it). Ordinary affinity cannot defeat that penalty.
   Configured concurrency caps admission and is not a quality signal. Initial
   placement retains the random tie-breaking approved on 2026-09-09. The
   all-platform soft-affinity fallback approved on 2026-10-20 (above) additionally
   compares occupied capacity among equivalent ready alternatives when an
   existing binding cannot serve; it never displaces a usable equivalent binding.
   A full preferred account must not force waiting while a lower-priority
   eligible account can accept the request. If all eligible accounts are busy,
   waiting remains bounded by the existing wait policy.    Shared, bounded
   saturation preference remains in force within the payment tier; rolling
   window, threshold, continuous penalty and account-capacity switch semantics
   are owned by
   [`rolling-capacity-saturation.md`](rolling-capacity-saturation.md).
   Existing empty-pool recovery runs once over that admitted pool, after
   authorization and hard eligibility: keep window-guard reserve accounts out
   while a normal candidate remains, and consider them only if none remains.
   Recovering each group's pool before union would let extra memberships admit
   reserve accounts early. This changes the existing check's scope, not its
   hard gates or sticky-only permissions.
   Snapshot occupancy is advisory: slot acquisition must recheck capacity and
   try another eligible account after a race instead of assuming the snapshot
   reserved a slot.
7. The selected execution path and its billing attribution must agree before
   upstream execution and any required billing reservation. Subscription,
   balance, quota, price and profit checks consume that same attribution.
   Selecting through one group and charging an unrelated group's entitlement
   is forbidden. Losing a slot or failing a final check must release acquired
   resources before reselection.
8. Sticky hits and retries must revalidate against the same authorized scope
   and payment policy. Rebinding a path requires corresponding billing checks
   and reservation cleanup; it cannot bypass a group restriction. Existing
   non-replayable requests, response continuations, started streams and stored
   media tasks retain their execution-affinity and retry-safety contracts.

Moving between authorized group origins is ordinary candidate reselection, not
a separate group-failover scheduling policy. Legacy fallback-group pointers must
converge on the same candidate owner; a pointer alone does not enlarge the
Direct bound-group scope or Universal effective authorized scope. Preserve
execution and billing checks on every reselection.

## Approved failure recovery supplement (2026-09-09)

Attributable failures on every account platform use the existing Redis counter
infrastructure, scoped to account and the actual Plan's resolved upstream model.
Native Gemini, Kiro and Bedrock paths without a Plan reuse their forwarding model
resolvers for the same read/write scope. This all-platform extension was approved
in the follow-up conversation on 2026-09-09. Counter reads fail
open to configured priority; fixed-window expiry restores preference without
configuration writes. Existing credential, explicit quota and provider cooldown
owners remain authoritative. Caller cancellation, invalid input, policy refusal
and ordinary request-scoped failures do not create this account penalty.
OpenAI provider capacity shed (`servers are currently overloaded` /
`server_is_overloaded` / `slow_down`, and the same transient-processing
capacity messages) remains request-scoped for hard cooldown purposes
(`RequestScopedTransient` still forbids cascading `temp_unschedulable`), but
**does** feed this soft effective-priority demotion so healthier accounts are
preferred while the overloaded account stays schedulable. This carve-in was
directed by feng on 2026-10-19 after prod evidence that uk2 OAuth overloaded
502s left `priority`/`schedulable` unchanged. Multiple feedback
owners combine by maximum count, never by adding duplicate penalties.
On 2026-10-28 feng directed that the first attributable failure applies a
+1000 penalty immediately, and each later failure in that same fixed window
adds another 1000 up to 10000. The window expiry still clears the whole
penalty, and later failures do not extend it. One completed execution records at most one failure, including a native execution
without a protocol Plan. Shared observations bypass the legacy OpenAI account-wide
health breaker; explicit quota and credential handling remain intact. Transport
errors retain sanitized output and are attributed only while the caller is alive;
caller cancellation/deadline and local validation cannot become transport penalties.

### Universal stream first-useful-output budget (2026-10-09)

Streaming first-useful-output is a **cross-platform** admission/failover budget,
not a NewAPI-only knob and not the same object as metered TTFT.

| Concept | Owner / meaning |
| --- | --- |
| **First-useful-output (this budget)** | Timer from attempt start until the attempt **commits** output that stops account failover/replay. Heartbeats, empty deltas, usage-only frames, and transport headers do **not** stop it. Platform commit events must match “client-bound progress that forbids silent retry” (e.g. NewAPI: content / reasoning / refusal / function-tool; Kiro: client-visible text or tool — unsigned thinking alone does not commit). |
| **TTFT (`usage_logs.first_token_ms`)** | Observability. May use a **narrower** arming rule (e.g. Kiro visible text only; OpenAI `semantic` vs `visible`). A request can therefore show TTFT ≠ the moment this budget stopped. Do not use TTFT percentiles alone to set this budget without checking the platform commit rule. |

Defaults (seconds): standard stream **120**, high-reasoning effort **600**
(`high` / `xhigh` / `max` and platform equivalents). Cap **600**.
Config SSOT: `gateway.stream_first_output_timeout_seconds` and
`gateway.stream_first_output_high_effort_timeout_seconds`. Platform-specific
keys may override when explicitly set; zero means inherit the universal default
(except OpenAI native where `0` remains an emergency disable for
`openai_first_output_timeout_seconds`).

OpenAI native defaults stay explicit keys so `openai_*=0` can emergency-disable
OpenAI waits without collapsing the cross-platform stream budget. Numeric
defaults are owned only by `ops/stage0/first_output_timeout_ssot.py`; run
`python3 scripts/checks/first-output-timeout-ssot.py --apply` to regenerate
viper / compose / remediate / `config.example.yaml` / Go defaults (preflight
`--check`). Policy: high-effort budget uses the 600-second class for long
Codex client thinking; compact path (`/responses/compact`),
`compaction_trigger` input, or request body ≥ `OPENAI_FORCE_HIGH_BODY_BYTES`
force the high-effort budget even when `reasoning.effort` is medium/low.
NewAPI Chat replay uses the **same promotion classes** (compact / large body /
high reasoning → high-latency tier) via `firstOutputBudgetReason`; only
the numeric knobs differ (`newapi_chat_*` / universal stream inherit).

### Kiro fixed request waiting budget (#2621 conversation approval)

Kiro owns independent `gateway.kiro_first_output_timeout_seconds` and
`gateway.kiro_high_effort_first_output_timeout_seconds`. Zero inherits Kiro's
own defaults from `ops/stage0/first_output_timeout_ssot.py`, never OpenAI or
the universal stream settings. Ordinary requests use 120 seconds; Fable/Opus
families, thinking `enabled`/`adaptive`, or effort `high`/`xhigh`/`max` use 600
seconds. Family matching respects model token boundaries, including dated IDs.

The first Kiro attempt chooses a fixed deadline once per inbound request.
Endpoint retries, backoff and account switches consume its remaining time.
The Kiro HTTP profile leaves header wait to this guard, avoiding an earlier
generic transport cutoff.

Streaming stops this timer on client-visible text/tool output; non-streaming
keeps it until the complete JSON response is ready. Thinking, local keepalive,
and upstream ping never extend or stop it. No separate idle timer or 15-minute
thinking extension is added. Exhaustion is a request-scoped terminal 504 (SSE
error if the stream already started), not another account retry. The existing
Kiro outcome header preserves this request-scoped result through the relay.
Caller cancellation propagates and is not recorded as an upstream account
failure; cancellation/timeout closes the body and releases the attempt.

New client fallback HTTP requests start new budgets: a client-side 360-second
limit or repeated fallback must still be verified with client logs.

`gateway.response_header_timeout` remains transport header wait only and must
not redefine these budgets. Grok’s first-byte header wait inherits
`stream_first_output_timeout_seconds` unless
`gateway.grok_response_header_timeout` is explicitly set (>0; cap 60).

A replayable NewAPI Chat request may immediately try another eligible account
on its first pre-output failure; it does not wait for three cross-request failures.
Streaming inherits the universal stream budget above (legacy
`gateway.newapi_chat_first_output_timeout` overrides when >0). Compact path,
body ≥ `OPENAI_FORCE_HIGH_BODY_BYTES`, or high reasoning (effort / long-thinking
model family) promote to the NewAPI high-latency tier
(`gateway.newapi_chat_high_effort_first_output_timeout`, else stream high-effort
SSOT; both NewAPI streaming overrides cap at 600 like the universal stream key) — strategy-aligned with OpenAI #2610; values remain platform-owned.
Non-streaming
uses `gateway.newapi_chat_nonstream_first_output_timeout`; numeric default,
host-inject fallback, Go fallback, and config max are owned only by
`ops/stage0/first_output_timeout_ssot.py` (regenerate via
`python3 scripts/checks/first-output-timeout-ssot.py --apply`; zero also means
the SSOT default). Each mode allows no more than five attempts/four switches and a shared budget
of five times that mode's per-attempt timeout. Started output is never replayed. Hard continuation,
WebSocket, server-side tools and non-text modalities retain their existing
owners. Partial output keeps known usage and cannot acquire a synthetic
successful end marker after an interrupted upstream. NewAPI transport
cancellation is opt-in so unrelated relay callers preserve their lifecycle.

Platform wiring for the same universal stream budget:

| Path | Status |
| --- | --- |
| NewAPI Chat (replayable) | Wired (inherits SSOT; optional override) |
| OpenAI native HTTP first semantic output | Wired (default on; `0` emergency off) |
| Grok first-byte header wait | Wired (`ResolveGrokFirstByteHeaderTimeout`: inherit stream SSOT; explicit `grok_response_header_timeout` overrides, cap 60) |
| Kiro streaming | Wired (commit = client-visible text/tool; `OnResponseBody` → `WatchClose` so budget cancel unblocks EventStream reads) |
| Anthropic passthrough / CN-native SSE / classic convert | Wired. Commit = first non-empty SSE `data:` frame (includes `message_start`; deliberately shorter switch window than Kiro visible-only). Keepalive ping does not Commit; post-ping failover uses `SafeToFailoverAfterWrite`. Classic convert (`gateway_forward` → `handleStreamingResponse`) arms the same helper + `WatchClose`. |
| Gemini Messages / native streaming | Wired (commit = first client-visible text/tool or native data frame) |

These are implementation and local test changes, not production acceptance.
Production cutover remains forbidden until the user reviews the prepared
candidate and explicitly authorizes switching traffic.

The 2026-09-10 SSOT repair work reconnects existing owners: candidate readiness
installs profit control from the actual billing origin, carries it through slot
and wait rechecks, and shares the pricing instant with settlement. User pricing
menus consume candidate discovery's verified origins, including cross-origin
billing-policy agreement, before attaching official catalog metadata. Neither
price rows nor group platform labels independently grant model support.

Group configuration must be classified by responsibility during implementation:
authorization/endpoint restrictions remain gates, prices and subscriptions stay
with billing, and account-ordering settings such as preferred-account routing
and sticky strategy move to an explicit scheduling owner. Copying conflicting
group policies into an account score is not a migration strategy. The public
group schema need not be deleted to establish these runtime boundaries.

### Session and resource identity

Session lookup maps an authenticated user/key scope plus session identity to
the actual account. Neither the current billing group nor a hash of the user's
changing authorized-group set belongs in that lookup identity. Account ID alone
is not a session key; ownership and session isolation remain required. Each hit
must revalidate account authorization and request policy before it can be used.

The 2026-10-13 conversation authorizes repairing Universal prompt-cache affinity.
For Universal HTTP Chat/Responses requests without an explicit session signal,
reusable system/developer/tools/instructions prefixes supply an additional
user/key/model-scoped soft binding for actual NewAPI execution accounts. This
binding replaces first-user content affinity for those candidates; two conflicting
fallback bindings must not compete. Other platforms retain their ordinary session
identity, and requests without reusable prefixes retain first-user anchoring.
Initial admission, acquisition, retries and waited-slot rechecks share this
preference and update it only after successful capacity/billing validation.
It cannot override authorization, Plan, payment tier, effective priority or ready
capacity, and does not guarantee the upstream provider will retain cached tokens.
Implementation and tests are authorized; rollout and live acceptance are separate.

Group-independent lookup and sticky-aware eligibility are separate obligations:
the pre-billing candidate evaluation must recognize a validated existing
session's sticky-only eligibility. Treating it as a new session can reject
usable capacity even after group IDs are removed from the cache namespace.
New sessions must not inherit another session's sticky-only allowance.

The user accepts a one-time cold start of ordinary soft-sticky bindings during
cutover. A new namespace may let those bindings expire naturally; dual-reading
or migrating the old soft-sticky cache is not required. Subsequent billing-origin
changes must preserve the new binding. This concession does not discard
Responses continuation ownership, active execution state, or submitted media
task routing: those records retain their actual account and owner.

Kiro session recovery exclusions follow the same stable session/account scope.
Physical account concurrency, cooldown and retry accounting remain shared across
memberships and request-policy variants. Wallet, subscription and configured
group limits retain their declared billing/limit scope. Changing an authorization
origin cannot create additional physical capacity or duplicate a shared limit.

The follow-up identifies same-credential, multi-protocol accounts as supplier-
managed projections. Reuse the supplier owner's normalized endpoint and existing
credential fingerprint for confirmed credential-wide failures and recovery.
Supplier source ID alone is insufficient because source identity includes
channel type. Model limits retain the actual upstream model dimension; protocol
errors and candidate Plans remain separate. Ordinary 429s and timeouts do not
prove a credential-wide failure. Neither shared credentials nor supplier
membership alone justify merging configured concurrency capacity.
Production examples from the 2026-09-08 review are accounts 115/124 (same upstream
model, different protocols) and 123/126 (different upstream model mappings).
`supplier_credential_fault.go` now propagates confirmed credential failures and
recovery through conditional repository writes; independent pauses, model limits,
and configured concurrency remain intact.

Group-specific request transformations, such as messages compaction, remain
explicit path policy. Different effective transformations are not equivalent
execution candidates, even when their account ID and model match.

### Request ingress and transport

The 2026-09-08 follow-up approves one authorization/candidate/payment policy for
HTTP and WebSocket. Their input becomes available at different times:

- HTTP must finish the bounded raw-body read before candidate lookup or billing
  binding. Pre-reading may buffer the complete original bytes for replay; a
  partial read and its error must never become a successful truncated request.
  Oversize reads return 413; incomplete/I/O reads reject the request. Repeated
  peeks reuse the buffer and retain errors, including reads by the OpenRouter
  preprocessing consumer. Decoding/model normalization remains owned by the
  existing parser and mapping owners, not by the raw-body replay buffer.
- WebSocket authenticates the connection first. The first `response.create`
  frame supplies the model, request features and continuation identifiers.
  Before upstream forwarding or charge reservation, validate execution ownership
  and the actual continuation account, evaluate authorized paths with the
  supported transport/Plan, then apply payment priority and billing admission.
  A zero wallet must not block an otherwise valid subscription-only connection
  before its request is available; key validity and connection limits still
  apply. Subsequent turns preserve execution affinity and enforce applicable
  authorization and billing checks. Missing authorization cannot become a nil
  group query against ungrouped accounts. Errors after upgrade use WebSocket
  error/close semantics, not writes of HTTP responses to an upgraded stream.

Raw-body replay and WebSocket first-frame admission are implemented in this
branch. GET `/responses` defers request admission until the first frame; every
turn refreshes the key, authorization and payment state before forwarding.
Changed execution mappings or API credentials require reconnecting, and current
account concurrency applies to the next turn. Merely resolving a billing group
after upgrade does not satisfy this contract.

User/platform quota semantics and the dated production usage evidence are owned
by the Universal contract's `Platform quota boundary` section. Grok account 65
and the other Grok account mapping/default/UI inconsistencies are a separate
follow-up; this change does not alter live account mappings or introduce a
candidate-level model-prefix exclusion to compensate for them.

### Implementation and acceptance boundary

Authentication prepares a request-local `CandidateRequest` with an execution
candidate and billing origin. Selectors repeat admission and own slot acquisition;
retry and wait consumers use the same request state. A group summary alone is
insufficient to authorize execution or quote its price.

Extend US-050 with behavioral checks for group-order/topology invariance,
duplicate-grant invariance, cross-group account competition, payment-tier
preservation, same-path authorization/billing, and Direct/Universal parity.
Tests must exercise the production handoff and selectors, including slot races
and stale sticky authorization. Model discovery must use the same authorization
and support projection without presenting a provisional group as a guaranteed
execution or price. Existing native/media and protocol-plan coverage remains
required. Add semantic sentinel anchors for the actual new consuming call sites
when those call sites exist.

The approved balance-origin, identity and ordering policies above must be
implemented together with the production handoff. Non-equivalent tariffs,
subscription entitlements and request policies are outside the lowest-multiplier
equivalence rule; do not silently collapse them or invent a price comparison.
Acceptance requires the actual request's execution, admission and billing to
consume the same selected path, including retries and final slot checks.

## Implementation

### Owners

| Fact or decision | Unique owner | Consumer contract |
| --- | --- | --- |
| Kiro request waiting budget | `kiro_wait_budget_tk.go` | Kiro uses fixed tier/deadline semantics; streaming commits on visible text/tool, non-streaming on complete JSON. |
| Model mapping, native/converter legality | `protocolrouter.Router.Plan` via `protocol_routing_context.go` | Parse the actual request using `protocolrouter.ParseCanonicalRequest`; a valid converter is equally eligible. |
| Codex supply model capability negatives | `openai_codex_model_support_tk.go` via shared account admission and resolved Plan checks | OAuth/SetupToken reject retired wire models and actual Claude upstream models; generic API suppliers retain their existing capability policy. |
| Authorization paths and account selection | `candidate_request_tk.go`, `candidate_selection_tk.go` | HTTP auth, Responses WS, both schedulers and retries consume one request-local state. |
| Empty-pool capacity selection diagnostics | `candidate_capacity_diag_tk.go` | Attaches account_total/supported/ready/reject_reasons to UniversalCapacityError so ingress can log why entitled pools had no ready path; does not change admission. |
| Inference ingress into candidate state | `candidate_ingress_tk.go` (`PrepareCandidateIngress`) | The single HTTP entry: existing client and session parsers run before billing admission, when sticky-only eligibility already matters. A new ingress joins this owner instead of preparing its own state. |
| Account pool admission projection | `candidate_eligibility.go` (`candidateSupportsRequest`) | Support and readiness stay separate; an empty live pool is never missing entitlement. Legacy adapters in `universal_routing_tk_serving.go` share this admission but keep their callers' snapshot/fallback semantics and are not the selection owner. |
| Multimodal supply known-negatives (request ContentKinds ∩ evidence-backed supply) | `candidate_multimodal_supply_tk.go` via `accountInputModalityRejection` / `ErrUnsupportedInputModality`; wired from `candidateSupportsRequest` and `openAIRequestEligibilityReason` **before** `protocolrouter.Plan` | Intersects parsed ContentKinds with supply known-negatives. Must precede Plan on both Universal and Direct OpenAI paths so Chat-only supplies (e.g. Volc Agent Plan) surface known-negative audio 400 instead of `no_legal_protocol_route`. Pure modality-empty pools return 400 (not capacity 429 / unsupported-model). Unknown supplies stay eligible. Does not own Plan/converter legality. Contract: [multimodal-supply-capability-ssot](multimodal-supply-capability-ssot.md). |
| Restricted Gemini Web request capability | `protocolrouter.GeminiWebRequestSupported` through `Router.Plan`; `gemini_web_request_tk.go` projects runtime readiness and local count-token/action eligibility | Session accounts and explicitly declared Web relays share original-request validation across native Gemini and compatibility ingress. Converter defaults cannot erase unsupported client semantics. Native API-key declarations are seeded only by the existing capability lifecycle; runtime consumes the linked persisted capability without reconstructing missing protocols. |
| Pinned OAuth egress readiness | `oauth_proxy_binding.go` via account readiness, authoritative execution, refresh and admin probes | A configured OAuth/setup-token proxy must exist, match and be active/unexpired. Explicit fallback persists the new binding; see [consolidation safety](oauth-consolidation-gateway-safety.md). |
| Current availability | `gateway_candidate_eligibility.go`, `openai_candidate_eligibility.go` and existing quota/auth/capability helpers | The global selector supplies the actual account platform and sticky identity, then applies recovery over the admitted payment tier. |
| Antigravity OAuth `project_id` readiness | `AntigravityOAuthProjectIDReady` / `resolveAntigravityProjectID` in `antigravity_gateway_service.go`; admission reason `missing_project_id` in `gateway_candidate_eligibility.go`; status quarantine via `finalizeAntigravityRefreshCredentials` + admin refresh `SetAccountError` (`missing_project_id:`) | Antigravity OAuth accounts without a dispatchable `project_id` (or `antigravity_project_id` fallback) are not sticky/routed/load-aware candidates. Temporary LoadCodeAssist failures that retain a prior `project_id` stay schedulable; never-had / still-empty after token refresh persist `status=error` and unschedulable. Forward-time resolution and schedule-time admission share the same helper. Approved in the 2026-11-17 AG hollow-active ops conversation. |
| Empty-pool feedback and expiring preference | `candidate_saturation.go` over existing Redis counters | Account scoring consumes shared scoped feedback; groups do not receive scheduling votes. |
| Billing origin and reservations | `candidate_billing_tk.go`, `candidate_inflight_reservation_tk.go`, `BillingCacheService`, existing hold lifecycle | Compare only equivalent origins, rebind reservations, snapshot the final path before async settlement. Persisted TokenKey holds suppress duplicate Redis reservations; native candidate reservations rebind through the same billing hook and retain async settlement references. |
| Profit admission | `candidate_profit_tk.go` delegates to the existing gateway profit owner | Actual billing origin and request pricing instant follow selection, slot checks and WS turns. |
| Stable affinity and continuation | `candidate_identity_tk.go`, `candidate_ws_identity_tk.go`, `candidate_ws_authorization_tk.go` | User/key/session soft affinity; user-owned response continuation with authorized legacy lookup and dual writes. |
| Supplier credential faults | `supplier_credential_fault.go`, `account_repo_supplier_fault.go` | Conditional updates share confirmed credential faults and preserve independent model limits, Plans and account concurrency. |
| Attributable failure observation and deprioritization | `candidate_failure_tk.go` | One attribution rule per account and resolved model. Caller cancellation, credential faults, ordinary request-scoped transients, same-account retries and caller errors keep their dedicated owners; OpenAI capacity-shed overload and NewAPI account-pressure 429 (`account_rate_limit`, including ServerOverloaded) still feed soft effective-priority demotion (+1000 per attributable failure in the fixed 90-second window, capped at 10000, cleared when the window expires) without hard unsched or rewriting configured `priority`; an observed failure must not also feed the legacy OpenAI health breaker. |
| OpenAI OAuth account-pressure 429 model cooldown and storm failover budget | `openai_oauth_429_pressure_cooldown_tk.go` via `tkApplyOpenAIOAuth429PressureModelCooldown` / `tkOpenAIOAuth429AccountAttemptBudget` | Only the transient "Rate limit exceeded" class (`isOpenAIAccountRateLimitPressure`) writes a `model_rate_limits` cooldown on the actual account and resolved model: Retry-After, else 30s, clamped to [5s, 60s]; never shortens a longer cooldown and never writes account status, `rate_limit_reset_at`, overload or temp-unsched. x-codex reset-after stays on the >=100% usage owner. While this instance has seen >=20 OAuth 429s in 10s, one request tries at most 2 OAuth accounts (3 otherwise). These cooldowns count toward the account-wide model-count cascade. Soft demotion via `candidate_failure_tk.go` is unchanged. |
| Per-turn RPM admission | `candidate_rpm_tk.go` | Peek before binding, count once after. Universal drops the auth snapshot's group override because it belongs to the original bound group. |
| Replayable Chat attempt budget | `candidate_chat_attempt_tk.go` | Pre-output failover only, bounded by the shared attempt cap; handlers still own switching. Never replay or synthesize completion after content or tool output. |
| Discovery request/account snapshot | `candidate_discovery_snapshot_tk.go` | One immutable request and account set per discovery shape; prepare each group's request policy once while runtime selection keeps fresh account validation. |
| Group model routing preference | `candidate_model_routing_tk.go` | Ranks explicitly routed accounts (`groups.model_routing_enabled` + `groups.model_routing`) ahead of non-listed accounts across all active platforms on `CandidateRequest` while preserving non-listed healthy accounts as automatic fallback and keeping routed peers eligible for intra-band load balancing. |
| Candidate static read snapshot | `candidate_read_snapshot_tk.go` and its provider/materializer | Materialized, complete, non-secret account/group/membership/capability facts may prefilter candidates; it never grants authorization, decides Plan legality, readiness or billing. Shadow parity and lag/gap state are observable; final selection/execution re-reads authoritative owners. |
| Gemini / Antigravity Images operation adaptation | `gemini_images_adapter_tk.go` delegates to `apicompat/gemini_images.go`; ingress in `universal_candidate_eligibility.go`, execution facade in `handler/gemini_images_tk.go` | Images parameters convert once per canonical preparation to a native Gemini Plan; the existing handler owns selection and settlement. Contracts: [Antigravity Images](antigravity-images-generations-adapter.md), [Web Pro](gemini-web-channel.md). |
| Ark Seedance task operation adaptation | `ShapeSeedance` in `universal_routing_tk_endpoint_map.go`, `seedance_video_adapter_tk.go`, `handler/seedance_video_tk.go` | Both Direct and Universal ingress use shared candidate admission. The actual NewAPI account uses `VideoSubmit` / `VideoFetch` with existing per-second billing, pinned task routes and user ownership; explicitly capable raw OpenAI accounts retain native forwarding and completion-token billing. Registry-owned `vt_` reads bypass rescheduling and new-spend checks; unsupported bridge cancellation returns 405 only to the task owner. |
| Image parameter projection | `candidate_image_capabilities_tk.go` | Projects complete image request profiles from authorized discovery paths; validates options through existing request admission. |
| Model discovery | `candidate_discovery_tk.go` | Direct and Universal model/capability surfaces and `me_pricing_candidate_tk.go` project the same authorization and support paths without live payment or slot admission. |
| Account-wide rate-limit admission (column lock + model-count cascade) | `account_wide_model_rate_limit_ssot_tk.go` via `accountWideRateLimitBlocks` / `AccountWideRateLimitResetAt`; SQL twin `accountNotBlockedByAccountWideRateLimit` | More than `AccountWideModelRateLimitThreshold` (3) active `model_rate_limits` scopes (excluding `AICredits` and the capability-only reason defined in [Antigravity capability repair](antigravity-model-capability-repair.md)) blocks the whole account for every platform and account type. Admin DTOs project the effective reset; list/schedulable SQL must stay aligned. |
| OpenAI OAuth intra-band idle/LRU selection and sticky burst spillover | `candidate_openai_load_balance_tk.go` via `tkOrderOpenAIOAuthPoolByIdleAndLRU` | Orders equivalent-priority healthy OpenAI OAuth peers by occupied concurrency ratio, cool 7d quota headroom (<70%), and `LastUsedAt` LRU on stateless and post-503 turns; silently spills bursty single-account sticky concurrency (>=4 streams or >=40% load) to idle OAuth peers without crossing priority/saturation tiers or hard `previous_response_id` ownership; opt-out via `candidate_openai_oauth_idle_lru_enabled`. |
| Kiro intra-band idle/LRU selection and sticky burst spillover | `candidate_kiro_load_balance_tk.go` via `tkOrderKiroPoolByIdleAndLRU` | Orders equivalent-priority healthy Kiro peers by occupied concurrency ratio and `LastUsedAt` LRU while keeping single-stream coding sessions sticky for Prompt Cache; silently spills bursty single-account sticky concurrency (>=2 streams or >=60% load) to cooler Kiro peers without crossing priority/saturation tiers; opt-out via `candidate_kiro_idle_lru_enabled`. |
| Kiro oversized payload threshold ranking | `candidate_kiro_payload_threshold_tk.go` via `candidateKiroPayloadRank` / `sortCandidatePoolByKiroPayloadRank` | Stably partitions ready non-Kiro peers (`rank=0`) strictly ahead of Kiro peers (`rank=1`) when request `len(body) > tkKiroCandidateSafeBodyBytes` (768 KiB, ~15% headroom below Kiro's 900 KiB wire limit in `integration/kiro/translator.go`), guarding `orderAffinityFallback` band boundaries so sticky/priority Kiro cannot outrank healthy non-Kiro peers; requests `<= 768 KiB` and Kiro-only pools remain unchanged. |
| NewAPI intra-band idle/LRU selection and opt-in sticky burst spillover | `candidate_newapi_load_balance_tk.go` via `tkOrderNewAPIPoolByIdleAndLRU` | Orders equivalent-priority healthy non-sticky `PlatformNewAPI` peers (Volcengine, Alibaba, etc.) by occupied concurrency ratio and `LastUsedAt` LRU; keeps sticky sessions pinned by default (opt-in burst spillover at `>=2` streams and `>=ratio` via `candidate_newapi_sticky_spill_ratio` in `(0, 1)`); opt-out via `candidate_newapi_idle_lru_enabled`. |

### Implemented behavior

1. Admission unions authorized memberships and evaluates complete paths. Groups
   do not filter accounts by platform label, model prefix or display order.
2. Direct preprocessing precedes Plan. Universal ignores group aliases. The
   selected canonical request and final channel mapping follow retries into
   execution and settlement; handlers do not repeat the mapping after Plan.
3. Subscription admission precedes balance, after hard continuation ownership.
   Non-equivalent same-account origins reject that candidate in that tier;
   independent usable peers remain eligible.
4. The pool follows the account ordering policy above. Occupancy determines
   capacity, not ready-account rank. Ready peers and slot-race alternatives precede bounded waiting.
   Acquired and waited slots recheck authorization, runtime state and route facts.
5. Window reserves recover only when the admitted global tier has no ordinary
   candidate. Shared saturation feedback remains bounded and expiring.
6. Responses WS validates the first frame and every subsequent turn, including
   fresh Key status, budget, user authorization and pinned execution account.
   Existing response ownership remains readable during migration and rollback.
7. Missing capability and infrastructure errors remain observable. Supported
   but unavailable pools return capacity errors; unsupported models return 400.
8. Scoped requests disable old CC-only and prompt-too-long group replacement.
   Ordinary retries stay in the authorized pool and rebind billing through the
   shared owner. Universal settlement no longer uses billing-platform quotas.
9. When more than three still-active per-model rate-limit scopes are present on
   an account (`AICredits` excluded), the account is account-wide rate-limited
   for scheduling and admin status. This cascade is read-time SSOT for
   every platform and account type (conversation approval 2026-09-22).

### Existing validation

Acceptance criteria and runnable test commands:
[US-050](../../.testing/user-stories/stories/US-050-candidate-eligibility-ssot.md).
Coverage includes production auth/selector handoff, account order and duplicate
membership invariance, billing and hold failures, actual HTTP forwarding, real
WebSocket ingress/upstream sockets, discovery and legacy continuation storage.
Gateway sentinels protect consuming call sites as well as shared owners and tests.

This is a backend/API change with no new UI surface, schema or live configuration.
Local unit and middleware integration tests are required.

### Release and acceptance evidence

[US-050 Status](../../.testing/user-stories/stories/US-050-candidate-eligibility-ssot.md#status)
owns dated release evidence. Its
[Coverage Boundaries](../../.testing/user-stories/stories/US-050-candidate-eligibility-ssot.md#coverage-boundaries)
own the remaining acceptance work. Keep those facts there; this contract owns
policy and the implementation owner table. A passing local gate or a successful
release does not close a live acceptance criterion.

## Antigravity Messages permission administration (2026-09-30)

The user approved fixing the AG permission controls and enabling the existing
Google-Antigravity group in conversation: “同意。请继续。打开这个权限。”
This extends administration of the existing conversion opt-in; it does not
change Plan, account membership, billing or model-mapping policy.

`sanitizeGroupMessagesDispatchFields` must retain an explicitly enabled or disabled
`allow_messages_dispatch` on Antigravity groups across creation, update and unrelated
edits. AG's legacy dispatch substitutions remain cleared; no GPT family defaults
or mandatory Claude family mappings are introduced. New groups remain disabled by
default. The shared `frontend/src/components/admin/GroupMessagesDispatchToggle.vue`
control exposes this opt-in in both Groups create/edit forms;
`frontend/src/views/admin/groupsMessagesDispatch.ts` owns platform visibility.

An enabled group permits legal Messages conversion Plans for both
Direct and authorized Universal requests. Disabled groups still allow legal native
Messages. Gemini, Chat, Responses and Images admission stays independent of this
flag; image permission remains a separate gate. AG count_tokens retains its
existing non-Plan handler/fallback path. Existing group update cache
invalidation must run after permission changes. Enable only the specifically
approved production group through the admin API after the fix is deployed; verify
readback and real gateway requests. Deployment and live enablement are evidence to
record separately from this approval.

## Codex GPT-5.5 supply retirement (2026-10-15)

Approved by feng in conversation: “同意。请修复。开 pr”. This authorizes
implementation and a PR; it is not deployment evidence.

Live ChatGPT/Codex accounts rejected
`gpt-5.5` with `not supported when using Codex with a ChatGPT account`, while
the API supplier continued serving that exact model. Treat this as a supply
capability negative, not account-wide unavailability or global model retirement.
The [OpenAI release notes](https://help.openai.com/en/articles/9624314-model-release-notes)
search index also reports the October 14 ChatGPT/Codex retirement with API access
unaffected; direct document retrieval was blocked, so live upstream responses
are the operational evidence for this change.

`openai_codex_model_support_tk.go` supplies the shared admission owner's
known-negative for OpenAI OAuth and SetupToken. Resolve ordinary account mappings and passthrough with the
forwarding owner, then reuse the Codex wire alias owner to reject GPT-5.5 and
aliases resolving to it. A configured remap to a supported model remains valid;
the public `gpt-5` alias follows the account’s `model_mapping` as of 2026-12-09. Without a mapping it retains its own wire ID. Plan also checks its final resolved
model so compact mappings cannot reintroduce GPT-5.5. Empty, stale identity,
wildcard mappings and passthrough cannot override the capability negative.

Direct and Universal selection, discovery, and pre-send Plan checks consume
this same admission. Account model pickers, mapped upstream catalogs, configured
Codex catalogs, and unmapped default supplementation apply the same supply negative;
a later generic API account in a mixed pool may still contribute GPT-5.5. Generic OpenAI API-key and newapi suppliers remain governed by their existing mappings and capabilities.
Keep GPT-5.5 catalog/pricing available through those valid suppliers. An
OAuth-only pool uses the existing unsupported-model result, not capacity 429.

Validation: `TestCodexRetiredModelAdmission`,
`TestCodexRetiredModelPlanAndSelection`, `TestCodexRetiredModelCompactMapping`,
`TestCodexRetiredModelCatalogProjection`, `TestCodexRetiredModelConfiguredCatalog`,
and `TestAccountHandlerAvailableModelsExcludesRetiredCodexSupply`.
Release and live acceptance remain separate.

## Codex Claude model admission (2026-10-16)

Approved by feng in conversation: “请修改。请修复”, following the live diagnosis
of Claude requests reaching ChatGPT/Codex and receiving deterministic 400s.
This authorizes the implementation; merge and production deployment remain separate.

The existing Codex supply-negative owner also rejects the `claude-*` family after
resolving the actual upstream model, including case-insensitive namespaced IDs.
OAuth and SetupToken cannot override this fact through empty,
identity, wildcard, passthrough or compact mappings. Explicit aliases resolving to
supported GPT models retain their existing behavior. Direct group dispatch that
already resolves a Claude client alias to GPT also retains its existing policy.
Generic API-key/newapi suppliers are still evaluated using their own capabilities.
The same Claude-family predicate is used by the existing empty-mapping/official
Codex protocol admission helper, so the requested and resolved checks agree.

Validation: `TestCodexClaudeModelAdmission`, `TestCodexClaudePlanAndSelection`,
`TestCodexClaudeCompactMapping`, `TestCodexClaudeAliasMappedToGPTPlan`, and
`TestCodexClaudeCatalogProjection`. No account status, model cooldown, Key binding,
pricing, or curated catalog is changed by this fix. Existing cooldown entries expire
normally; clearing them is not a substitute for preventing the invalid attempts.

## Unsupported request is not busy (2026-10-29)

Approved by feng in conversation: a selection that finishes with no account able
to serve the request must not use the busy 429 copy. That includes a route
miss and unknown or conflicted capability evidence. The result is
`ErrUniversalUnsupportedRequest`, HTTP 400, `invalid_request_error` /
`unsupported_request`, message `Unsupported request for model: <model>`.
Ops classifies it as a client request, not routing capacity.

Accounts that can serve the request but are not ready (concurrency, cooldown,
quota, temporary unschedulable, rate limit) stay a capacity 429. The manual
`Schedulable=false` switch removes the account before Plan; it is not pool
capacity. Approved by feng on 2026-11-12: 「schedulable=false 不应该进 plan，池子不足会是其他的临时不可调度、限流等。」
A concrete unsupported model name and a
known-negative input modality keep their existing 400s. A concrete model miss
still outranks unknown peer evidence.
