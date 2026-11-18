# Evidence: Outbox Candidate Discovery (Phase 02)

> Cập nhật diễn giải: các số A/B bên dưới so sánh selector có và không có index trên cùng
> fixture; chúng không chứng minh event selector nhanh hơn legacy Core scan. Đo lại trên
> PostgreSQL 17 cho thấy selector với index vẫn chậm hơn legacy scan ở fixture 20k variants.
> Xem [bằng chứng tối ưu hiện tại](../allocation-outbox-optimization/README.md) và raw plan mới.

Ngày chạy: 2026-11-14. PostgreSQL 17 trong container `datt-db-1`, schema ngẫu nhiên do
`internal/testdb` tạo; không dùng dữ liệu production hay kênh thật.

## Lệnh chạy

```powershell
cd apps/api
$env:APP_ENV='test'; $env:DB_HOST='127.0.0.1'; $env:DB_SSLMODE='disable'
# DB_PORT/DB_NAME/DB_USER/DB_PASSWORD lấy từ POSTGRES_* trong .env
$env:ALLOCATION_EXPLAIN='1'
go test -tags integration -count=1 -timeout=20m `
  -run '^TestAllocationCandidateQueryPlans$' -v ./internal/modules/syncing/
```

Output đầy đủ: `explain.txt` (`EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT)`, shared buffers đã
được làm ấm trước khi đo).

## Fixture

- 20,000 variant active, mỗi variant một listing `participating`.
- 2,000 variant có Core version 2 và một event version 2; 18,000 variant còn lại có
  watermark 1 và 12 event lịch sử version 1.
- Tổng 242,000 dòng `sync_events`, bảng 91 MB; 2,000 candidate.
- Cả ba query trả đúng 2,000 candidate, nên phép đo không so sánh hai câu trả lời khác nhau.

## A/B

| Query | Không index | Có `(variant_id,version)` |
|---|---:|---:|
| A outbox-driven (`GROUP BY sync_events`) | 187.7 ms / 583,846 buffers | 110.6 ms / 343,885 buffers |
| B Core watermark + `LATERAL` | 214.3 ms / 538,293 buffers | 97.6 ms / 298,293 buffers |
| Legacy balance scan (tham chiếu) | 63.3 ms / 199,829 buffers | 63.8 ms / 199,829 buffers |

Index size: 2,464 kB.

Không có index, B đọc toàn bộ 12 event lịch sử của từng variant
(`Heap Blocks: exact=242000`, `Rows Removed by Filter: 12`). Có index, lateral trở thành một
lần dò ngược `Index Cond: variant_id=... AND version > watermark`; B nhanh 2.2 lần và bỏ
240,000 lượt đọc heap block. A cũng nhanh hơn, nhưng B nhanh hơn và là shape duy nhất trả được
candidate `joining|leaving` mà không cần nhánh thứ hai.

Quyết định: thêm `00101_sync_events_variant_version.sql`. Index này không trùng
`sync_events_variant_recent` (khóa `id DESC`, phục vụ lịch sử gần đây) và không trùng
`sync_events_pending` (khóa thời gian retry, phục vụ dispatcher).

## Không bỏ sót event

- Event được ghi trong cùng transaction với thay đổi Core, nên không có khoảng trống sau commit.
- Selector không dùng cursor hay `last_seen_id`: điều kiện `version > watermark` được đánh giá
  lại trên dữ liệu hiện tại mỗi tick, nên event commit muộn hoặc có `id` thấp hơn vẫn được thấy.
- Writer cùng variant serialize trên row balance, nên version đơn điệu; variant khác nhau độc lập.
- Nhiều event trùng/ cũ được gộp bằng `max(version)`; event cũ đến sau không thay thế event mới
  và không tạo candidate thứ hai.
- `delivered`, `failed`, `pending`, `dead` đều được đọc vì trạng thái giao hàng thuộc dispatcher.
- Audit row version 0 không bao giờ lớn hơn watermark không âm.
- Shadow không nâng watermark, nên không "tiêu thụ" event nào.
- Thay đổi membership `joining|leaving` không có event và được predicate dùng chung trả về.

## Shadow safety

`ObserveAllocationCandidates` mở transaction `REPEATABLE READ READ ONLY`, chạy cả hai selector,
commit rồi chỉ ghi log. Nó không gọi `PreviewAllocation`, `StartAllocation`, adapter hay ghi
scheduling row. `Step` chạy observation trước phần việc legacy để hai selector nhìn cùng trạng
thái trước khi plan được tạo; lỗi shadow chỉ được log. `ALLOCATION_TRIGGER_MODE=event` bị từ chối
lúc khởi động và `WithTriggerMode("event").Step` trả `ErrAllocationTriggerModeUnavailable`.

## Tests

```powershell
go test -tags integration -count=1 -timeout=20m `
  -run '^(TestEventCandidateDiscovery|TestShadow|TestScanMode|TestEventTriggerMode)' `
  -v ./internal/modules/syncing/
```

PASS: toàn bộ kịch bản discovery bắt buộc (một event, nhiều event, nhiều variant, duplicate, event cũ đến
sau, delivered/dead, version 0, không event, không listing, joining/leaving, applying,
paused/blocked, projected Core plan, publication workflow, inactive variant, resync), commit
out-of-order, nhiều reader đồng thời, shadow không tạo plan/remote write, scan không observation,
và event mode bị chặn. Phase 01 regression set cũng PASS.

## Request table trong tương lai

Chưa cần cho Phase 02. Row outbox đã là durable request; thêm bảng request thứ hai sẽ nhân đôi
dữ liệu, cần lifecycle riêng và mở lại khoảng trống write-after-commit. Vấn đề còn lại là quyền
sở hữu watermark và retry/backoff, thuộc trạng thái plan hiện có chứ không cần queue mới. Chỉ
xem lại nếu Phase 03 cần scheduling theo từng candidate mà `variant_allocation_state.core_version`
cộng với plan row không diễn đạt được.
