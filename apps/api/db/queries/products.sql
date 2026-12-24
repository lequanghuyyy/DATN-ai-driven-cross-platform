-- name: ListProducts :many
-- Keyset pagination on the total order (name, id). Never OFFSET: rows inserted mid-walk
-- would otherwise shift the window and silently duplicate or skip results.
SELECT p.id::text AS id, p.name, p.category, p.brand, p.description, p.master_sku,
       p.currency, p.status,
       COALESCE((SELECT media.id::text
        FROM product_media media
        WHERE media.product_id = p.id
        ORDER BY (media.variant_id IS NULL AND media.color_code IS NULL) DESC, media.is_primary DESC, media.position, media.id
        LIMIT 1), '')::text AS primary_media_id,
       -- Keep mappings outside the inventory join: several channels can share a variant.
       ARRAY(
           SELECT DISTINCT c.code
           FROM product_variants linked
           JOIN channel_listings l ON l.variant_id = linked.id
           JOIN channels c ON c.id = l.channel_id
           WHERE linked.product_id = p.id
             AND c.type IN ('marketplace', 'website') AND c.environment <> 'simulated'
             AND c.status = 'connected'
             AND l.external_product_id IS NOT NULL AND l.external_variant_id IS NOT NULL
           ORDER BY c.code
       )::text[] AS channel_codes,
       count(v.id)::bigint AS variant_count,
       bool_or(v.id IS NOT NULL AND b.variant_id IS NULL)::boolean AS has_missing_balance,
       COALESCE(sum(b.on_hand), 0)::bigint AS total_on_hand,
       COALESCE(sum(b.reserved), 0)::bigint AS total_reserved,
       COALESCE(sum(b.safety_buffer), 0)::bigint AS total_safety_buffer,
       -- Totals are summed in SQL. A client must never re-derive ATS from partial data.
       (COALESCE(sum(b.on_hand), 0)::bigint - COALESCE(sum(b.reserved), 0)::bigint
          - COALESCE(sum(b.safety_buffer), 0)::bigint)::bigint AS total_available_to_sell
FROM products p
LEFT JOIN product_variants v ON v.product_id = p.id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE (p.name, p.id) > (sqlc.arg(cursor_name)::text, sqlc.arg(cursor_id)::text::uuid)
  AND (sqlc.narg(status_filter)::text IS NULL OR p.status = sqlc.narg(status_filter)::text)
  AND (sqlc.narg(category_filter)::text IS NULL OR p.category = sqlc.narg(category_filter)::text)
  AND (sqlc.narg(query)::text IS NULL
       OR strpos(lower(p.name), lower(sqlc.narg(query)::text)) > 0
       OR strpos(lower(COALESCE(p.master_sku, '')), lower(sqlc.narg(query)::text)) > 0
       OR strpos(lower(p.brand), lower(sqlc.narg(query)::text)) > 0
       OR EXISTS (
           SELECT 1 FROM product_variants searched
           WHERE searched.product_id = p.id
             AND strpos(lower(searched.sku), lower(sqlc.narg(query)::text)) > 0))
GROUP BY p.id
ORDER BY p.name, p.id
LIMIT sqlc.arg(page_limit)::integer;

-- name: ListProductVariants :many
SELECT v.id::text AS id, v.sku, v.color, v.color_description, v.size, v.package_metadata,
       v.price_minor, v.barcode, v.is_active::boolean AS variant_is_active,
       (v.is_active AND p.is_active)::boolean AS is_active,
       (b.variant_id IS NOT NULL)::boolean AS has_balance,
       COALESCE(b.on_hand, 0)::bigint AS on_hand,
       COALESCE(b.reserved, 0)::bigint AS reserved,
       COALESCE(b.safety_buffer, 0)::bigint AS safety_buffer,
       (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
          - COALESCE(b.safety_buffer, 0)::bigint)::bigint AS available_to_sell,
       COALESCE(ps.default_shared,false)::boolean AS default_shared,
       COALESCE(ps.stock_mode='shared' OR ps.default_shared,false)::boolean AS publication_shared,
       COALESCE(ps.available_online,0)::bigint AS available_online,
       COALESCE(ps.pos_revision,0)::bigint AS pos_revision,
       COALESCE(pa.remaining_quota,0)::bigint AS pos_remaining,
       COALESCE(can_reserve_before_publication(v.id) AND pa.transition_state='stable',false)::boolean AS can_reserve_before_publish,
       ARRAY(SELECT s.channel_id::text FROM publication_variant_selections s
             WHERE s.product_id=v.product_id AND NOT (v.id=ANY(s.variant_ids)) ORDER BY s.channel_id)::text[] AS excluded_channels
