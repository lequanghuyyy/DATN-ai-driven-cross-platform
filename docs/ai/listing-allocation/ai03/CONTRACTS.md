# Hợp đồng v2.0.0

Bản sửa R1–R5 của AI03-01. Tăng major từ 1.0.0 ở R1–R4 vì thêm trường bắt buộc và thay ngữ nghĩa budget/candidate/status; chưa có consumer runtime của v1 cần migration. R5 thực thi đầy đủ quy tắc nhóm ghi danh mục đã chọn, không thêm field hoặc đổi wire schema v2. Biên bản các lần bàn giao được giữ trong progress.

## Phạm vi và cách đọc

Các bảng/endpoint AI-03 dưới đây là quyết định thiết kế, chưa tồn tại ở HEAD. Go sở hữu scope, kiểm tra xung đột, thứ tự khóa, nghiệp vụ và audit; Python chỉ xếp hạng tập ID Go đã cung cấp. Không dùng fixture làm bằng chứng vận hành thật.

MVP chỉ một Core shop và một nguồn tồn vật lý, VND, một đơn vị listing = một đơn vị variant. Catalog Core hiện dùng chung toàn cục, `products`/`product_variants` không có `shop_id`; principal hiện không có membership shop. Vì vậy không thể tin `shop_id` client gửi. Chặn mọi phiên nếu không chứng minh được đúng một shop qua guard dùng chung; giữ nguyên `TIKI_SINGLE_SHOP_REQUIRED` cho Tiki. Muốn nhiều shop phải có thiết kế quyền riêng, ngoài phạm vi này.

## Danh tính và phiên bản

| Danh tính | Khóa ổn định | Không được thay thế bằng |
|---|---|---|
| Product family | Core `product_id`; trước commit là `proposed_family_id` UUID | Tên, ảnh, SKU hoặc ID sản phẩm cha ở sàn khác |
| Variant vật lý | Core `variant_id`; trước commit là `proposed_variant_id` UUID | Family, size FREE giả lập, giá, tồn |
| Listing ngoài | `(shop_id, channel_id, seller_id, entity_kind, external_product_id, external_variant_id)` | SKU, thứ tự trang, số nguyên JS |
| Snapshot trong staging | `snapshot_id` UUID + `revision.fingerprint` | ID listing đã ghi vào `channel_listings` |
| Connection | `channel_id` UUID gắn đúng shop, platform, seller, environment | `platform='lazada'` hay seller mới nhất |
| Epoch credential | `connection_generation` số nguyên dương trong DB, JSON dạng chuỗi | Danh tính order; token plaintext |
| Order xuyên suốt | `(shop_id, channel_id, seller_id, external_order_id)` | Session, generation, tên kênh |
| Observation | Order identity + fingerprint; delivery dùng `(channel_id, external_event_id)` nếu có | `sync_events.id`, thời điểm nhận làm revision nguồn |

`channel_id` không được tái sử dụng cho seller khác. Refresh cùng seller đổi generation, giữ order identity. Kết nối lại seller khác tạo channel khác. Lazada có thể có hai channel cùng platform: phải chọn từng tài khoản, không gọi `StatusForChannel("")` để quyết định scope.

Tiki `entity_kind=draft_request` giữ ID request riêng; product ID trong request không xác nhận đã có listing. Không gộp với `entity_kind=listing` trước khi đọc lại thành công. Woo simple dùng identity `wc:<product>:0`, variation dùng `wc:<parent>:<variation>` tương thích reader hiện tại. Shopify giữ nguyên GID. Lazada giữ item ID và SKU ID. Tiki giữ product ID, mã Tiki và original seller SKU riêng.

Schema: `schema_version='2.0.0'`, `kind` xác định một trong sáu root. ID ngoài và số version/revision trao đổi đều là string (tránh mất chính xác trên UI). Số lượng là integer trong miền an toàn JSON; tiền là decimal string không âm, unknown là null, quan sát số 0 là `'0'`. Mọi timestamp có timezone RFC3339, lưu UTC, hiển thị Asia/Ho_Chi_Minh. Khoảng thời gian là `[from,to)`.

