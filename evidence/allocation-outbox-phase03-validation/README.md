# Phase 03 — nghiệm thu event-only allocation

## Phạm vi và môi trường

- Nhánh kiểm tra: `feat/outbox-event-triggered-allocation`, HEAD đầu lượt `3db5f7b694aa61dbd040d4064b187a30163f4f4c`.
- Baseline so sánh: `origin/main` tại `902e8737e7bdd6d452bb1ceaeaf837fa7c05b71f` trong worktree tách biệt. Không merge.
- Windows 11, Go toolchain 1.26.8 theo `go.mod`, PostgreSQL 17.11 trong container `datt-db-1` đã chạy sẵn. Không build Docker.
- Test integration dùng `APP_ENV=test`, database schema ngẫu nhiên do `testdb.New` tạo và hủy; adapter Simulator, không bật ghi stock lên marketplace thật.
- Các file `*.txt` trong thư mục này là stdout/stderr thô. `syncing-integration-timed-out.txt` là lượt đầu bị timeout; không dùng nó để kết luận toàn bộ suite PASS/FAIL.

## Truy vết kiến trúc

`Inventory/Orders/Receiving/Reservations` ghi balance và `sync_events` trong cùng transaction. Membership writer ghi revision và event `listed`/`delisted` trong cùng transaction. `AllocationOrchestrator.Run` gọi `Step` theo ticker 2 giây; `Step` ưu tiên plan `applying`, tiếp đó kích hoạt projected Core plan, rồi `scheduleEventCandidate` dùng SQL polling trên balance + Outbox. Candidate được kiểm tra lại dưới session-level variant advisory lock. Planner đọc live Core, POS quota và listing; plan được lưu trong `allocation_plans`. Executor ghi giảm trước tăng, dùng adapter, đọc lại remote, và chỉ final verification mới nâng Core/membership watermark. Dispatcher chờ watermark để giao stock event, không tính thời gian chờ vào retry budget. Reconciliation là đường kiểm tra drift từ remote, không tạo Core plan bằng recovery scan.

Kiểm tra mã: không còn `scheduleCoreSync`, startup recovery pass hoặc recovery goroutine. Legacy state-scan SQL chỉ được gọi từ benchmark query. `INVENTORY_SYNC_MODE=polling` quét listing có target đã lập để delivery; nó không tự lập Core plan. `INVENTORY_SYNC_MODE=disabled` tắt auto discovery nhưng projected/applying/manual plan vẫn tiếp tục. Sơ đồ cuối cùng ở `docs/architecture/allocation-outbox-migration.md`.

## Ma trận nguồn kích hoạt

`V` là variant của dòng nghiệp vụ hoặc listing. `Plan/write` diễn tả điều kiện, không khẳng định lúc nào cũng có remote write. Với Core plan, điều kiện hoàn tất là read-back và final verification; plan `projected`/`applying` còn trong DB sau restart. Event delivery state độc lập với allocation watermark.

