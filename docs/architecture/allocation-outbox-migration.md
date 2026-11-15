# Architecture: Outbox-Triggered Core Allocation

Tài liệu này mô tả implementation hiện tại trên nhánh migration. Outbox ghi durable signal cho Core stock và membership; event mode vẫn kiểm tra Core state, coalesce theo variant và chạy theo ticker trong cùng API process. Không có worker service hay allocation worklist mới.

## 1. Luồng xử lý

~~~mermaid
flowchart LR
    subgraph CoreTx["Core transaction"]
        Writers["Adjust / Orders / Receiving / POS"]
        Balances[("inventory_balances")]
        Outbox[("sync_events")]
        Writers -->|"cùng transaction"| Balances
        Writers -->|"cùng transaction"| Outbox
    end

    subgraph API["AllocationOrchestrator trong API process"]
        StepLoop["Run / Step ticker"]
        EventSelector["Event Candidate Selector<br/>balances + watermark + outbox"]
        Recovery["Recovery Scanner<br/>startup pass + cadence loop"]
        Planner["Allocation Planner<br/>live Core / POS / policy"]
        Projected[("Durable projected plan")]
        Executor["Allocation Executor<br/>decrease before increase"]
        Verify["Remote read-back<br/>and final verification"]
        StepLoop --> EventSelector
        StepLoop --> Executor
        EventSelector --> Planner
        Recovery --> Planner
        Planner --> Projected
        Projected --> Executor
        Executor --> Verify
        Verify --> Balances
    end

    subgraph Channels["Adapters and dispatcher"]
        Adapters["Shopify / WooCommerce / Lazada / other adapters"]
        Dispatcher["Sync Dispatcher"]
        Reconcile["Reconciliation"]
    end
    Balances -.-> EventSelector
    Outbox -.-> EventSelector
    Balances -.-> Recovery
    Verify --> Adapters
    Outbox --> Dispatcher
    Dispatcher -.->|"waits for approved Core watermark"| Verify
    Reconcile <--> Adapters
    Reconcile --> Balances
~~~

Thứ tự trong worker: xử lý plan đang applying trước; sau đó kích hoạt projected Core plan cũ nhất; nếu không có plan cần kích hoạt mới tìm candidate. Event mode chỉ đổi nguồn discovery. Planner, executor, quota policy và verification tiếp tục dùng đường hiện có.

## 2. Trách nhiệm và ranh giới

- **Inventory Core** cập nhật balance version và ghi sync event trong cùng transaction. Event payload là lý do lập plan, không phải snapshot để tính target quantity.
- **Event Candidate Selector** bắt đầu từ inventory balances, join variant/product đang active và allocation watermark. Stock event được so với Core watermark; membership signal dùng revision bền vững được ghi cùng row outbox. Nó không phải pure outbox tail consumer.
- **Coalescing** trả tối đa một candidate cho mỗi variant; Core version hoặc membership revision mới nhất chỉ là tín hiệu. Planner đọc lại Core state hiện tại.
- **Joining/leaving** không đổi Core version. Listing transaction ghi `listed`/`delisted` với `membership_revision`; selector chỉ kiểm tra `membership_revision > membership_applied_revision`, không dò `allocation_state` để tự tạo trigger. Plan chụp revision và final verification mới nâng membership watermark. Recovery/scan vẫn giữ predicate trạng thái trong Phase 01 làm fallback.
- **Allocation Planner** dùng live Core ATS, calculateCoreSyncTargets, sold-by-channel attribution, POS quota/revision và allocation revision. POS dedicated giữ lại quota theo nghiệp vụ.
- **Variant lease** là PostgreSQL session-level advisory lock trên dedicated connection qua pg_advisory_lock/pg_advisory_unlock. Đây không phải transaction-level advisory lock. Lease bao phủ kiểm tra eligibility và tạo/chuẩn bị plan; transaction không bao trùm marketplace I/O.
- **Allocation Executor** tiếp tục plan đã lưu, giảm trước rồi mới tăng. Adapter write được kiểm tra bằng remote read-back; chỉ final verification mới cập nhật variant_allocation_state.core_version.
- **Dispatcher** quản lý transport delivery riêng. Stock event chờ allocation watermark; việc chờ không tăng retry_attempts. sync_events.state không phải allocation completion.
- **Reconciliation** vẫn là đường kiểm tra remote drift độc lập với candidate discovery.

## 2.1. Bảng nguồn kích hoạt

