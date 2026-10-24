# Baseline Polling Và Phân Bổ Tồn Đa Kênh

## Phạm vi

Baseline này chỉ chạy với `Simulator` nội bộ. `Simulator.Channel` từ chối mọi channel có
`environment` khác `simulated`; không có HTTP adapter tới Shopee, TikTok hoặc Lazada.

Polling và EDA là hai chế độ loại trừ nhau trong một lượt thực nghiệm:

```text
INVENTORY_SYNC_MODE=eda       # dispatcher transactional outbox
INVENTORY_SYNC_MODE=polling   # Poller đọc snapshot định kỳ
INVENTORY_SYNC_MODE=disabled  # không chạy worker đồng bộ
```

Polling được cấu hình bằng `POLL_INTERVAL`, mặc định `5s`. Policy được cấu hình bằng
`INVENTORY_ALLOCATION_WEIGHTS`, dạng `channel_code=weight` phân tách bởi dấu phẩy. Cấu hình
rỗng chia đều cho các listing hợp lệ của SKU. Server chỉ khởi động một worker theo mode, vì
chạy Poller và EDA cùng lúc sẽ làm thay đổi cùng listing trong một lượt benchmark.

## Luồng Một Chu Kỳ

`Poller.Step(ctx)` là hàm độc lập với ticker:

1. Đọc các row đã commit từ PostgreSQL qua `ListPollingCandidates`. Query đồng thời đọc balance,
   variant, mapping SKU, channel environment và các version.
2. Với từng variant, tính global ATS từ cùng ba cột Core.
3. Tính quota tất định bằng largest remainder theo channel code rồi listing id.
4. Ghi `target_quantity`, `target_version`, `target_at` chỉ khi version không cũ và listing còn
   hợp lệ.
5. Ghi `inventory_poll_attempts`, gọi simulator, ghi `pushed_quantity` và
   `reported_quantity`, kết quả, lỗi, timestamp và latency.
6. Nếu DB hoặc simulator lỗi, attempt được ghi `failed`; vòng worker chỉ ghi log rồi chờ tick
   tiếp theo. Context cancel dừng ticker và worker không tạo request mới.

`target_version` và `pushed_version` là guard chống ghi lùi. Lệnh update có điều kiện version;
attempt từ snapshot cũ không được ghi đè target/push mới. Retry cùng snapshot được phép khi push
trước đó thất bại.

## Chính Sách Quota

Chọn **quota allocation** làm baseline, không chọn shared-pool. Lý do là các marketplace chưa
có cơ chế phối hợp realtime đã được xác minh; quota là policy cấu hình được, tất định, dễ kiểm
chứng và tổng công bố không vượt global ATS.

Shared-pool chỉ an toàn ở phần giao dịch nếu mọi reserve/confirm đều đi qua cùng một row lock,
CHECK ngân sách và idempotency của Inventory Core. Nó không làm marketplace đã nhận snapshot cũ
tự biết giao dịch vừa xảy ra. Vì vậy gửi cùng một global ATS lên mọi kênh không phải cơ chế chống
oversell: tổng số lượng đã công bố có thể lớn hơn pool, và dữ liệu bên kênh vẫn stale.

Các số có nghĩa khác nhau:

| Số | Nguồn và ý nghĩa |
|---|---|
| `on_hand` | Hàng vật lý trong Core |
| `reserved` | Hàng đang được giữ, chưa xác nhận bán |
| `safety_buffer` | Đệm chung của Core, không phải đệm riêng từng kênh |
| `global_ATS` | `max(0, on_hand - reserved - safety_buffer)` |
| `target_quantity` | Quota muốn công bố cho một listing |
| `pushed_quantity` | Số ATS/quota đã gửi |
| `reported_quantity` | Số simulator/kênh xác nhận đang giữ |

Với Simulator, `reported_quantity` là bản ghi read-back gần nhất để hiển thị/đối chiếu; trạng thái
remote có thẩm quyền nằm riêng trong `simulated_channel_inventory` (`actual_quantity`,
`remote_version`, `remote_revision`). Push cập nhật trạng thái remote trước, sau đó báo cáo được
ghi từ `ReadStock()`. Thao tác fault `/api/v1/channels/simulator/report` cũng sửa trạng thái
remote trước, ghi `simulator_external_adjustments`, rồi gọi read-back; nó không ghi giả trực tiếp
vào `reported_quantity`.

Periodic reconciliation dùng cùng `QuotaPolicy` và listing lease với các worker đang có. Worker
này được điều khiển độc lập bằng `RECONCILIATION_ENABLED`, `RECONCILIATION_INTERVAL` và
`RECONCILIATION_BATCH_SIZE`; mặc định tắt để không làm thay đổi phép đo Polling/EDA. Listing có
inbound event `received` hoặc `quarantined` trên channel được audit `deferred` cho tới khi luồng
đơn hàng xử lý xong.

`published_quantity` của nhiều kênh không được cộng để suy ra `on_hand`. Safety buffer được trừ
một lần trước allocation.

Ví dụ:

