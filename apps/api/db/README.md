# Cơ sở dữ liệu

OctoFlow dùng PostgreSQL 17. Toàn bộ schema được tạo bằng các file migration trong [migrations](migrations), chạy bằng goose. Bản hiện tại đi từ `00001` đến `00161`, gồm 160 file, không có số `00053`.

| Nhóm dữ liệu | Bảng tiêu biểu |
|---|---|
| Tài khoản | `users`, phiên đăng nhập |
| Danh mục | `products`, `product_variants`, `product_media` |
| Kho | `inventory_balances`, sổ biến động, phiếu nhập, giữ hàng |
| Bán hàng | `orders`, `order_items`, trả hàng |
| Kênh bán | `channels`, `channel_listings`, bảng riêng của từng kênh |
| Đồng bộ | sự kiện outbox, việc cần chạy, kế hoạch phân bổ, bằng chứng đọc lại |
| AI | dự báo theo kỳ, `ai_sku_mode_decisions`, cài đặt AI |

Đặc tả ban đầu của phần kho: [schema](../../../docs/specs/inventory-schema.md) và [vòng đời tồn](../../../docs/specs/inventory-lifecycle.md).

## Chạy bằng Docker

Tại thư mục gốc, sau `node scripts/setup.mjs`:

```powershell
docker compose up --build -d --wait
docker compose run --rm dbtools status
docker compose run --rm dbtools seed
```

Compose có job `migrate` riêng, chạy xong thì API mới khởi động. API **không tự chạy migration**. Lệnh `seed` thêm sản phẩm mẫu với tồn bằng 0, chỉ chạy ở môi trường dev/test. Chạy lại không đặt lại dữ liệu đã đổi.

## Chạy trên máy đã cài Go

Cần Go theo `go.mod`, goose v3.27.3 và sqlc v1.31.1:

```powershell
go install github.com/pressly/goose/v3/cmd/goose@v3.27.3
go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
node scripts/db.mjs up
node scripts/db.mjs status
node scripts/db.mjs seed
```

`goose` phải nằm trong PATH, hoặc đặt `GOOSE_BIN`. Script đọc `.env` ở thư mục gốc và không in mật khẩu.

Các lệnh khác của `dbtool`, chạy từ `apps/api` sau khi đặt `APP_ENV` và các biến `DB_*`:

| Lệnh | Tác dụng |
|---|---|
| `go run ./cmd/dbtool create-user EMAIL ADMIN` | Tạo tài khoản, mật khẩu lấy từ biến `AUTH_PASSWORD` (tối thiểu 12 ký tự) |
| `go run ./cmd/dbtool seed-hm` | Thêm danh mục H&M gồm 120 sản phẩm, 183 biến thể, tồn bằng 0 |
| `go run ./cmd/dbtool init-hm-demo` | Tạo cửa hàng demo H&M đủ lịch sử bán, tồn và hai kênh mô phỏng. Cần database riêng, xem [hướng dẫn chạy phần AI](../../../docs/ai/RUN_LOCAL.md) |

Lệnh cũ `seed-channels` không còn chạy được với schema hiện tại. Kênh thật được tạo khi kết nối trong màn **Kênh bán**.

## Khi sửa schema hoặc câu truy vấn

1. Thêm file migration mới có số tăng dần. Không sửa file đã phát hành.
2. Sửa câu SQL trong [queries](queries), chạy `sqlc generate` từ `apps/api`. Không sửa tay mã sinh ra trong `internal/platform/dbgen`.
3. Chạy test với PostgreSQL rồi mới commit cả SQL và mã sinh.

## Lùi migration

```powershell
docker compose run --rm dbtools down --confirm-destructive
```

Lệnh này lùi **một** migration và có thể xóa dữ liệu của phần đó. Chỉ dùng trên database thử nghiệm. Lệnh từ chối chạy ở production. Một số migration từ chối lùi khi bảng liên quan đã có dữ liệu. Không dùng `docker compose down -v` để chữa lỗi mật khẩu hay migration vì lệnh đó xóa toàn bộ dữ liệu.

## Sao lưu và phục hồi

Trước khi chạy migration trên dữ liệu cần giữ, dừng API rồi sao lưu bằng `pg_dump` định dạng custom, lưu ngoài volume của database. Nếu một migration lỗi giữa chừng, goose hoàn tác migration đó. Kiểm tra `status` trước khi chạy lại.

Để phục hồi, tạo database mới, dùng `pg_restore` đưa bản sao lưu vào, kiểm tra số liệu rồi mới trỏ ứng dụng sang. Giữ database cũ để đối chiếu.

## Kiểm thử

`go test -tags=integration ./...` cần `APP_ENV=test`, các biến `DB_*`, goose và quyền tạo schema. Mỗi test tạo một schema tạm `datt_test_*` rồi tự xóa đúng schema đó. Không chạy với database thật.
