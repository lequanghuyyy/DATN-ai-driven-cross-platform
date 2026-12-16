# Shopify onboarding reader 1.0.1

This adapter implements the task-10 `NativeReader` and is registered only under
the existing `ONBOARDING_ENABLED=false` default. `SHOPIFY_ENABLED`, sandbox,
development-store verification, exact connected shop/account/generation and the
configured active location are required. Credentials stay in server config and
the existing Shopify client. No connector registration, mapping import, native
mutation, Core order creation or operating stock write is called here.

The read document set is pinned to Admin GraphQL **2026-10**. Each response must
confirm that version in `X-Shopify-API-Version`. An unsupported or silently
forwarded version blocks this source. Actual installation scopes are checked
through `currentAppInstallation.accessScopes` on every operation, independently
of the cached OAuth token. Missing access and a valid empty connection differ.

Catalog pagination includes ACTIVE, DRAFT and ARCHIVED variants. Product family
counts must have EXACT precision and agree with staged unique variants at the
terminal page. Shopify provides no snapshot token for this query: the adapter
does not claim a stable catalog epoch or authoritative global total. Identity,
options, vendor, barcode, description, variant/parent featured images and each
location's named quantities are kept. Only the configured active location
supplies observed stock; quantities from other locations are never added.
All observations remain read-only, including a draft with no SKU. Catalog/order
list pages request at most 20 rows; inventory-level pages request four, with a
32-location ceiling per variant. Line pages request 100, with a 200-line ceiling.
A nested empty page claiming more is rejected. These limits bound query cost and
work; exceeding them marks the source incomplete rather than truncating data.

Orders use the selected created-time interval (including task-09's explicit
overlap) and disjoint `updated_at` partitions, then fetch complete lineItems.
The later partition includes orders created within the window but updated after
its end. Pagination uses opaque cursors bound to the scope/generation. Every
line page repeats order ID and updatedAt; a change, missing cursor, duplicate
line or failed final page rejects the whole order page, leaving the durable
cursor unchanged. Detail readback does not restrict pending IDs by creation
date. The common capture sequence/revision/receipt fences and DB ObservedAt
remain unchanged; native coverage is never filled using that observation time.

`read_orders` normally exposes the last 60 days. If the requested lower bound
predates that window, this reader requires actual `read_all_orders`; it never
clamps dates or interprets HTTP 200/empty data as historic permission. Test flags
are persisted. Buyer/contact fields are not requested and evidence explicitly
records `PII_NOT_REQUESTED`. Field-level GraphQL errors still fail, including
HTTP 200. Cost throttle is classified for the common bounded retry path.

Item fulfillment status comes from the native **line**, never the order header.
Its GraphQL field is deprecated but still present in the pinned version.
`currentQuantity` excludes refunded/removed units: those differences are not
called cancelled stock. Raw current/unfulfilled quantities are retained; only
unadjusted, non-cancelled lines have derived fulfilled/cancelled counts. Missing
item status or adjusted ambiguous quantities remain blocked for reconciliation
by the unchanged task-09 guard. Complete line pagination alone does not prove
takeover eligibility. Task 11 never enables takeover.

Authored HTTP fixtures are versioned in `testdata/v1.0.0/responses.json`. They
contain no real merchant, buyer or credential. Tests inspect every HTTP request,
reject mutation/PII queries and run worker â†’ staging against a disposable DB.
The historic API evidence of **44 variants** is a past observation, not a test
total or runtime constant. This fixture deliberately uses three variants.

Official references checked for this implementation:

- [Product variants](https://shopify.dev/docs/api/admin-graphql/2026-10/queries/productVariants)
- [Orders and filters](https://shopify.dev/docs/api/admin-graphql/2026-10/queries/orders)
- [Order access window](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/Order)
- [Line item semantics](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/LineItem)
- [Actual installation scopes](https://shopify.dev/docs/api/admin-graphql/2026-10/queries/currentAppInstallation)
- [Version response header](https://shopify.dev/docs/api/usage/versioning)

These references support protocol choices, not a claim of live connector testing.
See `docs/ai/listing-allocation/ai03/progress/AI03-11.md` for measured results,
hashes, inherited failures and NOT_RUN.

## Option and metadata namespaces (11-R1)

`VariantSnapshot.attributes` and `raw_allowed.attributes` contain only selected
options, with their exact native names and values. No prefix is stripped or
reserved; `vendor`, `inventory_item_gid`, `option:vendor`, `metadata:vendor` and
`source_metadata` are all legal option names. Duplicate option names are checked
inside that option map, independently of metadata.

Metadata now lives in `raw_allowed.source_metadata`, a bounded string map with
an explicit allowlist: `shop_gid`, `vendor`, `barcode`, `selected_location_gid`,
`inventory_item_gid`, `inventory_tracked`, and `location:<Location GID>` quantities.
Consumers read Color/Size directly from attributes and source identity/vendor/
location from that raw metadata namespace. The existing raw_allowed object
contract already allows this key; no public schema or generated client changes
are required. Legacy snapshots remain immutable and readable. An old snapshot
that lost an option cannot be repaired by guessing whether a flat key was an
option or metadata; request a new scan instead. No stored data is rewritten here.
