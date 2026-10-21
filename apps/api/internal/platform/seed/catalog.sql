-- The 00004 columns are named explicitly rather than left to the column defaults. Adding a
-- column with a DEFAULT backfills existing rows without rewriting them, which is how a
-- database seeded before 00004 ends up carrying a different product than a fresh one.
-- price_minor matters most: an order cannot total a line with no price, and a demo
-- catalogue where every SKU is unsellable is not a useful demo.
--
-- The catalogue covers every canonical SKU the Seller App fixtures name, so a screen wired
-- to the API finds the same rows the fixture fallback would have shown. A POS basket built
-- from the fixture must sell, and a SKU the database has never heard of is a 404 at the
-- moment of payment.
--
-- The canonical SKUs themselves are NEVER parsed for attributes. Colour and size are stated
-- per variant here, the way a real catalogue import states them; the fact that
-- SHOE-001-BLK-42 spells out "BLACK" and "42" is a naming convention, not an input.
--
-- currency is VND throughout, and price_minor is minor units. VND has no circulating minor
-- unit, so one minor unit here means one đồng and the values below read like plain đồng
-- amounts. A currency with real minor units would need its prices divided by 100, and mixing
-- the two conventions inside one catalogue is how a total ends up 100x out.
--
-- on_hand and safety_buffer are also ZERO for every seeded variant. That is not laziness,
-- it is the only way this seed can be re-run: balances are inserted ON CONFLICT DO NOTHING,
-- so a variant whose balance row already exists keeps whatever the shop has, and a variant
-- the seed has never stocked stays at zero rather than inventing a balance row for it. The
-- live state a demo shop should look like — units on hand, held units, a buffer — is then
-- built by actually selling, holding and adjusting, which is what the write smoke scripts
-- and dbtool do. Inventing a starting quantity here would have meant a second, fictional
-- source of truth for stock: ResetDemoStock could restore numbers nothing had ever sold,
-- and a fresh demo database would report inventory the shop has never had.
--
-- What that costs is the out_of_stock and low_stock rows. Those are still REACHABLE, and
-- deliberately: a variant with no balance row at all is refused by GET /api/v1/inventory
-- with a 503 rather than reported as zero, so a demo catalogue has to have a balance row for
-- every variant it lists.
INSERT INTO products (id,name,category,brand,description,master_sku,currency,status,is_active) VALUES
('10000000-0000-4000-8000-000000000001','Running Shoe 001','FOOTWEAR','Northline',
 'Demo running shoe, the product the inventory and order fixtures both use.',
  'SHOE-001','VND','active',true),
('10000000-0000-4000-8000-000000000002','Thermal Insulated Bottle 750ml','ACCESSORIES','Northline',
 'Demo insulated bottle, the accessory the product fixtures list as a whole product.',
  'BTL-750','VND','active',true),
('10000000-0000-4000-8000-000000000003','Oversized Boxy Heavy Tee','APPAREL','Northline',
 'Demo heavyweight tee, the apparel product the product fixtures list in full.',
  'TEE-OVS','VND','active',true),
('10000000-0000-4000-8000-000000000004','Heavyweight French Terry Hoodie','APPAREL','Northline',
 'Demo hoodie, seeded as a draft so the catalogue screen has a non-active row to show.',
  'HD-FTR','VND','draft',false),
('10000000-0000-4000-8000-000000000005','Minimalist Leather Zip Wallet','ACCESSORIES','Northline',
 'Demo wallet, seeded as active so the low-stock path is reachable once stock exists.',
  'WLT-ZIP','VND','active',true),
('10000000-0000-4000-8000-000000000006','Performance Grip Socks (3-Pack)','ACCESSORIES','Northline',
 'Demo socks, the remaining whole product the product fixtures list.',
  'SCK-GRIP','VND','active',true),
('10000000-0000-4000-8000-000000000007','Corduroy Overshirt Autumn Edition','APPAREL','Northline',
 'Demo overshirt, the last whole product the product fixtures list.',
  'SHT-CORD','VND','active',true),
('10000000-0000-4000-8000-000000000008','AeroGlide Runner 001','FOOTWEAR','Northline',
 'Demo running shoe, the product the POS fixture lists under its retail name.',
  'SHOE-AG1','VND','active',true),
('10000000-0000-4000-8000-000000000009','Minimalist Leather Tote','ACCESSORIES','Northline',
 'Demo tote, the bag line the POS fixture sells.',
  'BAG-TOT','VND','active',true),
