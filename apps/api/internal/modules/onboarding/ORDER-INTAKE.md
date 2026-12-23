# AI03-09 order identity and inbox — v1.0.2

## Review correction R6

`FinishCatchup` and `CaptureStatus` share the account-scoped
`unresolvedOrderRegistries` predicate. It retains every registry with a LEFT
JOIN: RECONCILE blocks independently of observation availability, and a missing
latest observation blocks even when the disposition is still STAGED. Incomplete
observations, unknown order state and unresolved line evidence use the same
rules in both paths. A conflicting delivery key may retain a competing order's
observation without assigning its latest pointer; reading the original order
again cannot attest completeness for that competing registry.

Finish persists ORDER_RECONCILIATION_REQUIRED, latest_refetched=false and a NULL
high_sequence when this blocker remains. Status also clears its returned high
when a conflict invalidates an earlier seal; it keeps the previous stored
boundary as history until a new cycle or Finish writes the capture. Native
receipt blockers retain their existing precedence. Conflicts on another account
do not block a clean account. This correction changes no schema or public API;
there is still no automatic conflict resolution or business takeover.

## Review corrections R1–R5

Migration **127** records immutable `order_account_evidence` in the same
transaction as a new Core order INSERT. This audit trigger also runs with the
onboarding flag off: it preserves the historical native account binding before
the first registry bind, without calling a business lifecycle or marketplace.
It captures only a connected native connection and a connected/syncing channel;
if a source row cannot be verified/locked, no proof is fabricated. The gate
cannot link an existing Core order or apply a native event to it without matching
creation-time shop/channel/environment/account/external-ID evidence. Refresh of
the same account preserves that proof and its Core UUID. Processed historical
replays with matching ownership return their original receipt without another
lifecycle effect; wrong/unproven account replays remain quarantined.

Pre-migration orders have no new proof automatically. They are reconciled as
CORE_ACCOUNT_UNVERIFIED; the current account, current listings and v1.0.0 links
are not historical ownership evidence. Migration 127 archives old registry
links in `external_order_core_link_reviews`, then disarms them without changing
Core status, reservations or inventory. There is no endpoint that attests old
ownership from a boolean or updates immutable creation evidence.

Live ingress accepts connected **or syncing** channels while retaining native
connection status, generation, account and NOWAIT lock checks. Scan/capture
methods still use the reviewed connected-only 08 fence. Pending receipt checks
include Shopify poll receipts (everything except imported) and all Lazada push
rows for the exact VN seller, including leased rows and delayed retries. Other
sellers do not block this capture. Existing VN-only constraints are retained.

Migration **128** replaces boolean-only readback attestations with durable read
cycles. `BeginCapture` resumes unfinished work; after a completed page walk it
opens a new cycle, resets the page cursor and returns a new revision, read start
time and target sequence. `PendingReadbacks` pages exact order IDs that must be
refetched outside the transaction. `CatchupPage` stores current-cycle
registry/observation read receipts only for non-stale observations; old cached
details cannot prove a newer observation. Its read sequence is frozen at page
commit. `FinishCatchup(true)` additionally requires pages complete, every delivery
since the last boundary represented by a matching current read receipt, and the
account's current sequence equal to that page's frozen read sequence. It seals
only this observed sequence; it never raises high to the latest inbox max from
an old boolean. A delivery between read and Finish forces another cycle. Pending
native receipts or unresolved orders keep latest_refetched false. Upgrade resets
v1.0.0 attestations and keeps inbox/history intact. TakeoverEligible remains false.

`OrderIntake` is an internal Go service. There is no public intake endpoint,
credential in its payload, automatic import of historical business orders or
cutover command. `ONBOARDING_ENABLED` stays default-off. When enabled, server
wiring installs the optional gate on the shared inbound service, including its
dedicated production Lazada/Tiki instances. With no gate the existing lifecycle
is unchanged. eBay and POS are outside the four-channel onboarding gate.

## Identity and evidence

Migration 126 adds the following durable tables; it creates no business records
or permission grants and does not edit migrations 1–125:

| Table | Meaning |
|---|---|
| `external_order_accounts` | Verified shop/channel/platform/environment/remote account; channel permanently bound to one account/environment |
| `external_order_registry` | UUID for `(account, external_order_id)`, optional unique existing Core order UUID, latest observation pointer and disposition |
| `external_order_observations` | Immutable normalized source revision, fingerprint, source and received timestamps, generation, completeness and commercial evidence |
| `external_order_history_lines` | Every line in every observation, native ID/revision/fingerprint/status, source/received times and observed mapping/scope state |
| `external_order_deliveries` | Durable inbox, unique `(account, source, delivery_key)`, links to observation and a sequence watermark |
| `external_order_intake_conflicts` | Delivery/revision/line identity conflicts retained for reconciliation |
| `onboarding_order_captures` | Capture activation, low/high sequences, overlap window, atomic page cursor/revision and catch-up evidence |

Account keys are verified from locked native connection rows: Shopify shop GID,
Woo store origin, Lazada seller ID plus country, Tiki seller ID. SID, token,
credential fingerprint and connection generation are fences, not order identity.
A refresh/reconnect for the same remote account keeps the registry UUID.
Changing seller or environment on an already bound channel is rejected; register
a distinct channel to represent a distinct seller/environment. Two Lazada
sellers with the same external order ID receive different registry UUIDs.

All external IDs and numeric revisions remain strings, including values beyond
JavaScript integers and int64. No SKU parsing, parent/variant inference or
floating-point conversion is used. Each full observation keeps every line even
when two lines map to the same variant. Missing/duplicate line IDs are preserved
with an explicitly synthetic `unknown:` storage key and force reconciliation;
native IDs are stored separately, with `native:` storage keys, so a real ID
cannot collide with the namespace used for an unresolved line.
they never become trusted native identities. Item status is never inferred from
the header, quantity or payment state. Missing fulfilled/cancelled quantities
remain nullable, and an open order without them blocks catch-up readiness.
Financial observations do not restock.

Order identity uses exactly the existing SQL `LockInboundOrderIdentity` key:
`hashtextextended(jsonb_build_array(shop_id,channel_id,external_order_id)::text,0)`.
The new generated query uses the same format. Unique constraints and this
transaction lock serialize history/live races. The account row serializes inbox
commits with capture boundaries. Batch pages lock order tuples in sorted order
before account/capture rows. Connection/channel fences use the reviewed 08
native-first NOWAIT strategy. No transaction crosses a reader, ACK or network
call.

Core linking queries the exact shop/channel/external ID under the shared lock
and requires matching immutable creation-time account evidence. Current account
verification and the permanent registry binding alone cannot prove the owner of
an older Core order. Proven UUIDs are linked, never rewritten or recreated;
missing/mismatched proof quarantines the native event without lifecycle effects.
Migration does not guess account keys for old orders or backfill their ownership.

Source time chooses the latest observation. At equal time numeric revisions are
compared with arbitrary precision; differing opaque revisions/content are
ambiguous rather than lexically sorted. Older observations remain append-only
evidence and cannot replace the latest pointer or invoke the live lifecycle.
Native line revision regression or a changed product/variant for a stable line
ID also forces reconciliation. Equal delivery key with differing content keeps
the original delivery and retains the competing observation/conflict; replay
does not clear that conflict. No automatic conflict-resolution endpoint exists
in task 09.

## Ingress and ACK boundaries

`Receive` stores normalized, bounded evidence from a trusted verified connector.
It accepts no actor/customer fields and is not exposed by HTTP. `Deliver` calls
the supplied ACK callback only after `Receive` commits. A lost ACK returns an
error but leaves the inbox durable; retry with the same key returns the same
registry/observation/delivery. `Duplicate` describes observation deduplication,
including a second source carrying identical evidence.

The optional `orders.OrderIntakeGate` is installed before any Hold/Sell path:

1. Normal `InboundService.Receive` calls `Prepare`, committing normalized inbox
   evidence independently before opening the business transaction. A later
   business error/rollback cannot lose that inbox observation.
2. `CaptureTx` rechecks source/account/scope/order revision inside the business
   transaction. Mixed or unverified lines are quarantined as a whole. No partial
   line sale, reservation release or restock is performed by the gate.
3. A processed live order links its original Core UUID in the same transaction.
   Reprocess and deferred events also pass the gate. Older cached cancellations
   cannot bypass the latest-observation fence.