Major thay đổi khi đổi khóa/ngữ nghĩa hoặc trường bắt buộc. Schema đóng (`additionalProperties=false`): mọi field mới cần version và reader tương thích được thương lượng, không âm thầm thêm. Fingerprint SHA-256 trên JSON chuẩn hóa ổn định do Go tính: thứ tự field cố định, sort tập không có thứ tự, giữ nguyên mã gọi API; không đưa token/PII vào matcher. Không dùng fingerprint thay external revision; hai trường có mục đích khác nhau. Hash/digest trong fixture là placeholder tự tạo; validator kiểm tra định dạng và tham chiếu, chưa chứng minh canonical hash của runtime.

## Sáu loại dữ liệu

| Loại | Nội dung và quy tắc bắt buộc |
|---|---|
| `ExternalVariantSnapshot` | `scope`, `session_id`, `snapshot_id`, `entity_kind`, ID cha/variant/request, external SKU nullable, title, raw/normalized attributes có nguồn và trạng thái, ảnh parent/variant, commercial price/currency, stock quan sát + warehouse ownership, status, `revision`, observed time. Snapshot thiếu size/SKU vẫn lưu được; không đồng nghĩa đủ điều kiện commit/active. |
| `Candidate` | Scope của listing nguồn, snapshot ID + fingerprint, `expected_session_revision`, set/ID đã đóng băng theo đúng nguồn, target Core variant hoặc snapshot cùng phiên (kèm target fingerprint), rank, scores, probability nullable, model/evidence/reasons. Set cũng gắn source/scope/session/revision. Go kiểm tra tất cả target trong set thuộc allowlist và còn current; cosine không là probability. |
| `Decision` | Scope, actor UUID lấy từ session auth, idempotency key, expected session revision, snapshot fingerprints, candidate set/target hoặc đề xuất family/variant, action `link/create/skip`, approval `catalog_only`, reason codes. Không có action activate. Tạo mới yêu cầu kiểm tra trùng và xác nhận seller. |
| `OrderObservation` | Scope, identity/delivery/revision, status header và status gốc từng line riêng, timestamps, open/closed/unknown, complete/partial, ID/SKU gốc, mapped variant nullable, commercial amounts nullable, quantities fulfilled/cancelled, Core evidence, core_order_id nullable. `takeover_eligible` là kết luận kiểm tra evidence; không suy status line từ header hoặc quantity. Luôn giữ cả unresolved line. |
| `Coverage` | Scope, resource catalog/orders, window yêu cầu/đã đọc, page cursor, watermark, complete/partial/blocked, gaps có lý do, constraints/capabilities đã quan sát, checked time. `complete` chỉ có nghĩa trong window/filters/quyền đã nêu. Không có dữ liệu ngoài window khác số bán bằng 0. |
| `OpeningPreview` | Shop/session/actor + expected revision, digest/expiry, `budget_snapshot_id/budget_revision`, `budget_scopes` toàn SKU và `scopes` được ghi, coverage/watermark, versions, targets có quota evidence, `preserved_quotas` ngoài scope, count/obligation/POS/unallocated/control/zero consent/blocker. `confirmable` là kết luận server; không do client tự đặt. |

### Tham chiếu lồng và nguồn candidate (R2/R3)

Mỗi snapshot và coverage có `session_revision`. Dùng bất cứ tham chiếu nào phải load bản ghi, kiểm schema, session ID/revision, toàn bộ scope (shop/channel/seller/platform/environment), generation hiện hành và fingerprint trước khi dùng nội dung. Áp dụng cho source/target snapshot, từng member, candidate/set/source của set, coverage và quota evidence, kể cả nguồn của quota chỉ được bảo toàn. Không chỉ kiểm payload ngoài cùng hoặc so ID với allowlist. Đối chiếu toàn scope coverage với `budget_scopes`; có cùng channel nhưng khác seller/generation vẫn stale. Coverage ngoài ngân sách cũng không được thay vào cho đủ số lượng resource.

