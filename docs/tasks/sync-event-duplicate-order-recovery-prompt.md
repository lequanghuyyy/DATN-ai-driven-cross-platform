# Implementation prompt — Kiểm event trùng và đảo thứ tự

Repository: lequanghuyyy/DATN-ai-driven-cross-platform
Working branch ALREADY CREATED: test/sync-event-dup-order-recovery-20261022
Base commit: 5512971a282e647c9ddce204d5c770607d8da221

## Vai trò và mục tiêu
Bạn là kỹ sư full-stack Go/PostgreSQL/React/SSE đang hoàn tất task trong plan:
- Cách làm: Fault injector; so version listing và UI; kiểm khi mất kết nối rồi nhận lại sự kiện.
- Xong khi: UI lấy lại trạng thái mới nhất; kết quả gắn event_id/commit để đối chiếu.

Hãy IMPLEMENT và TEST các phần còn thiếu, không chỉ lập kế hoạch. Làm việc trên nhánh đã tạo ở trên; kiểm tra nhánh đang dùng và chuyển sang nhánh này trước khi sửa; không commit lên main, không tự merge.

## Hiện trạng cần kế thừa, không viết lại từ đầu
- apps/api/internal/modules/syncing/{fault.go,simulator.go,dispatcher.go,change_feed.go,handler.go}
- apps/api/internal/modules/syncing/{syncing_integration_test.go,change_feed_integration_test.go,change_feed_test.go}
- apps/api/internal/transport/sync_stream_integration_test.go
- apps/api/db/queries/sync.sql và migrations về sync_event, sync_jobs, channel_listings
- apps/seller/src/features/realtime/{manager.ts,transport.ts,RealtimeProvider.tsx} và các test
- apps/seller/src/features/shared/{useApiPage.ts,useApiPage.test.ts}
- apps/seller/src/features/sync/{SyncPage.tsx,SyncPage.test.tsx}
- apps/seller/src/features/inventory/InventoryPage.tsx, channels/ChannelDetailPage.tsx, scripts/smoke-sync.mjs.

Các version guard, uniqueness, SSE ready/dropped, retry, revalidate đã tồn tại. Giữ kiến trúc snapshot-is-source-of-truth, không patch số tồn kho trực tiếp từ notification SSE. Không biến event đã commit thành command giảm tồn mới.

## Công việc bắt buộc
1. Đọc lại HEAD của nhánh và rà contract dữ liệu: core inventory_balances.version; sync_events.event_id, version, correlation_id; sync_jobs theo event_id; channel_listings.target_version/pushed_version/report_version và quantity; HTTP snapshot của frontend. Phân biệt rõ commit PostgreSQL, event_id, snapshot version và Git SHA. Không dùng sequence id/occurred_at làm thứ tự commit vì transaction có thể commit ngược.

2. Bổ sung fault injector DETERMINISTIC dành riêng test/simulator để điều khiển replay 1 event nhiều lần, phát notification theo thứ tự version đảo, trì hoãn ACK/event, làm rơi frame, ngắt SSE rồi nối lại. Khai báo interface và scenario testable, reset fault hoàn toàn khi kết thúc; cách bật an toàn, không expose endpoint nguy hiểm ở production và không kết nối marketplace thật. Sửa hoặc loại bỏ channel_id/variant_sku trong fault request hiện bị bỏ qua; nếu giữ phải scope fault thực sự. Nếu fault injector giao tiếp trực tiếp với Hub ở test thì phân biệt rõ replay notification với tác động nghiệp vụ.

3. Viết/hoàn thiện Go unit/integration test (DB test riêng, transaction thật): hai transaction sinh id theo A<B nhưng commit B trước A; rollback không phát change; repeat same event_id không làm tăng tồn/trừ tồn thêm; hai event versions vN và vN+1 đến đảo thứ tự; ACK/report vN đến sau vN+1 không ghi lùi listing; retry/delivery lại không tạo duplicate side-effect hoặc job sai; lost connection và resumed snapshot; mark dropped khi buffer tràn. Assert không chỉ trạng thái job mà cả core snapshot, expected allocated quota, target/pushed/reported/version của từng listing và event_id.