```text
on_hand       = 100
reserved      = 10
safety_buffer = 10
global_ATS    = 80

weights: shopee=35, tiktok=25, pos-web=20
target:  shopee=35, tiktok=25, pos-web=20
sum(target) = 80 <= global_ATS
```

Trong test integration, với cùng Core snapshot `version=10`, các giá trị thực tế là
`target/pushed/reported = 35/35/35`, `25/25/25`, `20/20/20`. Trường hợp hai channel chia đều
ATS 51 cho kết quả `26` và `25`, không phải 51 và 51.

## Sale Và Stale Inventory

Test sale mô phỏng tạo đơn từ channel A, rồi đọc Core và chạy kỳ Polling. Core chuyển từ
`on_hand=20, reserved=0, ATS=20` sang `on_hand=18, reserved=0, ATS=18, version=3`; channel B
nhận target mới `9` trong policy chia đều. Test ghi latency từ `inventory_balances.updated_at`
đến acknowledgement simulator, cùng snapshot version.

Quota không loại bỏ hoàn toàn oversell trong mọi hệ thống bất đồng bộ. Nó giới hạn tổng target
đã phân bổ trong snapshot Core, còn marketplace có thể giữ số cũ trước tick tiếp theo hoặc nhận
đơn đồng thời. Oversell trong Core vẫn được bảo vệ bởi transaction, row lock, budget CHECK và
idempotency; lỗi nhận đơn do channel stale phải được phân biệt với Core âm.

## Chạy Lại Và Bằng Chứng

Tại `apps/api`, với PostgreSQL Compose đang chạy:

```powershell
$env:APP_ENV='test'
$env:DB_HOST='127.0.0.1'
$env:DB_PORT='5432'
$env:DB_NAME='datt'
$env:DB_USER='datt'
$env:DB_PASSWORD='(mật khẩu trong .env)'
$env:DB_SSLMODE='disable'
go test -count=1 ./...
go test -tags=integration -count=1 -timeout=10m ./...
```

Test liên quan nằm tại:

- `internal/modules/syncing/allocation_test.go`: policy, buffer, ticker, stop và recovery.
- `internal/modules/syncing/syncing_integration_test.go`: quota thực trên PostgreSQL, sale A/B,
  contention, stale version, simulator fault/mapping/environment và so sánh EDA.
- `internal/modules/syncing/contention_integration_test.go`: đơn cạnh tranh, Core không âm và
  không confirm trùng.

Bản ghi kết quả lần chạy trong workspace được tóm tắt tại
`evidence/baseline-polling/README.md`. Log runtime của Poller có timestamp, channel, snapshot
version, target/pushed/reported quantity và latency.

## Runner Thực Nghiệm

Runner reset/seed/run/export chạy được bằng một lệnh:

```powershell
scripts/run-polling-experiment.ps1 -Scenario traffic -seed 42
scripts/run-polling-experiment.ps1 -Scenario stale-channel
scripts/run-polling-experiment.ps1 -Scenario traffic -mode burst -duration 6s -burst-after 4s
```

Script nạp `.env` như `verify.ps1`, ép `APP_ENV=test`, gọi `go run ./cmd/experiment` và khôi phục
environment trong `finally`. Runner từ chối chạy nếu `APP_ENV` không phải `test`, nên nó không thể
vô tình migrate/seed một database không phải đồ dùng một lần.

Mỗi lượt chạy tạo schema cô lập `datt_exp_<timestamp>_<rand>`, migrate bằng goose, seed, chạy
scenario, export bằng chứng rồi drop schema (trừ `-keep-schema`). Hai bảng chỉ dùng cho thực nghiệm
(`experiment_channel_stock`, `experiment_channel_orders`) được tạo lúc chạy trong schema cô lập, không
thêm migration cho production.

Scenario: `traffic` (normal/burst, poller nền), `a-to-b`, `contention`, `stale-channel`,
`failure-recovery`. Mỗi lượt ghi `config.json`, `manifest.json` (commit SHA, phiên bản Go/PostgreSQL,
config hash, input hash), `input.jsonl`, `orders.jsonl` (quyết định của cả kênh và Core trên cùng một
đơn), `polling-attempts.jsonl`, `inventory-snapshots.jsonl`, `channel-state.jsonl`, `summary.json`,
`run.log`, `README.md` dưới `evidence/experiments/`.

Input hash chỉ phủ payload/timing và bỏ run id, nên cùng scenario + seed + weights phải cho cùng
input hash; `summary.json` ghi `oversell` là `measured` hoặc `not_measured` (kèm lý do) để số 0 không
bị đọc thành "đã kiểm và không có".

## Giới Hạn Ngoài Phạm Vi

- Chưa có adapter marketplace thật hoặc sandbox credential; simulator không chứng minh hành vi
  rate limit/webhook/API của sàn, và mọi kênh của runner đều là `environment='simulated'`.
- Chưa thực hiện EX01 Polling so với EDA của ngày 17/11/2026; task này chỉ thêm cùng allocation
  policy và test đối chiếu target trong cùng snapshot, không phải benchmark EX01.
- Chưa có cơ chế reserve atomically trên marketplace thật; quota chỉ là baseline kiểm soát công
  bố, không phải cam kết loại bỏ mọi oversell bất đồng bộ.
