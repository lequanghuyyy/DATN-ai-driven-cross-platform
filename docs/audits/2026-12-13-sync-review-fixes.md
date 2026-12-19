# Rà soát đồng bộ 13/12/2026 — lỗi tìm thấy, đã sửa, chưa sửa

Phạm vi: `apps/api` (lõi đồng bộ `syncing`, phân bổ/tồn kho, adapter Shopify/Woo/Lazada/Tiki/eBay).
Cách làm: đọc mã theo ba mảng, sửa lỗi xác nhận được, mỗi lỗi có test; các test đã sửa được chứng minh
**đỏ khi bỏ bản sửa** (đối với lỗi #4) và xanh khi có.

## Đã sửa (có test)

> Sau khi gộp với AI-03, hai migration `00125` và `00126` trong bảng dưới đây lần lượt mang số `00150` và `00151`. Xem [hướng dẫn nâng cấp](../ai/RUN_LOCAL.md).

| # | Lỗi | Sửa | Test |
|---|---|---|---|
| 2 | `ChangeFeed` quét **toàn bộ** `sync_events` và `orders` mỗi giây, hai map trong bộ nhớ lớn mãi | Chỉ quét cửa sổ 15 phút + các sự kiện còn chờ; map dựng lại từ kết quả. Migration `00125` thêm chỉ mục | `TestChangeFeedScansOnlyTheRecentWindowAndStaysBounded` |
| 4 | Kế hoạch phân bổ tạm dừng `PLAN_STALE` (đã có bước thực thi) kẹt vĩnh viễn trên SKU bán nhanh | Sau 1 phút được thay bằng kế hoạch mới, vẫn qua bước đọc lại tồn trên kênh | `TestEventMode_StalePausedPlanWithStepsIsReplacedAndTheVariantCatchesUp` |
| 5 | Đơn sàn vượt tồn gốc bị từ chối, rollback, thử lại vô hạn, không để lại dấu vết | Chạy trong savepoint, lưu biên nhận `quarantined` với lý do `insufficient_stock`; giao lại đơn sau khi nhập kho thì hoàn tất. Migration `00126` | `TestInboundOrderBeyondCoreStockIsQuarantinedWithoutPartialHoldsAndCompletesAfterRestock` |
| 6 | Bộ đối soát luôn quét N biến thể đầu theo SKU; timeout 10 giây tính cho cả lượt; lỗi bị nuốt | Xoay vòng theo lần kiểm gần nhất; timeout theo từng listing; ghi log lỗi | `TestReconcilerCandidatesRotateToTheLeastRecentlyCheckedVariant` |
| 7 | Sự kiện chờ phân bổ bị nhận lại mỗi 2 giây vô hạn, mỗi lần mở một kết nối Postgres | Thời gian chờ nhân đôi dần tới 60 giây; cảnh báo log sau 15 phút. Vẫn không cho thành `dead` (chờ phân bổ là tiến trình, không phải lỗi) | `TestAllocationWaitBacksOffInsteadOfSpinning` |
| 8 | Poller thử lại push lỗi mỗi 5 giây không giới hạn, ghi dòng `skipped` mỗi nhịp | Backoff 5s → 5 phút theo số lần thất bại của cùng snapshot | `TestPollingBacksOffAListingWhosePushKeepsFailing` |
| 9 | Một đơn eBay hỏng làm kẹt việc nhận đơn của cả kênh | Bỏ qua đơn hỏng (đã lưu thành lỗi mở, vẫn chặn mọi lần tăng tồn) và tiếp tục | không có test trực tiếp cho `pollChannel` (cần token mã hoá + client giả); chốt chặn tăng tồn có test `TestEbayUpwardSafety…` |
| 10 | Giá Woo/eBay kẹt `pending` khi job bị thay thế mà không có job mới | Job bị thay thế sinh một job bổ sung (một lần) nếu còn giá chờ | `TestSupersededWooPriceJob…`, `TestSupersededEbayPriceJob…` |
| — | **Lỗi có sẵn phát hiện thêm:** `UPDATE ebay_product_sync_jobs` trong `finishError` bị Postgres từ chối (`inconsistent types deduced for parameter $2`), nên mọi job eBay lỗi/bị thay thế không bao giờ được ghi trạng thái | Ép kiểu `$2::text` | cùng test eBay ở trên |
| — | Đếm job theo trạng thái bỏ qua bộ lọc kênh | Lọc theo kênh | `TestMetricsJobCountsFollowTheChannelFilter` |
| — | `List` trả 400 cho dữ liệu hỏng, `Read` trả 503 | Thống nhất 503 `SYNC_INCONSISTENT` | — |
| — | SSE không giới hạn số kết nối | Tối đa 200 luồng, quá thì 503 `SYNC_STREAM_FULL` | `TestHubRefusesStreamsBeyondItsCap` |

## Chủ ý không sửa

- **Giữ lịch sử `sync_events`, `sync_jobs`, `channel_sync_evidence`** — đây là dấu vết kiểm toán; xoá là quyết định của người vận hành, không phải của bản sửa kỹ thuật. Khối lượng ghi mỗi giây đã được giới hạn (#2), nhưng bảng vẫn lớn dần.
- **Độ trễ đồng bộ** (`SyncLatencyPercentiles`) chỉ đo job đã được kênh xác nhận (resync/poller). Đó là chủ ý của truy vấn; khi viết đồ án đừng gọi nó là độ trễ của mọi lần bán. `delivered` của sự kiện tồn thường nghĩa là "phân bổ đã bắt kịp", chưa phải "kênh đã xác nhận".
- **Tiki price worker** (lỗi mạng hiện như lỗi cấu hình) và **làm mới token Lazada giữ giao dịch qua HTTP**: nằm trên đường ghi giá/xác thực của kênh production, không thể kiểm bằng sàn thật nên không sửa mù.
- **Ghi giá trị tuyệt đối không CAS** ở Woo/eBay: khác biệt thiết kế giữa các kênh; có đọc lại sau ghi nhưng không đóng kín cửa sổ.
- **SSE không kiểm lại phiên đăng nhập** sau khi kết nối.
- Cửa sổ oversell "đọc rồi ghi" của kế hoạch phân bổ (F04) vẫn còn, như tài liệu thiết kế đã nêu.

## Về test

Commit `0a98c07a` (17/11) đã xoá ~277 file test, trong đó có toàn bộ test của `syncing`, `inventory`,
`reservations`, `posquota`, `orders` và `ebay`. Tài liệu `2026-10-24-periodic-inventory-reconciliation.md`
vẫn viện dẫn những test đó. Trong lần rà soát này các test được khôi phục từ `0a98c07a^` vào working tree
để làm lưới hồi quy. **Chưa commit** vì đó là quyết định của nhóm.

Hiện trạng khi khôi phục: nhiều test cũ đỏ do lỗi thời, **không phải do lỗi mã** — phần lớn vì API chỉnh kho nay
bắt buộc `expected_version`, và vì sự kiện tồn kho không còn đẩy thẳng lên adapter (chờ kế hoạch phân bổ).
Baseline xanh: syncing 98, orders 92, reservations 58, inventory 32. Sau các bản sửa: syncing 105, orders 93,
reservations 58, inventory 32, **không có test nào xanh trước đó bị đỏ**. Đỏ có sẵn ngoài phạm vi:
`tiki` (`TestOEMChoice…`, `TestCoreMediaSelects…`, đỏ cả khi bỏ hết thay đổi), một test `ebay` cũ về target stale.

Cách chạy: `APP_ENV=test`, `DB_*`, `DATABASE_URL`, `go test -tags integration ./... -p 1`.
