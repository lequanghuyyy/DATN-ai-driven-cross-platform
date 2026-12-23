# AI03-21 · octoflow-sales/1.0.1

Internal versioned export for T02.3, in units, for `[T,T+24h)`. It does not
change or invoke the existing 7-day forecast provider, train a model, allocate
quota, or write sales/stock. The CLI opens the configured database; use isolated
test DB environment variables during verification. It never runs migrations.

```
go run ./cmd/sales-feed --actor ACTOR_UUID --shop SHOP_UUID --start 2026-12-01T00:00:00Z --as-of 2026-12-03T00:00:00Z
```

`--seal` persists the final label once with ADMIN/current manage membership;
ordinary export requires current shop read membership and uses a read-only
repeatable-read transaction. Source rows are limited and an oversized export
fails rather than returning a truncated training dataset. No public Seller
endpoint can assert provenance or manufacture coverage.

The bundle carries version, shop, single physical Core pool, channel scope digest,
pinned mapping versions (listing, variant, account, environment, generation and
time known), UTC period/cutoff, excluded source lines and reasons, refund
observations, and coverage per listing/channel. It shares the durable order
registry with historical and live Orders; Core order totals are never quantities.
Mappings approved after T cannot label older sales. The append-only version log
starts with future legitimate mapping changes; installation does not backdate or
rewrite existing listings. A→B→A retains three version identities. Credential or
seller changes need fresh verified mapping/window evidence.

Each revision must be known by the cutoff and have source time no later than it.
Equal unorderable revisions, durable conflicts, missing pages/line IDs, unknown
cancellations/status, ambiguous mapping, account mismatch and unverified warehouse
scope cause missing data, not zero. Known cancelled units are subtracted from
quantity, never from price. Refund evidence is separate and does not subtract
units again. Physical received-return quantities are not established by financial
refund evidence; no return command is emitted.

At T+24h the bundle is provisional, usable as observations but not a final training
label. At/after T+48h the knowledge cutoff is clamped to T+48h. Seal stores the
first final payload/digest by period and pinned scope; later processing does not
change it. Late changes remain in the source registry for reconciliation.

Only `state=complete` has numeric `units`. True zero requires complete, source
separated, available inventory/order observations for the entire pinned scope.
Quota exhaustion yields `quota_limited`, missing channels/read gaps yield
`missing`, and unseparated origins yield `quarantined_source`; all retain null
units and `keep_current_policy_no_training`. Windows must cover at most two hours,
be known by the query cutoff, and be recorded within two hours after their end.
Coverage reports union duration, including later segments after a gap.

`OrderEvidence.sales_origin` is optional for backward compatibility. Trusted
intake may record `natural`, `self_purchase`, `simulated`, `hm_seed` or `unknown`.
Absent origin is unknown. A test flag alone cannot establish natural demand or
distinguish self-purchases. POS has no native account in this feed, while tests,
H&M seed, self-purchases and simulated/development orders are explicitly excluded.

`SalesFeedService.RecordWindow` is a server collector interface. It checks actor,
current mapping/account/generation and stores a native evidence digest. Its caller
must possess inventory availability plus complete order-read proof for the exact
window; it must not infer such proof from catalog success or an empty page.
Native adapters explicitly mark unverified origin as unknown; it is never
promoted from non-test. For legacy fingerprint compatibility, normalization treats
absent and explicit unknown identically. The native adapters do not by themselves
establish self-purchase separation or continuous full-day coverage.

Production collection entry point (same binary, no marketplace calls):

```
go run ./cmd/sales-feed --actor ACTOR_UUID --ingest trusted-proof.json --signature HMAC_HEX
```

`SALES_FEED_INGEST_KEY` must be configured server-side, at least 32 bytes, and
shared only with a trusted evidence producer. HMAC-SHA256 authenticates the exact
JSON bytes. `SalesCollection` defines the wire fields: actor/shop/channel/account,
environment/generation/mapping key, coverage start/end, native observed available
quantity, complete order-pagination digest, inventory readback digest, explicit
source-separation statement and full normalized orders with origin assertions.
The producer must verify native permissions, complete pages/lines, exact native
inventory scope, and source provenance independently. A digest or test flag alone
is not proof of natural demand. No key or producer is enabled automatically.

`IngestSigned` rejects forged bodies, wrong scope, stale/future windows, revoked
actors and windows before the mapping was known. It verifies current ADMIN manage
membership and account/generation, derives quota state from the signed native
availability observation, and records origin-bearing inbox evidence, windows and
an immutable actor/digest receipt in one transaction. Unknown origins quarantine;
incomplete order details cannot attest complete order coverage. Identical proofs
return their original receipt without refreshing observation time. Receipts are
stored by migration137; no raw signed transaction body, signature or secret key is
stored there. CLI input is bounded to 1 MiB. Nothing calls sale/allocation or ACKs
an external queue.

Configured trusted evidence is still a runtime prerequisite. This task provides
and tests a callable intake route, not a claim that four live shops now have
verified origins, permission or 24-hour coverage. A short genuine window remains
partial and must not become a full-day zero. No collector scheduler is enabled.

Python `apps/ai/sales_feed.py:load_feed` validates export SHA256, explicit shop and
scope, the 24-hour target and final-label cutoff. Missing/quota bundles and
provisional labels are rejected. It reconciles accepted line units against the
bundle total and keeps mapping/account keys. Callers may not merge a partial
channel export into whole-shop demand or fill rejected days with zero.

R1/R2 v1.0.1: order completeness is checked before line iteration, including
empty latest revisions. An order with empty lines is not an empty order list.
Mapping ties use max(recorded_at,id) in both recorder and exporter, independent
of SQL/input ordering. Existing frozen labels whose stored digest differs from
current evidence return conflict; no old immutable label is overwritten. Python
rejects v1 exports; regenerate under the current processing version and reconcile
any old conflicting frozen label explicitly, retaining the audit trail.