Set lưu `(session_id, session_revision, source snapshot ID, source fingerprint, source scope)` và tập `(candidate_id, frozen target)`. Candidate phải khớp đúng tuple đó. Decision dùng candidate phải chứa đúng source snapshot/fingerprint trong members, có scope nguồn và session revision tương ứng; cùng candidate ID/target không đủ. Không thể thay decision Woo M bằng Lazada B L rồi giữ candidate cũ. Target external giữ fingerprint riêng, được kiểm current scope và mọi hard conflict với toàn group. Target Core dùng allowlist do Go cấp cho phiên; runtime còn phải kiểm thuộc tính Core.

Manual link hợp lệ có cả `candidate_id` và `candidate_set_id` bằng null, target vẫn phải qua allowlist/scope/revision/attribute checks. Không bỏ checks chỉ vì không qua matcher. Fixture có cả manual link Core và manual link snapshot M hợp lệ; target L bị chặn.

### Nhóm hiệu lực khi ghi danh mục (R5 · AT06)

Với Decision `link/create`, mọi điều kiện ghi phải áp dụng cho nhóm hiệu lực gồm **members và external target**, không chỉ kiểm hard conflicts của target. Trước hết từ chối member gốc lặp snapshot ID hoặc channel; không tự dedup members để che bản ghi trùng. Sau khi resolve và kiểm scope/revision/fingerprint, nếu external target chưa thuộc members thì thêm vào nhóm; nếu đã có đúng snapshot ID trong nhóm nhiều member hợp lệ thì chỉ tính target một lần. Cùng channel nhưng khác snapshot ID (ví dụ Shopify 200 và 220) vẫn phải chặn, không tự coi chúng là cùng một member dù ID ngoài giống nhau.

Toàn nhóm hiệu lực phải là `entity_kind=listing`, có external SKU không rỗng/không chỉ gồm khoảng trắng và tối đa một listing cho mỗi channel; mọi cặp còn phải qua hard attribute conflicts. Target Tiki draft 205 hoặc target listing thiếu SKU đều bị `MAPPING_SCHEMA_LIMIT`, kể cả khi đến từ candidate/set hợp lệ. Kiểm tra không tự sửa mã SKU gốc. Candidate chỉ là kết quả xếp hạng, không cấp quyền bỏ điều kiện ghi. Manual và candidate-backed Decision dùng cùng một phép kiểm nhóm.

External self-link khi chỉ có một snapshot Woo và target chính nó không tạo liên kết có ý nghĩa, trả `DECISION_INVALID`. Nhóm Woo + Shopify có target đã nằm trong nhóm vẫn hợp lệ; link một member Woo tới Core variant hợp lệ vẫn được phép. `skip` không ghi mapping nên được bỏ qua draft, nhưng không được chứa write target hoặc member gốc trùng. Các guard source binding/session/generation ở R2/R3 vẫn áp dụng trước khi lưu quyết định được chấp nhận.

### Trạng thái item và khả năng tiếp quản (R4)

Mỗi OrderLine bắt buộc có `external_status` raw string hoặc null và `status_state=known/missing/unknown`. Missing phải là null, không được bỏ field. Unknown giữ nguyên chuỗi chưa hiểu; không đổi thành pending, fulfilled hoặc cancelled. Header `external_status` giữ riêng, không đổ vào line để lấp chỗ trống. Với Lazada, danh sách trạng thái known bám `orders.go:classifyItems`; dữ liệu raw không bị sửa, phân loại chỉ dùng lower/trim.