FROM product_variants v
JOIN products p ON p.id = v.product_id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
LEFT JOIN variant_publication_stock ps ON ps.variant_id = v.id
LEFT JOIN variant_pos_allocations pa ON pa.variant_id=v.id
WHERE v.product_id = sqlc.arg(product_id)::text::uuid
ORDER BY v.sku, v.id;

-- name: GetProduct :one
SELECT p.id::text AS id, p.name, p.category, p.brand, p.description, p.master_sku,
       p.currency, p.status, p.catalog_metadata, p.shopify_sync_version AS product_version,
       count(v.id)::bigint AS variant_count,
       COALESCE(sum(b.on_hand), 0)::bigint AS total_on_hand,
       COALESCE(sum(b.reserved), 0)::bigint AS total_reserved,
       COALESCE(sum(b.safety_buffer), 0)::bigint AS total_safety_buffer,
       (COALESCE(sum(b.on_hand), 0)::bigint - COALESCE(sum(b.reserved), 0)::bigint
          - COALESCE(sum(b.safety_buffer), 0)::bigint)::bigint AS total_available_to_sell
FROM products p
LEFT JOIN product_variants v ON v.product_id = p.id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE p.id = sqlc.arg(product_id)::text::uuid
GROUP BY p.id;

-- name: ResolveOrderVariant :one
-- Read-only lookup for order line resolution. It deliberately takes no lock: balances are
-- locked later, in ascending variant_id order, by reservations.TxEngine.
SELECT v.id::text AS variant_id, v.product_id::text AS product_id, v.sku, p.name AS product_name,
       v.price_minor, p.currency, (v.is_active AND p.is_active)::boolean AS is_active
FROM product_variants v
JOIN products p ON p.id = v.product_id
WHERE v.sku = sqlc.arg(sku)::text;

-- name: ListInventoryRows :many
-- Every variant gets a row. A missing balance is reported via has_balance so the caller
-- can refuse the whole page (see the plan, D9) rather than inventing a zero-stock record.
--
-- Newest variants first: the inventory screen is where an operator checks a product they
-- have just created, and a SKU-ordered walk can bury it pages deep behind older stock.
-- (created_at, id) is a total order, so the keyset cursor can resume without skipping or
-- repeating a row even when a whole product is inserted in one transaction.
SELECT v.id::text AS variant_id, v.product_id::text AS product_id, v.sku, v.color, v.size,
       v.created_at, p.name AS product_name, p.category, v.price_minor, p.currency,
       COALESCE((SELECT media.id::text
        FROM product_media media
        WHERE media.product_id = v.product_id
        ORDER BY (media.variant_id IS NULL) DESC, media.is_primary DESC, media.position, media.id
        LIMIT 1), '')::text AS primary_media_id,
       (b.variant_id IS NOT NULL)::boolean AS has_balance,
       COALESCE(b.on_hand, 0)::bigint AS on_hand,
       COALESCE(b.reserved, 0)::bigint AS reserved,
       COALESCE(b.safety_buffer, 0)::bigint AS safety_buffer,
       (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
          - COALESCE(b.safety_buffer, 0)::bigint)::bigint AS available_to_sell,
       COALESCE(b.version, 0)::bigint AS version,
       (pos.variant_id IS NOT NULL)::boolean AS has_pos_allocation,
       COALESCE(pos.mode, '')::text AS pos_mode, COALESCE(pos.desired_mode, '')::text AS desired_pos_mode,
       COALESCE(pos.desired_quota, 0)::bigint AS desired_pos_quota, COALESCE(pos.active_quota, 0)::bigint AS active_pos_quota,
       COALESCE(pos.remaining_quota, 0)::bigint AS pos_remaining, COALESCE(pos.revision, 0)::bigint AS pos_revision,
       COALESCE(pos.transition_state, '')::text AS pos_transition_state,
       CASE WHEN pos.transition_state = 'pending' THEN
              GREATEST(0::bigint,
                (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint - COALESCE(b.safety_buffer, 0)::bigint)
                - CASE WHEN pos.desired_mode = 'dedicated' THEN pos.desired_quota ELSE 0 END)
            WHEN pos.mode = 'dedicated' THEN
              GREATEST(0::bigint,
                (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint - COALESCE(b.safety_buffer, 0)::bigint)
                - pos.remaining_quota)
            ELSE (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
                  - COALESCE(b.safety_buffer, 0)::bigint)
       END::bigint AS online_budget,
       CASE WHEN pos.transition_state <> 'stable' THEN 0
            WHEN pos.mode = 'dedicated' THEN LEAST(pos.remaining_quota,
              (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
                - COALESCE(b.safety_buffer, 0)::bigint))
            ELSE (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
                  - COALESCE(b.safety_buffer, 0)::bigint)::bigint
       END::bigint AS pos_sellable