| Nghiệp vụ | Có đổi Core version? | Durable event / plan | Trigger hiện tại | Xử lý Phase 01 |
|---|---:|---|---|---|
| Điều chỉnh tồn, bulk adjustment, receiving và restock return | Có | `sync_events` trong cùng transaction | Event selector theo Core version; recovery fallback | Giữ nguyên writer và planner |
| POS checkout, marketplace order, reservation, cancel/restore và expiry | Có | Outbox trong transaction; POS `Consume`/`Restore` cùng transaction đơn hàng | Event selector theo Core version; POS quota là đầu vào của planner | Giữ nguyên |
| Shopify publish / inventory activation đưa listing sang `joining` | Không | `listed` event và membership revision cùng transaction | Trước đây selector dò trạng thái; giờ selector đọc revision bền vững | Bổ sung event có correlation theo job |
| WooCommerce publish / activation đưa listing sang `joining` | Không | `listed` event và membership revision cùng transaction | Trước đây event cùng Core version bị watermark bỏ qua | Thay event cũ bằng membership revision; phát hiện transition trong transaction |
| eBay publish đưa listing sang `joining` | Không | `listed` event và membership revision cùng transaction với cập nhật publication | Trước đây recovery scan | Gom cập nhật listing/publication/event vào một transaction |
| Lazada QC được duyệt và remote state xác nhận `live` | Không | `listed` event và membership revision cùng transaction cập nhật listing live | Trước đây không có trigger membership rõ ràng | Chỉ chuyển sang `joining` sau QC/live read-back; không lập plan sớm khi còn QC pending |
| Shopify/Woo/eBay withdrawal đưa listing sang `leaving` | Không | `delisted` event và membership revision cùng transaction | Trước đây selector dò trạng thái + recovery | Ghi event từ `RequestProductAllocationWithdrawal`; listing chỉ bị unlist sau verified zero |
| POS desired quota transition | Không | Durable allocation plan; quota chỉ được áp dụng ở `StartAllocation`/final verification | Business command gọi planner trực tiếp | Giữ nguyên, không ép thành stock event |
| Coordinated publication workflow | Không nhất thiết | Durable workflow lưu allocation plan ID và gọi planner/executor | Workflow worker | Giữ nguyên; candidate selector bỏ qua variant đang thuộc workflow |
| Manual allocation preview | Không | Durable plan từ `PreviewAllocation` | Người dùng gọi planner trực tiếp | Giữ nguyên |
| Manual resync | Không | Targeted `resync` event | Dispatcher xử lý listing đích | Độc lập với Core allocation |
| WooCommerce mapping import/refresh | Không | `delisted`/`listed` membership event cùng transaction khi listing cũ không còn hoặc được bật lại và state trước đó đang tham gia allocation | Không tự join mapping mới hoặc row `excluded`; event chỉ giữ cho membership đã có | Giữ row excluded; phát trigger khi mapping change làm đổi membership đang hoạt động |
| Channel reconnect / remote reconciliation | Không | Connection/reconciliation state riêng | Reconciliation hoặc thao tác vận hành | Không tạo allocation plan tự động |
| Policy/weights | Không | Lưu trong plan snapshot; không có command cập nhật policy bền vững | Plan tiếp theo hoặc workflow | Không thêm API/config trigger mới; ghi nhận đây không phải mutation workflow hiện có |

Membership revision được tăng dưới row lock của `variant_allocation_state`; các transaction cho cùng variant vì vậy không phụ thuộc thứ tự `sync_events.id` hay thứ tự commit toàn cục. Duplicate retry cùng correlation id không tăng revision lần nữa. Event `state` vẫn thuộc Dispatcher và không đánh dấu allocation hoàn tất.

## 3. Event Candidate Selector và kết quả PostgreSQL

Query hiện tại có dạng:

~~~sql
FROM inventory_balances b
JOIN product_variants v ON v.id = b.variant_id AND v.is_active
JOIN products p ON p.id = v.product_id AND p.status = 'active'
LEFT JOIN variant_allocation_state s ON s.variant_id = b.variant_id
LEFT JOIN LATERAL (
    SELECT max(e.version) AS latest_version
    FROM sync_events e
    WHERE e.variant_id = b.variant_id
      AND e.version > COALESCE(s.core_version, 0)
      AND e.operation <> 'resync'
) ev ON true
WHERE (ev.latest_version IS NOT NULL OR
       COALESCE(s.membership_revision,0)>COALESCE(s.membership_applied_revision,0))
  AND allocation_eligibility
ORDER BY b.updated_at, b.variant_id
LIMIT 1
~~~

Index sync_events_variant_version trên (variant_id, version) hỗ trợ lookup range theo Core watermark. Index không lọc theo delivery state: pending, delivered, failed và dead đều có thể là allocation evidence nếu version còn lớn hơn watermark. `resync` bị loại vì đó là yêu cầu channel-local, không phải Core stock change. Membership candidate lấy revision từ row state đã được cập nhật atomically với membership event, nên không thêm probe lịch sử Outbox cho mỗi variant idle.

