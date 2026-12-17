# Onboarding sessions — AI03-08 v1.0.1

The existing normalization rules remain independent. This service persists scan
coordination, checkpoints and audit only. Product/order snapshots and external
read adapters are separate later tasks.

## Activation and authorization

`ONBOARDING_ENABLED` defaults to `false`. With the flag off the server does not
construct the service, register its routes or start its worker. The migration
does not enable the flag or grant permissions. With it on, no external reader is
registered: a claimed source becomes `BLOCKED / ADAPTER_NOT_READY`.

Exactly one Core shop must exist. Every request names that shop explicitly;
neither HTTP nor the worker chooses the first shop. Every read checks the current
active database user, role and unrevoked `onboarding_shop_memberships` row. Reads
allow ADMIN/STAFF; commands require ADMIN and `can_manage=true`. Cookie commands
also use the existing CSRF middleware. The authenticated principal supplies the
actor; the body cannot override it. The worker rechecks the run actor's current
permission when claiming, heartbeating and committing a page.

Permissions have no public provisioning endpoint in this task. An authorized
operator must review the actual shop and user before provisioning, for example
with parameterized SQL in a controlled maintenance transaction:

```sql
INSERT INTO onboarding_shop_memberships(shop_id,user_id,can_manage)
VALUES ($1::uuid,$2::uuid,$3::boolean);
-- Revoke without deleting audit history:
UPDATE onboarding_shop_memberships SET revoked_at=clock_timestamp()
WHERE shop_id=$1::uuid AND user_id=$2::uuid;
```

No permission bootstrap was run against a live database. Tests provision authored
fixture users in a separately created PostgreSQL container.

## HTTP contract

All paths start with `/api/v1/onboarding/sessions`.

| Method/path | Input | Result |
|---|---|---|
| POST | `shop_id`, explicit `channel_ids`; both order dates only for the legacy combined workflow; `Idempotency-Key` header | 201 created, 200 exact replay |
| GET | required `shop_id`, optional `after`, `limit` (1–50, default 20) | Keyset page of sessions |
| GET `/{sessionID}` | required `shop_id` | Session, per-source progress and latest 100 audit events |
| POST `/{sessionID}/resume` | `shop_id`, `expected_revision`; key header | Resume PAUSED only |
| POST `/{sessionID}/retry` | same | Retry BLOCKED/PAUSED; reset automatic retry budget |
| POST `/{sessionID}/cancel` | same | Cancel and fence existing leases; keep committed staging/history |

IDs, revision, generation and accumulated counts are JSON strings. Revision is a
command epoch, incremented by accepted resume/retry/cancel/expiry; page progress
and heartbeat do not increment it. A lease token fences each worker claim within
that epoch. Request and response types are defined in the public OpenAPI file and
generated seller TypeScript. The command body must be a JSON object, at most
16 KiB, without unknown, duplicate or null fields. Source IDs are normalized and
sorted before hashing; duplicate IDs are rejected. At most eight
connections are selected. When both dates are supplied, the order window is UTC, nonempty, at most 366 days,
starts in/after 2000 and ends no later than five minutes in the future.

Command keys are scoped by shop and actor, shared across operations. A
transaction advisory lock serializes the key. The canonical payload hash
includes operation and target/session revision as applicable. Same key and
payload replay the stored historical response; a different payload returns 409.
Current permission is checked before replay. Source lock contention returns
503 `ONBOARDING_BUSY` with `Retry-After: 1`; retry the entire command using the same
key. No command, attempt, lease or page mutation survives that rolled-back
operation. Worker claim contention is reconsidered on a later scheduled pass.
Stale command epochs return 409;
missing sessions inside an authorized shop return 404. A foreign or unknown shop
returns 403; multiple Core shops return 409. Raw database/adapter errors never
enter public JSON or the event log.

## Source identity and concurrent work

