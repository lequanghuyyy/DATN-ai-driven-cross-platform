# Evidence: Baseline Polling

Ngày chạy: 2026-10-20. Đây là bằng chứng từ test chạy trên PostgreSQL 17 trong container Compose
`db` và schema ngẫu nhiên do `internal/testdb` tạo; không sử dụng shop thật.

## Commands

```powershell
docker compose up -d db --wait
cd apps/api
go test -count=1 ./...
go test -tags=integration -count=1 -timeout=10m ./...
```

## Observed Results

- API unit suite: PASS.
- API integration suite: PASS, gồm `internal/modules/syncing` và toàn bộ package.
- Polling allocation example: Core `H=100, R=10, B=10, version=10`, `ATS=80`; targets,
  pushed và reported là `shop-a=35`, `shop-b=25`, `pos-web=20`; tổng là `80`.
- Sale A then Polling B: Core sau sale `H=18, R=0, ATS=18, version=3`; channel B nhận target
  `9` và test ghi latency acknowledgement `59ms` trong một lần chạy cụ thể. Đây là sample test
  local, không phải benchmark đại diện.
- Contention: test bốn writer cạnh tranh ba đơn vị và sáu writer cạnh tranh đơn vị cuối đều
  giữ invariant Core không âm; confirm replay không trừ lần hai.
- Fault/mapping/version: simulator timeout được ghi failed rồi phục hồi; sandbox listing bị
  skipped; unlisted mapping không có attempt; snapshot cũ không ghi đè target/version.
- EDA parity: cùng Core snapshot và policy cho target giống Polling; khác cơ chế phát hành.

Các dòng log runtime đã quan sát có dạng:

```text
INFO inventory polling push succeeded channel=shop-b snapshot_version=3 target_quantity=9 pushed_quantity=9 reported_quantity=9 latency_ms=59
WARN inventory polling delivery failed channel=shop-a snapshot_version=1 target_quantity=25 error="simulated transport failure"
```

Hai dòng trên phản ánh output của test simulator tương ứng; số latency chỉ là phép đo local của
lần chạy đó, không được dùng làm benchmark marketplace.
