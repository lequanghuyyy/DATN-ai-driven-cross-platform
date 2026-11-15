# Architecture: Outbox-Triggered Core Allocation Migration

Tài liệu thiết kế và di chuyển kiến trúc lập kế hoạch phân bổ kho Core (Core Stock Allocation) từ cơ chế quét toàn bộ số dư (`scan`) sang điều phối dựa trên transactional outbox (`event`), bổ sung cơ chế khôi phục độc lập (`recovery`) và ma trận rollback an toàn.

---

## 1. Tổng quan & Động lực

Trong hệ thống thương mại đa kênh OctoFlow, khi tồn kho Core thay đổi (do nhập kho, điều chỉnh thủ công, đơn hàng online hoặc POS), hệ thống phải tính toán lại hạn mức phân bổ cho từng kênh bán (Shopify, WooCommerce, Lazada, TikTok Shop, POS,...) theo chính sách đã cấu hình và đẩy số dư mới lên các sàn.

### 1.1 Hiện trạng trước Phase 03 (`scan` mode)
- Bộ điều phối `AllocationOrchestrator` thực hiện quét tuần tự bảng `inventory_balances` để tìm các variant có sự chênh lệch giữa phiên bản tồn kho (`inventory_balances.version`) và watermark phân bổ đã chốt (`variant_allocation_state.core_version`).
- **Nhược điểm**:
  - Không có thông tin về nguyên nhân gây biến động kho (ai thay đổi, kênh nào bán).
  - Không thể phân bổ theo kênh bán (channel attribution): khi sàn A bán được 1 sản phẩm, hệ thống không biết trừ trực tiếp vào quota của sàn A mà phải phân bổ lại đều hoặc theo tỷ trọng cho mọi sàn.
  - Quét liên tục bảng `inventory_balances` ngay cả khi phần lớn variant đứng yên (low change rate).

### 1.2 Kiến trúc mới (`event` mode với `recovery`)
- Sử dụng bảng transactional outbox `sync_events` (vốn đã được ghi nguyên tử trong cùng transaction nghiệp vụ với mọi biến động tồn Core) làm tín hiệu kích hoạt lập kế hoạch phân bổ.
- Tích hợp **Candidate Discovery** bằng câu lệnh tối ưu `LEFT JOIN LATERAL` kết hợp index `(variant_id, version)` được bổ sung từ migration `00101_sync_events_variant_version.sql`.
- Vẫn bảo lưu **Recovery Scanner** chạy theo chu kỳ độc lập (mặc định 30 giây) để quét lại watermark Core, đảm bảo không bỏ sót bất kỳ thay đổi nào ngay cả khi outbox event bị mất, lỗi ghi, hoặc luồng event liên tục làm nghẽn.
- Giữ nguyên toàn bộ logic lập kế hoạch (preview), khóa variant lease, phân chia quota (policy), cơ chế giảm trước tăng sau (decrease-before-increase), và xác thực phản hồi từ kênh (read-back verification).

---

## 2. Kiến trúc Thành phần (Components Architecture)

```mermaid
flowchart TD
    subgraph CoreTransactions ["Giao dịch Nghiệp vụ Core (ACID Tx)"]
        Order[Đơn hàng / Inbound Order]
        Adjust[Điều chỉnh Tồn / Adjust]
        Receiving[Nhập kho / Goods Receiving]
        Balances[(inventory_balances)]
        Outbox[(sync_events)]
        
        Order -->|Ghi đồng thời| Balances
        Order -->|Ghi đồng thời| Outbox
        Adjust -->|Ghi đồng thời| Balances
        Adjust -->|Ghi đồng thời| Outbox
        Receiving -->|Ghi đồng thời| Balances
        Receiving -->|Ghi đồng thời| Outbox
    end

    subgraph Orchestrator ["Allocation Orchestrator (Vòng lặp Step)"]
        ApplyingPlan[1. Tiếp tục Applying Plan dở dang]
        ProjectedPlan[2. Kích hoạt Projected Plan cũ nhất]
        
        subgraph DiscoveryPaths ["Nhánh Phát hiện Work"]
            EventDisc[3a. Event Candidate Discovery\n(version > core_version)]
            RecoveryDisc[3b. Independent Recovery Scan\n(Every 30s cadence)]
        end
        
        Planner[4. Core Sync Planner\n(Acquires Variant Lease)]
        Preview[5. Preview & Validate\n(Core Ver, POS Quota, Channel Targets)]
        Execute[6. Sequential Step Executor\n(Decrease First -> Increase After)]
        FinalVerify[7. Final Verification & Watermark Advance\n(Updates variant_allocation_state.core_version)]
    end

    subgraph ExternalChannels ["Kênh Bán hàng & Dispatcher"]
        Shopify[Shopify Adapter]
        Woo[WooCommerce Adapter]
        Lazada[Lazada Adapter]
        Dispatcher[Sync Dispatcher\n(Consumes sync_events for direct pushes)]
    end

    Outbox -.->|Đọc candidate| EventDisc
    Balances -.->|Đọc chênh lệch watermark| RecoveryDisc
    
    ApplyingPlan --> Execute
    ProjectedPlan --> Execute
    EventDisc --> Planner
    RecoveryDisc --> Planner
    Planner --> Preview
    Preview --> ProjectedPlan
    Execute --> Shopify
    Execute --> Woo
    Execute --> Lazada
    Execute --> FinalVerify
    FinalVerify --> Balances
    
    FinalVerify -.->|Nâng watermark| Dispatcher
    Outbox -.->|Đẩy event sau khi watermark đạt| Dispatcher
```