('10000000-0000-4000-8000-000000000010','Nordic Oxford Derbies','FOOTWEAR','Northline',
 'Demo derby shoe, the second shoe line the POS fixture sells.',
  'SHOE-OXF','VND','active',true),
('10000000-0000-4000-8000-000000000011','Canvas Utility Crossbody','ACCESSORIES','Northline',
 'Demo crossbody, the third bag line the POS fixture sells.',
  'BAG-CRB','VND','active',true),
('10000000-0000-4000-8000-000000000012','Silk-Touch Linen Overshirt','APPAREL','Northline',
 'Demo linen overshirt, the apparel line the POS fixture sells.',
  'APP-LSH','VND','active',true),
-- The inventory-management fixture's own SKUs. Seeded as separate products because the
-- schema forbids two variants of one product sharing a colour and size, and these SKUs
-- repeat attributes the product fixture's tee and wallet already use.
('10000000-0000-4000-8000-000000000013','Oversized Boxy Tee (Inventory)','APPAREL','Northline',
 'Demo tee SKUs that only the inventory-management fixture names, as their own product so the schema allows them.',
  'TEE-OVS-ALT','VND','active',true),
('10000000-0000-4000-8000-000000000014','Vintage Leather Zip Wallet (Inventory)','ACCESSORIES','Northline',
 'Demo wallet SKU that only the inventory-management fixture names, as its own product so the schema allows it.',
  'WLT-ZIP-ALT','VND','active',true)
ON CONFLICT (id) DO UPDATE SET
    name=EXCLUDED.name, category=EXCLUDED.category, brand=EXCLUDED.brand,
    description=EXCLUDED.description, master_sku=EXCLUDED.master_sku,
    currency=EXCLUDED.currency, status=EXCLUDED.status, is_active=EXCLUDED.is_active;