PostgreSQL 17 đã biến aggregate MAX(version) trong fixture thành Limit + Index Scan Backward trên sync_events_variant_version. Việc viết lại thành ORDER BY version DESC LIMIT 1 không cho thấy kế hoạch tốt hơn trong phép đo; không có thay đổi SQL được giữ lại.

EXPLAIN (ANALYZE, BUFFERS) trên fixture 20.000 variants, 2.000 candidates và 242.000 event rows ở baseline trước membership revision cho thấy:

| Query, LIMIT 2100 để trả toàn bộ candidate set | Không có index | Có index |
|---|---:|---:|
| Outbox-driven GROUP BY variant (test-only) | 183.2 ms / 583,846 root buffer hits | 109.0 ms / 343,885 |
| Selector hiện tại, Core + LATERAL | 215.3 ms / 538,293 | 103.2 ms / 298,293 |
| Legacy Core scan | 76.8 ms / 199,829 | 63.6 ms / 199,829 |

Index giảm rõ rệt chi phí selector LATERAL so với cùng selector không có index, nhưng selector vẫn chậm hơn legacy scan trong fixture này. Khi đo idle với 20.000 variants và 30 lần gọi, baseline selector có p50 86.63 ms và p95 110.47 ms. EXPLAIN chỉ ra khoảng 20.030 lần lookup balance/state/eligibility và 20.030 event index probes; vì vậy idle cost tăng theo số variant đủ điều kiện kiểm tra, không theo tổng số event lịch sử. Membership revision được thêm sau phép đo baseline; không dùng các số này làm phép đo trước/sau cho thay đổi đó. Tăng history từ 242.000 lên 302.000 rows giữ nguyên root buffer hits (290.143) và p50 gần như không đổi trong fixture đó.

Buffer count trong bảng trên là counter ở root node của EXPLAIN. Các node con hiển thị counter tích lũy giống root; cộng mọi dòng Buffers sẽ đếm lặp cùng page và tạo ra số sai. Phase 04 JSON cũ có lỗi cộng dồn này ở trường buffers_hit/buffers_read; không dùng các trường đó làm buffer/page count mỗi query. Bản đo đã sửa và raw plan nằm trong evidence/allocation-outbox-optimization/.

### Vì sao giữ query

1. Tối ưu query hiện tại: MAX đã dùng min/max index optimization trên PostgreSQL 17. Selector vẫn phải đánh giá danh sách balance/eligibility và làm sort theo updated_at; hiện chưa có index hợp lệ theo cross-table watermark để bỏ qua mọi variant idle.
2. Outbox-driven GROUP BY: quét/group history append-only; phép đo test-only chậm hơn selector hiện tại khi có index. Membership signal có revision riêng, không cần GROUP BY event history hoặc nhánh dò trạng thái `joining/leaving` trong Event Selector. Index (variant_id, version) không tạo global commit-ordered tail.
3. Cursor theo MAX(id) không an toàn cho commit out-of-order. Không thêm cursor hay bảng worklist trong task.
4. LISTEN/NOTIFY có thể làm tín hiệu đánh thức giảm idle polling, nhưng cần xử lý reconnect/mất notification và fallback scanner ở mọi instance. Hiện chưa có bằng chứng lợi ích đủ bù cho phần vận hành đó.
5. Giữ ticker 2 giây hiện tại. Không nới cadence để che idle cost vì sẽ làm tăng độ trễ event. Không tạo partial index so sánh sang watermark ở bảng khác.

ORDER BY b.updated_at,b.variant_id ưu tiên các balance update cũ hơn và có UUID làm tie-breaker. Đây là thứ tự phục vụ thực tế, không phải cam kết FIFO theo commit timestamp. Một variant có burst được coalesce thành một candidate; nếu tốc độ thay đổi vượt tốc độ lập/hoàn tất plan thì không có giới hạn starvation tuyệt đối.

## 4. Recovery Scanner

Trong event mode, Run thực hiện một recovery pass khi khởi động; sau đó một goroutine trong cùng Go process chạy pass theo ALLOCATION_RECOVERY_INTERVAL. Ticker recovery riêng với execution loop. Pass dùng legacy Core predicate và scheduleCoreSync, chỉ tạo/chuẩn bị plan qua planner chuẩn; không gọi adapter và không ghi tồn lên marketplace.

Phase 01 cố ý giữ scanner này để phục hồi các row membership cũ hoặc writer chưa phát event. Chỉ gỡ ở Phase 02 sau khi test chứng minh các business writer đang phát đủ durable signal.

Step có thể đang chờ remote API trong khi recovery loop tiếp tục. Cả hai đường đều dùng variant lease và locked eligibility recheck, nên hai API instances hoặc event/recovery race không tạo duplicate projected auto-plan. Mỗi pass chạy tuần tự; nếu pass kéo dài, lần kế tiếp đợi đến hết interval sau khi pass hoàn tất. Context cancellation dừng loop và chờ goroutine kết thúc. Không có transaction mở trong lúc remote I/O.