FROM product_variants v
JOIN products p ON p.id = v.product_id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
LEFT JOIN variant_pos_allocations pos ON pos.variant_id = v.id
WHERE (v.created_at, v.id) < (sqlc.arg(cursor_created_at)::timestamptz, sqlc.arg(cursor_id)::text::uuid)
  AND (sqlc.narg(query)::text IS NULL
       OR v.sku ILIKE '%' || sqlc.narg(query)::text || '%'
       OR p.name ILIKE '%' || sqlc.narg(query)::text || '%')
ORDER BY v.created_at DESC, v.id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: AdjustOnHand :one
-- The condition is the whole point: an issue (negative delta) may never push on_hand below
-- reserved + safety_buffer, because that would strand other customers' holds. Failing the
-- WHERE clause surfaces as a clean 409 instead of the DB's 23514 CHECK blowing up.
--
-- `previous` exists for the outbox, not for the arithmetic. The event written in this
-- transaction has to say what the balance was BEFORE as well as after, and a second SELECT
-- cannot supply that: under READ COMMITTED it reads a different snapshot, so a concurrent
-- adjustment between the two statements would put a number in the audit trail that was never
-- the balance at any instant. Both sides come from ONE statement, so they are the two ends
-- of one real transition.
WITH previous AS (
    SELECT on_hand, reserved, safety_buffer, version
    FROM inventory_balances WHERE variant_id = sqlc.arg(variant_id)::text::uuid
),
updated AS (
    UPDATE inventory_balances
    SET on_hand = on_hand + sqlc.arg(delta)::integer,
        version = version + 1,
        updated_at = clock_timestamp()
    WHERE variant_id = sqlc.arg(variant_id)::text::uuid
      AND on_hand::bigint + sqlc.arg(delta)::integer >= reserved::bigint + safety_buffer::bigint
      AND on_hand::bigint + sqlc.arg(delta)::integer >= 0
    RETURNING on_hand, reserved, safety_buffer, version,
        (on_hand::bigint - reserved::bigint - safety_buffer::bigint)::bigint AS available_to_sell
)
SELECT updated.on_hand, updated.reserved, updated.safety_buffer, updated.version,
       updated.available_to_sell,
       previous.on_hand AS previous_on_hand,
       previous.reserved AS previous_reserved,
       previous.safety_buffer AS previous_safety_buffer,
       previous.version AS previous_version
