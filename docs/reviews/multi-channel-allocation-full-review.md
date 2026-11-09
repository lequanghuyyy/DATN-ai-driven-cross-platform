# OctoFlow — kiểm toán phân bổ tồn kho đa kênh

Ngày review: 08/11/2026. Nhánh: `feat/multi-channel-product-publishing`. Phạm vi: mã nguồn hiện tại của Go API, PostgreSQL migrations/queries, Shopify, eBay, WooCommerce, order ingestion và Seller UI. Review-only; không gọi API ghi của cửa hàng và không sửa logic. `OCTOFLOW_MULTI_CHANNEL_ALLOCATION_CONTEXT.md` không có trong repository hoặc thư mục cha đã tìm; đối chiếu thêm `README.md`, `docs/specs/baseline-polling-allocation.md`, `docs/specs/inbound-order-events.md`, các đặc tả inventory và audit liên quan. Giả định tải: một hoặc nhiều API/worker instance, nhiều đơn trên cùng SKU, connector bất đồng bộ.

> **Cập nhật sau review, 08/11/2026:** Người dùng đã yêu cầu sửa mã dựa trên báo cáo. Phần A–H dưới đây lưu lại bằng chứng ở thời điểm kiểm toán ban đầu. Xem mục **I. Kết quả sửa và kiểm chứng** cuối tài liệu để biết trạng thái hiện tại. **F02 được rút lại:** truy vấn thực tế đã có `e.version <= liveCoreVersion`; nhận định cận `<` ở bản kiểm toán ban đầu là sai.

## A. Executive Summary

**Chưa đạt điều kiện sử dụng thực tế cho phân bổ đa kênh.** Core giữ `on_hand`, `reserved`, `safety_buffer` theo variant; quota policy tất định; revision riêng Core version; cấu trúc Orchestrator có thứ tự giảm → xác minh → tăng và read-back. Tuy nhiên, bước đầu tiên của một plan có thay đổi quantity hiện không đọc được giá trị `NULL` của `observed_quantity` (F01). Plan đứng ở `applying`, và worker liên tục chọn lại plan cũ nhất. Đường tự cập nhật quota sau đơn còn bỏ qua sự kiện `sold` tại Core version mới nhất (F02). Retry workflow sau thành công một phần bị kẹt ở snapshot revision cũ (F03).

**Độ sẵn sàng:** thuật toán và mô hình dữ liệu phù hợp thử nghiệm nội bộ; workflow ba kênh **không sẵn sàng vận hành**. Connector thực tế bị giới hạn ở Shopify dev store, eBay Sandbox, WooCommerce development store; cờ ghi mặc định tắt (`.env.example:24,44-46,73`, `apps/api/cmd/server/main.go:374-384`). Không có kiểm chứng nền tảng thật trong review này. Các kết luận “logic đã đọc” dưới đây không thay cho tích hợp PostgreSQL hoặc kiểm chứng remote.

## B. Coverage Matrix — bảy phase

| Phase | Yêu cầu | Implementation đã đọc | Trạng thái | Bằng chứng / còn thiếu |
|---|---|---|---|---|
| 1. Allocation State & Revision | Revision riêng, một plan hiện hành/SKU | `db/migrations/00084`, `00086`; `syncing/allocation_plan.go:383-428`, `allocation_orchestrator.go:1119-1139` | **PARTIAL** | Có `current_revision`, `next_revision`, unique revision và unique open plan. F01 cản plan hoàn tất; chưa chạy DB integration. |
| 2. Safe Rebalancing | Thu hồi rồi mới cấp; read-back/recovery | `allocation_orchestrator.go:408-470,486-573,790-933,988-1145`; `00085` | **FAIL** | Thứ tự trong code đúng, nhưng F01 dừng tại bước đầu. Test integration có trong `allocation_orchestrator_integration_test.go:113,189,218,241`, chưa chạy. |
| 3. Unified Inventory Sync | EDA/polling/reconciler không tự quyết quota | `cmd/server/main.go:360-499`; `dispatcher.go:327-366`; `poller.go:69-115`; `reconciler.go:171-194` | **PARTIAL** | Các worker dùng variant/listing lease và chặn plan mở. F02 làm mục tiêu sau đơn sai; không có test tích hợp runtime cùng ba kênh được chạy. |
| 4. Publication + Allocation | Published khác Ready; worker nối Orchestrator | `publicationworkflows/worker.go:97-180,339-410,426-539`; `publications/service.go:84-95` | **PARTIAL** | Workflow tạo/publish zero stock rồi gọi plan; F03 và F05. `publicationworkflows` không có test Go. |
| 5. Allocation UI | Xem Core, quota, reported, trạng thái | `ProductAllocationPanel.tsx:485-508,590-665`; `api/allocations.ts` | **PARTIAL** | UI lấy proposed quota từ API, hiển thị target/reported khác nhau. Chưa kiểm tra UI với DB/live worker; 11 test frontend targeted đã chạy. |
| 6. Simplify Channel UI | Bớt thao tác và tránh luồng cũ xung đột | `ChannelProductPublishingWizard.tsx:289-380,419-457`; `ProductPublicationPanel.tsx` | **PARTIAL** | Wizard vẫn cho tắt workflow để dùng luồng một kênh; đường cũ không được chứng minh đầy đủ cùng ba kênh. F04 ảnh hưởng khôi phục. |
| 7. Multi-channel Publishing | Một hành động, các kênh độc lập, retry | `publicationworkflows/{preview,service,worker}.go`; `00088`; `ChannelProductPublishingWizard.tsx:509-545` | **FAIL** | Có parent/child/event và polling UI, nhưng retry thành công một phần không chạy được (F03); không có test backend cho coordinator. |