-- The four original demo variants keep their ids: the integration tests and the write smoke
-- scripts address them directly, and an id that moved would silently point them at a
-- different variant. Everything after them is new.
INSERT INTO product_variants (id,product_id,sku,color,size,price_minor,color_description) VALUES
('20000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000001','SHOE-001-BLK-41','BLACK','41',990000,'Black'),
('20000000-0000-4000-8000-000000000002','10000000-0000-4000-8000-000000000001','SHOE-001-BLK-42','BLACK','42',990000,'Black'),
('20000000-0000-4000-8000-000000000003','10000000-0000-4000-8000-000000000001','SHOE-001-WHT-41','WHITE','41',990000,'White'),
('20000000-0000-4000-8000-000000000004','10000000-0000-4000-8000-000000000001','SHOE-001-WHT-42','WHITE','42',990000,'White'),
-- Accessories product fixtures.
--
-- BTL-750 and BOT-750 are the SAME bottle written two ways, because two fixtures disagree:
-- products.ts calls the variants BOT-750-BLK/STL/OLV, while inventory-management.ts spells
-- one of them BTL-750-BLK. Both spellings are seeded deliberately. An out_of_stock product
-- has no line items and no reservations anywhere in the database, so the two cannot collide
-- on product_variants_attributes_unique — and the alternative, seeding only one spelling,
-- leaves a SKU the inventory screen looks up as a 404. This mismatch is a fixture bug, and
-- it is recorded in docs/FIXTURES.md rather than papered over by quietly picking a winner.
('20000000-0000-4000-8000-000000000005','10000000-0000-4000-8000-000000000002','BTL-750-BLK','BLACK','750ML',185000,'Black'),
('20000000-0000-4000-8000-000000000006','10000000-0000-4000-8000-000000000002','BOT-750-STL','STEEL','750ML',185000,'Brushed steel'),
('20000000-0000-4000-8000-000000000007','10000000-0000-4000-8000-000000000002','BOT-750-OLV','OLIVE','750ML',185000,'Olive'),
('20000000-0000-4000-8000-000000000008','10000000-0000-4000-8000-000000000005','WLT-ZIP-TAN','TAN','ONE-SIZE',2450000,'Tan'),
('20000000-0000-4000-8000-000000000009','10000000-0000-4000-8000-000000000005','WLT-ZIP-BLK','BLACK','ONE-SIZE',2450000,'Black'),
('20000000-0000-4000-8000-000000000010','10000000-0000-4000-8000-000000000006','SCK-GRIP-BLK','BLACK','M-L',95000,'Black'),
('20000000-0000-4000-8000-000000000011','10000000-0000-4000-8000-000000000006','SCK-GRIP-WHT','WHITE','M-L',95000,'White'),
-- Apparel product fixtures.
('20000000-0000-4000-8000-000000000012','10000000-0000-4000-8000-000000000003','TEE-OVS-CREAM-M','CREAM','M',420000,'Kem'),
('20000000-0000-4000-8000-000000000013','10000000-0000-4000-8000-000000000003','TEE-OVS-CREAM-L','CREAM','L',420000,'Kem'),
('20000000-0000-4000-8000-000000000014','10000000-0000-4000-8000-000000000003','TEE-OVS-WHT-M','WHITE','M',420000,'Trắng'),
('20000000-0000-4000-8000-000000000015','10000000-0000-4000-8000-000000000003','TEE-OVS-WHT-L','WHITE','L',420000,'Trắng'),
('20000000-0000-4000-8000-000000000016','10000000-0000-4000-8000-000000000003','TEE-OVS-BLK-M','BLACK','M',420000,'Đen'),
('20000000-0000-4000-8000-000000000017','10000000-0000-4000-8000-000000000003','TEE-OVS-BLK-L','BLACK','L',420000,'Đen'),
('20000000-0000-4000-8000-000000000018','10000000-0000-4000-8000-000000000004','HD-FTR-BLK-M','BLACK','M',790000,'Đen'),
('20000000-0000-4000-8000-000000000019','10000000-0000-4000-8000-000000000004','HD-FTR-BLK-L','BLACK','L',790000,'Đen'),
('20000000-0000-4000-8000-000000000020','10000000-0000-4000-8000-000000000004','HD-FTR-GRY-M','GREY','M',790000,'Xám'),
('20000000-0000-4000-8000-000000000021','10000000-0000-4000-8000-000000000004','HD-FTR-GRY-L','GREY','L',790000,'Xám'),
('20000000-0000-4000-8000-000000000022','10000000-0000-4000-8000-000000000007','SHT-CORD-OLV-S','OLIVE','S',1250000,'Olive'),
('20000000-0000-4000-8000-000000000023','10000000-0000-4000-8000-000000000007','SHT-CORD-OLV-M','OLIVE','M',1250000,'Olive'),
('20000000-0000-4000-8000-000000000024','10000000-0000-4000-8000-000000000007','SHT-CORD-OLV-L','OLIVE','L',1250000,'Olive'),
('20000000-0000-4000-8000-000000000025','10000000-0000-4000-8000-000000000007','SHT-CORD-TAN-M','TAN','M',1250000,'Nâu'),
('20000000-0000-4000-8000-000000000026','10000000-0000-4000-8000-000000000007','SHT-CORD-TAN-L','TAN','L',1250000,'Nâu'),
-- The two SKUs ONLY the inventory-management fixture uses, plus the wallet it spells a
-- second way. Each gets its OWN product, because the schema's UNIQUE (product_id, color,
-- size) refuses two variants of one product that differ only by SKU: TEE-OVS-CRM-L would
-- collide with the product fixture's TEE-OVS-CREAM-L, and WLT-ZIP-TAN-01 with WLT-ZIP-TAN.
--
-- Their colours and sizes are therefore stated on their own products rather than repeated
-- under the tee and wallet. That is the right way to satisfy the constraint — a shop really
-- does sell these as their own SKUs — and it is also why the catalogue shows these rows
-- separately from the products fixture's rows. Recorded in docs/FIXTURES.md.
('20000000-0000-4000-8000-000000000027','10000000-0000-4000-8000-000000000013','TEE-OVS-CRM-L','CREAM','L',420000,'Kem'),
('20000000-0000-4000-8000-000000000028','10000000-0000-4000-8000-000000000013','TEE-OVS-BLK-XL','BLACK','XL',420000,'Đen'),
('20000000-0000-4000-8000-000000000029','10000000-0000-4000-8000-000000000014','WLT-ZIP-TAN-01','TAN','ONE-SIZE',2450000,'Nâu vàng'),
-- POS fixture lines. SHOE-001-CRM-39 is deliberately a second shoe of product 1 rather than
-- a ninth product: the POS fixture calls it "AeroGlide Runner 001" in cream size 39, and the
-- sync fixture lists SHOE-001-CRM-39 beside SHOE-001-BLK-42 as variants of one shoe. That
-- makes it the one SKU whose product placement is agreed on by two fixtures.
('20000000-0000-4000-8000-000000000030','10000000-0000-4000-8000-000000000001','SHOE-001-CRM-39','CREAM','39',1850000,'Trắng kem'),
('20000000-0000-4000-8000-000000000031','10000000-0000-4000-8000-000000000009','BAG-TOT-TAN-01','TAN','ONE-SIZE',2450000,'Nâu tan'),
('20000000-0000-4000-8000-000000000032','10000000-0000-4000-8000-000000000010','SHOE-OXF-BRN-41','BROWN','41',2200000,'Nâu espresso'),
('20000000-0000-4000-8000-000000000033','10000000-0000-4000-8000-000000000011','BAG-CRB-OLV-M','OLIVE','M',1150000,'Xanh olive'),
('20000000-0000-4000-8000-000000000034','10000000-0000-4000-8000-000000000012','APP-LSH-CHR-L','CHARCOAL','L',1450000,'Than chì')
ON CONFLICT (id) DO UPDATE SET
    product_id=EXCLUDED.product_id, sku=EXCLUDED.sku, color=EXCLUDED.color,
    size=EXCLUDED.size, price_minor=EXCLUDED.price_minor,
    color_description=EXCLUDED.color_description;

