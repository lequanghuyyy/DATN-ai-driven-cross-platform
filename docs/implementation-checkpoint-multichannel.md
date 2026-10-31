# Checkpoint: hoàn thiện quản lý bán hàng đa kênh

Ngày ghi nhận: 2026-10-31
Branch: `feat/multichannel-commerce-completion`
Worktree: `C:\Users\admin\.codex\worktrees\multichannel-commerce-completion\DATT-ai-driven-cross-platform`

## Quyết định phạm vi

- Phase 06 — Nhập sản phẩm từ marketplace về OctoFlow — được người dùng yêu cầu bỏ qua. Không triển khai Phase 06; không thay thế quy trình import mapping hiện có.
- Hoàn tất Phase 05, sau đó dừng. Không bắt đầu Phase 07 trở đi trong lượt này.
- Tiếp tục công việc còn lại ở Phase 07 khi người dùng yêu cầu.

## Trạng thái đến checkpoint

- Phase 01–04 đã có trên branch trong các commit trước: `e83c77e`, `f25a297`, `b341e59`, `addf079`, `4e6768b`, `a4f4553`.
- Phase 05 — eBay Inventory Item, Offer, publish, giá và fulfillment/tracking — đã được triển khai trong commit `9dae49a`. Commit tài liệu checkpoint này đứng ngay sau commit Phase 05.
- Migrations Phase 05: `00060_ebay_product_lifecycle.sql`, `00061_ebay_fulfillment_records.sql`.
- Không có kết quả live eBay Sandbox. Ghi trạng thái `LIVE_SANDBOX_BLOCKED`; không diễn giải test mock hoặc test DB thành xác minh API thật. Các write flags mặc định tắt, chỉ hỗ trợ Sandbox ở môi trường không production, và production từ chối bật write flags.

### Phạm vi Phase 05 đã làm

- eBay OAuth scopes chỉ thêm inventory/fulfillment write scope tương ứng với feature flag được bật.
- Quản lý Inventory Location, Inventory Item, Offer, variation group, publish/withdraw, giá theo currency eBay nhập thủ công, trạng thái/job và readback.
- Thêm UI sản phẩm eBay để chọn category/aspects, policy, location và giá; thao tác ghi có xác nhận rõ ràng.
- Thêm shipping fulfillment API đọc/tạo, idempotency key, kiểm tra order đã import và thanh toán, đối chiếu line item/quantity, đọc lại kết quả eBay rồi mới chuyển Core sang `shipped`.
- Khi fulfillment đang xử lý hoặc chưa được đối soát, Core từ chối hủy đơn. Ghi nhận lịch sử fulfillment không bị xóa bởi rollback migration.
- eBay notifications vẫn là `CAPABILITY_UNAVAILABLE`; order polling hiện tại tiếp tục làm fallback.

## Việc còn lại để triển khai sau

### Phase 07 — Giá riêng theo kênh

- Thiết kế giá Core và giá override theo Shopify/eBay/WooCommerce, gồm currency, trạng thái desired/last pushed/last verified, revision và drift.
- Thay đổi giá Core chỉ enqueue kênh không có override; không sửa inventory.
- Xác minh ownership, currency, mapping, version; ghi remote và readback; giữ giá đã xác minh gần nhất khi lỗi.
- Không quy đổi tiền nếu chưa có nguồn tỷ giá và quy tắc làm tròn được xác minh.

### Phase 08 — Dữ liệu thương mại và đơn hàng

- Mở rộng order/line snapshots cho giá bán thực tế, giảm giá, phí, thuế, currency và shipping; biểu diễn rõ missing/unknown khác zero.
- Tách payment evidence khỏi settlement; chỉ lưu PII khi scope cho phép.
- Thêm cập nhật đơn/quarantine an toàn và bổ sung parser Shopify/eBay; giữ WooCommerce hiện có.
- Không cộng tổng tiền khác currency và không biến dữ liệu giả lập thành giao dịch thật.

### Phase 09 — POS, shipment, returns và reports

- Bổ sung shipment tracking, return lifecycle và metadata marketplace ở order detail; có thể nối UI tới eBay fulfillment routes đã làm trong Phase 05.
- Hoàn thiện POS tổng tiền/giảm giá/payment/change và reports có filter channel/date, currency, payment evidence, returns và lỗi đồng bộ.
- Refund mutation vẫn để ngoài phạm vi nếu chưa có thiết kế/endpoint an toàn.

### Phase 10 — UX quản lý đa kênh

- Hoàn thiện màn sản phẩm, kho, channel, order, POS và reports theo API thật; responsive desktop/mobile.
- Hiển thị trạng thái publish, mapping, giá, lỗi, job history và retry đúng khả năng backend.
- Không để nút giả hoạt động hoặc dữ liệu placeholder trông như dữ liệu marketplace thật.

### Phase 11 — Nghiệm thu

- Bổ sung unit/integration coverage cho revisions, mappings, duplicate SKU, ownership, readback mismatch, leases, idempotency, cancel/unpublish, order import, duplicate/out-of-order events, reconciliation, partial failure, CSRF, permission và PII redaction.
- Chạy các scenario A–G trong prompt gốc khi môi trường phù hợp; lưu kết quả, không nới assertion để ép pass.
- Lập acceptance report riêng cho Shopify, eBay, WooCommerce với code/DB/mock/live read/live mutation/readback, blocker, scope, environment, timestamp và commit SHA.
- Chỉ ghi `LIVE_VERIFIED` sau khi có bằng chứng API thật. Nếu thiếu credentials/entitlement, ghi `LIVE_SANDBOX_BLOCKED`, giữ flags tắt và tiếp tục phần offline.
- Tạo hướng dẫn demo không dùng fake data để chứng minh đã kết nối marketplace.

## Kiểm tra đã chạy cho Phase 05

- PASS — `go test ./internal/modules/ebay ./internal/modules/orders ./internal/config ./internal/transport ./cmd/server`.
- PASS — `go build ./cmd/server`.
- PASS — `go test -tags=integration ./internal/modules/ebay -count=1` trên PostgreSQL test; gồm migration và rollback guard.
- PASS — integration `internal/modules/orders` và `internal/transport` trên PostgreSQL test; test hủy đơn khi eBay fulfillment chưa được xác minh cũng PASS.
- PASS — `npm run api:generate`, `npm run typecheck`, `npm run build`.
- PASS — `npm run test -- --run src/features/products/components/EbayProductPanel.test.tsx` (3 tests).
- Live eBay API — `LIVE_SANDBOX_BLOCKED`: không có seller credentials/scope để xác minh live; không gửi live mutation.

PostgreSQL integration chạy trong schema tách biệt do `testdb` tạo trên container test local `octoflow-products-test`; không dùng schema production.
