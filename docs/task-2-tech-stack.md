# Task 2 — Tech Stack và sơ đồ kiến trúc V1

> **Loại tài liệu:** Tài liệu tham chiếu cho kiến trúc và các task liên quan
>
> **Phạm vi:** Hoàn thiện Task 2 ở mức technology stack/system container; chưa code, chưa thiết kế database chi tiết và chưa triển khai nghiệp vụ tồn kho.
>
> **Trạng thái:** Đề xuất kỹ thuật cập nhật của nhóm, dùng làm cơ sở tham chiếu cho các task sau. **Chưa được viết hoặc diễn giải là stack đã được GVHD chính thức phê duyệt.**
>
> **Nguồn bối cảnh:** Các góp ý được tổng hợp từ comments ngày 18/09 và 21/09 trong biên bản/audit của repo, đặc biệt `docs/audits/2026-09-21-hoang.md` và `docs/adr/0001-webview-go.md`.

---

## 1. Mục tiêu của Task 2

Task 2 chuyển các góp ý kiến trúc thành:

1. Sơ đồ kiến trúc V1 ở mức **Tech Stack / System Container**.
2. Bảng Tech Stack đề xuất làm chuẩn tham chiếu cho các task sau.
3. Decision Note ghi nhận các thay đổi so với kiến trúc cũ.
4. Bảng truy vết góp ý, yêu cầu cần làm và câu hỏi mở.

Tài liệu này không đi sâu vào:

- Bảng database hoặc schema Product–Variant–SKU.
- Thuật toán reservation.
- Sequence diagram.
- Chi tiết endpoint/API implementation.
- Code implementation.

### Phạm vi sản phẩm

Dự án là **Seller / Inventory Management Application** cho bài toán quản lý và đồng bộ tồn kho đa kênh ngành thời trang ở cấp SKU/biến thể, có hỗ trợ AI.

- Tập trung vào Seller App và Inventory Core.
- **Không phát triển Buyer App riêng trong phạm vi hiện tại.**
- AI chỉ cung cấp prediction/recommendation; AI không được trực tiếp sửa dữ liệu tồn kho.
- Inventory phải có một nguồn dữ liệu trung tâm và các quy tắc bảo vệ tính nhất quán.

---

## 2. Sơ đồ kiến trúc V1 — Tech Stack / System Container

```mermaid
flowchart TD
    Seller[Seller / Người bán]

    subgraph Client[Client applications]
        Web[Responsive Web]
        React[React + TypeScript + Vite]
        Query[TanStack Query<br/>server state]
        Cap[Capacitor]
        Android[Android WebView]
        IOS[iOS WebView]
    end

    subgraph Backend[Go Modular Monolith]
        API[Go + chi API]
        REST[REST + OpenAPI]
        SSE[SSE realtime updates]
        Modules[Product · Inventory · Order<br/>Channel · Sync · AI · Auth]
        Worker[Go Worker]
        Outbox[Transactional Outbox<br/>PostgreSQL durable queue]
    end

    subgraph Data[Data and integrations]
        PG[(PostgreSQL<br/>Inventory Source of Truth)]
        SQL[pgx + sqlc + goose]
        Channel[Channel / Marketplace Integration Layer]
        Shopee[Shopee Adapter]
        TikTok[TikTok Adapter]
        Mock[Mock / Simulator]
    end

    subgraph AI[AI / ML]
        Python[Python AI Service]
        Model[Prediction · Recommendation<br/>Anomaly · SKU matching]
    end

    Seller --> Web
    Seller --> Android
    Seller --> IOS
    Web --> React
    React --> Query
    React --> API
    React --> Cap
    Cap --> Android
    Cap --> IOS
    Android --> API
    IOS --> API
    API --> REST
    API --> SSE
    API --> Modules
    Modules --> PG
    Modules --> SQL
    Modules --> Outbox
    Outbox --> Worker
    Worker --> Channel
    Channel --> Shopee
    Channel --> TikTok
    Channel --> Mock
    Modules --> Python
    Python --> Model
    Model --> API
    API -. policy validation before applying result .-> Modules
```

### Luồng mobile