Đơn hai line quantity đều 1 nhưng status `pending` và `ready_to_ship` vẫn lưu cả hai status; `takeover_eligible=false`, không hợp nhất trạng thái theo header. Giữ chính sách an toàn hiện tại `MIXED_ITEM_STATUSES`; hỗ trợ tiếp quản mixed trong tương lai cần thiết kế evidence riêng. Missing/unknown vẫn lưu history hoặc staging, nhưng không được gắn `obligation_evidence=verified` hay `takeover_eligible=true`. Một status known cũng chưa đủ: tiếp quản cần toàn bộ line map/đủ dòng/obligation verified/chưa xuất hoặc hủy, trạng thái open phù hợp. Với Lazada, unpaid/shipped/shipping/delivered/canceled không tự chứng minh hàng chờ xuất còn trong kho; header open không ghi đè điều này. Flag eligible chỉ nói đủ dữ liệu ở lớp hợp đồng, không xác nhận cutover/warehouse/quyền runtime đã đạt.

`attributes` là mảng có `name`, `raw`, `normalized`, `source`, `state=known/missing/ambiguous`; fixture chỉ thể hiện cấu trúc. Normalizer và rule engine thuộc AI03-03. Brand/model/color/size-system/pack/GTIN tin cậy xung đột là hard block. So mọi cặp trong nhóm; không suy luận bắc cầu A–B–C. Giá/tồn không phải bằng chứng danh tính. Không tạo feature từ source ID, synthetic SKU chứa đáp án hoặc path ảnh; giữ truth ID bên ngoài input mô hình (AI03-02).

## Persistence được chọn

Tên bảng đề xuất cho AI03-08/09/19; chưa tạo migration:

- `onboarding_sessions`, `onboarding_scopes`, `onboarding_jobs`: actor, shop, request fingerprint, trạng thái, revision, lease/checkpoint per connection; unique active work theo scope và loại việc, không khóa hoạt động kênh cũ.
- `onboarding_variant_snapshots`, `onboarding_candidates`, `onboarding_decisions`: immutable revisions, version hợp đồng/mô hình, reason, người duyệt, receipt commit. Candidate set đóng băng source/scope/session revision, danh sách target ID/fingerprint và candidate ID; lưu cùng transaction kết quả xếp hạng. `snapshot_id` không là `channel_listings.id`.
- `external_order_registry`: UUID identity, unique `(shop_id,channel_id,seller_id,external_order_id)`, optional unique `core_order_id`, shop/channel FK; cả history/live phải claim trước. Đối chiếu seller với connection. Backfill registry từ `orders(shop_id,channel_id,external_id)` có xác minh, không suy seller bằng phỏng đoán.
- `external_order_observations`, `external_order_history_lines`: append-only source evidence, unique `(registry_id,fingerprint)`, unique line trong observation. Một order nhiều dòng cùng variant vẫn giữ nguyên line ID và giá; Core có thể tổng hợp line khi vận hành, không sửa history.
- `external_order_deliveries`: dedup delivery, payload hash conflict, liên kết receipt đã bền trước ACK. Delivery trùng khác payload là conflict. Observation có thể đến từ nhiều delivery.
- `onboarding_coverage`, `onboarding_obligations`, `onboarding_cutover_receipts`: coverage/gaps, obligation từng order line với bằng chứng movement/reservation, receipt từng bước trước/sau remote write. Unique obligation `(registry_id,external_line_id,effect_kind)` để không adopt hai lần.

Lịch sử nằm riêng, không tạo `order_items` giả hoặc reservation giả; không nới `reservation_id NOT NULL` để nhét đơn cũ. Không gọi `InboundService.Receive`/`sellWithIdentity` cho history: chúng Hold/Sell và phát outbox tồn. Registry trỏ Core order đang có; đọc Orders hợp nhất bằng registry (AI03-20), tránh union đếm đôi. Commercial snapshot giữ số nguồn, không tính lại theo giá catalog. `order_external_snapshots/lines` hiện phụ thuộc FK order Core, không dùng như kho độc lập cho lịch sử chưa có Core order.