---

## 3. Thành phần Thay đổi vs Không thay đổi (Changed vs Unchanged)

### 3.1 Những thành phần GIỮ NGUYÊN (Unchanged)
1. **Mô hình Dữ liệu Core Tồn kho**:
   - Bảng `inventory_balances`, `inventory_adjustments`, `variant_allocation_state`, `channel_listings`, `variant_pos_allocations`.
2. **Thuật toán & Chính sách Phân bổ**:
   - `QuotaPolicy` (Equal / Weighted).
   - Thứ tự ưu tiên giảm trước - tăng sau (`decrease-before-increase`) để phòng ngừa overselling trên đa sàn.
3. **Quy trình Khóa & Serialization**:
   - Khóa variant lease độc quyền qua advisory lock trên `variant_id`.
   - Thứ tự khóa mức dòng PostgreSQL: `inventory_balances` FOR UPDATE, sau đó `variant_pos_allocations` FOR UPDATE.
4. **Watermark Duy nhất**:
   - Cột `variant_allocation_state.core_version` chỉ được nâng trong hàm `finalVerifyPlan` sau khi tất cả các bước đẩy sang kênh bên ngoài đã hoàn thành và read-back được xác thực khớp 100%. Không có bất kỳ worker hay selector nào được phép tự ý tăng watermark này.
5. **Độc lập của Manual Resync & Publication Workflow**:
   - Manual resync đẩy trực tiếp snapshot đã chọn, không qua Core planning.
   - Sản phẩm đang trong trạng thái publish/unpublish workflow bị loại trừ khỏi candidate discovery tự động.

### 3.2 Những thành phần THAY ĐỔI / NÂNG CẤP (Changed)
1. **Transactional Outbox Candidate Discovery**:
   - Thêm query `coreEventCandidateSelect` kết hợp `LEFT JOIN LATERAL` đọc phiên bản mới nhất từ `sync_events` vượt quá watermark hiện tại (`e.version > s.core_version`).
   - Tối ưu bằng index composite `sync_events_variant_version (variant_id, version)`.
2. **Channel Attribution cho Inbound Orders**:
   - Nối transactional outbox recorder vào `orders.InboundService` qua `.WithEvents(recorder)`.
   - Khi có đơn hàng từ sàn (ví dụ Shopify), event được lưu kèm `channel_id`, giúp thuật toán `calculateCoreSyncTargets` trừ trực tiếp hạn mức của sàn đó.
3. **Dispatcher Accounting (Tách biệt attempts & retry_attempts)**:
   - `LeaseSyncEvents` chỉ tăng `attempts` (đếm số lần thăm dò).
   - Thêm query `DeferSyncEventForAllocation`: hoãn xử lý event khi variant đang bận lập plan hoặc chưa đạt watermark Core mà **không tiêu tốn ngân sách retry** (`retry_attempts` giữ nguyên, không bị dead-letter).
