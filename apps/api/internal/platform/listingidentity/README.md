# Verified native aliases · AI03-18 v1.0.0

`Resolve` requires a listing UUID or a complete native product/variant tuple,
scoped to channel and optionally shop/Core variant. It never searches Core by a
seller SKU when an ID is missing or disagrees. An alias also needs a nonempty
observed seller code. Native Tiki SKU is separate from its seller original SKU.
The result includes both Core/native codes, current account/generation, native
IDs, InventoryItem/Location/warehouse and a mapping revision digest.

`listing_identity_verified` is the common DB predicate used by readers, inbound,
allocation, resync, reconciliation and native adapters. A legacy exact mapping
without a catalog identity ledger retains its existing checks. A catalog-linked
mapping requires its committed approved choice and exact saved link: shop,
channel, Core variant/SKU, source snapshot/fingerprint, native product/variant,
seller SKU, account and current generation. Matching strings cannot bypass a
stale catalog receipt. Credential generation changes require fresh identity
verification; this does not create another order identity.

Adapter policy is additional: Shopify inventory item/tracked/configured location;
Woo variation identity and per-variation managed stock with no backorders;
Lazada seller VN/dropshipping/no FBL and complete single-stock interpretation;
Tiki native SKU, seller model, warehouse baseline and scope generation. Live
readback compares those exact native targets and current observed code. Model,
ID, warehouse/location or SKU reuse fails closed before mutation. Mapping
revisions are retained through preflight and rechecked before delivery.

Identity is **not activation**. Migration 133 preserves the original activation
authority implementation and adds identity validity to that same guard using
`CREATE OR REPLACE` (same function OID). Enqueue triggers, old jobs, manual and
scheduled retries and clients' last-attempt checks therefore keep both fences.
It writes no legacy data or permission rows. No runtime setting enables writes.

`PreserveImported` runs before legacy exact-SKU mapping imports. It preserves
existing approved aliases and never activates, reassigns or invalidates them.
Collisions by native variant, observed seller SKU or the alias's Core SKU refuse
the import. Tiki's pure mapping report gets a DB-verified imported witness and
retains its exact legacy matcher for unlinked candidates.

Catalog create/rebuild publishers are a different authorization: imported aliases
do not acquire permission to replace SKU/name/price/media, create a second remote
product or publish it. `CatalogRewriteAllowed` refuses those flows and workers
park jobs rather than repeatedly reclaiming them. Shopify/Woo price sync currently
uses that Core-owned rebuild path, so it remains disabled for imported aliases.
Lazada price writes retain their existing platform block. Tiki's existing explicit
price-only intent path supports an approved active alias using native product ID,
native Tiki SKU and seller SKU; no stock or Core price is changed. This task adds
no alias catalog publishing or price-only endpoint to Shopify/Woo.

Inbound resolves complete native IDs and observed code to a Core variant and
records the **Core** SKU on order items. Alias inputs cannot fall back to SKU-only.
Lifecycle/cancellation/payment paths recheck the current relation and activation
for existing alias lines. Historical ingress/inbox remains independent; no order
is ACKed, imported or activated by this package. Shopify webhook/poller product
IDs use the same Product GID representation as catalog mappings. Shopify and
Lazada fulfillment retain native order/item IDs and check alias readiness before
side effects. POS retains its existing Core-only path.

No external API shape changed. `CanonicalOrderLine.external_product_id` already
existed and is now included in the generated SQL lookup. `sqlc` owns that generated
Go code; OpenAPI/TS and Seller components are unchanged. See progress AI03-18 and
its per-condition audit for test commands, boundaries and NOT_RUN.