FROM updated LEFT JOIN previous ON true;
-- name: WriteProductStatus :one
-- The lifecycle move. The whole guard lives in the WHERE clause so the decision and the
-- write are ONE statement. A service that read the product, decided in Go, then wrote would
-- leave a gap where a second caller moves the status in between and this writer's decision
-- was already stale.
--
-- The allowed moves are an explicit edge list, not "any status that is not terminal". Both
-- readings would eventually disagree with an operator's mental model, and the edge list is
-- the one they can hold in their head. It is mirrored in Go by productTransitions; the test
-- TestSQLProductStatusGuardMatchesTheGoTable fails if the two drift apart.
--
-- is_active is derived from status IN THE SAME UPDATE, and this is the entire reason the
-- writer exists rather than leaving the column for an administrator to keep in step by hand.
-- Two columns that must agree, written by two writers, agree until the day someone forgets:
-- a product reads as sellable to LookupReservableVariant (which requires
-- v.is_active AND p.is_active) while the catalogue shows it archived, or the reverse. Deriving
-- it in one statement makes that state unreachable rather than merely unlikely.
--
--   active, out_of_stock  -> is_active = true  (the product is on sale; 'out_of_stock' is
--                                                   about the stock, not about the listing)
--   draft, paused, archived -> is_active = false
--
-- 'out_of_stock' is not a free choice. It is a claim that every variant is at zero
-- available-to-sell, so this statement verifies that claim against the same expression the
-- catalogue shows (on_hand - reserved - safety_buffer) and refuses to record it otherwise.
-- Otherwise a person could mark a well-stocked product out of stock and the catalogue would
-- disagree with itself on the next read.
--
-- updated_at is the transaction clock, never the request's.
UPDATE products p SET
    status = sqlc.arg(to_status)::text,
    is_active = sqlc.arg(to_status)::text IN ('active', 'out_of_stock'),
    updated_at = clock_timestamp()
WHERE p.id = sqlc.arg(product_id)::text::uuid
  AND (p.status, sqlc.arg(to_status)::text) IN (
        ('draft', 'active'),
        ('active', 'archived'), ('active', 'out_of_stock'),
        ('out_of_stock', 'active'), ('out_of_stock', 'archived'),
        ('active', 'paused'), ('out_of_stock', 'paused'),
        ('paused', 'active'), ('paused', 'archived'))
  AND (
        sqlc.arg(to_status)::text <> 'out_of_stock'
        OR NOT EXISTS (
            SELECT 1 FROM product_variants v
            JOIN inventory_balances b ON b.variant_id = v.id
            WHERE v.product_id = p.id
              AND b.on_hand::bigint - b.reserved::bigint - b.safety_buffer::bigint > 0))
RETURNING p.id::text AS id, p.status, p.is_active;

-- name: ProductWithheld :one
-- Whether a status move is withheld because the product's stock disagrees with it.
--
-- It exists so the caller can tell "that move is not in the lifecycle" from "that move is in
-- the lifecycle but the stock says otherwise" — 400 against 409. Without it, refusing to mark
-- a stocked product out_of_stock is a 409 whose body says nothing about why, and the only way
-- to find out is to go and count the variants.
SELECT EXISTS (
    SELECT 1 FROM product_variants v
    JOIN inventory_balances b ON b.variant_id = v.id
    WHERE v.product_id = sqlc.arg(product_id)::text::uuid
      AND b.on_hand::bigint - b.reserved::bigint - b.safety_buffer::bigint > 0
) AS has_stock;

-- name: GetProductStatus :one
-- Read the product's status under the same transaction that will move it, so the Go
-- lifecycle check decides against the real current value rather than one it inferred.
SELECT status, is_active::boolean AS is_active FROM products
WHERE id = sqlc.arg(product_id)::text::uuid FOR UPDATE;

-- name: RecordProductStatusChange :one
-- The append-only history, written in this transaction rather than after the commit.
--
-- A history row recorded outside the transaction that changed the status could outlive a
-- rollback and describe a move that never happened — an audit trail that lies about the one
-- thing it exists to record. The PRIMARY KEY default supplies the id; the CHECK on the table
-- refuses from_status = to_status, so a history row can never claim a no-op was a change.
INSERT INTO product_status_audit(product_id, from_status, to_status)
VALUES(sqlc.arg(product_id)::text::uuid, sqlc.arg(from_status)::text, sqlc.arg(to_status)::text)
RETURNING changed_at;