## C. Architecture Findings

1. **Nguồn tồn Core:** `inventory_balances` theo `variant_id`, order sale đi qua `reservations.TxEngine` trong transaction và ghi transactional `sync_events` (`orders/service.go:240-280`, `reservations/engine.go:323-327`). Listing chỉ lưu target/pushed/reported. Không thấy đường connector ghi ngược Core. Điều này xác nhận thiết kế nguồn Core duy nhất ở mã đã đọc; chưa chứng minh không có thao tác DB ngoài ứng dụng.
2. **Plan hiện hành:** `variant_allocation_state.current_revision` chỉ tăng khi final verify; `allocation_plans_one_open_per_variant` giới hạn một plan `applying/paused/blocked` (`00085:18-20`). Preview có thể đồng thời nhiều bản `projected`, nhưng activation kiểm tra base revision và Core version (`allocation_orchestrator.go:142-177`). Revision có thể đổi khi Core version giữ nguyên, không tăng giả version.
3. **Quyền quyết định quota:** `QuotaPolicy.Allocate` chia theo largest remainder (`allocation.go:52-115`); `PreviewAllocation` gọi policy và lưu plan. Core sync tính mục tiêu duy trì quota sau sale (`allocation_core_sync.go:18-89`), nhưng sự kiện sale được chọn sai ở F02. Dispatcher giao non-resync chỉ đánh thức/chờ plan (`dispatcher.go:349-366`); Poller và Reconciler chỉ dùng target đang khớp Core version/revision và dừng khi plan mở. Manual resync kiểm tra plan mở (`manual_resync.go:295-334`) và dispatcher kiểm tra lại (`dispatcher.go:432-445,595-606`). Chưa thấy cơ chế quota độc lập cố ý cạnh tranh với Orchestrator; vẫn còn các đường *ghi mục tiêu đã duyệt* qua dispatcher/poller/reconciler/manual resync.
4. **Publication/connector contract:** coordinator gọi worker riêng từng kênh, chỉ đưa listing đã published vào allocation (`publicationworkflows/worker.go:220-260,339-410,544-552`). Ba adapter có `Push`/`ReadStock` và kiểm tra identity, write flag, Core version/revision, mapping. Shopify dùng so sánh trước ghi; WooCommerce và eBay ghi quantity tuyệt đối rồi read-back, với khoảng đua remote được nêu ở F06.
5. **Order/pending:** webhook và poller gọi inbound service; inbound lưu event, dedup theo identity, map exact listing và gọi order transaction (`orders/inbound.go:356-436`, `orders/service.go:165-280`). Hủy đơn hoàn lại Core và outbox (`orders/service.go:801-853`). Orchestrator từ chối tăng khi có inbound chưa xử lý (`allocation_orchestrator.go:669-682`), nhưng điều này không thay thế giám sát độ trễ giữa remote sale và lúc nhận event.
6. **Bảo trì:** trách nhiệm quota nằm trong `QuotaPolicy` và Core sync, thực thi ở Orchestrator. `publicationworkflows` có một coordinator riêng, phù hợp nghiệp vụ, nhưng trạng thái snapshot và retry hiện không nhất quán. Chưa có bằng chứng cần viết lại các module Core, policy, connector; ưu tiên sửa các lỗi cụ thể bên dưới.

## D. Detailed Findings

### Must fix

#### F01 — P0 — Plan có thay đổi quantity đứng vĩnh viễn tại bước đầu (đã xác nhận bằng mã)

