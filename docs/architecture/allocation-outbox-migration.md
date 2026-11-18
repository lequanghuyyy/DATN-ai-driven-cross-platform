# Allocation triggered by the transactional Outbox

Tài liệu này mô tả implementation hiện tại trên nhánh `feat/outbox-event-triggered-allocation`. Inventory Core là nguồn tồn có thẩm quyền. Mọi thay đổi tồn được ghi cùng transactional Outbox; Allocation Orchestrator polling Outbox để chọn variant cần lập plan. Hệ thống không có Recovery Scanner hoặc worker service riêng.

## 1. Luồng xử lý

```mermaid
flowchart LR
    subgraph Tx["Inventory transaction"]
        Writers["Inventory / Orders / Receiving / Reservations / POS"]
        Balances[("inventory_balances")]
        Events[("sync_events")]
        Membership["Membership revision"]
        Writers -->|"cùng transaction"| Balances
        Writers -->|"cùng transaction"| Events
        Writers -->|"listing thay đổi"| Membership
        Membership -->|"cùng transaction"| Events
    end

    subgraph API["AllocationOrchestrator trong API process"]
        Run["Run ticker → Step"]
        Applying["Resume applying plan"]
        Selector["Event Candidate Selector\nSQL polling"]
        Planner["Allocation Planner\nlive Core / POS / policy"]
        Projected[("Durable projected plan")]
        Executor["Allocation Executor\ndecrease before increase"]
        Readback["Marketplace read-back"]
        Final["Final verification\nadvance Core / membership watermark"]
        Run --> Applying
        Run --> Selector
        Selector --> Planner
        Planner --> Projected
        Projected --> Executor
        Applying --> Executor
        Readback --> Final
    end

    subgraph Delivery["Delivery và adapter trong API process"]
        Dispatcher["Dispatcher"]
        Adapter["Shopify / WooCommerce / Lazada / eBay adapters"]
        Reconcile["Reconciliation"]
    end
    Remote[("Marketplace API / Simulator")]

    Balances -.-> Selector
    Events -.-> Selector
    Membership -.-> Selector
    Events --> Dispatcher
    Dispatcher -.->|"chờ allocation watermark"| Final
    Executor -->|"ghi target"| Adapter
    Adapter -->|"đọc lại"| Readback
    Dispatcher -->|"delivery / manual resync"| Adapter
    Adapter <--> Remote
    Reconcile <--> Adapter
```

`Run()` gọi `Step()` theo `AllocationOrchestrator.Interval` (mặc định 2 giây). Mỗi bước ưu tiên plan đang `applying`; nếu không có thì kích hoạt projected Core plan cũ nhất; sau đó mới hỏi Event Candidate Selector. Việc gọi selector là polling theo ticker, không phải push ngay sau commit. Một bước đang chờ remote API có thể làm chậm bước tiếp theo.

## 2. Thành phần và giới hạn

- **Inventory Core** ghi balance, version và Outbox event trong cùng transaction. Event payload chỉ là tín hiệu; planner không dùng snapshot trong event để tính số lượng đích.
- **Transactional Outbox** giữ lịch sử event bền vững. Candidate selector không lọc theo `sync_events.state`: `pending`, `delivered`, `failed` và `dead` đều có thể là bằng chứng allocation nếu version còn mới hơn watermark. Event `resync` bị loại khỏi Core allocation vì đó là yêu cầu đẩy riêng một listing.
- **Event Candidate Selector** đọc balance, variant/product đang hoạt động, allocation watermark và event mới hơn watermark. Nó trả một candidate cho mỗi variant; burst được coalesce. Membership signal dùng revision được ghi cùng transaction với event membership.
- **Allocation Planner** đọc Core, POS quota/revision, listing và policy đang có. Planner kiểm tra eligibility lại khi giữ variant lease và dùng live state để tạo plan.
- **Variant lease** là PostgreSQL session-level advisory lock trên dedicated connection (`pg_advisory_lock` / `pg_advisory_unlock`), không phải transaction-level advisory lock. Lease bao phủ kiểm tra và lập plan; không bao trùm marketplace I/O.
- **Durable Allocation Plan** giữ targets, revisions, plan kind và execution steps. Plan `projected` và `applying` còn lại sau restart được Orchestrator tiếp tục xử lý.
- **Allocation Executor** giảm remote stock trước khi tăng. Adapter write cần remote read-back; chỉ final verification mới cập nhật `variant_allocation_state.core_version` và `membership_applied_revision`.
- **Dispatcher** xử lý trạng thái gửi event riêng. Stock event chờ allocation watermark; trạng thái chờ không tiêu hao transport retry budget. `sync_events.state` không phải allocation completion.
- **Marketplace Adapter** thực hiện thao tác từ plan và đọc lại kết quả. Simulator test không thay thế nghiệm thu API marketplace thật.
- **Reconciliation** dò drift từ remote marketplace độc lập với allocation discovery; nó không thay thế Outbox và không tự chứng minh mọi Core write có event.