Đơn đã đóng nhập lịch sử: không balance/version, reservation, movement, outbox tồn hay membership change. Refund chỉ là quan sát tài chính; nhận hàng hoàn vật lý có lệnh và receipt nghiệp vụ riêng, không tự restock. Đơn mở thiếu dòng/bằng chứng hoặc giao một phần chưa đối soát chặn SKU đó; SKU chưa rõ thì chặn scope kênh liên quan. Không cắt đơn để hạch toán phần map được.

## Trạng thái phiên và quyền lệnh

Luồng chính: `CREATED → SCANNING → REVIEW_READY → CATALOG_APPROVED → HISTORY_READY → OPENING_READY → CUTTING_OVER → COMPLETED`.
`SCANNING` có checkpoint từng connection; hoàn thành với gaps vẫn review được, chưa đủ activate. Catalog rỗng có thể `COMPLETED` với zero effects. Rescan tạo revision mới, invalidate decision/preview bị ảnh hưởng; giữ quyết định đã commit và mapping đang chạy. Không lùi `ACTIVE` của kênh cũ.

`PAUSED` lưu resumable phase sau timeout/429/mất mạng. `BLOCKED` lưu phase và blocker; chỉ retry sau khi điều kiện đã đổi. `CANCELLED` chỉ trước side effect chuyển giao; sau đó dùng receipt phục hồi và trạng thái `PARTIAL`. Trạng thái nghiệp vụ per scope độc lập là `IMPORT_ONLY/BLOCKED/PARTIAL/ACTIVE`; `COMPLETED` của phiên import-only không có nghĩa đồng bộ active.

Endpoint đề xuất dưới `/api/v1/ai/onboarding`; phải đưa vào OpenAPI/client khi AI03-08 triển khai. Phân quyền theo convention router hiện có:

| Lệnh | Quyền | Gating và side effects được phép |
|---|---|---|
| GET session/jobs/snapshots/candidates/history/coverage | admin hoặc staff có scope | Auth + đúng một shop + channel thuộc shop; redaction dữ liệu người mua |
| POST sessions; POST `{id}/scan`; POST `{id}/scan/resume` | admin + CSRF | Idempotency; read-only adapter, chỉ staging/job/audit, không gọi mapping import hoặc poll live |
| PUT `{id}/decisions`; POST `{id}/catalog/preview` | admin + CSRF | Revision, candidate allowlist, mọi cặp trong group; chỉ draft/preview |
| POST `{id}/catalog/confirm` | admin + CSRF | Preview digest + Idempotency-Key; tạo Core catalog/mapping đã duyệt; membership excluded, không stock push |
| POST `{id}/orders/import` và retry | admin + CSRF | Window/quyền/identity; chỉ history/registry/coverage, không Sell |
| POST `{id}/cutover/preview` | admin + CSRF | Đủ evidence, zero khác missing; lưu preview, không gọi API ghi |
| POST `{id}/cutover/confirm`; POST `{id}/cutover/resume` | admin + CSRF | Digest/expiry/generation/version/quyền đọc-ghi kiểm lại; worker + command Core + outbox trong transaction ngắn |
| POST `{id}/cancel` | admin + CSRF | Chỉ khi chưa cutover effect; audit/receipt; không xóa mapping hoặc sự kiện |
| Nội bộ matcher | Service identity, không route public | Chỉ IDs đã cấp, không token/PII, không quyền DB/remote ghi |

Actor không được lấy từ request JSON; field actor trong object lưu/fixture là server-stamped. Admin ở đây là role có thật, chưa phát minh role owner/viewer. Chỉ xem dùng staff. Auth thiếu membership là lý do fail-closed multi-shop, không thêm tham số shop để vượt guard.