-- name: VariantIdentity :one
-- The SKU behind a variant id, for the outbox.
--
-- Resolved lazily and only when a recorder is attached, so the reservation engine's own hot
-- path pays nothing for the event it is not recording. A PK lookup, and the alternative —
-- threading the SKU down from every caller — would change the signatures of the hardest
-- functions in this repository to save one indexed read.
SELECT v.sku, v.product_id::text AS product_id
FROM product_variants v WHERE v.id = sqlc.arg(variant_id)::text::uuid;

-- name: UpdateVariant :one
-- The only writer of a variant's catalog fields, and the only one that may change its SKU or price.
--
-- Renaming a SKU is allowed but NOT silent: order_items keeps a snapshot of the SKU taken at
-- sale time, so sales history stays correct whatever happens here afterwards. What this
-- deliberately does not touch is the balance. Stock moves through the reservation engine or
-- through an adjustment, both of which write an event; a catalogue edit that changed on_hand
-- would be a stock change with no event, and the outbox would then describe a history that
-- never happened.
--
-- Color and size are unique per product, so a collision returns the constraint's own error
-- rather than being pre-checked: two concurrent renames can both pass a SELECT and only one
-- can win the index.
UPDATE product_variants
SET sku        = COALESCE(sqlc.narg(new_sku)::text, sku),
    color      = COALESCE(sqlc.narg(new_color)::text, color),
    size       = COALESCE(sqlc.narg(new_size)::text, size),
    price_minor = CASE WHEN sqlc.arg(set_price)::boolean
                       THEN sqlc.narg(new_price_minor)::bigint ELSE price_minor END,
    is_active  = COALESCE(sqlc.narg(new_is_active)::boolean, is_active),
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(variant_id)::text::uuid
RETURNING id::text AS id, product_id::text AS product_id, sku, color, size, is_active;

-- name: VariantHasOrderHistory :one
-- Whether this variant has ever appeared on a line item. A variant that has cannot be made
-- inactive silently: it disappears from the catalogue while its SKUs stay on historical
-- orders, and the report of "what did we sell last March" stops matching the catalogue.
SELECT EXISTS (SELECT 1 FROM order_items WHERE variant_id = sqlc.arg(variant_id)::text::uuid) AS has_history;

-- name: RecordVariantUpdate :one
-- The audit row, written in the same transaction as the change. The before/after pair is
-- carried in full rather than as a JSON patch, because "who changed this SKU" is answered by
-- reading the two values, not by replaying a diff.
INSERT INTO variant_update_audit (variant_id, from_sku, to_sku, from_color, to_color, from_size, to_size, reason)
VALUES (sqlc.arg(variant_id)::text::uuid, sqlc.arg(from_sku)::text, sqlc.arg(to_sku)::text,
        sqlc.arg(from_color)::text, sqlc.arg(to_color)::text, sqlc.arg(from_size)::text, sqlc.arg(to_size)::text,
        sqlc.arg(reason)::text)
RETURNING id::text AS id, changed_at;

-- name: LockProductVersionForUpdate :one
-- Serialize optimistic catalog updates on the same product. A blocked caller sees the latest
-- committed revision after the lock is acquired, even when another variant was edited first.
SELECT shopify_sync_version
FROM products
WHERE id = sqlc.arg(product_id)::text::uuid
FOR UPDATE;

-- name: LockProductCatalogForUpdate :one
SELECT id::text AS id, name, category, brand, description, catalog_metadata,
       shopify_sync_version AS product_version
FROM products
WHERE id = sqlc.arg(product_id)::text::uuid
FOR UPDATE;

