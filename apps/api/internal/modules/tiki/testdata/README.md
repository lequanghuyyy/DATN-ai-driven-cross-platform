# Tiki normalization fixtures

Inspected 2026-11-29. These are synthetic, reduced fixtures, **not live API captures**.

- `product-v2.1.json`: shape from [Get latest products v2.1](https://open.tiki.vn/docs/docs/current/api-references/product-api/). The documented listing omits `active`. The documented warehouse sample contains `quantity_reserved: -37`. IDs and price are deliberately enlarged to exercise exact parsing; empty seller SKU, zero available quantity and canary unknown fields exercise presence/redaction.
- `order-v2.json`: reduced [Order V2 sample](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-v2/) and [Order Item](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-item-v2/). Seller ID is changed to the isolated test seller, line ID is enlarged, names/images/address are synthetic. The source itself pairs COD, `is_prepaid:false`, `status:success`, zero grand total and signed seller fees.
- Timestamp rule: [Order API](https://open.tiki.vn/docs/docs/current/api-references/order-api-v2/) specifies `yyyy-MM-dd HH:mm:ss` at UTC+07:00.
- Status vocabulary: [Order Status](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-status-v2/). Tests deliberately substitute unknown values; these are not claimed to be real statuses.
- Inline pagination fixtures in `catalog_test.go` model the Product API `data`/`paging` envelope, with synthetic missing/duplicate/changing pages.

No currency is documented in these bodies. Order tests supply `VND` explicitly as caller-established context; catalog prices remain currency-unverified.
