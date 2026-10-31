# Checkpoint: hoàn thiện quản lý bán hàng đa kênh

Ngày ghi nhận: 2026-10-31
Branch: `main`
Worktree: `C:\Users\admin\.codex\worktrees\multichannel-commerce-completion\DATT-ai-driven-cross-platform`

## Quyết định phạm vi

- **Phase 06 — Nhập sản phẩm từ marketplace về OctoFlow:** người dùng yêu cầu bỏ qua; không triển khai.
- Tiếp tục theo thứ tự Phase 07 → 08 → 09 → 10 → 11.
- Không commit/merge thay cho người dùng. Không khởi động lại các container đang chạy.

## Trạng thái

- Phase 01–05 đã có từ các commit trước; Phase 05 gồm eBay listing và fulfillment.
- **Migration reconciliation:** hai nhánh đã dùng trùng version `00053`. Migration `00062` bảo đảm index `order_items_variant_order`; `00063` bảo đảm `product_price_audit`. Cả hai dùng `IF NOT EXISTS` để tiếp tục an toàn trên DB đã áp dụng một trong hai migration gốc. Các phase mới tiếp tục từ version `00064`.
- **Phase 07 — Giá riêng theo kênh:** triển khai API, migration `00064`, revision/idempotency/audit, Shopify/Woo/eBay sync với readback, UI giá theo kênh. Giá Core chỉ fan-out khi chưa có override. Schema hiện là mô hình một shop; bảng products chưa có `shop_id`, vì vậy không mở rộng giả định ownership nhiều shop.
- **Phase 08 — Dữ liệu thương mại và đơn hàng:** migration `00065` thêm snapshot và line identities, currency, giá/discount/tax/shipping, payment evidence tách settlement, phân biệt unknown với amount zero, thêm external return metadata. Parser Shopify/eBay/Woo map commercial data; cập nhật unsafe được quarantine; không phát sinh thay đổi stock khi sửa external lines. Order detail thể hiện dữ liệu ngoài tách Core.
- **Phase 09 — POS, fulfillment, returns và reports:** migration `00066` thêm discount audit, phương thức thanh toán, cash received/change. Discount chỉ ADMIN, POS checkout idempotent. Manual payment không thể đánh dấu marketplace order đã trả. Order detail có Shopify/eBay fulfillment và return inspection; chỉ hàng sellable đã kiểm tra được nhập kho, có outbox/idempotency. Reports có giá trị đơn trước/sau hủy, multi-currency marketplace totals/payment evidence và số lượng return sellable theo thời điểm kiểm tra. Không có refund mutation hoặc marketplace return importer; chỉ hiển thị bằng chứng nguồn đã lưu, không giả định connector hỗ trợ.
- **Phase 10 — UX:** trang sản phẩm nối giá và publication/channel panels; workspace kênh có overview/products/inventory/orders/history/settings; chi tiết kho tra mapping, target quantity, trạng thái sync/drift thật theo SKU; chi tiết đơn có snapshot thương mại, payment evidence, fulfillment và returns; POS và Reports trình bày theo API. Fixture kho chỉ xuất hiện ở chế độ demo.
- **Phase 11 — Kiểm thử/nghiệm thu:** có acceptance report riêng tại [acceptance-report-multichannel.md](acceptance-report-multichannel.md). Offline checks pass; live marketplace/E2E cần credential và scope thật nên ghi `LIVE_SANDBOX_BLOCKED`. Scenario D không chạy do yêu cầu bỏ Phase 06.

## Kiểm tra

- PASS — `go test ./...`.
- PASS — integration trên PostgreSQL test schema cô lập cho `orders`, `pricing`, `reports`, `transport`; có duplicate/out-of-order order events, payment/discount, price revision/idempotency, report filters và return restock replay.
- PASS — Seller: 58 test files, 482 tests; typecheck và production build.
- PASS — `git diff --check`.
- PASS — Docker images `datt-api`, `datt-migrate`, `datt-web` đã build. Lệnh build không restart hoặc thay container đang chạy.
- Chưa chạy live Shopify/eBay/WooCommerce mutation/readback. Chưa chạy full multi-channel E2E A–G ngoài Scenario D đã bỏ theo yêu cầu.

## Hạn chế cần giữ rõ

- Không ghi `LIVE_VERIFIED` khi chưa có credential/scope và readback thực từ từng nền tảng.
- Remote returns, refund amounts và seller fees chưa được nhập bởi connector; không hiển thị thành doanh thu/settlement đã xác minh.
- WooCommerce fulfillment/tracking write chưa được mở vì chưa có capability được xác minh.
- Sau khi người dùng quyết định rollout, cần chạy migration mới trên đúng môi trường rồi recreate service để container dùng image vừa build; việc build ở checkpoint này chưa deploy code.
