# Fixture mismatches — known inconsistencies in the Seller App mocks

`apps/seller/src/mocks/*` were written screen by screen and never reconciled with each
other. The backend seed
(`apps/api/internal/platform/seed/catalog.sql`) now covers every canonical SKU those
fixtures name, and in doing so had to make decisions about SKUs that two fixtures spell
differently, or place differently.

**This file records those decisions. It is not a list of things to do later — each entry is
a deliberate call, and the seed test
`apps/api/internal/platform/seed/stock_test.go` enforces it.**

The rule everywhere below: **the seed serves the fixtures.** Until the fixtures are
reconciled, the database must contain every SKU any screen looks up, even where two screens
disagree about what that SKU is called.

---

## 1. The 750ml bottle is `BTL-750` in one fixture and `BOT-750` in another

| Fixture | SKU |
|---|---|
| `mocks/inventory-management.ts` | `BTL-750-BLK` |
| `mocks/products.ts` | `BOT-750-BLK`, `BOT-750-STL`, `BOT-750-OLV` |

`products.ts` calls the product "Thermal Insulated Bottle 750ml"; `inventory-management.ts`
calls it "Thermal Bottle 750ml" and prefixes `BTL-`. They are the same product.

**Decision.** Seed all three `BOT-750-*` variants plus `BTL-750-BLK`, all on one product.
The schema's `UNIQUE (product_id, color, size)` would normally forbid `BTL-750-BLK` beside
`BOT-750-BLK` — same product, same colour, same size. It does not apply here because
`products.ts` marks the bottle product `state: 'out_of_stock'` with `total: 0`, so it can
never have a line item or a reservation anywhere in the database. The two spellings
therefore cannot collide.

If that product ever gains stock, the collision becomes real and one of the two fixture
spellings has to go. The fix belongs in the fixtures.

## 2. Three SKUs exist in `inventory-management.ts` but not in `products.ts`

| SKU | In `products.ts`? |
|---|---|
| `TEE-OVS-CRM-L` | No — the fixture has `TEE-OVS-CREAM-L` |
| `TEE-OVS-BLK-XL` | No — the fixture has no XL tee |
| `WLT-ZIP-TAN-01` | No — the fixture has `WLT-ZIP-TAN` |

**Decision.** Seed all three as variants of their **own** products, `TEE-OVS-ALT` and
`WLT-ZIP-ALT`, rather than as extra sizes of the product fixture's tee and wallet.

The reason is the same `UNIQUE (product_id, color, size)`: `TEE-OVS-CRM-L` would collide
with `TEE-OVS-CREAM-L` (both CREAM/L on the tee), and `WLT-ZIP-TAN-01` with `WLT-ZIP-TAN`.
Their attributes are therefore stated on their own products instead of repeated.

**Consequence.** `GET /api/v1/products` shows two tee rows and two wallet rows. That is a
real, visible artefact of the fixtures disagreeing, and it should disappear when
`inventory-management.ts` is switched to the API and its SKUs are reconciled.

## 3. `SHOE-001-CRM-39` belongs to product 1, not to the POS fixture's "AeroGlide Runner"

`mocks/pos.ts` lists `SHOE-001-CRM-39` as "AeroGlide Runner 001 / Trắng kem / 39", which
would place it on a product called AeroGlide. But the SKU prefix says `SHOE-001`, and
`mocks/sync.ts` lists `SHOE-001-CRM-39` and `SHOE-001-BLK-42` together as variants of one
shoe.

**Decision.** Seed it on **product 1**, "Running Shoe 001", alongside `SHOE-001-BLK-42`.
Two fixtures place it on the same product; the POS fixture's product name is retail
branding and `products.ts` shows the same thing — "Pro Lightweight Runner 001" for the
`SHOE-001-*` SKUs.

Never parse attributes out of a SKU string to settle this. The colour and size are stated
on the variant row; the fact that the SKU happens to start with `SHOE-001-` is a naming
convention, not data.

## 4. Prices are VND, and VND has no minor unit

The contract carries money as integer minor units (`price_minor`, decision D7 in the plan).
`products.ts` and `pos.ts` display prices in four currencies — VND, USD, SGD, MYR — as
floating-point major units (`price: 129` alongside `priceDisplay: '1.850.000₫'`).

**Decision.** The whole seed catalogue is **VND**, and one `price_minor` means one đồng. So
`SHOE-001-BLK-42` is `990000`, which is 990,000₫.

The POS fixture's own `priceValue` numbers (1850000, 2450000, 2200000, 1150000, 1450000)
are already VND major units and are used verbatim as minor units. Mixing a real minor-unit
currency into this catalogue without dividing by 100 would make every total wrong by exactly
100x, so a second currency cannot simply be added later.

## 5. Fixture stock numbers are not seeded

`pos.ts` and `inventory-management.ts` carry `onHand`, `reserved` and `safetyBuffer`
numbers. The seed does **not** reproduce them: balances are inserted
`ON CONFLICT DO NOTHING`, so a variant whose balance row already exists keeps whatever the
shop has, and every new variant starts at **zero**.

**Decision.** The seed creates identity and price, never stock. A seeded quantity would be a
second source of truth that no order could ever have moved, and `ResetDemoStock` would be
restoring numbers nothing ever sold — which is exactly the stock-lying-about-orders state
this system exists to prevent.

**Consequence.** Out-of-stock and low-stock states are reached the honest way: sell, hold,
adjust, or let a hold expire. `seed` prints these two lines on completion:

```
The seed creates products, prices and balances but stocks nothing new. To have stock to sell:
  - POST /api/v1/inventory/adjust with a positive delta (the real path, and audited), or
  - sell to a test database, which is what the write smoke scripts do.
```

A balance row at zero still has to exist for every variant, because `GET /api/v1/inventory`
answers **503 for the whole page** rather than reporting a variant with no balance row as
sold out.

## 6. `orders.sql` fixture money is in mixed currencies

`mocks/orders.ts` lists orders in more than one currency. `POST /api/v1/orders` refuses a
cart whose lines do not share one currency, so the multi-currency order states in the
fixture cannot be created through the API at all. This is correct behaviour and not a seed
problem — it is recorded here so nobody tries to "fix" the API to accept them.