4. **Bộ quét Khôi phục Độc lập (Independent Recovery Scanner)**:
   - Bổ sung `ALLOCATION_RECOVERY_INTERVAL` (mặc định 30 giây).
   - Kiểm tra chu kỳ trước mỗi `Step`, độc lập hoàn toàn với lưu lượng event. Nếu event discovery bị trễ hoặc có biến động không sinh event outbox, recovery scanner sẽ tự động phát hiện và lập plan qua đường dẫn tiêu chuẩn.
5. **Cấu hình Đa chế độ & Khả năng Rollback**:
   - `ALLOCATION_TRIGGER_MODE=scan|shadow|event`.
   - Chuyển đổi qua lại giữa `scan` và `event` ngay lập tức mà không làm mất trạng thái hay xung đột plan.

---

## 4. Lý do Tái sử dụng Outbox thay vì Tạo Bảng Yêu cầu Mới (Request Table)

Trong quá trình thiết kế Phase 02 & Phase 03, quyết định tái sử dụng bảng `sync_events` (transactional outbox hiện có) đã được chọn thay vì tạo bảng mới `allocation_requests`.

| Tiêu chí | Tái sử dụng Outbox (`sync_events`) | Thêm Bảng Mới (`allocation_requests`) |
|---|---|---|
| **Tính nguyên tử (Atomicity)** | Đã được ghi trong cùng transaction với mọi thay đổi Core. 100% không mất mát dữ liệu. | Phải bổ sung code ghi vào bảng mới ở tất cả các writer (Adjust, Order, Receiving, Returns, POS). Rủi ro sót writer rất cao. |
| **Dung lượng lưu trữ (Storage)** | Tận dụng hàng trăm nghìn dòng outbox sẵn có, chỉ tốn ~2.4 MB cho index `(variant_id, version)`. | Nhân đôi khối lượng ghi (write amplification). Gấp đôi dung lượng WAL và lưu trữ bảng. |
| **Vòng đời & Dọn dẹp (Lifecycle)** | Đã có sẵn retention policy và dispatcher sweep hoàn chỉnh. | Phải xây dựng thêm scheduler dọn dẹp, cơ chế xử lý trạng thái dở dang và dead-letter riêng. |
| **Bảo toàn Thứ tự Nhân quả** | Phiên bản `version` gắn liền với số dư Core trong bảng outbox phản ánh chính xác thứ tự cam kết. | Nguy cơ race condition giữa bảng request và bảng outbox khi ghi lệch microsecond. |

**Kết luận**: Bảng `sync_events` là một bản ghi yêu cầu bền vững (durable request log) lý tưởng. Không cần thiết kế thêm một hàng đợi thứ hai.

---

## 5. Cơ chế Gộp Sự kiện (Coalescing) & Quản lý Watermark

### 5.1 Gộp Sự kiện (Coalescing)
Khi một SKU nhận hàng loạt biến động liên tiếp (ví dụ flash sale với 100 giao dịch/giây):
- Trong bảng `sync_events`, các event được ghi tuần tự với version tăng dần: $v_{101}, v_{102}, \dots, v_{200}$.
- Selector candidate sử dụng biểu thức gộp:
  ```sql
  LEFT JOIN LATERAL (
      SELECT max(e.version) AS latest_version
      FROM sync_events e
      WHERE e.variant_id = b.variant_id
        AND e.version > COALESCE(s.core_version, 0)
        AND e.operation <> 'resync'
  ) ev ON true
  ```
- Kết quả: Orchestrator chỉ nhận được **duy nhất 1 candidate** mang `LatestEventVersion = 200`. Hệ thống không bao giờ tạo 100 plan cho 100 event, loại bỏ hoàn toàn hiện tượng nghẽn lập lịch.

### 5.2 Cơ chế Watermark Core
- Cột `variant_allocation_state.core_version` đóng vai trò là "high-water mark" của quá trình đồng bộ tồn kho.
- Khi một plan được lập ở Core version $V_{new}$, nó chuyển qua trạng thái `projected` -> `applying` -> đẩy sang kênh -> verify read-back.
- Chỉ khi tất cả các kênh xác nhận số dư mới thành công, `finalVerifyPlan()` mới cập nhật:
  ```sql
  UPDATE variant_allocation_state
  SET core_version = $new_version, current_revision = $new_revision, updated_at = clock_timestamp()
  WHERE variant_id = $variant_id
  ```
- Nhờ cơ chế này, nếu server bị restart ở bất kỳ bước nào, watermark vẫn ở giá trị cũ, và variant sẽ được lập lại kế hoạch an toàn.

