# Môi trường kiểm thử và giới hạn

Ghi ngày 13/10/2026. Tài liệu này trả lời một câu hỏi duy nhất: **kiểm thử đã chạy trên cái gì**,
và phần nào của nó không chạy được ở đây.

## PostgreSQL thật, không phải giả lập

Docker **không có** trên máy này:

```
$ docker --version
timeout: failed to run command 'docker': No such file or directory
```

Nên `docker compose up` — bước mà CI chạy — không thể chạy ở đây. Thay thế là một PostgreSQL
thật, cài trực tiếp:

```
PostgreSQL 17.11 (Ubuntu 17.11-1.pgdg22.04+2) on x86_64-pc-linux-gnu
```

| | Compose (CI) | Thay thế tại máy này |
|---|---|---|
| PostgreSQL | 17 (container) | 17.11 (native, `127.0.0.1:5433`) |
| Cổng 5432 bị chiếm | không | có — nên dùng 5433 |
| Tách biệt test | schema tạm ngẫu nhiên | schema tạm ngẫu nhiên, **cùng cơ chế** |
| `dbtools seed` | `docker compose run --rm dbtools` | `go run ./cmd/dbtool seed` |
| `APP_ENV` | development | development |
| Reset dữ liệu | không | không |

Cơ chế cách ly là **giống nhau**, không phải xấu xa: `internal/testdb` tạo một schema ngẫu nhiên
cho mỗi test, chạy migration vào schema đó, và `DROP` nó khi xong. Nó không bao giờ chạm
`public`, nên chạy integration test không tiêu thụ hàng demo — đó là điều CI đã khẳng định và
giữ nguyên được.

### Hai lỗi flake tìm thấy khi chạy đồng thời

Hai test từng fail **một lần trong sáu lần chạy** khi Vitest chạy song song với toàn bộ Go race
suite trên cùng máy. Cả hai là lỗi của **test**, không phải của ứng dụng, và cả hai đã sửa tận
gốc thay vì nới thời gian chờ:

1. `ProductDetailPage › copies a canonical SKU` — helper chờ **heading** rồi dùng **bảng**. Header
   vẽ trước bảng, nên trên máy rảnh assertion chạy sau khi bảng đã có; trên máy tải thì không.
   Sửa: chờ chính bảng mà test phụ thuộc vào.
2. `SyncPage › re-reads the rows when the dispatcher publishes` — hai `waitFor` **tuần tự**, và lần
   re-read làm bảng quay về trạng thái loading một khoảnh khắc, gỡ luôn đoạn văn bên dưới. Sửa:
   gộp hai điều kiện vào **một** lần poll.

Thêm vào đó `vite.config.ts` đặt `testTimeout: 20000` thay vì mặc định 5s. Ngưỡng 5s là ngân sách
cho máy rảnh, còn các test này render trọn Seller App. Nới ngưỡng **không** làm một test treo đạt:
một test treo vẫn cháy hết ngân sách rồi vẫn fail.

Sau khi sửa: **6 lần chạy liên tiếp 322/322 xanh**, trong đó có lần chạy song song với toàn bộ
Go race suite.

### Hệ quả phải nói thẳng

Các bằng chứng dưới đây **đo trên PostgreSQL native, không phải trong container**:

- `go test -race -tags=integration ./...` → 17/17 package xanh
- `scripts/smoke*.mjs` → 8/8 PASS, chạy cả trực tiếp và qua proxy `5173`
- Playwright desktop + mobile → 34/34 xanh
- `sqlc generate` không đổi file nào (drift = 0); `npm run api:generate` không đổi client

Những gì **chưa** được chứng minh ở đây và chỉ CI mới chứng minh được:

| Việc | Vì sao chưa có bằng chứng ở đây |
|---|---|
| `docker compose config --quiet` | không có `docker` |
| `docker compose up --build -d --wait` | không có daemon |
| Build image `api` và `web` từ Dockerfile | cần daemon |
| Smoke qua network container thật | cần daemon |

Đây không phải lý do để bỏ qua: CI chạy đúng những việc đó trên mỗi lần đẩy branch. Nó là lý do
để **không ghi trong báo cáo rằng stack Compose đã chạy**.

## Thứ tự chạy smoke, và vì sao `smoke-inventory` cần chạy trước

`scripts/smoke-inventory.mjs` tự ghi trong đầu file: *"Requires explicit pristine demo seed.
Does not insert, reset or modify data."* Nó kiểm `on_hand` bằng **đúng số seed** (5/10/7/3 cho bốn
SKU `SHOE-001-*`), vì đó là hợp đồng của nó: đọc đúng số mà seed đặt ra.