-- name: UpdateProductCatalog :exec
UPDATE products
SET name = sqlc.arg(name)::text,
    category = sqlc.arg(category)::text,
    brand = sqlc.arg(brand)::text,
    description = sqlc.arg(description)::text,
    catalog_metadata = sqlc.arg(catalog_metadata)::jsonb,
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(product_id)::text::uuid;

-- name: RecordProductCatalogUpdate :exec
INSERT INTO product_catalog_audit (
    product_id, request_key, product_version_before, product_version_after,
    before_state, after_state, actor_user_id, reason
)
VALUES (
    sqlc.arg(product_id)::text::uuid,
    sqlc.arg(request_key)::text,
    sqlc.arg(product_version_before)::bigint,
    sqlc.arg(product_version_after)::bigint,
    sqlc.arg(before_state)::jsonb,
    sqlc.arg(after_state)::jsonb,
    sqlc.arg(actor_user_id)::text::uuid,
    sqlc.arg(reason)::text
);

-- name: RecordProductPriceUpdate :exec
INSERT INTO product_price_audit (
    product_id, variant_id, request_key, from_price_minor, to_price_minor,
    product_version_before, product_version_after, actor_user_id
)
VALUES (
    sqlc.arg(product_id)::text::uuid,
    sqlc.arg(variant_id)::text::uuid,
    sqlc.arg(request_key)::text,
    sqlc.narg(from_price_minor)::bigint,
    sqlc.narg(to_price_minor)::bigint,
    sqlc.arg(product_version_before)::bigint,
    sqlc.arg(product_version_after)::bigint,
    sqlc.arg(actor_user_id)::text::uuid
);

-- name: LockProductForVariantCreate :one
SELECT id::text AS id, status FROM products
WHERE id = sqlc.arg(product_id)::text::uuid
FOR UPDATE;

-- name: RecordProductVariantCreate :exec
INSERT INTO product_variant_create_audit (product_id, variant_id, request_key)
VALUES (sqlc.arg(product_id)::text::uuid, sqlc.arg(variant_id)::text::uuid, sqlc.arg(request_key)::text);

-- name: GetVariantForUpdate :one
-- Read inside the write transaction, immediately before the UPDATE, so the audit row records
-- what the row actually held rather than what the caller believed it held. A client that sent
-- a stale colour would otherwise write an audit line claiming the old colour was something it
-- never was.
SELECT v.id::text AS id, v.product_id::text AS product_id, v.sku, v.color,
       v.color_description, v.size, v.package_metadata, v.price_minor, v.barcode,
       v.is_active::boolean AS variant_is_active,
       (v.is_active AND p.is_active)::boolean AS is_active,
       (b.variant_id IS NOT NULL)::boolean AS has_balance,
       COALESCE(b.on_hand, 0)::bigint AS on_hand,
       COALESCE(b.reserved, 0)::bigint AS reserved,
       COALESCE(b.safety_buffer, 0)::bigint AS safety_buffer,
       (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
          - COALESCE(b.safety_buffer, 0)::bigint)::bigint AS available_to_sell
FROM product_variants v
JOIN products p ON p.id = v.product_id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE v.id = sqlc.arg(variant_id)::text::uuid
FOR UPDATE OF v;

-- name: FindProductByMasterSKU :one
-- The import's identity test. Non-null master SKUs are unique (migration 00027), so this is
-- an index lookup and the uniqueness is the constraint rather than a convention.
SELECT id::text AS id FROM products WHERE master_sku = sqlc.arg(master_sku)::text;

-- name: FindVariantBySKU :one
-- Whether a CSV line's SKU is already a sellable variant. The answer decides between creating a
-- product and attaching a variant to one that exists, and it is a separate lookup from the
-- master SKU on purpose: a file can legitimately add a colourway to an existing product.
SELECT v.id::text AS id, v.product_id::text AS product_id FROM product_variants v
WHERE v.sku = sqlc.arg(sku)::text;

-- name: FindVariantByAttributes :one
SELECT id::text AS id FROM product_variants
WHERE product_id = sqlc.arg(product_id)::text::uuid
  AND color = sqlc.arg(color)::text
  AND size = sqlc.arg(size)::text;