- **File/dòng:** `apps/api/db/migrations/00085_safe_allocation_execution.sql:29-31`; `apps/api/internal/modules/syncing/allocation_orchestrator.go:563-565,768-787,295-316`.
- **Hiện tại:** `preparePlan` chèn step mà không có `observed_quantity`, nên cột nullable là `NULL`. `nextAllocationStep` đọc cột đó vào `int64` (`&step.observed`), không phải `pgtype.Int8`. pgx không scan `NULL` vào `*int64`, trả lỗi trước khi `processAllocationStep`. `Run` log lỗi và tick lại; `Step` luôn chọn plan `applying` cũ nhất.
- **Mong muốn:** Pending step có thể được đọc khi chưa có quan sát; chỉ cập nhật quan sát sau read-back.
- **Nguyên nhân gốc:** kiểu scan không khớp schema nullable; `GetAllocationExecution` đã dùng `pgtype.Int8` đúng ở dòng 246-255 nhưng đường worker không dùng.
- **Tái hiện:** Shopify đang 7, plan mới Shopify 3/eBay 4; sau `StartAllocation` và một `Step` tạo step, `Step` tiếp theo lỗi scan `observed_quantity=NULL`. Không gọi connector, không giảm và không tăng; plan sau cũng bị plan này chiếm thứ tự đầu.
- **Rủi ro:** toàn bộ rebalancing có write không tiến, workflow treo, tồn các kênh không được cập nhật; auto Core sync có thể bị nghẽn toàn cục.
- **Sửa:** scan bằng `pgtype.Int8` hoặc `COALESCE` có chủ đích; giữ được trạng thái “chưa quan sát”. Thêm DB integration test thực sự chạy qua first pending step và plan thứ hai.

#### F02 — Đã rút lại — Cận version của sale

- **File/dòng:** `apps/api/internal/modules/syncing/allocation_core_sync.go:247-253,275-281`; `apps/api/internal/modules/reservations/engine.go:323-327`; `apps/api/internal/modules/syncing/allocation_test.go:16-44,86-110`.
- **Đính chính:** truy vấn mã nguồn hiện tại dùng `e.version > oldCoreVersion AND e.version <= liveCoreVersion`. Sale ở version mới nhất đã nằm trong tập xét. Nhận định ban đầu đọc sai toán tử; không có thay đổi production code cho F02. Unit test helper hiện có chưa kiểm chứng đường SQL tích hợp.
- **Bằng chứng còn thiếu:** chưa có integration test tạo đơn rồi assert tập `soldByChannel` từ SQL, target từng kênh và số lệnh remote. Phần này giữ trạng thái **NOT VERIFIED**, không còn là lỗi đã xác nhận.

#### F03 — P1 — Retry workflow sau thành công một phần dùng revision cũ (đã xác nhận bằng mã)

- **File/dòng:** `apps/api/internal/modules/publicationworkflows/service.go:391-403`; `apps/api/internal/modules/publicationworkflows/worker.go:426-447,520-535`; `apps/api/internal/modules/syncing/allocation_orchestrator.go:1119-1129`.
- **Hiện tại:** retry một child reset **mọi** workflow variant, tăng generation, xóa plan nhưng giữ nguyên `core_version` và `allocation_revision` snapshot. Variant đã có plan completed làm `current_revision` tăng. Worker mới so sánh live revision với snapshot cũ và đánh `STALE_ALLOCATION_SNAPSHOT` ngay trước khi tạo plan.
- **Mong muốn:** retry kênh thất bại dựa trên Core/revision mới, giữ kết quả kênh đã xác minh và chỉ lập plan mới nếu cần.
- **Nguyên nhân gốc:** trạng thái retry và baseline phân bổ được reset khác nhau.
- **Tái hiện:** workflow 2 SKU: SKU A phân bổ hoàn tất, SKU B/kênh eBay lỗi; parent `partial_failure`. Gọi retry eBay. Cả A/B được reset nhưng snapshot A vẫn revision trước completed; lần advance sau chặn A. Tình huống một SKU cũng xảy ra khi một kênh fail nhưng plan cho các kênh còn lại đã completed.
- **Rủi ro:** chức năng retry hiển thị cho người bán nhưng không thể khôi phục thành công một phần; cần tạo workflow mới thủ công, có thể gây lặp publication intent.
- **Sửa:** tại retry, đọc lại Core/revision của từng SKU dưới khóa, giữ variant đã verified hoặc tạo snapshot mới có nguồn gốc rõ; test coordinator với partial success rồi retry.

#### F04 — P1 — Không có bảo đảm atomic với đơn remote trong khoảng đọc → ghi của eBay/WooCommerce (rủi ro có căn cứ)