```text
React + Vite production build
              ↓
          Capacitor
         /         \
     Android       iOS
      WebView      WebView
```

- Web, Android và iOS dùng chung frontend React.
- Mobile production đóng gói static frontend assets.
- Không phụ thuộc Vite dev server.
- Không sử dụng `server.url` trong bản bàn giao production.
- Không sử dụng Flutter hoặc React Native trong kiến trúc mới.

### Luồng asynchronous synchronization V1

```text
Inventory operation
        ↓
PostgreSQL transaction
        ↓
Transactional Outbox
        ↓
PostgreSQL Durable Queue
        ↓
Go Worker
        ↓
Marketplace Adapter
```

### Luồng AI an toàn

```text
Python AI Service
        ↓
Prediction / Recommendation
        ↓
Go AI Orchestrator
        ↓
Validation
        ↓
Policy / Business Rule
        ↓
Inventory Service
        ↓
PostgreSQL
```

**AI không được trực tiếp `UPDATE` inventory database.** Go phải kiểm tra output AI, phiên bản, quyền và policy trước khi một đề xuất được áp dụng.

---

## 3. Bảng Tech Stack đề xuất

| Layer | Công nghệ đề xuất | Vai trò | Ràng buộc/ghi chú |
|---|---|---|---|
| Product client | React | Xây Seller Dashboard và các màn hình quản lý | Một frontend responsive dùng chung |
| Language | TypeScript | Type safety ở frontend | Dùng cùng React/Vite |
| Frontend build | Vite | Dev server và production build | Mobile chỉ đóng gói production assets |
| Server state | TanStack Query | Fetch, cache, refetch và trạng thái API | Không thêm Redux nếu chưa có nhu cầu rõ ràng |
| Local/global UI state | React local state hoặc Zustand | State chỉ thuộc UI/client khi thực sự cần | Không dùng client state làm nguồn dữ liệu tồn kho |
| Mobile packaging | Capacitor | Đóng gói frontend Web vào Android/iOS WebView | Không dùng Flutter/React Native; không phụ thuộc dev server |
| Backend | Go | API, business rules, transaction và orchestration | Modular monolith, không tách microservices từ đầu |
| HTTP router | chi | Routing và middleware cho Go API | Backend dùng chung cho web/mobile |
| API style | REST + OpenAPI/Swagger | Command, query, CRUD, inventory và marketplace management | OpenAPI là contract cần cập nhật cùng thay đổi API |
| Realtime downstream | SSE | Sync status, inventory update, job progress và cảnh báo | Không thêm WebSocket nếu chưa có use case hai chiều bắt buộc |
| Database | PostgreSQL | Single Source of Truth của inventory | Bảo vệ invariant bằng SQL/concurrency control, không chỉ nói “có transaction” |
| PostgreSQL driver | pgx | Kết nối và truy vấn PostgreSQL từ Go | Pool/config phải được kiểm soát theo môi trường |
| Query generation | sqlc | Sinh query Go có kiểu | Bắt đầu khi triển khai schema/query |
| Migration | goose | SQL migration có version | Không auto-migrate phá dữ liệu lúc app khởi động |
| Inventory consistency | Atomic SQL, transaction, conditional update, row locking, constraints, idempotency | Bảo vệ tồn kho và chống oversell | Chiến lược phải được kiểm chứng bằng test PostgreSQL thật |
| Event durability | PostgreSQL Transactional Outbox | Ghi event cùng transaction nghiệp vụ | Không mất event khi transaction thành công |
| Queue V1 | PostgreSQL durable queue | Lưu job sync bền vững | Có thể dùng `SKIP LOCKED` khi nhiều worker |
| Worker | Go Worker | Retry và xử lý job ngoài transaction | Không giữ khóa tồn khi gọi marketplace/AI |
| Marketplace boundary | Channel / Marketplace Integration Layer | Tách business core khỏi API từng sàn | Có interface và adapter riêng cho từng channel |
| Marketplace adapters | Shopee, TikTok, Mock/Simulator | OAuth, webhook, pull order, push inventory và mapping | API-specific errors/rate limits không lan vào domain core |
| AI/ML | Python | Training, data processing, inference và ML libraries | Có thể dùng FastAPI/lightweight HTTP service cho inference |
| AI orchestration | Go AI Orchestrator | Gọi AI, validate output và áp dụng policy | AI không được trực tiếp cập nhật inventory |
| Object storage | S3-compatible storage; MinIO local nếu cần | Lưu ảnh sản phẩm cho SKU matching | Không lưu image binary trực tiếp trong PostgreSQL nếu không có lý do đặc biệt |
| Authentication | Authentication + Authorization/RBAC | Bảo vệ Seller App/API | Không thiết kế IAM phức tạp ở V1 nếu chưa cần |
| Secrets | Environment variables / secret manager theo môi trường | Marketplace credentials/tokens và secrets | Không commit hoặc hard-code token/secret |
| Logging | Go `slog` hoặc structured logging | Theo dõi request/sync processing | Không ghi credential hoặc secret vào log |
| Correlation | `event_id`, `correlation_id`, timestamps | Truy vết từng sync event | Nên có channel, SKU, status và retry count |
| Testing backend | Go test, httptest, race detector, PostgreSQL integration | Kiểm logic/API/concurrency | Race detector không thay thế DB concurrency test |
| Testing frontend | Vitest, React Testing Library, Playwright | Unit/component/browser flow | Playwright mobile viewport không thay native test |
| Testing mobile | Android smoke; iOS smoke nếu có môi trường | Kiểm native build/bridge | iOS cần macOS/Xcode phù hợp |
| Load testing | k6 | Đo reserve, spike, slowdown và recovery | Không tuyên bố capacity khi chưa benchmark |
| Local orchestration | Docker Compose | PostgreSQL, Go backend, AI/MinIO nếu cần, frontend khi phù hợp | Cổng local bind loopback trong development |
| CI | GitHub Actions | Lint, test, build và integration test | Pin toolchain và dùng lock files |
| Deployment edge | HTTPS / reverse proxy | Phân phối frontend và chuyển tiếp API | Có environment config, migration và backup/restore tối thiểu |
| Future scale-out | Kafka/RabbitMQ/Redis/Grafana/Prometheus/Kubernetes | Chỉ là phương án mở rộng | Không đưa vào V1 nếu benchmark chưa chứng minh cần thiết |