HTTP: 401 chưa đăng nhập, 403 thiếu quyền/CSRF, 404 entity ngoài scope (không leak tồn tại), 409 stale/conflict/state, 422 dữ liệu/nghĩa vụ không hợp lệ, 503 dependency unavailable. Reason codes cố định: `SCOPE_MISMATCH`, `CONNECTION_CHANGED`, `STALE_REVISION`, `STALE_PREVIEW`, `IDENTITY_CONFLICT`, `MAPPING_SCHEMA_LIMIT`, `HARD_ATTRIBUTE_CONFLICT`, `ATTRIBUTE_UNVERIFIED`, `CANDIDATE_OUT_OF_SET`, `COVERAGE_INCOMPLETE`, `OPEN_OBLIGATION_UNPROVEN`, `WAREHOUSE_NOT_CORE`, `CHECKOUT_UNCONTROLLED`, `REMOTE_BASELINE_UNVERIFIED`. Giữ mã Tiki có sẵn.

R1–R4 bổ sung `BUDGET_INCOMPLETE` (bỏ sót/đếm trùng listing), `BUDGET_STALE` (identity/quota revision/POS/budget thay đổi), `CANDIDATE_SOURCE_MISMATCH`, `ITEM_STATUS_UNVERIFIED`, `MIXED_ITEM_STATUSES`.

Idempotency dùng `(shop,session,command,key)` + canonical request hash; cùng key khác payload trả conflict. Catalog commit thêm unique logical decision group và durable result, key mới không tạo lại variant. Cutover command có unique plan digest + scope; retry không ghi đè số cũ. Không dựa vào `inventory_commands` đã prune sau retention để dedup history suốt đời.

## Khóa và biên transaction

Tách hai miền: (1) staging/identity và (2) nghiệp vụ Core. Không giữ staging row lock rồi tùy tiện gọi service tự mở transaction khác. Claim work bằng lease/CAS; commit checkpoint trước network; lấy dữ liệu ngoài transaction; mở transaction ngắn, đọc lại fence, rồi ghi. Guard một shop và connection/seller/generation được kiểm tại ranh giới commit.

Thứ tự dự kiến phải kiểm chứng DB integration ở AI03-09/17/23:

1. Nếu cần tenant guard, `LOCK TABLE shops IN SHARE MODE` trước row locks; xác minh duy nhất shop. Khóa advisory order identity theo thứ tự tuple tăng dần, dùng cùng key SQL `LockInboundOrderIdentity` hiện có cho cả history/live (đổi format phải migrate đồng bộ).
2. Lock connection/channel theo UUID tăng dần, kiểm generation; lock registry/order lifecycle và event receipt. Không giữ connection lock qua gọi mạng như một số luồng refresh hiện có.
3. Resolve toàn bộ variant không lock; lock `inventory_balances` theo variant UUID tăng dần một lượt; sau đó allocation plan (nếu có), allocation state, POS quota cùng thứ tự, rồi listing theo UUID. Thứ tự balance → plan → allocation state → POS khớp `AllocationOrchestrator.StartAllocation` hiện có. Sale chỉ cần balance → POS; không thêm allocation-state lock sau POS. `RecordMembershipChange` lấy allocation-state lock sau balance nếu đang ghi nghiệp vụ.
4. Reservation đã có chỉ khóa sau balance trong command tương thích engine; ghi obligation/movement/result/audit/outbox cùng transaction. Commit xong mới cho worker remote chạy.

Đây không phải khẳng định mọi đường hiện có đã cùng thứ tự: phải rà chu trình với allocation lease, inbound lifecycle, refresh token và Tiki guard trước tích hợp. Command catalog chỉ tạo metadata, không cần lock tồn để reset. Cross-scope batch chia transaction theo nghiệp vụ, giữ whole-order atomicity khi có stock effects. Lease remote theo variant/listing không thay thế version fence; crash cần checkpoint/owner token và đọc lại trạng thái đích.

## Hai luồng cần giữ