- **File/dòng:** `apps/api/internal/modules/woocommerce/inventory.go:89-109,123-165`; `apps/api/internal/modules/ebay/inventory_adapter.go:98-124,135-177`.
- **Hiện tại:** adapter đọc quantity, kiểm tra inbound/freshness, rồi gửi cập nhật quantity tuyệt đối. eBay/WooCommerce có read-back sau ghi nhưng lệnh remote này không kèm precondition quantity/revision tương đương compare-and-swap. Khóa trong PostgreSQL chỉ bảo vệ các worker OctoFlow, không khóa đơn phát sinh trên nền tảng.
- **Mong muốn:** nếu remote bán hàng ngay sau lần đọc, không ghi tăng trở lại lượng vừa bán; kết quả không rõ phải dừng và đối soát.
- **Nguyên nhân gốc:** khoảng đua giữa remote read và absolute write; read-back chỉ xác minh kết quả *sau* khi đã có thể bù sai.
- **Tái hiện:** WooCommerce trả 2, sau GET khách mua 1 (remote còn 1), OctoFlow PUT mục tiêu 2 trước khi webhook/polling nhận đơn; GET sau ghi trả 2 nên adapter có thể xác nhận “verified” trên snapshot Core cũ. Tình huống tương tự với `BulkUpdatePriceQuantity` của eBay. Đây là rủi ro theo mã, chưa tái hiện trên nền tảng thật.
- **Rủi ro:** oversell do hồi tồn remote, đặc biệt khi event đơn chậm. Shopify có compare-and-swap riêng (`shopify/adapter.go:474-549`), nên mức bảo vệ giữa ba connector không đồng nhất.
- **Sửa:** nếu nền tảng hỗ trợ precondition/CAS thì dùng; nếu không, giới hạn upward write theo chứng cứ đơn gần nhất, đọc lại ngay trước ghi và đối soát lại sau ingestion, ghi rõ residual race trong contract. Chạy fault test có sale xen giữa read/write.

### Should fix

#### F05 — P2 — Không có test backend cho coordinator đa kênh (đã xác nhận)

- **File/dòng:** `apps/api/internal/modules/publicationworkflows/{service,worker,preview}.go` (package không có `*_test.go`); các nhánh `worker.go:339-410`, `service.go:312-416`.
- **Hiện tại:** unit Go của các connector và integration Orchestrator có, nhưng coordinator nối draft → publish → allocation → partial failure → retry chưa có test backend. Test wizard chỉ kiểm tra UI (`ChannelProductPublishingWizard.test.tsx`).
- **Mong muốn:** test thực thi toàn workflow với fake connector + PostgreSQL, assert trạng thái từng child, từng SKU, plan và idempotency sau restart.
- **Nguyên nhân gốc:** các phase được test riêng, không có test hợp thành cho state machine mới.
- **Tái hiện:** F03 không bị bộ test hiện tại phát hiện.
- **Rủi ro:** thay đổi nhỏ trong trạng thái connector hoặc revision có thể làm workflow ba kênh kẹt mà test xanh.
- **Sửa:** thêm một integration fixture qua `RunOnce`, gồm partial failure/retry, Core change giữa publish và allocation, và restart. Đây là test cần thiết cho đường ghi có rủi ro cao.

#### F06 — P2 — UI không mở lại được workflow đang chạy sau đóng/tải lại (đã xác nhận bằng mã)

- **File/dòng:** `apps/seller/src/features/channels/components/ChannelProductPublishingWizard.tsx:87-125,228-245,270-286`; `apps/seller/src/api/publication-workflows.ts:45-50`.
- **Hiện tại:** khi mở wizard, `workflow` đặt về `null`; sessionStorage chỉ lưu product/step/receipt của luồng cũ, không lưu workflow ID. UI chỉ polling khi biến `workflow` đang có. API `listPublicationWorkflows` tồn tại nhưng không được gọi ngoài file API.
- **Mong muốn:** người bán quay lại xem tiến trình, lỗi từng kênh và retry sau khi rời màn hình.
- **Nguyên nhân gốc:** trạng thái workflow chỉ nằm trong React memory của Drawer.
- **Tái hiện:** xác nhận workflow, đóng Drawer hoặc reload trang, mở lại sản phẩm; wizard trở về chọn SKU/kênh và không nối lại workflow vừa tạo.
- **Rủi ro:** không thể tự phục hồi một plan cần xử lý từ giao diện chính, dễ tạo workflow trùng.
- **Sửa:** tải workflow đang hoạt động/gần nhất từ endpoint list khi chọn product, cho mở detail trước khi tạo intent mới.

#### F07 — P2 — Plan `blocked/paused` cần thao tác mới nhưng UI workflow không chỉ đường phục hồi (đã xác nhận bằng mã)