Recovery giữ nguyên predicate eligibility: active variant/product, listing participating/joining/leaving, không có plan applying/paused/blocked hoặc projected Core plan khác, và không nằm trong publication workflow. Pass không tự activate projected plan; activation vẫn do Orchestrator Step xử lý.

Giới hạn: Recovery interval 30s không đồng nghĩa mọi lỗi được sửa trong tối đa 30s. Khi có thiếu event, phát hiện chờ đến pass kế tiếp; sau đó planner, executor, remote API và final verification vẫn cần thời gian riêng.

## 5. Modes, cấu hình và rollback

- ALLOCATION_TRIGGER_MODE mặc định scan. scan dùng Core watermark query; shadow giữ scan là plan source và chạy Event Selector trong REPEATABLE READ READ ONLY để quan sát; event dùng selector event cho discovery.
- Event mode vẫn kích hoạt projected plan và tiếp tục applying plan kể cả khi WithCoreSync(false) chặn discovery mới.
- INVENTORY_SYNC_MODE=disabled không tương thích ALLOCATION_TRIGGER_MODE=event; config validation từ chối tổ hợp này. scan/shadow có thể khởi chạy nhưng automatic Core discovery bị gate tắt.
- ALLOCATION_RECOVERY_INTERVAL mặc định 30s, giá trị 0 tắt recovery loop. scan/shadow đã dùng Core scan làm plan source.
- AllocationOrchestrator.Interval mặc định 2s trong constructor. SYNC_INTERVAL điều khiển dispatcher EDA, không set allocation interval. SYNC_INTERVAL=0 tắt background dispatcher EDA nhưng không tắt allocation loop; polling dùng POLL_INTERVAL.
- Đổi mode qua environment cần restart API. Khi rollback về scan, plan projected vẫn được kích hoạt, plan applying tiếp tục từ durable steps, outbox history không bị xóa và dispatcher vẫn quản lý delivery state riêng. Stock event cũ không tự tạo lại allocation plan nếu Core watermark đã qua version đó.

## 6. Benchmark và cách diễn giải

- Query profiling trong allocation_event_candidates_explain_integration_test.go dùng PostgreSQL 17, fixture 20k variants / 242k historical events. Raw output đã lưu ở evidence/allocation-outbox-optimization/explain-before.txt.
- Query performance suite đo p50/p95 cho selector idle, history lớn, burst cùng SKU, nhiều candidate và low-change. Cỡ mẫu thường 20–30 lần, đủ mô tả fixture nhưng không đủ để tuyên bố cải thiện p95 ổn định.
- allocation_mode_benchmark_integration_test.go gọi Step chủ động. Nó đo chi phí xử lý sau khi gọi worker, không tính độ trễ ticker của Run; dùng làm diagnostic scan/event trên Simulator.
- allocation_worker_runtime_integration_test.go chạy Run loop thực tế cho scan/event với cùng fixture 5.000 variants, 20 listing Simulator, interval test 100ms và recovery test interval 2s. Hai interval này được ghi trong raw output và đã tăng tốc so với production defaults (2s và 30s). Mỗi mode có 10 sample; số p95 chỉ mang tính mô tả, không dùng kết luận thống kê.
- Simulator không đại diện thời gian, quota, lỗi hoặc eventual consistency của Shopify/WooCommerce/Lazada thật. Không có marketplace write thật trong benchmark.

Reproduction commands và raw samples: evidence/allocation-outbox-optimization/README.md.

## 7. Giới hạn còn lại

- Remote read/write race F04 vẫn là giới hạn riêng, chưa được giải quyết bởi outbox migration hay recovery split.
- Idle selector tiếp tục có work tỷ lệ với số variant đủ điều kiện; đo 20k variants không chứng minh mức tải ở 100k.
- Nhiều API instances cùng chạy recovery sẽ cạnh tranh DB và variant lease; correctness được serialize, nhưng database scaling cần đo trên topology production.
- Chưa nghiệm thu với API marketplace thật. Không khẳng định event mode luôn nhanh hơn scan hoặc loại bỏ overselling.

## 8. Vận hành

Giữ ALLOCATION_TRIGGER_MODE=scan cho đến khi event mode được nghiệm thu bằng test/cấu hình triển khai phù hợp. Bật event mode cần INVENTORY_SYNC_MODE=eda hoặc polling và một recovery interval khác 0 theo quyết định vận hành. Rollback: đặt ALLOCATION_TRIGGER_MODE=scan rồi restart API. Không cần xóa hoặc sửa sync_events.