### Membership changes

Joining/leaving không nhất thiết thay đổi Core version. Writer tăng `membership_revision` dưới row lock của `variant_allocation_state` và ghi `listed`/`delisted` event trong cùng transaction. Selector kiểm tra revision yêu cầu lớn hơn `membership_applied_revision`; nó không dò trạng thái `joining`/`leaving` như một nguồn trigger độc lập. Plan đọc lại listing hiện tại và final verification mới nâng membership watermark. Migration 00102 backfill event cho membership đang chờ từ phiên bản trước.

## 3. Nguồn trigger và kiểm chứng

Plan tự động chỉ được tạo khi có Core event hoặc membership revision chưa được áp dụng và variant đủ điều kiện. Remote write xảy ra nếu execution plan cần thay đổi remote target; plan không có thay đổi có thể hoàn tất qua verification mà không ghi remote. Manual command và durable publication workflow có thể gọi planner trực tiếp theo nghiệp vụ.

| Nguồn | Durable trigger / workflow | Plan và remote write | Hoàn tất và restart | Kiểm chứng trong repo |
|---|---|---|---|---|
| POS sale | `sold` Outbox event trong transaction của order; dedicated quota được tiêu thụ cùng checkout | Event selector lập plan nếu online target cần đổi; dedicated quota không bị phân lại cho marketplace | Final verification; order, event và plan đều durable | `TestEventMode_POSDedicatedCheckout_LeavesOnlineTargetUnchangedAndProducesNoPush`, POS quota integration tests |
| Shopify inbound order | Inbound receipt/order và `sold` event trong transaction qua `InboundService` | Selector coalesce event; channel attribution giữ ở Core planner; write nếu target đổi | Receipt idempotent; applying plan tiếp tục sau restart | `TestEventMode_ShopifyInboundSale_AttributesToChannelAndDecreasesRemote`, Shopify webhook tests |
| WooCommerce inbound order | Adapter chuyển event cho shared `InboundService`; receipt và Core event durable | Cùng selector và planner; write nếu target đổi | Adapter receipt và plan durable | WooCommerce webhook/polling integration test. Chưa có allocation end-to-end riêng cho Woo inbound |
| Lazada inbound order | Adapter chuyển event cho shared `InboundService`; receipt và Core event durable | Cùng selector và planner; write nếu target đổi | Adapter receipt và plan durable | Lazada inbound flow chưa có allocation end-to-end riêng |
| Receiving | `received` Outbox event cùng transaction với receipt/balance | Selector lập plan từ live ATS; executor ghi nếu target đổi | Receipt, event, plan và step được lưu bền vững | `TestEventMode_Receiving_PlansAndExecutesToCompletion`, receiving integration tests |
| Inventory adjustment / bulk adjustment | `adjusted` event cùng transaction với balance/version | Selector lập plan; write theo delta target | Plan hoàn tất sau remote read-back và final verification | `TestEventMode_SingleAdjustment_PlansAndExecutesToCompletion`, inventory outbox tests |
| Reservation release/cancel/expiry | `released`, `cancelled` hoặc `expired` event cùng transaction khi hold được trả | Selector lập plan nếu ATS làm target thay đổi | Reservation transition, event và plan durable | `TestEventMode_OrderCancellationAndReservationReleaseRemainTriggers`, reservations lifecycle tests |
| Order cancellation / return | `restored` event cùng transaction với stock restore và transition row | Selector lập plan theo live Core state; không dựa event snapshot | Order replay-safe; applying plan resume sau restart | `TestEventMode_OrderCancellationAndReservationReleaseRemainTriggers`, order cancellation outbox tests |
| Listing joining/leaving | `listed`/`delisted` event và membership revision cùng transaction | Selector tạo một coalesced reallocation; membership state/eligibility được đọc lại | Final verification mới áp dụng membership revision | `TestEventMode_JoiningAndLeavingMembership_PlansReallocationWithoutStockChange`, membership writer tests |
| POS quota transition | Durable allocation preview/plan và POS revision; không phải stock Outbox event | Command/workflow chủ động gọi planner; adapter write chỉ theo confirmed plan | POS revision guard, plan state và final verification durable | POS quota repository tests; preview revision guards. Không đi qua Event Candidate Selector |
| Publication workflow | Durable workflow/job và allocation plan ID | Workflow worker gọi planner/executor; selector bỏ qua variant đang workflow-owned | Workflow và plan có thể tiếp tục sau restart | `TestEventMode_PublicationWorkflow_PostponesAutomaticPlanning`, publication workflow tests |
| Manual allocation | Durable preview plan do người dùng yêu cầu | Manual activation gọi `StartAllocation`; không phải automatic discovery | Projected/applying plan durable | `TestEventMode_ManualAllocationPreviewsRemainIndependent` |
| Manual resync | Targeted `resync` event | Dispatcher đẩy listing đích; không tạo Core allocation plan | Event/job có retry riêng của Dispatcher | `TestEventMode_ManualResyncEvent_IsExcludedFromCorePlanningAndPushedDirectly` |