---

## 4. Mô tả trách nhiệm theo lớp

### 4.1. Frontend — React/TypeScript/Vite

Frontend dùng chung cho:

- Seller Dashboard.
- Quản lý sản phẩm.
- Quản lý SKU/variant.
- Xem tồn kho.
- Quản lý đơn hàng.
- Theo dõi trạng thái đồng bộ.
- Hiển thị kết quả hoặc gợi ý AI khi cần.

Frontend không tự tính lại hoặc sửa số dư tồn kho backend. Số liệu tồn kho phải do server trả về.

### 4.2. Capacitor

Capacitor là lớp đóng gói frontend web thành Android/iOS WebView. Production app phải dùng static assets từ build React/Vite và không tải một Vite dev server từ xa.

### 4.3. Go Modular Monolith

Backend Go là nơi:

- Expose REST API.
- Xử lý business rules.
- Kiểm soát transaction.
- Điều phối inventory.
- Điều phối marketplace adapter.
- Gọi AI và kiểm tra output AI.
- Áp dụng authorization và policy.
- Phát SSE cho các cập nhật từ server tới Seller UI.

Các module logic dự kiến:

```text
Product
Inventory
Order
Channel Integration
Synchronization
AI Orchestration
Authentication
```

Đây là các ranh giới logic ở mức kiến trúc; không tạo package/interface trống chỉ để làm đủ sơ đồ.

### 4.4. PostgreSQL và inventory consistency

PostgreSQL là **Single Source of Truth của inventory**.

Invariant ví dụ:

```text
available_stock >= 0
```

Tính nhất quán phải dựa trên tổ hợp:

- Atomic SQL.
- Transaction.
- Conditional update.
- Row locking khi cần.
- Database constraints.
- Idempotency.
- Integration test với PostgreSQL thật.

Không được kết luận “không oversell” chỉ vì hệ thống có transaction. Cần xác định chiến lược concurrency control và kiểm thử nhiều request tranh chấp cùng SKU.