Năm script smoke ghi còn lại **cố ý tiêu thụ** tồn demo. Chạy chúng trước rồi chạy
`smoke-inventory` sẽ FAIL — không phải vì hỏng, mà vì database không còn ở trạng thái seed. Đó là
hệ quả đúng đắn của việc smoke tiêu thụ hàng thật thay vì sửa dữ liệu để ép xanh.

Thứ tự đúng trên máy cục bộ:

```bash
# 1. Đọc: cần đúng số seed
node scripts/smoke-inventory.mjs

# 2. Ghi: cố ý tiêu thụ, không reset gì
ALLOW_INVENTORY_WRITES=1 node scripts/smoke-reservations.mjs
ALLOW_INVENTORY_WRITES=1 node scripts/smoke-orders.mjs
node scripts/smoke-sync.mjs
node scripts/smoke-analytics.mjs
node scripts/smoke-variants.mjs
node scripts/smoke-import.mjs
```

CI làm đúng thứ tự này: `dbtools seed` ngay trước, rồi `smoke-inventory`, rồi mới tới các
script ghi.

Muốn chạy lại `smoke-inventory` sau khi đã tiêu thụ thì phải trả tồn demo về số seed:

```bash
cd apps/api && go run ./cmd/dbtool reset-demo-stock --confirm-destructive
```

Lệnh này **từ chối chạy ngoài dev/test** và bắt buộc `--confirm-destructive`. Nó là con dao có
chốt, không phải cách lách test: nó đặt `on_hand` về đúng số seed và không đụng vào đơn hàng đã
bán thật.

## Tranh chấp đồng thời

`evidence/concurrency-summary.json` là bản tổng hợp từ log thô, không phải từ nhãn trạng thái:

```json
{
  "allGoTests":      { "lastUnitRaces": 50,  "rollbackRaces": 2,  "passesIncludingSubtests": 582 },
  "repeatedContention": { "lastUnitRaces": 250, "rollbackRaces": 10, "passesIncludingSubtests": 30 }
}
```

Mỗi dòng tranh chấp được kiểm là có **hai PostgreSQL backend PID khác nhau** và kết quả
`200/409` với `reserved=1 ats=0 reservations=1 commands=1`. Đây là hai HTTP server thật, hai
session PostgreSQL thật, có chờ khoá thật — không phải mô phỏng bằng `sync.Mutex`.

### Nhiều kênh tranh cùng lượng tồn khan hiếm

`internal/modules/syncing/contention_integration_test.go` trả lời câu hỏi vượt tồn:

- `TestSeveralChannelsRacingForTheSameScarceStockNeverOversell` — 4 kênh mô phỏng, **3 đơn vị
  tồn**, 4 writer cùng xuất phát từ một barrier, mỗi writer một idempotency key khác nhau. Đọc
  lại `on_hand`/`reserved`/số hold từ database sau khi tất cả kết thúc. Chạy `-count=20` đều xanh.
- `TestConfirmingUnderContentionNeverSellsMoreThanOnHand` — 6 writer tranh **1 đơn vị cuối**,
  rồi confirm và replay confirm. `on_hand` về 0, `reserved` về 0, và đúng **1** hold
  `CONFIRMED`.

Phép đo là số đơn vị thực sự rời kệ, đếm từ `reservations WHERE status='CONFIRMED'` chứ không
phải từ số dòng `inventory_commands` — đếm số dòng lệnh là đếm số lần **thử**, và sẽ gọi lần
phát lại là lần bán thứ hai dù tồn không hề động.

## Node

Máy này chạy Node `v22.23.2`, trong khi `apps/seller/package.json` khai báo `>=24 <25`. Cổng
typecheck, Vitest, build, Playwright và `api:generate` đều chạy được và xanh trên 22. CI chạy
trên bản Node mà `package.json` yêu cầu. Sự lệch này được ghi ở đây thay vì bị bỏ qua.

## Thứ chưa chạy ở bất kỳ đâu

| Việc | Lý do |
|---|---|
| Build native iOS | cần macOS + Xcode; máy này là Linux |
| Build native Android | cần Android SDK/Gradle, không có ở đây |
| Gọi API marketplace thật | Issue #2, chưa có quyền Development Shop |
| Gọi nhà cung cấp mô hình | chưa có quyền truy cập |

Bốn dòng cuối là điều kiện bên ngoài. Trong khi chúng chưa được đáp ứng, hệ thống báo đúng sự
thật thay vì giả vờ: `marketplace_connected=false`, `ai_ready=false`,
`reason: no_ai_provider_configured`.