---

## 6. Mô hình Đồng thời & Serialization (Concurrency Model)

```mermaid
sequenceDiagram
    autonumber
    participant W1 as Worker 1 (Step)
    participant L as Variant Lease (Advisory Lock)
    participant DB as PostgreSQL
    participant Adapter as Remote Channel Adapter

    W1->>L: withAllocationVariantLease(variantID)
    L->>DB: pg_try_advisory_xact_lock(variant_id)
    DB-->>L: Lock GRANTED
    L->>W1: verify lease callback
    W1->>DB: BEGIN Tx
    W1->>DB: SELECT ... FROM inventory_balances FOR UPDATE
    W1->>DB: SELECT ... FROM variant_pos_allocations FOR UPDATE
    Note over W1,DB: Kiểm tra version còn khớp Preview không.<br/>Nếu Core version đổi: Đánh dấu plan SUPERSEDED.
    W1->>DB: UPDATE allocation_plans SET status='applying'
    W1->>DB: COMMIT Tx
    Note over W1,Adapter: Thực thi ngoài Transaction Database
    W1->>Adapter: Push(listingA, targetQty)
    Adapter-->>W1: Push Accepted
    W1->>Adapter: ReadStock(listingA)
    Adapter-->>W1: Readback Verified == targetQty
    W1->>DB: finalVerifyPlan() -> Nâng core_version
    W1->>L: Release Variant Lease
```

---

## 7. Cơ chế Khôi phục Độc lập (Recovery Scan)

Để đáp ứng yêu cầu vận hành sản xuất khắt khe, `event` mode không phụ thuộc hoàn toàn 100% vào sự xuất hiện của outbox event:
1. **Chu kỳ độc lập**: Được điều khiển bởi cấu hình `ALLOCATION_RECOVERY_INTERVAL` (mặc định `30s`, cho phép cấu hình từ `0` đến `1h`).
2. **Không bị nghẽn (No Starvation)**: Phương thức `runRecoveryIfDue(ctx)` được gọi trước mỗi `Step` trong vòng lặp chính của `AllocationOrchestrator.Run`, không phải chỉ gọi khi hàng đợi event rỗng. Do đó, một luồng event liên tục không thể làm nghẽn chu kỳ quét khôi phục.
3. **Tái sử dụng đường dẫn quy chuẩn**: Recovery scan gọi trực tiếp `scheduleCoreSync(ctx)` — chính là hàm quét watermark của `scan` mode. Nó chỉ đóng vai trò **phát hiện candidate** và chuyển giao cho `planCoreSyncVariant`.
4. **Không tạo plan trùng lặp**: Do có variant lease và kiểm tra `status IN ('projected', 'applying')`, nếu variant đã có plan đang chạy, recovery scan sẽ bỏ qua an toàn.
5. **Tuân thủ quy tắc nghiệp vụ**: Tự động loại trừ các variant bị `paused`, `blocked` hoặc đang chạy publication workflow.

---

## 8. Cơ chế Rollback Cấu hình An toàn (`ALLOCATION_TRIGGER_MODE`)

Hệ thống cho phép chuyển đổi tức thì giữa các chế độ thông qua biến môi trường:
- `ALLOCATION_TRIGGER_MODE=scan`: Chế độ quét bảng truyền thống (fallback an toàn).
- `ALLOCATION_TRIGGER_MODE=shadow`: Chạy quét scan thật, đồng thời chạy selector event ở chế độ ngầm (`REPEATABLE READ READ ONLY`) để so sánh đối chứng mà không tạo plan.
- `ALLOCATION_TRIGGER_MODE=event`: Chế độ hướng sự kiện outbox chính thức, có recovery scanner hỗ trợ.

### 8.1 Tính bất biến khi Rollback về `scan`
- **Không mất dữ liệu**: Không có bất kỳ câu lệnh `DELETE` hay reset bảng nào xảy ra khi chuyển mode.
- **Tiếp tục thực thi dở dang**: Các plan đang ở trạng thái `projected` hoặc `applying` do event mode tạo ra vẫn được `scan` mode thực thi hoàn tất bình thường.
- **Không sinh xung đột nguồn**: Khi chuyển về `scan`, selector event lập tức dừng hoạt động; chỉ có một nguồn tạo plan duy nhất là `scheduleCoreSync`.
- **Không phát lại sự kiện cũ (No replay)**: Các event ở trạng thái `delivered`, `failed`, hoặc `dead` trong outbox không bao giờ bị phát lại thành remote write vì dispatcher và orchestrator quản lý vòng đời độc lập.
- **Bảo toàn hạn mức POS**: Quota POS (`variant_pos_allocations`) được duy trì nguyên vẹn qua mọi lần rollback.