Transactional Tiki/queue callers use `ReceiveTx` inside their existing durable
native receipt transaction. Capture commits or rolls back together with their
receipt/checkpoint; it never commits behind a caller-owned transaction. Native
Shopify/Woo webhook handlers already persist receipt intent before HTTP ACK;
normalization happens later. Lazada/Woo pollers call inbound before advancing
their own cursors. Tiki stores encrypted batch/receipt intent before ACK and
normalizes authoritative detail later. Those existing remote protocols are not
reimplemented here. Pending/failed/quarantined native receipts block a catch-up
boundary, including a receipt ACKed before canonical normalization.

The shared normalized bridge retains native line IDs and available commercial
amounts (including line discounts/tax and native refund IDs/amounts), order
number/creation time, excludes contact/raw bodies, and does not fabricate per-item statuses
or open/closed state absent from `CanonicalOrderEvent`. Those observations remain
ineligible for takeover until the later native read adapters provide full
evidence. Source labels in fixture races exercise the common inbox; a real
production poll/webhook/queue round trip is not claimed by those tests.

## Scope isolation and capture protocol

Existing operational mappings are resolved from exact external listing/variant
IDs in `channel_listings`, with `listed` and allocation state participating or
leaving. No caller-supplied mapped variant is trusted. An order with both old
and new lines is retained intact as `MIXED_SCOPE_ORDER`. Missing line identity
or incomplete line coverage produces `LINES_UNVERIFIED`. Entirely new scope
remains STAGED/UNADOPTED_SCOPE. Cancelling/releasing scan work retains this
durable source guard; cancellation is not adoption of its new listings.
For a channel that has entered onboarding only fully old
scope proceeds to the existing live lifecycle. Unrelated channels continue
normally; history ingestion through `OrderIntake.Receive` never calls that
lifecycle regardless of mapping. Existing live responsibilities are retained
when an order is held for reconciliation.

Internal trusted reader sequence for task 10 onward:

1. Create/authorize the 08 session and select exact connection scope.
2. Call and commit `BeginCapture(actor,session,scope)` **before** requesting any
   remote snapshot. It checks current user/grant, session, generation and full
   08 identity fence, records the committed inbox low sequence, and returns
   `orders_from - 5 minutes` as the overlapping read start. Once a page walk is
   complete, calling Begin again opens a fresh read cycle/revision. Fetch
   `PendingReadbacks` IDs in pages to read current native detail outside the DB.
3. Read network pages outside transactions. Supply full `OrderDelivery` evidence
   to `CatchupPage`, with expected capture revision and input cursor. The whole
   page's inbox evidence and next cursor commit atomically. A stale/replayed
   cursor cannot double-apply the page. Invalid/incomplete terminal coverage
   rolls back both events and cursor. It also records the exact observations
   read in this cycle and freezes a read sequence. Use its returned revision.
4. Call `FinishCatchup` after all current details have entered CatchupPage. It
   verifies current-cycle read receipts against latest observations and rejects
   a delivery committed after that page's read sequence. Only that observed
   sequence can become high. Conflicts/incomplete orders/pending native receipts
   keep it blocked. `CaptureStatus` detects later deliveries; call Begin to open
   another cycle, fetch the returned IDs, and submit actual current observations.

`latestRefetched` is an internal acknowledgement, not evidence by itself: it
cannot replace read receipts or increase high past the frozen page boundary.
Task 09 supplies the mechanism and fixture
tests; native pagination/permission/retention guarantees belong to tasks 10–14.
`TakeoverEligible` is always false in this task, even at AWAITING_CUTOVER. No
activation, obligation adoption, inventory reset, order history UI/feed, external
ACK write or adapter read is enabled by these methods.

Authenticated evidence reads and capture methods require the explicit active
shop grant; internal ingress uses the verified native account fence. Exactly one
Core shop is required. History and inbox metadata are durable audit records, not
08 temporary staging, and are not purged by session cancellation/retention.
Downgrade refuses when account/registry, provenance or capture history exists. Future privacy/archival policy
requires a reviewed forward migration.

See local `docs/ai/listing-allocation/ai03/progress/AI03-09.md` for actual tests,
hashes, environment, baseline failures and NOT_RUN layers.