### 4.5. Marketplace Integration Layer

Business core chỉ phụ thuộc vào channel interface, không phụ thuộc trực tiếp vào implementation của Shopee/TikTok.

```text
Inventory Domain
       ↓
Channel Interface
       ↓
Shopee / TikTok / Other Channel
```

Adapter chịu trách nhiệm:

- Authentication/OAuth.
- Webhook.
- Pull order.
- Push inventory.
- Rate limit.
- Retry.
- External error mapping.
- External SKU mapping.
- API-specific logic.

### 4.6. PostgreSQL Outbox và Go Worker

V1 không thêm Kafka, RabbitMQ hoặc Redis Streams nếu chưa có benchmark chứng minh PostgreSQL queue không đáp ứng.

Worker cần hỗ trợ:

- Retry.
- Exponential backoff.
- Idempotency.
- Inbox/deduplication.
- Dead-letter hoặc failed-job handling.
- Replay/reprocessing.
- `SKIP LOCKED` nếu dùng nhiều worker.

Worker xử lý mạng ngoài transaction. Không giữ khóa tồn kho khi gọi marketplace hoặc AI.

### 4.7. AI/ML

Python phục vụ:

- Model training.
- Data processing.
- Model inference.
- ML libraries.

Các hướng AI có thể nghiên cứu:

- Cross-channel SKU Matcher.
- Dynamic Safety Buffer.
- Reservation lock/demand spike detection.
- Sync Health Monitor.

Các output AI có thể là prediction, score, recommendation, suggested buffer, anomaly score hoặc SKU similarity. Go là nơi quyết định output nào được phép áp dụng.

### 4.8. Observability

Mỗi sync event nên truy vết được tối thiểu:

```text
event_id
correlation_id
sku_id
channel
created_at
processed_at
pushed_at
status
retry_count
```

Mục tiêu đo lường:

- Sync Latency.
- Error Rate.
- Retry Rate.
- Oversell Rate.
- Inventory Accuracy.
- UI Update Latency.

ELK, Grafana và Prometheus là optional future enhancements nếu chưa nằm trong implementation V1.

---

## 5. Testing và CI phải có

### Backend

- `go test`.
- `httptest`.
- Race detector.
- PostgreSQL integration test.
- Inventory invariant test.
- Concurrent reservation/sell test.

Test concurrency mục tiêu:

```text
N concurrent requests
        ↓
Same SKU
        ↓
PostgreSQL thật
        ↓
Assert inventory invariant: inventory >= 0
```

Race detector không thay thế kiểm thử concurrency ở tầng database.

### Frontend

- Vitest.
- React Testing Library khi có component nghiệp vụ.
- Playwright cho browser flow.

### Mobile

- Android smoke test.
- iOS smoke test nếu môi trường build cho phép.
- Capacitor/native bridge test khi sử dụng plugin native.

### Performance/load

Dùng k6 cho các kịch bản:

- Concurrent reserve.
- Normal traffic.
- Livestream spike.
- Marketplace slowdown.
- Marketplace outage.
- Retry/recovery.

### CI

CI tối thiểu:

```text
lint
 test
build
integration test
```

Các thành phần cần pin/version-lock:

- Go.
- Node.
- PostgreSQL.
- Capacitor.
- Dependency lock files.

---

## 6. Development và deployment

### Development

Docker Compose có thể phục vụ:

- PostgreSQL.
- Go Backend.
- AI Service nếu cần.
- MinIO nếu cần.
- Frontend khi phù hợp.

Trong repo hiện tại, stack nền đã có Compose cho PostgreSQL, Go API và web frontend. AI service, MinIO và các module nghiệp vụ sẽ được bổ sung chỉ khi task tương ứng yêu cầu.

### Deployment mức kiến trúc

```text
HTTPS / Reverse Proxy
        ↓
Frontend / API
        ↓
Backend
        ↓
PostgreSQL
```

Cần có:

- Environment config.
- Production build.
- Migration có kiểm soát.
- Backup/restore tối thiểu.

Không cần Kubernetes hoặc microservices orchestration ở V1.