```mermaid
sequenceDiagram
    actor Seller
    participant Go
    participant Stage as Staging
    participant Remote as Kênh đã chọn
    participant Core
    Seller->>Go: Quét lại (session/revision/generation)
    Go->>Remote: Đọc trang + chi tiết, không ghi
    Remote-->>Go: IDs, revision, coverage
    Go->>Stage: Append snapshots, checkpoint
    Go->>Core: Đọc mapping hiện có theo identity
    alt Không đổi
        Go-->>Seller: 0 tạo mới, giữ mapping/quota/balance
    else Đổi nội dung hoặc thiếu trang
        Go->>Stage: Invalidate preview bị ảnh hưởng, giữ evidence cũ
        Go-->>Seller: Review hoặc resume; không delist vì mất trang
    end
    Seller->>Go: Duyệt catalog bằng digest mới
    Go->>Core: Metadata/mapping excluded, receipt idempotent
    Go-->>Seller: Catalog đã duyệt; cutover là bước riêng
```

```mermaid
sequenceDiagram
    participant Remote
    participant Intake as Intake worker
    participant Registry
    participant Session
    participant Core
    Remote->>Intake: Webhook/queue/poll (có thể trùng/muộn)
    Intake->>Registry: Verify scope + persist receipt/observation
    Note over Intake,Registry: ACK chỉ sau durable receipt; không ACK queue thật khi test
    Registry->>Session: Tăng ledger watermark, invalidate preview
    alt Scope đang staging/import-only
        Session-->>Registry: Giữ đủ dòng và nghĩa vụ; chưa Sell
    else Scope đã active và đủ evidence
        Intake->>Core: CanonicalOrderEvent qua cùng identity lock
        Core-->>Registry: Link Core order/receipt, effects đúng một lần
    end
    Session->>Remote: Refetch latest + overlap tới boundary khi cutover
    Session->>Registry: Đối chiếu đơn cũ/đơn mới, generation và watermark
    Session->>Core: Command baseline/adopt đúng phần chưa phản ánh
    Note over Session,Core: Event mới/stale/partial → dựng lại preview hoặc chặn
```

Không dùng created_at đơn đơn thuần làm ranh giới: điều kiện là registry disposition và receipt Core đã áp dụng, source revision mới nhất, window overlap và watermark liên tục. Mất poll/queue coverage chặn cutover dù catalog đủ. Kênh Core cũ đang active tiếp tục live intake; không chuyển toàn shop sang staging khi chỉ thêm một kênh.

## Kiểm kê và preview

Số kiểm vật lý gồm hàng chờ giao còn trong kho. Khi mở mới: `projected_on_hand = physical_count - unreflected_open_quantity`; nghĩa vụ đã hạch toán không trừ lại. Core ATS tính theo `Balance.AvailableToSell()` hiện hữu (`on_hand - reserved - safety_buffer`); không khôi phục thuật toán buffer/Reservation Lock AI đã loại. Nếu command adopt dùng reservation thì kế hoạch phải điều chỉnh baseline tương ứng để tổng effect vẫn chỉ một lần.

Fixture 50, 3 chưa phản ánh → 47; Core đã 47 và 3 có movement evidence → vẫn 47. Lịch sử đã giao 10 không bị trừ lại. Không cộng remote 18+15+20+12 thành baseline 65. Core đang vận hành: projected_on_hand giữ số Core, physical_count chỉ trình bày reconciliation; chênh lệch muốn sửa cần command kiểm kê riêng có admin duyệt.

### Ngân sách toàn SKU và phạm vi ghi (R1)

`budget_scopes` là phạm vi đọc/đối soát toàn SKU do server xác định; `scopes` là tập con được phép thay đổi trong phiên. Khi thêm Woo, Shopify/Lazada/Tiki đang chạy vẫn thuộc ngân sách dù không thuộc phạm vi ghi. Không lấy danh sách listing từ selection của client hoặc chỉ từ targets. Trong MVP một shop, Go đọc toàn bộ listing liên quan nguồn tồn qua channel_listings/channels, allocation state/plans/steps, target/quota và observation đã xác minh; kể cả participating/joining/leaving, lượng đang công bố hoặc tăng đang chờ chưa giải quyết. Snapshot phải liệt kê hết kết quả truy vấn, có membership revision để phát hiện listing mới/rời nhóm. Thiếu remote evidence hoặc không chứng minh đầy đủ thì block/import-only, không mặc định quantity=0.