Kết quả test phản ánh Simulator và fixture PostgreSQL. Chúng không chứng minh timing, rate limit, eventual consistency hoặc write safety của marketplace API thật.

## 4. Candidate query, index và fairness

Query tự động vẫn bắt đầu từ `inventory_balances`, join product/variant và allocation state, rồi dùng lateral lookup trên Outbox:

```sql
LEFT JOIN LATERAL (
    SELECT max(e.version) AS latest_version
    FROM sync_events e
    WHERE e.variant_id = b.variant_id
      AND e.version > COALESCE(s.core_version, 0)
      AND e.operation <> 'resync'
) ev ON true
WHERE (ev.latest_version IS NOT NULL OR
       COALESCE(s.membership_revision, 0) > COALESCE(s.membership_applied_revision, 0))
  AND allocation_eligibility
ORDER BY b.updated_at, b.variant_id
LIMIT 1
```

Index `(variant_id, version)` giúp tìm version mới hơn watermark. PostgreSQL 17 fixture trước đây dùng `Limit + Index Scan Backward` cho `MAX(version)`; phép thử `ORDER BY version DESC LIMIT 1` không cho thấy plan tốt hơn. Query vẫn có thể xét phần lớn balance rows khi idle và làm index probes theo số variant đủ điều kiện. Đây không phải pure Outbox tail consumer và không bảo đảm giảm shared buffer/CPU trong mọi fixture.

Đo lịch sử trước khi loại scan/shadow đã ghi trong `evidence/allocation-outbox-phase02/` và `evidence/allocation-outbox-phase04/`. Các số đó là kết quả trên fixture cũ, không phải benchmark trước/sau của code event-only hiện tại. Query-level benchmark đối chứng legacy vẫn có trong `allocation_candidate_scaling_integration_test.go` và `allocation_event_candidates_explain_integration_test.go`; runtime scan-vs-event benchmark đã được bỏ vì runtime không còn scan mode.

`ORDER BY b.updated_at, b.variant_id` ưu tiên balance được cập nhật lâu hơn và dùng UUID làm tie-breaker; đây không phải FIFO theo commit. Một variant có burst được coalesce. Không có bảo đảm chống starvation tuyệt đối nếu tốc độ phát sinh/hoàn tất plan không cân bằng.

## 5. Event-only discovery, cấu hình và rollback