- **File/dòng:** `apps/api/internal/modules/syncing/allocation_orchestrator.go:732-759`; `apps/api/internal/modules/publicationworkflows/worker.go:520-539`; `apps/api/internal/modules/publicationworkflows/service.go:354-367`; `apps/seller/src/features/channels/components/ChannelProductPublishingWizard.tsx:539-545`.
- **Hiện tại:** Orchestrator giữ plan `paused/blocked` để tránh đoán thành công. Workflow `paused` chỉ hiện `applying` vô thời hạn; parent chưa có timeout/operator action. Workflow `blocked` được chuyển thành variant `failed`, parent có thể `partial_failure`, nhưng retry endpoint chỉ nhận child `failed/blocked`, không nhận lỗi chỉ ở allocation variant. UI chỉ có nút retry trên child.
- **Mong muốn:** hiển thị plan pause/block, hướng người dùng làm mới preview và khởi tạo plan mới an toàn cho SKU, không chờ mãi.
- **Nguyên nhân gốc:** state machine coordinator chỉ coi `blocked/failed/superseded` là terminal ở plan, bỏ qua `paused`; retry giới hạn child publication.
- **Tái hiện:** remote quantity thay đổi sau preview; `pauseAllocationPlan` lưu `paused`. `advanceVariantAllocation` nhận execution status `paused`, vào nhánh default và trả `applying`; parent vẫn `allocating`, UI polling không kết thúc.
- **Rủi ro:** kế hoạch cần can thiệp không có đường khôi phục rõ; tồn quota cũ có thể tiếp tục bán.
- **Sửa:** đưa `paused` lên trạng thái cần hành động, cung cấp lệnh lập preview/plan mới có guard và cập nhật UI; không tự tiếp tục plan cũ.

#### F08 — P2 — Replay tạo workflow bị chặn bởi preflight mới trước khi tra idempotency key (đã xác nhận bằng mã)

- **File/dòng:** `apps/api/internal/modules/publicationworkflows/service.go:61-85,100-115`.
- **Hiện tại:** `Create` chạy `Preview` và trả `ErrBlocked`/version error trước khi truy vấn `request_key` đã lưu. Một replay cùng key/payload sau khi workflow đầu đã được commit có thể không trả lại workflow cũ nếu product version đổi hoặc điều kiện Core/channel khiến preview mới bị chặn.
- **Mong muốn:** replay hợp lệ trả cùng workflow ID và trạng thái hiện hành, kể cả khi điều kiện tạo workflow *mới* không còn đúng.
- **Nguyên nhân gốc:** thứ tự kiểm tra idempotency đặt sau preflight trạng thái động.
- **Tái hiện:** POST create đã commit nhưng HTTP response mất; trong khi client retry, sản phẩm được chỉnh hoặc tồn Core đổi. POST lại cùng key/payload trả lỗi preflight thay vì workflow đã tạo.
- **Rủi ro:** client không biết intent ban đầu có được nhận hay không, dễ tạo yêu cầu thứ hai bằng key mới; F06 khiến việc tìm lại workflow khó hơn.
- **Sửa:** kiểm tra key và fingerprint trước preflight động; chỉ thực hiện preview/validation để tạo intent mới. Test replay sau thay đổi Core/product.

## E. Test Evidence và kịch bản S01–S18

**Đã chạy trong phiên này:**

- `go test -count=1 ./internal/modules/syncing ./internal/modules/orders ./internal/modules/shopify ./internal/modules/ebay ./internal/modules/woocommerce` từ `apps/api`: **PASS** năm package. `publicationworkflows`: Go báo `[no test files]` khi chạy lần đầu.
- `npm test -- --run src/features/channels/components/ChannelProductPublishingWizard.test.tsx src/features/inventory/components/ProductAllocationPanel.test.tsx src/api/allocations.test.ts` từ `apps/seller`: **PASS 3 file/11 test**.
- `npm run typecheck` từ `apps/seller`: **PASS**.
- Không chạy test `-tags=integration`: `docker ps` không có container PostgreSQL; test harness `internal/testdb/database_integration.go:34-64` yêu cầu `APP_ENV=test` và DB để tạo schema tạm. Không dùng credentials cửa hàng hoặc sửa DB/production data. Không chạy browser E2E hay Shopify/eBay/WooCommerce live write/read-back.

Ký hiệu: **Mã** = đã truy vết logic; **Test có** = có test liên quan trong repo; **Chạy** = test liên quan đã chạy trong phiên này. `PASS` chỉ dùng khi đủ bằng chứng cho phạm vi nêu; `PARTIAL` không có nghĩa đã kiểm chứng nền tảng thật.