-- Balances are the one thing the seed must never touch: ON CONFLICT DO NOTHING, so a rerun
-- cannot hand a demo catalogue fresh stock over stock a previous smoke run already sold.
--
-- A balance row exists for EVERY variant, because GET /api/v1/inventory refuses to answer 200
-- with a missing one — it answers 503 for the whole page rather than silently dropping a row
-- that happens to be sold out. An out_of_stock row and a row that does not exist are
-- different facts, and this table is where that difference lives.
--
-- reserved and safety_buffer are deliberately zero: a seeded balance with a hold behind it
-- is a hold the shop cannot explain and cannot release, so the demo catalogue would begin
-- with inventory permanently reserved. Stock states are reached by selling and adjusting.
INSERT INTO inventory_balances (variant_id,on_hand,reserved,safety_buffer) VALUES
('20000000-0000-4000-8000-000000000001',5,0,0),
('20000000-0000-4000-8000-000000000002',10,0,0),
('20000000-0000-4000-8000-000000000003',7,0,0),
('20000000-0000-4000-8000-000000000004',3,0,0),
('20000000-0000-4000-8000-000000000005',0,0,0),
('20000000-0000-4000-8000-000000000006',0,0,0),
('20000000-0000-4000-8000-000000000007',0,0,0),
('20000000-0000-4000-8000-000000000008',0,0,0),
('20000000-0000-4000-8000-000000000009',0,0,0),
('20000000-0000-4000-8000-000000000010',0,0,0),
('20000000-0000-4000-8000-000000000011',0,0,0),
('20000000-0000-4000-8000-000000000012',0,0,0),
('20000000-0000-4000-8000-000000000013',0,0,0),
('20000000-0000-4000-8000-000000000014',0,0,0),
('20000000-0000-4000-8000-000000000015',0,0,0),
('20000000-0000-4000-8000-000000000016',0,0,0),
('20000000-0000-4000-8000-000000000017',0,0,0),
('20000000-0000-4000-8000-000000000018',0,0,0),
('20000000-0000-4000-8000-000000000019',0,0,0),
('20000000-0000-4000-8000-000000000020',0,0,0),
('20000000-0000-4000-8000-000000000021',0,0,0),
('20000000-0000-4000-8000-000000000022',0,0,0),
('20000000-0000-4000-8000-000000000023',0,0,0),
('20000000-0000-4000-8000-000000000024',0,0,0),
('20000000-0000-4000-8000-000000000025',0,0,0),
('20000000-0000-4000-8000-000000000026',0,0,0),
('20000000-0000-4000-8000-000000000027',0,0,0),
('20000000-0000-4000-8000-000000000028',0,0,0),
('20000000-0000-4000-8000-000000000029',0,0,0),
('20000000-0000-4000-8000-000000000030',0,0,0),
('20000000-0000-4000-8000-000000000031',0,0,0),
('20000000-0000-4000-8000-000000000032',0,0,0),
('20000000-0000-4000-8000-000000000033',0,0,0),
('20000000-0000-4000-8000-000000000034',0,0,0)
ON CONFLICT (variant_id) DO NOTHING;
