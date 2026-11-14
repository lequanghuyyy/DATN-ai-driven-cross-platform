# Evidence: Outbox-Triggered Core Allocation Activation (Phase 03)

Ngày chạy: 2026-11-14. Môi trường kiểm thử: PostgreSQL 17 trong container `datt-db-1`, database test tách biệt do `internal/testdb` tạo cho từng test run; không can thiệp dữ liệu production hay kênh bên ngoài thật.

## 1. Mục tiêu & Quyết định Kiến trúc

Phase 03 kích hoạt cơ chế lập kế hoạch phân bổ kho Core dựa trên sự kiện transactional outbox khi cấu hình `ALLOCATION_TRIGGER_MODE=event`.

### 1.1 Luồng xử lý trong Event Mode (`Step`)
1. **Ưu tiên thực thi plan đang chạy (`applying`)**: Kiểm tra và tiếp tục các plan đang dở dang (hỗ trợ restart server an toàn, thực thi từng bước giảm trước tăng sau).
2. **Kích hoạt plan dự phóng (`projected`)**: Khi không có plan applying, orchestrator ưu tiên kích hoạt plan Core sync dự phóng cũ nhất. Quá trình kích hoạt vẫn diễn ra ngay cả khi `WithCoreSync(false)` (ví dụ khi tắt discovery tự động, tránh bỏ rơi plan do workflow hoặc tick trước tạo ra).
3. **Phát hiện candidate từ outbox**: Chỉ khi trạng thái rảnh và `coreSyncEnabled=true`, orchestrator dùng selector outbox đã tối ưu từ Phase 02 (`version > core_version`) kết hợp điều kiện membership (`joining`/`leaving`) để tìm variant cần lập plan.
4. **Serialization & Đọc trạng thái live**: Mỗi variant được khóa qua variant lease độc quyền; planner đọc trạng thái live từ Core (`inventory_balances`), POS (`variant_pos_allocations`), và kênh (`channel_listings`) trước khi chốt target.
5. **Giữ nguyên đường dẫn hoàn tất duy nhất**: Hàm `finalVerifyPlan()` là nơi duy nhất nâng watermark `variant_allocation_state.core_version` và đánh dấu plan `completed`. Selector và dispatcher tuyệt đối không can thiệp vào watermark Core.

### 1.2 Mô hình hạch toán Retry của Dispatcher
- **Tách bạch `attempts` và `retry_attempts`**:
  - `LeaseSyncEvents` chỉ tăng `attempts` phục vụ audit trail khi claim event.
  - Lỗi transport thực sự hoặc kênh yêu cầu defer tăng `retry_attempts` qua `FailSyncEvent`.
  - Khi event bị hoãn do variant đang có plan phân bổ (`open`) hoặc chưa đạt watermark Core (`approvedCoreVersion < event.Version`), dispatcher gọi `DeferSyncEventForAllocation`. Thao tác này hoãn event mà **không tiêu tốn ngân sách retry** (`retry_attempts` giữ nguyên, trạng thái giữ `failed`, không bao giờ bị chuyển sang `dead`).
  - Yêu cầu manual resync retry (`sync_manual_retry_requests`) giữ trạng thái `queued` trong suốt quá trình chờ phân bổ.

### 1.3 Inbound Marketplace Sales & Attribution
- Đã bổ sung `.WithEvents(recorder)` cho `InboundService` và kết nối tại `cmd/server/main.go`. Khi đơn hàng marketplace đổ về qua Inbound, sự kiện bán hàng outbox được ghi kèm `channel_id`, cho phép thuật toán Core sync ghi nhận chính xác kênh đã bán để trừ quota tương ứng.

### 1.4 Ma trận cấu hình tương thích
- `INVENTORY_SYNC_MODE=eda|polling|disabled`:
  - `scan` và `shadow` tương thích với cả `eda`, `polling`, và `disabled`.
  - `event` hợp lệ với `eda` và `polling` (hỗ trợ cả `SYNC_INTERVAL=0` trong chế độ `eda` khi tắt background worker nhưng giữ outbox và executor).
  - `event` kết hợp với `disabled` bị từ chối ngay khi khởi động (`fail fast`).

---

## 2. Danh sách file thay đổi