---

## 7. Decision Note — thay đổi stack

Kiến trúc cũ trong báo cáo trước đây mô tả Flutter/FastAPI, có Buyer App và có khả năng đưa RabbitMQ/WebSocket cùng nhiều thành phần hạ tầng vào từ sớm. Sau khi tiếp thu các góp ý đã ghi nhận, nhóm đề xuất cập nhật thành React + TypeScript + Vite cho frontend, Capacitor cho lớp đóng gói Android/iOS, Go + chi cho backend modular monolith và PostgreSQL làm nguồn dữ liệu tồn kho trung tâm.

Seller App là phạm vi client hiện tại; Buyer App không còn nằm trong phạm vi triển khai này. V1 ưu tiên Inventory Core, PostgreSQL transaction/concurrency control, transactional outbox và Go Worker. Marketplace được cô lập qua channel/adapter layer. SSE được dùng cho cập nhật một chiều từ server tới Seller UI; WebSocket chưa được thêm vì chưa có use case hai chiều bắt buộc. Python được tách cho AI/ML, nhưng mọi output AI phải đi qua Go validation và business policy trước khi có thể ảnh hưởng nghiệp vụ.

Kafka, RabbitMQ, Redis Streams, Kubernetes và hệ thống observability lớn không được đưa vào V1 nếu chưa có benchmark hoặc yêu cầu thực tế chứng minh cần thiết. Các công nghệ này chỉ là phương án scale-out/future enhancement.

> **Cách diễn đạt bắt buộc:** Đây là **đề xuất kỹ thuật mới của nhóm sau khi tiếp thu góp ý**, không phải tuyên bố rằng GVHD đã chính thức duyệt stack cụ thể này. Những điểm chưa có xác nhận phải tiếp tục được ghi dưới dạng câu hỏi mở.

---

## 8. Bảng truy vết góp ý cho Task 2

| ID | Nguồn đã ghi nhận | Góp ý/yêu cầu | Quyết định hoặc tác động lên stack | Việc cần làm tiếp | Câu hỏi mở | Trạng thái |
|---|---|---|---|---|---|---|
| FB-01 | Comments 18/09, tổng hợp trong audit 21/09 | Bỏ Buyer App, tập trung Seller App | Chỉ xây Seller / Inventory Management Application | Giữ UI và API theo nhu cầu người bán | Phạm vi Seller role đầu tiên gồm những role nào? | Đề xuất đã ghi nhận; cần xác nhận phạm vi |
| FB-02 | Comments 18/09 | Làm Inventory Core trước EDA/AI | PostgreSQL là nguồn tồn kho trung tâm; AI không trực tiếp sửa tồn | Đặc tả invariant, schema, reserve/confirm và concurrency test ở task sau | Mốc nghiệm thu Inventory Core cụ thể là gì? | Chưa triển khai |
| FB-03 | Comments 18/09 | Quản lý variant/SKU/UUID và nhiều đại lượng tồn | Business core ở cấp SKU/variant; không để frontend tự tính tồn | Đặc tả contract và data model trước migration | Danh sách field/định nghĩa cuối cùng cần ai xác nhận? | Cần đặc tả |
| FB-04 | Comments 18/09 | Transaction và test tranh chấp để tránh oversell | Atomic SQL + transaction + conditional update/locking/constraints/idempotency | Viết PostgreSQL integration test với nhiều request cùng SKU | Mô hình reservation/confirm cuối cùng là gì? | Chưa triển khai |
| FB-05 | Comments 18/09 và ADR 21/09 | Thay đổi Flutter/FastAPI | React + TypeScript + Vite + Capacitor; Go + chi | Duy trì contract và kiểm chứng web/mobile | Stack mới cần xác nhận chính thức ở mốc nào? | Đề xuất của nhóm; chưa ghi là GVHD duyệt |
| FB-06 | Comments 21/09 | Có khả năng tích hợp sandbox/marketplace | Tách Channel/Marketplace Integration Layer và adapter | Xác định sandbox, OAuth, webhook, rate limit và mapping | Marketplace tối thiểu là những kênh nào? Quyền API nào được cấp? | Cần xác nhận |
| FB-07 | Comments 21/09 | Cân nhắc lựa chọn model AI theo tính năng | Python AI Service + Go AI Orchestrator/Policy | Lập bảng feature → model/input/output/evaluation khi đến task AI | Model và nguồn API cuối cùng là gì? | Chưa chốt |
| FB-08 | Comments 21/09 | Kiểm React/Capacitor và đường build iOS | Capacitor dùng static production assets; native test tách khỏi browser viewport | Kiểm Android; kiểm iOS khi có macOS/Xcode | Có máy Mac và thiết bị test iOS không? | Chưa kiểm chứng đầy đủ |
| FB-09 | Góp ý về realtime/sync | Cần theo dõi trạng thái sync và cập nhật Seller UI | SSE cho downstream updates; outbox + Go Worker cho asynchronous sync | Đặc tả event/status/retry và reconnect behavior | Khi nào cần realtime hai chiều để cân nhắc WebSocket? | Đề xuất V1 |
| FB-10 | Yêu cầu kỹ thuật V1 | Không thêm broker/cache/hạ tầng lớn khi chưa có số liệu | PostgreSQL durable queue ở V1; Kafka/RabbitMQ/Redis là future scale-out | Benchmark latency/error/retry/load trước khi đổi hạ tầng | Ngưỡng tải nào sẽ kích hoạt phương án broker? | Quy tắc kiến trúc |