- `AllocationOrchestrator` mặc định dùng Event Candidate Selector. Không còn `scheduleCoreSync`, `discoverCoreSyncCandidate`, startup recovery pass, Recovery Scanner goroutine hoặc recovery cadence.
- Legacy Core-state candidate SQL chỉ còn làm query comparator trong benchmark; nó không được gọi từ `Run()` hoặc `Step()`.
- `ALLOCATION_TRIGGER_MODE` và `ALLOCATION_RECOVERY_INTERVAL` đã bị xóa khỏi Config, `.env.example` và `compose.yaml`. Nếu vẫn được đặt khác rỗng, API báo lỗi cấu hình rõ ràng để tránh hiểu nhầm.
- `INVENTORY_SYNC_MODE=eda|polling|disabled` chọn đường delivery. `SYNC_INTERVAL=0` tắt EDA Dispatcher background loop, không xóa Outbox. `POLL_INTERVAL` áp dụng cho Poller: nó quét các listing có target đã được lập và đủ điều kiện để đẩy, không quét Core version để tạo plan. Server truyền `disabled` vào `WithCoreSync(false)`, nên chế độ đó không discovery Core allocation tự động; explicit allocation plan vẫn có thể chạy.
- `AllocationOrchestrator.Interval` mặc định 2 giây. Outbox discovery là polling, vì vậy độ trễ phụ thuộc ticker và thời gian Step trước đó. Không dùng `LISTEN/NOTIFY`.
- Không reset watermark, xóa event, hay replay event đã qua watermark khi chuyển phiên bản. Plan projected/applying hiện có tiếp tục được xử lý; migration 00102 phát tín hiệu cho pending membership cũ. Nếu writer bỏ sót event sau rollout, selector không tự phát hiện Core state đó.
- Không còn chuyển mode event → scan bằng env ở phiên bản này. Rollback phần mềm cần deploy lại bản trước và cấu hình của bản đó. Outbox history, watermark và durable plans vẫn được giữ nguyên.

Thiếu event là giới hạn được chấp nhận có điều kiện: cần điều tra qua audit/log và thực hiện workflow/manual allocation phù hợp. Không có background scan tự chữa thiếu event. Event-only không tự loại bỏ overselling.

Nếu Core version đổi sau khi một plan đã vào `applying`, guard đánh dấu plan cũ `paused` trước remote write tiếp theo. Event mới vẫn còn trong Outbox, nhưng selector bỏ qua variant đang có plan `paused`; người vận hành phải xử lý hoặc supersede plan cũ rồi mới cho phép lập plan mới. Đây là giới hạn về liveness có chủ ý để tránh ghi đè từ snapshot cũ.

## 6. Regression coverage và giới hạn

Nhóm event allocation bao gồm coalescing/burst, duplicate/out-of-order event, concurrent candidate reads, concurrent auto-planning, membership không đổi Core version, POS dedicated checkout, inbound Shopify, receiving, adjustment, manual allocation/resync, publication workflow và paused/blocked plans. Test restart kiểm tra cả projected và applying plan, cùng trường hợp worker dừng sau remote write nhưng trước orchestrator read-back. Test runtime xác nhận missing event không được phát hiện bởi ticker, còn event được commit sau đó được Run loop phát hiện. Ma trận trigger, raw log và đối chiếu lỗi với `origin/main` nằm trong `evidence/allocation-outbox-phase03-validation/README.md`.

Các giới hạn còn lại:

- Shopify/WooCommerce/Lazada inbound không đều có test allocation end-to-end riêng; từng adapter dùng chung `InboundService`, nhưng coverage trực tiếp còn khác nhau như bảng trên.
- Remote read/write race F04 vẫn là giới hạn riêng. Chưa nghiệm thu write lên marketplace API thật.
- Idle query vẫn chịu chi phí theo số balance/variant cần xét. Đo fixture 20k không chứng minh tải ở 100k variants.
- Nhiều API instances dùng session-level variant lease để tránh duplicate projected plan; correctness đã được test theo luồng concurrent, nhưng chưa có benchmark database scale production.
- Remote call dài trong `Step()` trì hoãn các lần poll kế tiếp; không có recovery loop độc lập.
- Không tuyên bố Event Mode luôn nhanh hơn scan, giảm latency trong mọi tình huống, hoặc tự ngăn overselling.