| ID | Kết luận | Mã / test có / chạy | Bằng chứng và giới hạn |
|---|---|---|---|
| S01 Shopify đơn kênh ATS 7 | PARTIAL | Có / có / unit | `allocation.go:52-115`, `allocation_test.go:112-184`; F01 cản áp dụng remote. |
| S02 Thêm eBay, giảm trước | FAIL | Có / integration có / chưa | Thứ tự `advancePlan:427-468` đúng; F01 chặn first step. |
| S03 Thêm WooCommerce | FAIL | Có / integration có / chưa | Test integration ba kênh `allocation_orchestrator_integration_test.go:113-185`; F01. |
| S04 Shopify bán 1 | FAIL | Có / unit helper có / unit | Core order ghi sale; F02 bỏ version sale mới nhất; chưa chạy integration. |
| S05 Hai kênh bán đồng thời | PARTIAL | Có / integration có / chưa | Core khóa balance và idempotency; remote oversell vẫn có cửa sổ bất đồng bộ. |
| S06 Giảm Shopify lỗi | PARTIAL | Có / integration có / chưa | Nhánh giảm chặn tăng trong mã; test `...integration_test.go:189-217` chưa chạy, F01 cản. |
| S07 Timeout sau ghi | PARTIAL | Có / integration có / chưa | Orchestrator đọc lại `790-933`; test reconciler `reconciler_integration_test.go:176-216` chưa chạy. |
| S08 Restart giữa plan | FAIL | Có / integration có / chưa | Durable steps có; first pending step lỗi F01. |
| S09 Core version giữ, revision đổi | PARTIAL | Có / integration có / chưa | Migration 84/86 và `StartAllocation` tách version; F01 cản hoàn tất. |
| S10 Manual resync lúc rebalance | PARTIAL | Có / integration có / chưa | Guard `manual_resync.go:295-334`, dispatcher chặn plan mở. |
| S11 Ngừng bán thu hồi quota | PARTIAL | Có / không thấy test đặc hiệu / chưa | Withdrawal `publication_allocation.go:80-171` yêu cầu remote 0 + final evidence; F01 cản plan mới. |
| S12 Thiếu quyền write | PARTIAL | Có / connector tests có / unit | Preflight và adapter fail closed; chưa xác minh remote scopes thật. |
| S13 ATS ít hơn số kênh | PARTIAL | Có / unit policy chung có / unit | Mã largest remainder cho ATS 2/3 kênh ra quota 1/1/0 theo tie-break channel code, không âm; chưa có targeted test đúng bộ dữ liệu này hoặc kiểm chứng publish. |
| S14 Đơn chưa nhập Core | PARTIAL | Có / integration có / chưa | Pending gate `allocation_orchestrator.go:669-682`; remote race F04 còn lại. |
| S15 Đăng ba kênh | FAIL | Có / không có backend test / chưa | Coordinator nối các child nhưng F01/F03; không có end-to-end evidence. |
| S16 Plan mới lúc plan cũ chạy | PARTIAL | Có / integration có / chưa | Variant lease + supersede `allocation_orchestrator.go:169-193`; test `...integration_test.go:241`. |
| S17 Đơn trong lúc giảm quota | NOT VERIFIED | Có / không thấy test đặc hiệu / chưa | Core version guard có; remote sale giữa read/write chưa thử. |
| S18 Listing sửa thủ công | PARTIAL | Có / reconciler integration có / chưa | Read-back/drift và pending gate có; F04 khi sửa/bán trong cửa sổ ghi. |

Không gán PASS cho toàn workflow từ unit test thuật toán. Test trên simulator cũng chưa chứng minh Shopify/eBay/WooCommerce thật.

## F. Gap Analysis

- **Backend ↔ UI:** API có list/get workflow và plan evidence; wizard chỉ giữ workflow mới tạo trong memory (F06). Paused plan không được đưa thành hành động phục hồi trong coordinator/UI (F07).
- **Tests:** integration Orchestrator nằm sau build tag; coordinator không có test backend. Không có test xuyên suốt ba connector và Core trên cùng một SKU, hay fault injection sale remote giữa read/write.
- **Database/migration:** migration 84 gán listing `listed` cũ thành `participating` nhưng `current_revision=0`, target revision mặc định 0; auto Core sync có thể phải xử lý baseline remote chưa xác minh. Đây là chuyển đổi bảo thủ, chưa được chạy migration trên bản sao dữ liệu cũ trong phiên này. Unique open plan và FK có; evidence step lưu timestamps/last_error nhưng F01 khiến không tiến tới evidence.
- **Connector:** Shopify có kiểm tra tracking, inventory policy và location trước publish; eBay kiểm Inventory Item + Offer cùng seller SKU và chặn nhiều published offer (`ebay/inventory_adapter.go:89-97`); WooCommerce kiểm `manage_stock`, `stock_quantity`, `backorders=no` (`woocommerce/inventory.go:238-275`). Không thể xác nhận quyền, market behavior và atomicity ngoài code mà không có môi trường sandbox/dev được phép.
- **Độ phù hợp AI:** policy tách connector nên có thể thêm thuật toán đề xuất quota về sau. Schema hiện chỉ cho `equal/weighted` (`00084:33-34`), chưa có loại AI proposal, provenance/model version/experiment assignment. Có sync latency/attempt evidence và experiment oversell (`syncing/model.go:187-189`, `internal/experiment/runner.go`), nhưng chưa có bộ đo vận hành đầy đủ stockout, fulfillment rate, số lần tái phân bổ và chi phí API gắn với từng quyết định. AI readiness **partial**, chưa nên đưa AI vào đường thực thi cho tới khi correctness/recovery được chứng minh.