Each scope captures channel ID, platform, environment, native connection
generation, private shop identity and a SHA-256 identity fingerprint. Shopify
uses shop GID/domain; Woo uses origin/site URL; Lazada uses seller/country; Tiki
uses its existing seller/SID/credential fingerprint fence. Two Lazada sellers
remain separate sources. Migration 124 adds generation columns/triggers to the
other three native connection tables; Tiki's existing generation/guard remain
unchanged. Relevant persisted identity/status updates and explicit generation
changes advance the epoch; Lazada token ciphertext changes also advance it.
Migration 125 additionally fences Shopify `uninstalled_at` transitions, including
clearing the marker in the existing `Repository.Register` reconnect path. It
bumps all preexisting Shopify generations once on upgrade because a pre-fix
uninstall/reconnect may already have cleared the marker. An uninstalled native
Shopify row is rejected even when its channel badge still says connected. Old
sessions must be cancelled and freshly created after reconnect; retry never
recaptures the new generation silently. Migration 124 is unchanged.

Shopify/Woo credentials currently live in server configuration. A configuration
only secret rotation is not detectable by these database triggers. No reader is
registered here; later adapter activation must bind credential identity and bump
the persisted generation on reconnect/configuration changes. This task does not
claim a verified credential rotation protocol for those future adapters.

A partial unique index prevents simultaneous unreleased sessions for one
channel. Cancel or session expiry releases the scope; REVIEW_READY retains it.
Claims select bounded due candidates and use short transactions with session
serialization and job row locks. The worker has a unique owner and a fresh
random token per lease, with a 30-second lease and heartbeat. Expired claims
recover the saved cursor with a new token; an old worker cannot renew or commit.
Automatic retries allow three retries after the first attempt, with bounded
backoff. An explicit authorized retry starts a new command epoch. Failure codes
are allowlisted per source, with other pending sources marked SESSION_BLOCKED.

Each worker pass has a 20-second context, each reader a 10-second context, and
maintenance a five-second context. Readers must honor cancellation. A registered
reader executes outside all database transactions, with five-second heartbeat
checks. Revocation/cancel/reconnect fences its result before persistence. No
business writer or existing connector is registered as a reader.

Page completion atomically inserts staging metadata for the input cursor, then
advances the checkpoint/counts and writes an audit event. Unique `(scope_id,
cursor_hash)` prevents repeated page application. Invalid pages block with
READ_FAILED; raw cursor, lease owner/token, credentials and shop identity are
never returned. Staging stores only digest/count metadata in task 08; full
snapshots and their read-side contract belong to tasks 10–14. No mapping,
inventory balance, reservation, order, membership/outbox or job outside these
onboarding tables is modified by the session service.

## Retention and locking

Sessions expire after seven days. Maintenance cancels at most 25 expired sessions
per pass, fences their leases and releases their scopes. It deletes at most 1000
expired staging metadata rows, only for cancelled sessions. Command responses
expire after 30 days and are cleared in batches; key/hash tombstones remain so
the old key cannot be reused as a new command. Audit events and session metadata
are retained; no unrelated historical rows are purged.

Lock order is shop-table SHARE (single-shop insertion fence), user/grant SHARE,
idempotency advisory lock for commands, session UPDATE, then source job/connection
locks. Worker mutations lock session before job. Source discovery reads the
channel without a row lock, then locks the native connection with SHARE NOWAIT,
then locks/revalidates the channel with SHARE NOWAIT. Neither source row lock
waits: this avoids cycles with existing native-first disconnect/reconnect flows
and legacy channel-first writers, including multi-source sessions. The locked
channel must still have the same shop, platform and environment and be connected.
A busy source is a temporary error, not a connection-change BLOCKED transition.
No transaction crosses a reader call. Migration 124 downgrade is refused when
session or grant state exists; migration 125 refuses downgrade with any Shopify
scope history. Deploy a forward migration for populated installations. Tests
cover 1–125 clean, 123→125 with legacy data, and 124→125 with an existing Shopify
session/lease.

## Verification

