# Acceptance report — quản lý bán hàng đa kênh

Ngày: 2026-10-31
Branch: `main`
Trạng thái live connector: `LIVE_SANDBOX_BLOCKED`

## Kết quả offline

| Hạng mục | Kết quả | Bằng chứng |
|---|---|---|
| Go unit tests | PASS | `go test ./...` |
| Go PostgreSQL integration | PASS | `orders`, `pricing`, `reports`, `transport`, test chạy qua `testdb` với schema `datt_test_*` trên container PostgreSQL test riêng |
| Seller tests | PASS | `npx vitest run --maxWorkers=1`: 58 files, 482 tests |
| Seller typecheck/build | PASS | `npm run build` |
| Docker images | PASS | `docker compose build api web migrate`; images `datt-api`, `datt-web`, `datt-migrate` |
| Diff whitespace | PASS | `git diff --check` |

## Kịch bản A–G

| Scenario | Trạng thái | Ghi chú |
|---|---|---|
| A — Core → Shopify | Offline PASS / live BLOCKED | Có product publication, channel pricing, inventory/order integrations và Shopify fulfillment. Chưa có Dev Store credentials để tạo listing, đặt đơn thật và xác minh readback. |
| B — Core → WooCommerce | Offline PASS / live BLOCKED | Có REST product sync, order webhook/polling và retry. Chưa thực hiện checkout/readback trên development store cho lượt nghiệm thu này. |
| C — Core → eBay | Offline PASS / live BLOCKED | Có inventory item/offer lifecycle, pricing và fulfillment API route. Chưa có tài khoản Sandbox đủ điều kiện để publish và kiểm tra live. |
| D — Marketplace → Core product import | SKIPPED | Phase 06 được người dùng yêu cầu bỏ qua. |
| E — cạnh tranh tồn kho đa kênh | Offline PARTIAL / live BLOCKED | Order duplicate, out-of-order cancellation, transaction retry, reservation và outbox có integration coverage. Chưa chạy tải đồng thời qua nhiều connector thật, restart worker và reconciliation E2E. |
| F — returns | Offline PASS / marketplace BLOCKED | Integration test xác nhận chỉ 1 sellable unit được restock và replay không restock lần hai. Marketplace return ingestion chưa có connector capability được xác minh. |
| G — commercial data | Offline PASS / live BLOCKED | Parser/model giữ currency, amount observation, line values và payment evidence riêng settlement; báo cáo không cộng khác currency. Chưa đối soát order/refund/fees thật từ seller accounts. |

## Giới hạn bằng chứng

- Integration tests dùng disposable PostgreSQL schemas; kết quả này không phải live marketplace verification.
- API/web/migrate image đã build nhưng container đang chạy chưa được recreate. Chưa áp migration lên database của deployment.
- Không có bằng chứng verified về refund totals hoặc seller fees. UI/API không gọi các giá trị này là revenue/settlement.
- Không chạy Scenario D vì phạm vi Phase 06 bị loại trừ.

## Điều kiện để đổi sang `LIVE_VERIFIED`

Chạy từng scenario A/B/C trên đúng Shopify Dev Store, WooCommerce development store và eBay Sandbox seller đã cấp quyền; lưu environment, API scopes, timestamp, remote IDs, readback và kết quả đối chiếu tồn/giá/order. Chỉ đánh dấu một connector `LIVE_VERIFIED` sau khi có các bằng chứng đó.