4. Bổ sung test SSE/HTTP cho ready, dropped và recovery với kết nối xác thực: thời điểm ngắt, commit thêm events, nối lại, GET snapshot cuối. SSE hiện không có replay cursor/Last-Event-ID; KHÔNG tự giả định có replay. Nếu snapshot-on-reconnect đủ để đảm bảo thì test chặt tính đúng đắn đó. Nếu thêm resume cursor thì phải làm contract end-to-end và đảm bảo thứ tự commit an toàn.

5. Fix frontend, nhất là SyncPage: khi API cold-start fail -> fixture, SSE ready/resync và mạng phục hồi phải có cách retry GET để rời fixture và hiển thị API mới nhất; hiện callback và degraded polling đang phụ thuộc isApi nên có thể kẹt fixture. Có loading/degraded/error rõ ràng, không nói 'đã cập nhật' trước khi GET thành công. Giữ generation/AbortController chống response cũ ghi đè mới. Đảm bảo event duplicate/reorder không làm UI lùi version; nếu UI phụ thuộc version/listing thì guard theo đúng entity/listing, không so timestamp giữa các entity. Revalidate dựa trên backend snapshot, không cộng/trừ stock từ event.

6. Vitest/React Testing Library: phát change v2,v2,v1,v3; delayed HTTP response; dropped; offline->online; ready/resume; logout/login khác account; cold API outage->fixture->API recover. Assert UI cuối tương đương GET backend v3, không duplicate row, không stale version, không nhiều SSE connections/timers. Bổ sung smoke/Playwright test bằng backend thật hoặc server deterministic có version readback; test cả SyncPage, InventoryPage và listing/channel UI. Test Web trước; kiểm tra Capacitor/WebView theo công cụ repo sẵn có; không ghi PASS iOS/Android device nếu chưa chạy thiết bị.

7. Evidence: tạo báo cáo docs/evidence hoặc evidence đúng convention hiện có với table cho mỗi scenario: scenario/seed, Git commit SHA của code đang test, transaction commit đã thực sự hoàn tất (chứng minh bằng read-after-commit), event_id, correlation_id, SKU/listing/channel, before/after core snapshot, inventory version, target_version, pushed_version, reported version/quantity, rendered UI version/quantity, trạng thái SSE, số lần phát/trùng/rớt, kết quả PASS/FAIL và lệnh/test logs. Đối chiếu từng case bằng event_id; KHÔNG dùng Git SHA để thay thế identity của DB transaction; không bịa PostgreSQL commit timestamp/LSN nếu schema chưa hỗ trợ.

8. Rà tính an toàn: test chỉ dùng APP_ENV=test, simulator, isolated DB schema; không chạm kênh thật hay dữ liệu production; không giữ lỗi hoặc báo thành công giả; không trừ tồn do replay notification; không để background polling chạy thêm khi stream live. Thêm/điều chỉnh test regression trước hoặc cùng bản fix.

## Acceptance bắt buộc
- Backend snapshot và listing không giảm version sau replay, delayed ACK, reordering.
- Sau offline + commits v1,v2,v3, online/resume, UI tự động hiển thị đúng GET v3 mà không cần reload tay; kể cả khởi đầu bằng fixture.
- 100 duplicate/out-of-order frames (tùy test) không tạo 100 side effects, không cộng/trừ tồn lần nữa và không gây stale UI.
- Each tested event traceable bằng event_id -> committed source row -> per-channel job/listing state -> UI; có Git SHA và report test riêng.
- Có các automated tests deterministic đủ để fail nếu cố ý bỏ version guard hoặc bỏ reconnect resync.
- Chạy gofmt, Go unit/integration (đọc quy tắc APP_ENV=test, -p 1 khi cần cô lập migration), frontend typecheck, Vitest, build, Playwright/smoke liên quan. Báo exact commands, PASS/FAIL/SKIP, nguyên nhân môi trường. Không đánh dấu hoàn tất nếu không chứng minh đủ.

## Đầu ra
Thực hiện sửa code/test, commit lên nhánh test/sync-event-dup-order-recovery-20261022, push và tạo draft PR vào main (không merge). Báo cáo file thay đổi, logic thay đổi, từng acceptance pass/fail, Git SHA, URL PR, các kiểm tra chưa chạy. Nếu phát hiện task đã đủ ở một tiêu chí, giữ nguyên và bổ sung bằng chứng thay vì rewrite.