## G. Remediation Plan

1. **P0 — mở lại đường thực thi:** sửa scan nullable F01; chạy integration PostgreSQL cho S02/S03/S06/S08/S09/S16, gồm plan thứ hai sau plan đầu.
2. **P1 — đúng quota sau đơn:** sửa cận phiên bản F02; test sale Shopify, eBay, WooCommerce, hai đơn đồng thời, hủy đơn/nhập hàng và assert *từng* quota + số lệnh API. Không đổi Core version để ép sync.
3. **P1 — recovery workflow:** sửa F03; thêm test coordinator cho partial success/retry/restart và sự kiện Core thay đổi trong lúc publish. Giữ các plan đã xác minh; chỉ replan từ baseline hiện hành.
4. **P1 — contract remote:** đánh giá khả năng conditional write cho Woo/eBay; dựng simulator fault cho sale xen giữa read/write, xác định hành vi dừng/đối soát khi nền tảng không hỗ trợ CAS (F04).
5. **P2 — vận hành:** hiển thị lại workflow qua list/get, xử lý paused/blocked rõ ràng (F06/F07); test UI mở lại và retry. Chạy migration trên bản sao DB cũ và kiểm tra backfill/baseline.
6. **P2 — idempotency:** sửa F08 và test lost-response replay sau khi Core/product đổi.
7. **Sau correctness:** chuẩn hóa dữ liệu thực nghiệm/metrics cho AI proposal, model provenance và đánh giá hiệu quả. Không viết lại Inventory Core, QuotaPolicy hoặc connector đang có chỉ để xử lý các lỗi trên.

## H. Final Verdict

- **Giữ:** Core balance theo variant, transaction/outbox của order, policy equal/weighted tất định, revision schema, guard mapping/write flag, read-back và thiết kế decrease-before-increase.
- **Phải sửa trước khi dùng thực tế:** F01, F02, F03; kiểm chứng và giới hạn F04 bằng test remote race. Sau đó chạy DB integration và thử ba kênh trong môi trường được phép.
- **Nên làm sau:** F05–F08, migration rehearsal và metrics đánh giá AI.
- **AI-driven Allocation:** chỉ sẵn sàng về *ranh giới kiến trúc* giữa policy và executor; chưa sẵn sàng cho thử nghiệm vận hành hoặc triển khai thực tế. AI nên đề xuất quota vào plan có revision, còn Orchestrator duy trì điều kiện an toàn; không cho AI ghi Core/connector trực tiếp.

**Danh sách ưu tiên tồn tại:** F01 (P0) → F02, F03, F04 (P1) → F05, F06, F07, F08 (P2). Không có bằng chứng phù hợp để kết luận hệ thống ba kênh đã PASS.

## I. Kết quả sửa và kiểm chứng sau kiểm toán

Phần A–H là ảnh chụp trước khi sửa. Bảng này là trạng thái hiện tại; không coi các nhận định cũ về F02 hoặc kết quả test cũ là kết luận mới.