| File | Mục đích |
|---|---|
| `apps/api/cmd/server/main.go` | Cấu hình `InboundService` kèm transactional outbox recorder. |
| `apps/api/internal/modules/orders/inbound.go` | Hỗ trợ chaining `.WithEvents(recorder)` cho `InboundService`. |
| `apps/api/db/queries/sync.sql` | Tách biệt `attempts` và `retry_attempts`; bổ sung `DeferSyncEventForAllocation`. |
| `apps/api/internal/platform/dbgen/sync.sql.go` | Code gen sqlc cho query defer và fail event. |
| `apps/api/internal/config/config.go` | Cho phép `ALLOCATION_TRIGGER_MODE=event`; kiểm tra ma trận tương thích. |
| `apps/api/internal/config/config_test.go` | Bộ test ma trận tương thích cấu hình sync mode và trigger mode. |
| `apps/api/internal/modules/syncing/allocation_event_candidates.go` | Bỏ chặn `event` mode; bổ sung discovery và locked recheck cho event candidate. |
| `apps/api/internal/modules/syncing/allocation_core_sync.go` | Định tuyến step trong event mode; kích hoạt projected plan; liên kết candidate outbox. |
| `apps/api/internal/modules/syncing/allocation_orchestrator.go` | Tích hợp event mode vào vòng lặp Step. |
| `apps/api/internal/modules/syncing/dispatcher.go` | Áp dụng `deferAllocationWait` khi variant bận hoặc chờ watermark Core. |
| `apps/api/internal/modules/syncing/allocation_event_mode_integration_test.go` | 18 kịch bản tích hợp kiểm chứng toàn diện Phase 03. |
| `apps/api/internal/modules/syncing/allocation_event_candidates_integration_test.go` | Cập nhật helper snapshot hợp lệ và kiểm tra switch event trigger. |
| `apps/api/internal/modules/syncing/allocation_orchestrator_integration_test.go` | Bổ sung metadata xác thực độc lập cho test adapter. |
| `.env.example` | Cập nhật tài liệu cấu hình cho `ALLOCATION_TRIGGER_MODE=event`. |

---

## 3. Lệnh chạy và Kết quả Test

### 3.1 Suite tích hợp Event Mode & Dispatcher Accounting (18 kịch bản)

```powershell
cd apps/api
$env:APP_ENV='test'; $env:DB_HOST='127.0.0.1'; $env:DB_PORT='5432'; $env:DB_NAME='datt'; $env:DB_USER='datt'; $env:DB_PASSWORD='...'; $env:DB_SSLMODE='disable'
go test -tags integration -v -count=1 -timeout=20m `
  -run 'TestEventMode_|TestDispatcher_AllocationWait_|TestDispatcher_ManualRetry_' `
  ./internal/modules/syncing/
```

**Kết quả: 18/18 PASS**
- `TestEventMode_SingleAdjustment_PlansAndExecutesToCompletion`: PASS (6.77s)
- `TestEventMode_BurstCoalescing_CreatesSinglePlanForLatestVersion`: PASS (3.79s)
- `TestEventMode_CoreVersionChangeDuringPreview_SupersedesAndReplans`: PASS (3.47s)
- `TestEventMode_ConcurrentPlanning_CreatesSingleProjectedPlan`: PASS (3.00s)
- `TestEventMode_ProjectedActivationWithCoreSyncDisabled`: PASS (3.33s)
- `TestEventMode_ApplyingPlanRestart_ContinuesExecution`: PASS (3.09s)
- `TestEventMode_PausedAndBlockedPlans_ExcludeVariantFromDiscoveryAndDispatch`: PASS (5.08s)
- `TestEventMode_ShopifyInboundSale_AttributesToChannelAndDecreasesRemote`: PASS (2.77s)
- `TestEventMode_POSDedicatedCheckout_LeavesOnlineTargetUnchangedAndProducesNoPush`: PASS (2.68s)
- `TestEventMode_Receiving_PlansAndExecutesToCompletion`: PASS (2.58s)
- `TestEventMode_JoiningAndLeavingMembership_PlansReallocationWithoutStockChange`: PASS (4.51s)
- `TestEventMode_ManualAllocationPreviewsRemainIndependent`: PASS (2.23s)
- `TestEventMode_PublicationWorkflow_PostponesAutomaticPlanning`: PASS (2.34s)
- `TestEventMode_ManualResyncEvent_IsExcludedFromCorePlanningAndPushedDirectly`: PASS (2.33s)
- `TestEventMode_NoOpTarget_AdvancesWatermarkWithoutRemotePush`: PASS (2.47s)
- `TestDispatcher_AllocationWait_DoesNotConsumeRetryBudget`: PASS (2.62s)
- `TestDispatcher_ManualRetry_StaysQueuedThroughAllocationWait`: PASS (2.56s)
- `TestEventMode_NoRemoteStaleOverwrite_PausesWhenRemoteChangedExternally`: PASS (2.91s)

### 3.2 Bộ test Candidate & Core Sync

```powershell
go test -tags integration -count=1 -timeout=10m `
  -run 'TestAllocationCandidate|TestCoreSyncDiscovery|TestCoreSyncPreview' `
  ./internal/modules/syncing/
```
**Kết quả: PASS (13.04s)**

### 3.3 Bộ test cấu hình ma trận tương thích

```powershell
go test -count=1 ./internal/config/...
```
**Kết quả: PASS (0.04s)**

### 3.4 Unit test module syncing

```powershell
go test -count=1 ./internal/modules/syncing/...
```
**Kết quả: PASS (0.21s)**