-- name: CreateImportedProduct :one
-- A product created by an import starts at 'draft', never 'active'.
--
-- This is the single most important decision in this file. An import is bulk data from a
-- spreadsheet a human edited; a typo in row 400 must not put a sellable product on the shelf
-- that nobody reviewed. 'draft' also means the lifecycle's only legal next move exists, so the
-- row is not created into a state it cannot leave.
INSERT INTO products (name, category, brand, master_sku, currency, status, is_active)
VALUES (sqlc.arg(name)::text, sqlc.arg(category)::text, sqlc.arg(brand)::text,
        sqlc.arg(master_sku)::text, sqlc.arg(currency)::text, 'draft', false)
RETURNING id::text AS id;

-- name: AttachImportedVariant :one
-- A variant added to a product that already exists.
--
-- The balance row is created here at zero, for the same reason the demo seed creates balances
-- without stocking anything: every variant has one, and the inventory list refuses to answer
-- while any variant is missing one (a row without a balance is an integrity gap, not zero
-- stock — see TestMissingBalanceIsNotFakeZeroStock). Creating it at zero keeps that invariant
-- true for imported rows.
--
-- Zero is honest here because it means exactly what it says: nothing has been counted into
-- this SKU yet. Stock still arrives only through an adjustment, which is the only path that
-- writes an outbox event.
WITH variant AS (
    INSERT INTO product_variants (product_id, sku, color, size, is_active)
    VALUES (sqlc.arg(product_id)::text::uuid, sqlc.arg(sku)::text, sqlc.arg(color)::text, sqlc.arg(size)::text, true)
    RETURNING id::text AS id, product_id::text AS product_id, sku
)
INSERT INTO inventory_balances (variant_id) SELECT id::uuid FROM variant
RETURNING variant_id::text AS id, (SELECT product_id FROM variant)::text AS product_id, (SELECT sku FROM variant) AS sku;

-- name: CreateProductVariant :one
WITH variant AS (
    INSERT INTO product_variants (
        product_id, sku, color, color_description, size, price_minor, barcode, is_active
    ) VALUES (
        sqlc.arg(product_id)::text::uuid, sqlc.arg(sku)::text, sqlc.arg(color)::text,
        sqlc.arg(color_description)::text, sqlc.arg(size)::text, sqlc.narg(price_minor)::bigint,
        sqlc.narg(barcode)::text, true
    )
    RETURNING id
)
INSERT INTO inventory_balances (variant_id)
SELECT id FROM variant
RETURNING variant_id::text AS id;

-- name: CreateProduct :one
INSERT INTO products (name, category, brand, description, master_sku, currency, status, is_active, catalog_metadata)
VALUES (sqlc.arg(name)::text, sqlc.arg(category)::text, sqlc.arg(brand)::text,
        sqlc.arg(description)::text, sqlc.arg(master_sku)::text, sqlc.arg(currency)::text,
        'draft', false, sqlc.arg(catalog_metadata)::jsonb)
RETURNING id::text AS id;

-- name: RecordProductCreate :exec
INSERT INTO product_create_audit (product_id, request_key)
VALUES (sqlc.arg(product_id)::text::uuid, sqlc.arg(request_key)::text);

-- name: RecordImportLine :one
INSERT INTO product_import_audit (import_batch_id, row_number, product_id, sku, action)
VALUES (sqlc.arg(import_batch_id)::text::uuid, sqlc.arg(row_number)::int, sqlc.arg(product_id)::text::uuid,
        sqlc.arg(sku)::text, sqlc.arg(action)::text)
RETURNING id::text AS id;

-- name: NewImportBatchID :one
-- The batch identifier comes from the database rather than from a UUID library in Go.
-- gen_random_uuid() is pgcrypto's, it is the same generator products.id already uses, and it
-- keeps the import path free of a dependency whose only job would be to produce the same 16
-- bytes. Asking the database also means a dry run and a real run mint their id the same way.
SELECT gen_random_uuid()::text AS batch_id;