### Cách đọc trạng thái

- **Đề xuất V1:** Có thể dùng làm cơ sở thiết kế task tiếp theo, nhưng chưa phải xác nhận ngoài repo.
- **Chưa triển khai:** Có trong kiến trúc hoặc kế hoạch, chưa có implementation/bằng chứng chạy.
- **Cần đặc tả:** Chưa được phép code chi tiết trước khi chốt contract/quy tắc.
- **Cần xác nhận:** Cần hỏi nhóm/GVHD hoặc người sở hữu tài khoản/quyền trước khi kết luận.

---

## 9. Checklist hoàn thành Task 2

### Tài liệu

- [x] Có sơ đồ Tech Stack / System Container V1.
- [x] Có bảng Tech Stack đề xuất.
- [x] Có Decision Note về thay đổi Flutter/FastAPI → React/Capacitor/Go.
- [x] Có ghi rõ không phát triển Buyer App riêng.
- [x] Có bảng truy vết góp ý và yêu cầu.
- [x] Có câu hỏi mở và trạng thái chưa xác nhận.
- [x] Có ghi rõ stack mới chưa được diễn giải là GVHD đã duyệt.

### Ranh giới không được vượt trong Task 2

- [ ] Không tự tạo schema database chi tiết trong tài liệu này.
- [ ] Không tự kết luận inventory đã chống oversell khi chưa có test PostgreSQL concurrency.
- [ ] Không triển khai reserve/confirm trong Task 2.
- [ ] Không thêm Buyer App.
- [ ] Không thêm Kafka/RabbitMQ/Redis/Kubernetes chỉ để làm sơ đồ đầy đủ.
- [ ] Không để AI trực tiếp cập nhật inventory.

### Cơ sở để mở task tiếp theo

1. Chốt inventory lifecycle và API contract.
2. Chốt Product/Variant/SKU và invariant tồn kho.
3. Chốt migration/query/seed strategy.
4. Chọn marketplace sandbox, quyền API và test credentials theo môi trường.
5. Chốt feature/model/evaluation plan cho AI.
6. Kiểm chứng Android/iOS native khi có môi trường phù hợp.

---

## 10. Tài liệu liên quan trong repo

- `docs/audits/2026-09-21-hoang.md` — tổng hợp phạm vi, đối chiếu nguồn và câu hỏi mở.
- `docs/audits/2026-09-21-test-results.md` — bằng chứng nền đã kiểm chứng và giới hạn chưa triển khai.
- `docs/adr/0001-webview-go.md` — quyết định React/Capacitor + Go ở mức repo.
- `docs/DEVELOPMENT.md` — hướng dẫn đọc code và các mốc phát triển.
- `README.md` — cách chạy Compose và phạm vi hiện tại.