---

## 9. Phân tích Giới hạn & Điểm khác biệt Cốt lõi

### 9.1 Phân biệt: "Polling the Outbox" KHÔNG PHẢI là "State Polling"
Một số quan điểm dễ nhầm lẫn rằng: *"Việc selector định kỳ truy vấn bảng `sync_events` bản chất vẫn là polling"*. Đây là nhận định không chính xác về mặt bản chất kiến trúc:

| Đặc tính | State Polling (Quét số dư Core) | Outbox Event Polling (Truy vấn sự kiện) |
|---|---|---|
| **Bản chất đối tượng** | Quét trạng thái hiện tại (mutable state) trong bảng `inventory_balances`. | Đọc luồng sự kiện nghiệp vụ bất biến (immutable business event stream). |
| **Tính nhân quả (Causality)** | Mất toàn bộ lịch sử trung gian nếu số dư thay đổi nhiều lần giữa 2 lần quét ($10 \to 12 \to 10$). | Bảo toàn đầy đủ chuỗi giao dịch và nguyên nhân biến động. |
| **Gán quyền kênh (Attribution)** | Hoàn toàn không biết kênh nào vừa bán được hàng. | Biết chính xác `channel_id` của đơn hàng inbound để trừ quota tương ứng. |
| **Độ trễ phản hồi** | Phải đợi hết chu kỳ quét toàn bảng. | Gần như tức thì ngay sau commit giao dịch. |
| **Ảnh hưởng dữ liệu** | Không thể phân biệt đơn hàng với kiểm kê kho. | Phân loại rõ ràng thao tác (`sold`, `adjusted`, `received`, `reserved`). |

### 9.2 Giới hạn Đo lường từ Thực nghiệm Phase 04 & Đề xuất Cải tiến
Trong bài test hiệu năng outbox (`allocation_outbox_performance_integration_test.go`), câu truy vấn candidate hiện tại:
- Thực hiện quét bảng `inventory_balances` làm gốc và `LEFT JOIN LATERAL` sang `sync_events`.
- Kết quả đo đạc trên fixture 20,000 variant và 242,000 sự kiện:
  - Thời gian phản xạ khi hệ thống rảnh (idle latency): **p50 ≈ 81.5 ms**, **p95 ≈ 92.5 ms**.
  - Bộ đệm PostgreSQL: tốn khoảng **2.7 triệu shared buffer hits** cho mỗi lượt quét do phải duyệt qua danh sách balances.
- **Khuyến nghị kiến trúc**:
  - Không vội vàng đưa vào bảng worklist thứ hai (`durable worklist`) vì sẽ tăng độ phức tạp quản lý hàng đợi và nguy cơ lệch dữ liệu.
  - Hướng cải tiến ưu tiên: Cải tiến câu query candidate để duyệt trực tiếp từ chỉ mục của bảng `sync_events` (tail scan) hoặc bổ sung partial index trên `inventory_balances` đối với các bản ghi có watermark chưa khớp, thay vì thực hiện lateral probe trên toàn bộ variant.

---

## 10. Bảng số liệu Benchmark Thực tế (A/B Testing: Scan vs Event)

Dữ liệu đo đạc thực tế từ suite kiểm thử tích hợp Phase 04 trên PostgreSQL 17 (container `datt-db-1`, 5,000 variants, 20 listings tham gia):