| Nguồn | Durable signal/workflow; V | Plan / remote write | Hoàn tất, restart và bằng chứng |
|---|---|---|---|
| POS sale | Order + reservation transition + `sold`; V của order line | Core plan nếu online target đổi; dedicated quota không bị phân cho online | Final verification; order/event/plan durable. `TestEventMode_POSDedicatedCheckout_LeavesOnlineTargetUnchangedAndProducesNoPush` |
| Shopify inbound order | Receipt/order + `sold` qua `InboundService`; V từ external mapping | Core plan; write nếu target đổi | Receipt idempotent; plan resume. `TestEventMode_ShopifyInboundSale_AttributesToChannelAndDecreasesRemote` |
| WooCommerce inbound order | Adapter receipt + shared `InboundService` + `sold`; V từ mapping | Cùng planner; write có điều kiện | Receipt/plan durable. Adapter inbound test FAIL cùng baseline vì thiếu bảng `order_external_snapshots`; chưa có allocation E2E riêng |
| Lazada inbound order | Adapter receipt + shared `InboundService` + `sold`; V từ mapping | Cùng planner; write có điều kiện | Receipt/plan durable. Chưa có inbound/allocation E2E riêng; unit và listing test PASS |
| Receiving | Receipt + `received`; V của receipt item | Core plan; write nếu ATS đổi target | Final verification; `TestEventMode_Receiving_PlansAndExecutesToCompletion` |
| Inventory adjustment | Adjustment + `adjusted`; V theo SKU | Core plan; write nếu target đổi | Final verification; `TestEventMode_SingleAdjustment_PlansAndExecutesToCompletion` |
| Reservation release | Hold transition + `released`/`cancelled`/`expired`; V của hold | Core plan nếu ATS/target đổi | Final verification; `TestEventMode_OrderCancellationAndReservationReleaseRemainTriggers` |
| Order cancellation / return | Order/return transition + `restored`; V của order line | Core plan nếu target đổi | Idempotent restore, final verification; cùng test trên và order transition tests |
| Listing joining | `listed` + membership revision; V của listing | Core reallocation; write nếu target đổi | Membership watermark chỉ nâng ở final verification; `TestEventMode_JoiningAndLeavingMembership_PlansReallocationWithoutStockChange` |
| Listing leaving | `delisted` + membership revision; V của listing | Core reallocation về target phù hợp | Cùng guard và test joining; listing còn addressable đến khi verified zero |
| POS quota transition | Durable command/preview + POS revision; V của quota row | Planner do command gọi, không qua event selector; write theo plan | POS revision guard, plan durable; `TestCoreSyncPreviewSupersedesStalePOSRevision` và POS quota suite |
| Publication workflow | Workflow/job + plan ID; V của product listing | Workflow gọi planner; auto selector bỏ qua workflow-owned V | Workflow/plan durable; `TestEventMode_PublicationWorkflow_PostponesAutomaticPlanning` |
| Manual allocation | User preview + durable plan; V do request chọn | Manual activation; write theo plan | Projected/applying resume; `TestEventMode_ManualAllocationPreviewsRemainIndependent` |
| Manual resync | Targeted `resync` event; V của listing đích | Dispatcher push approved target, không tạo Core plan | Retry/terminal delivery state; `TestEventMode_ManualResyncEvent_IsExcludedFromCorePlanningAndPushedDirectly` |

## Concurrency và durability

| Tình huống | Bằng chứng / kết luận |
|---|---|
| Burst cùng SKU, nhiều variants | `TestEventMode_BurstCoalescing_CreatesSinglePlanForLatestVersion`, `TestEventCandidateDiscoveryFindsMultipleVariants` |
| Duplicate, old event và commit lệch ID | `TestEventCandidateDiscoveryDeduplicatesSameVersion`, `TestEventCandidateDiscoveryKeepsNewestVersionWhenOlderArrivesLater`, `TestEventCandidateDiscoverySurvivesOutOfOrderCommits`; không dùng `MAX(id)` cursor |
| Event mới khi plan applying | `TestEventMode_NewEventWhileApplyingPausesStalePlan`: plan cũ paused trước write, watermark giữ nguyên; cần xử lý plan paused trước khi selector lập plan mới |
| Concurrent auto-preview | `TestEventMode_ConcurrentPlanning_CreatesSingleProjectedPlan`, `TestCoreSyncConcurrentPlanningCreatesOneProjectedPlan` |
| Restart giữa planning/activation và applying | `TestEventMode_ApplyingPlanRestart_ContinuesExecution` dùng ba instance liên tiếp |
| Restart sau remote write trước orchestrator read-back | `TestEventMode_RestartAfterRemoteWriteBeforeReadBackDoesNotPushAgain`: hủy context sau accepted simulator write, expire lease thử nghiệm, instance mới đọc target và hoàn tất với một push |
| Dispatcher chờ quá retry budget | `TestDispatcher_AllocationWait_DoesNotConsumeRetryBudget`, `TestDispatcher_ManualRetry_StaysQueuedThroughAllocationWait` |
| Paused/blocked plan | `TestEventMode_PausedAndBlockedPlans_ExcludeVariantFromDiscoveryAndDispatch` |
| Missing event | `TestRunUsesOutboxDiscoveryAndDoesNotRecoverMissingEvents`: không có scan tự chữa; cần audit/manual workflow |
| Membership không đổi Core version | `TestEventMode_JoiningAndLeavingMembership_PlansReallocationWithoutStockChange` |
| POS revision đổi khi preview | `TestCoreSyncPreviewSupersedesStalePOSRevision` |

## Kết quả test và baseline

Các lệnh chạy tuần tự với `-p 1 -parallel 1 -tags integration -count=1`; cấu hình DB được đọc từ `.env` trong shell, không ghi password vào log. Xem raw files trong thư mục này. Các test không có tag integration dùng `go test -count=1` tương ứng.

Tái lập từ root repository trên PowerShell, khi PostgreSQL đã chạy và `.env` đã được setup:

```powershell
$settings = @{}
Get-Content .env | ForEach-Object {
    if ($_ -match '^([A-Z0-9_]+)=(.*)$') { $settings[$matches[1]] = $matches[2] }
}
$env:APP_ENV = 'test'
$env:DB_HOST = '127.0.0.1'
$env:DB_PORT = if ($settings.ContainsKey('POSTGRES_PORT')) { $settings.POSTGRES_PORT } else { '5432' }
$env:DB_NAME = if ($settings.ContainsKey('POSTGRES_DB')) { $settings.POSTGRES_DB } else { 'datt' }
$env:DB_USER = if ($settings.ContainsKey('POSTGRES_USER')) { $settings.POSTGRES_USER } else { 'datt' }
$env:DB_PASSWORD = $settings.POSTGRES_PASSWORD
$env:DB_SSLMODE = 'disable'
Set-Location apps/api
go test -p 1 -parallel 1 -tags integration -count=1 -timeout=20m ./internal/modules/syncing/...
```

| Package / nhóm | Kết quả trên nhánh | Đối chiếu `origin/main` |
|---|---|---|
| Config | PASS | Không cần: không có fail |
| Inventory | FAIL: 13 test trước panic ở `TestListCarriesTheProductPrimaryImage`; chạy 22 test phía sau có thêm 1 FAIL, 21 PASS | Cùng cả 14 test fail trên main |
| Orders | FAIL: 1 test create/read item mismatch | Cùng test fail trên main |
| Receiving | PASS | Không cần |
| Reservations | FAIL: 5 test | Cùng 5 test fail trên main |
| POS quota | PASS | Không cần |
| Publication workflows | PASS | Không cần |
| Syncing event/core/dispatcher focused | PASS | Không cần: test migration mới |
| Ba ca restart/event bổ sung | PASS | Không áp dụng cho test mới |
| Syncing full suite | FAIL: 38 test; lượt chạy lại đi đến cuối suite | Cả 38 test fail cùng tên khi chạy chọn lọc trên main |
| Shopify webhook + cancellation trigger | PASS | Không cần |
| WooCommerce membership trigger | PASS | Không cần |
| WooCommerce inbound trigger | FAIL: thiếu `order_external_snapshots` | Cùng lỗi trên main |
| Lazada listing integration + unit | PASS | Không cần |
| Inventory bulk adjustment Outbox | PASS | Không cần |
| Config/syncing unit + server compile | PASS | Không cần |
| Query EXPLAIN, scaling và performance fixtures | SKIPPED: ba test opt-in yêu cầu `ALLOCATION_EXPLAIN`, `ALLOCATION_SCALE_BENCHMARK`, `ALLOCATION_PERF` | Dữ liệu query trước đây nằm ở `evidence/allocation-outbox-optimization/` |

Lượt full `syncing` đầu bị timeout khi host/tool session bị gián đoạn; test đang chạy lúc đó là `TestASupersededPushEchoesTheHeldQuantityNotTheVersion`. Test này PASS khi chạy riêng trên cả nhánh và main. Lượt full thứ hai hoàn tất với timeout 20 phút. Các lỗi baseline được so sánh theo cùng tên test; không có test fail chỉ trên nhánh trong các tập đã chạy. Full regression vẫn là FAIL vì những lỗi baseline này chưa được sửa.

## Khác biệt với `origin/main` và file sửa ở Phase 03

Nhánh này có migration membership Outbox, Event Candidate Selector và `AllocationOrchestrator` chỉ discovery Core plan qua Outbox. `origin/main` chưa có đường event-only này. Phase 03 không thay production code hoặc schema: chỉ mở rộng `allocation_event_mode_integration_test.go` với ca paused khi event đến lúc applying, ca restart sau remote write, và ca restart projected plan; cập nhật `docs/architecture/allocation-outbox-migration.md`; lưu báo cáo và raw logs tại thư mục này. Không tạo CI, không merge main.

## Giới hạn còn lại

- Không có background recovery scanner. Core write thiếu Outbox sẽ không tự được lập plan; phải điều tra và xử lý bằng manual business command/workflow.
- Plan paused/blocked chặn auto candidate cho variant cho đến khi có xử lý thủ công.
- WooCommerce và Lazada inbound chưa có allocation end-to-end riêng; Woo inbound adapter test còn bị lỗi schema baseline. Simulator không thay thế nghiệm thu marketplace API thật.
- Remote read/write race F04, tải PostgreSQL khi idle và multi-instance ở quy mô production chưa được chứng minh giải quyết bằng Phase 03.
- Các lỗi full regression trùng baseline vẫn là lỗi cần xử lý riêng; Task 3 không sửa assertion hoặc mở rộng sang Inventory Core/adapter.