Use an isolated PostgreSQL database with `APP_ENV=test` and the explicit DB test
variables. `testdb.New` creates and removes a random schema; it must never point
at an operating database.

```text
cd apps/api
sqlc generate
go test ./internal/modules/onboarding ./internal/config ./internal/transport ./cmd/server ./cmd/variantcheck
go test -tags=integration -count=1 -v ./internal/modules/onboarding
go vet ./internal/modules/onboarding ./internal/config ./internal/transport ./cmd/server
```

The integration suite covers clean/upgrade migrations, permission provisioning,
both actors' current permissions, idempotency, stale commands, two workers,
restart/lease recovery, forged lease fences, cancel during a read, native
generation/uninstall/reconnect changes, real Woo Disconnect competing against
claim/heartbeat/completion, both source lock directions, missing/invalid readers,
retry limits, retention and HTTP
responses backed by the real test database. Its business-preservation check
fingerprints every non-onboarding table before/after session operations,
including a preexisting nonzero inventory balance fixture. See the local
`docs/ai/listing-allocation/ai03/progress/AI03-08.md` for commands/results, hashes,
known baseline failures and NOT_RUN integration layers.


## Product/order split — 2026-12-16, migration 142

An overlapping open channel scope returns HTTP 409 `ONBOARDING_ACTIVE_SESSION`.
This differs from stale revisions, changed connections and idempotency payload
conflicts. The active-channel unique index remains enforced. Continue reviewing
the existing scan, or explicitly cancel it before starting a new scan; opening
the channel picker does not cancel scans or release their scope. Cancellation
retains staging data. Clients must not silently cancel or claim a new scan ran.
No error payload fields or success schemas changed.

Create a product scan with `{ "shop_id": "…", "channel_ids": ["…"] }`.
No order date is invented or sent to adapters. `scan_mode=CATALOG_ONLY` persists
with NULL order dates (wire: null). Supplying both valid dates preserves
`CATALOG_AND_ORDERS` for existing clients; supplying one date is invalid.
Old sessions, commands and historical checkpoints retain their original epochs.

Catalog-only jobs walk catalog pages and stop at verified terminal catalog proof.
They never begin an order capture, probe order capabilities, read orders or
wait for order receipts. Adapter catalog authority is separate from order
window authority; order entry points reject `CatalogOnly`. The existing shop,
membership, connection generation, lease, cursor, family completeness, retry,
resume/cancel and fingerprint fences remain in force.

`REVIEW_READY` for a catalog-only session means the catalog jobs finished.
It does not attest order coverage. Source `catalog_complete` is independent of
`orders_complete`/`orders_ready`; the latter remain false. Source run status stays
PARTIAL for operations that also require order proof. A complete current source
in an older BLOCKED session is reviewable without changing its session status.
Incomplete sources are excluded by the seller adapter; backend node loading
still checks terminal catalog proof. No approval, import or activation follows
from readiness.

Order history import and cutover preview on a catalog-only session return
409 `ORDER_WORKFLOW_REQUIRED`; they cannot turn a product scan into operational
order/stock authority. Legacy combined sessions retain the historical import,
inventory count and cutover workflow with every existing coverage guard.
See [RELATED-ORDERS-API.md](RELATED-ORDERS-API.md) for the independent read preview.

### Optional catalog grouping

`auto_group: true` on a catalog-only create requests a durable grouping run
after all selected catalogues complete. Omitting it preserves manual builds.
Dates and auto_group cannot be combined. See [review](REVIEW-API.md).

### Remove a scan from shop history

`POST /api/v1/onboarding/sessions/{sessionID}/remove` accepts the same
shop, expected revision, CSRF and idempotency key as cancel. It requires a
managing ADMIN. The transaction cancels outstanding scan jobs, releases scopes
and records HISTORY_REMOVED even for an already cancelled session. All shop
history pages exclude that marker before pagination. Committed data, receipts,
image sources and audit evidence remain accessible under their original permissions.
An incomplete historical import or unverified handoff blocks removal.