| Kịch bản Kiểm thử | Chế độ | Phát hiện (p50 / p95 ms) | Bắt đầu (p50 / p95 ms) | Hoàn tất (p50 / p95 ms) | Thời gian Step ms | Số query DB | Buffer Hits | Ghi kênh từ xa |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| **1. Idle (Hệ thống rảnh)** | Scan | 0.00 / 0.00 | 0.00 / 0.00 | 0.00 / 0.00 | 2.30 | 30 | 37 | 0 |
| | Event | 0.00 / 0.00 | 0.00 / 0.00 | 0.00 / 0.00 | 1.38 | 30 | 37 | 0 |
| **2. Single SKU Change** | Scan | 30.27 / 57.06 | 56.57 / 99.47 | 325.83 / 423.66 | 313.74 | 2,230 | 48,549 | 10 |
| | Event | 30.20 / 63.45 | 58.58 / 98.51 | 345.04 / 453.13 | 336.34 | 2,230 | 109,117 | 10 |
| **3. Many SKUs Change** | Scan | 25.79 / 54.63 | 59.65 / 100.58 | 3033.57 / 3472.02 | 2977.09 | 11,190 | 210,356 | 50 |
| | Event | 21.74 / 23.55 | 42.33 / 62.74 | 2738.85 / 2900.13 | 2682.42 | 11,190 | 209,798 | 50 |
| **4. Burst Same SKU (100 tx)**| Scan | 41.13 / 72.33 | 67.83 / 127.13 | 385.77 / 477.70 | 379.48 | 1,115 | 52,648 | 5 |
| | Event | 25.13 / 54.17 | 46.60 / 99.71 | 235.62 / 431.56 | 229.63 | 1,115 | 49,731 | 5 |
| **5. POS Dedicated Checkout** | Scan | 25.64 / 33.36 | 47.27 / 53.61 | 193.77 / 283.50 | 188.57 | 890 | 26,349 | 0 |
| | Event | 29.80 / 44.40 | 53.99 / 95.62 | 235.65 / 350.24 | 230.24 | 890 | 26,482 | 0 |
| **6. Marketplace Inbound Order**| Scan | 36.55 / 44.90 | 64.40 / 78.80 | 342.60 / 410.44 | 335.80 | 1,080 | 33,430 | 5 |
| | Event | 27.65 / 49.54 | 52.05 / 78.45 | 288.74 / 418.75 | 284.17 | 1,080 | 32,482 | 5 |
| **7. Adapter Timeout (Retry)** | Scan | 41.02 / 46.72 | 70.41 / 94.87 | 1458.17 / 1471.71 | 639.89 | 1,113 | 59,899 | 6 |
| | Event | 23.62 / 37.71 | 44.45 / 80.11 | 1285.61 / 1407.42 | 508.53 | 1,104 | 66,412 | 6 |
| **8. Worker Restart** | Scan | 33.76 / 43.51 | 68.78 / 81.41 | 331.10 / 443.71 | 292.21 | 985 | 29,653 | 5 |
| | Event | 42.92 / 49.58 | 79.40 / 99.75 | 403.87 / 466.62 | 350.20 | 985 | 27,381 | 5 |
| **9. Stale Core Plan Replan** | Scan | 57.77 / 76.88 | 92.02 / 126.43 | 410.96 / 495.53 | 401.90 | 1,175 | 76,519 | 5 |
| | Event | 78.83 / 104.16 | 143.05 / 155.87 | 562.04 / 632.92 | 548.33 | 1,175 | 34,171 | 5 |
| **10. Recovery Missing Event** | Scan | 44.29 / 58.64 | 92.64 / 112.56 | 336.06 / 404.41 | 326.37 | 890 | 21,995 | 0 |
| | Event | 128.14 / 149.28 | 128.14 / 149.28 | 453.31 / 509.13 | 364.71 | 760 | 18,417 | 0 (Rec: 65.8ms) |

---

## 11. Hướng dẫn Triển khai & Vận hành

### 11.1 Cấu hình Khuyến nghị cho Production
```bash
# Chọn chế độ kích hoạt phân bổ kho qua Outbox
ALLOCATION_TRIGGER_MODE=event

# Chu kỳ quét khôi phục độc lập bảo vệ hệ thống
ALLOCATION_RECOVERY_INTERVAL=30s

# Đồng bộ dữ liệu Outbox sang các kênh (EDA mode)
INVENTORY_SYNC_MODE=eda
```

### 11.2 Quy trình Rollback Khẩn cấp (Nếu xảy ra sự cố)
Nếu phát hiện bất thường trên môi trường production, quản trị viên chỉ cần cập nhật biến môi trường:
```bash
ALLOCATION_TRIGGER_MODE=scan
```
Sau đó restart API service. Hệ thống sẽ ngay lập tức quay lại cơ chế quét state truyền thống, tự động tiếp tục các plan đang dở dang mà không gây gián đoạn hay sai lệch tồn kho.