`BudgetSnapshot` và `QuotaEvidence` là cấu trúc phụ trong schema. Budget server-stamped có shop/session/revision, full scopes/generations, phiên bản tồn/allocation/membership/POS và ATS theo SKU, mọi listing liên quan. Quota evidence có evidence ID, listing ID, variant ID, full scope, session/revision, source snapshot ID/fingerprint, product/variant ID ngoài, mapping revision, quota revision, current quota, quantity quan sát và lượng tăng đang chờ. `in_flight_quantity` là upper bound tuyệt đối của target chưa giải quyết, không phải delta. Các ID, version/revision và digest phải được kiểm lại khi confirm; không cho client chọn snapshot cũ dù ID vẫn tồn tại.

Mỗi listing trong snapshot ngân sách phải xuất hiện **đúng một lần** trong targets hoặc preserved_quotas; hai tập rời nhau và phủ toàn bộ listing liên quan. Chặn trùng listing ID hoặc alias cùng external identity; không gộp theo SKU text hay platform. Mỗi target chứa quota_evidence khớp bản đóng băng và thuộc write scopes. Mỗi preserved quota chỉ thuộc ngoài write scopes, giữ nguyên evidence/revision; không có trường proposed hoặc lệnh ghi cho kênh đó. Coverage catalog/orders phải current và khớp toàn scope cho tất cả budget scopes, không chỉ kênh mới.

Budget bảo toàn cho mỗi listing ngoài scope là `max(current_quota, observed_quantity, in_flight_quantity)` để không giải phóng quyền bán khi chưa có readback. Đây là số giữ trong phép kiểm ngân sách, không phải yêu cầu ghi lại quota cũ. Với mỗi SKU:

`sum(preserved_quantity) + sum(proposed_quantity trong write scopes) + POS_remaining + unallocated = Core ATS`.

Fixture thêm Woo: ATS 47, Shopify 12 + Lazada A 12 + Tiki 11 = 35 cần giữ, POS 0 → Woo 12 hợp lệ, Woo 47 bị `QUOTA_EXCEEDED`. Không ghi hoặc đổi quota ba kênh cũ. Nếu exposure bên ngoài đã vượt ngân sách thì chặn phần chuyển giao, không tự giảm kênh ngoài phạm vi.

Digest SHA-256 do server tạo trên actor, cả read/write scope, budget snapshot/revision và phân hoạch listing đầy đủ, identity/mapping/quota evidence, session revision, inventory/allocation/membership/POS versions, ledger watermark, coverage, warehouse/control evidence, từng quota và expiry. Fixture có digest minh họa, chưa là digest xác nhận runtime. Mọi event/mapping/version/quyền thay đổi invalidate. Không có chứng cứ kiểm soát checkout/exposure thì chỉ import-only. Mọi giảm quota trong write scope phải đọc lại xác nhận trước tăng đích; zero baseline Tiki cần consent riêng, không phải hệ quả tự động của catalog approve. Giảm không rõ kết quả thì PARTIAL, đọc lại trước retry, không rollback bằng ghi đè.

Manifest đóng vai nguồn dữ liệu server giả cho validator, với candidate_sets và budget_snapshots đầy đủ. `generation_override`, `budget_snapshot_override`, `reference_overrides` chỉ là dependency injection từng ca fixture để tái hiện race/stale; không phải trường API hay quyền client thay dữ liệu server. Các patch được cô lập và reset giữa các ca. Lịch sử/replay đổi generation vẫn dùng cùng order identity; dùng lại lịch sử làm evidence hiện hành phải đọc/đối chiếu lại connection mới.