| Mục | Trạng thái hiện tại | Bằng chứng |
|---|---|---|
| F01 — pending step `NULL` | **Đã sửa, integration PASS** | Worker không chọn cột observation chưa dùng; `TestAllocationOrchestratorPersistsReduceBeforeIncreaseAndResumesAfterRestart` khẳng định pending step có `NULL`, chạy qua giảm Shopify → tăng eBay/Woo → final verify. |
| F02 — cận sale | **Rút lại** | `allocation_core_sync.go` đã dùng `e.version<=$3` trước khi sửa. Cần test order-to-plan; chưa gán PASS cho S04/S05. |
| F03 — retry revision | **Đã sửa, integration PASS cho rebase** | Retry cập nhật `on_hand/reserved/safety_buffer/ATS/core_version/current_revision` trong cùng transaction trước khi tăng generation. `TestRetryRebasesPreviouslyVerifiedAllocation` PASS. Chưa có test toàn bộ ba connector sau retry. |
| F04 — remote read/write race | **Còn tồn tại, P1** | eBay/WooCommerce không có remote compare-and-swap; các guard order/read-back chỉ giảm xác suất và phát hiện một số drift, chưa loại trừ sale ở giữa. Chưa test nền tảng thật. |
| F05 — thiếu test coordinator | **PARTIAL** | Đã thêm ba integration test cho replay, retry rebase và paused plan; chưa có full draft → publish → allocation → partial failure → retry ba kênh. |
| F06 — mở lại workflow | **Đã sửa, UI test PASS** | Wizard dùng list/get để tải workflow gần nhất cho product/channel; test reopen và liên kết phục hồi PASS. |
| F07 — paused plan | **Đã sửa, integration + UI test PASS** | Worker đưa `paused`/`blocked` về variant/parent `blocked`, hiển thị link phân bổ tồn. Plan vẫn cần người vận hành đối soát và tạo plan mới; không tự đoán đã thành công. |
| F08 — idempotent replay | **Đã sửa, integration PASS** | Tra key/fingerprint trước dynamic preview; replay sau khi product version đổi trả ID cũ. Chưa test hai create đồng thời cùng key. |

### Lỗi bổ sung phát hiện khi chạy PostgreSQL cô lập

1. **P0 — migration 00086 lỗi trên schema mới:** PostgreSQL đặt tên constraint CHECK trong `00084` là `allocation_plans_check`, còn `00086` cố xóa `allocation_plans_allocation_revision_check`. Fresh migration dừng ở 86 (`SQLSTATE 42704`). Đã sửa đúng tên; testdb đã migrate qua 88 và các integration test ở trên chạy được.
2. **P0 — final verify không commit được:** `next_revision=GREATEST(next_revision,$2+1)` suy luận `$2` thành hai kiểu khác nhau (`SQLSTATE 42P08`) ở `allocation_orchestrator.go`. Đã ép `$2::bigint`; test hoàn tất plan ba kênh PASS.
3. **P1 — preview mới bị supersede trước khi kích hoạt:** `StartAllocation` trước đây đánh dấu mọi plan `projected` khác là `superseded`, kể cả revision mới hơn. Đã giới hạn supersede ở revision nhỏ hơn và chặn kích hoạt plan cũ khi plan mới hơn đang mở. `TestStartingANewerAllocationSupersedesTheOlderPlanForThatVariant` PASS.
4. **P1 — Reconciler query lỗi alias:** CTE `selected s` và `variant_allocation_state s` dùng cùng alias, khiến `listCandidates` trả `SQLSTATE 42712`. Đã đổi alias CTE. Test reconciler cũ đã vượt qua lỗi SQL này nhưng vẫn fail ở assertion vì fixture không có target/current allocation hợp lệ; chưa có bằng chứng end-to-end reconciliation PASS.

### Test chạy sau sửa

- **PASS:** `go test -count=1 ./internal/modules/syncing ./internal/modules/publicationworkflows` (unit/build); `go test -tags integration -count=1 -run 'TestAllocationOrchestrator|TestStartingANewerAllocation' ./internal/modules/syncing` (PostgreSQL cô lập); `go test -tags integration -count=1 ./internal/modules/publicationworkflows` (ba test); `npx vitest run src/features/channels/components/ChannelProductPublishingWizard.test.tsx` (3 test); `npm run typecheck`.
- **FAIL, chưa xử lý hết:** `go test -tags integration -count=1 ./internal/modules/syncing` toàn package có nhiều test lịch sử fail. Ví dụ fixture cũ đọc `target_quantity=NULL` vào `int64`, manual resync/dispatcher mong target tồn tại nhưng chưa có allocation hiện hành, và Reconciler test không có deferred audit sau khi alias được sửa. Các test này cần đối chiếu lại fixture với model allocation revision; không dùng suite fail này để kết luận runtime PASS.
- **Giới hạn:** PostgreSQL chạy trong container tạm với schema test ngẫu nhiên; không dùng credential hoặc ghi vào cửa hàng thật. Chưa thử remote sale xen giữa read/write, ba connector thật cùng lúc, hoặc migration trên bản sao production data.
- **Shortcut debt:** tìm các comment `shortcut:` và `ponytail:` trong repository, không có mục nào.

**Ưu tiên còn lại:** (1) F04 và test sale xen giữa read/write, tìm conditional API hoặc giới hạn có chứng cứ; (2) cập nhật integration fixtures của đồng bộ/reconciliation và chạy full suite xanh; (3) test coordinator ba kênh hoàn chỉnh, order-to-plan S04/S05/S14/S17, migration rehearsal; (4) sau đó mới đánh giá triển khai thực tế và AI proposal.
