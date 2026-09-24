# Database — mốc schema/read 24/09/2026

Đã có `00001_inventory.sql`, query sqlc và seed bốn SKU. Chỉ có **GET tồn**; reserve/confirm và các bảng order/reservation chưa triển khai. Xem [schema](../../../docs/specs/inventory-schema.md) và [vòng đời](../../../docs/specs/inventory-lifecycle.md).

## Cách chạy ít cài đặt nhất

Tại root repo, sau `node scripts/setup.mjs`:

```powershell
docker compose up --build -d --wait
docker compose run --rm dbtools status
docker compose run --rm dbtools seed
node scripts/smoke-inventory.mjs
```

Compose dev có job migration riêng, phải thành công rồi API mới khởi động. Binary API **không auto-migrate**. Seed là lệnh riêng, chỉ dev/test, chạy lặp không đặt lại số lượng đã thay đổi. Smoke kỳ vọng dữ liệu demo gốc; nếu bạn đã thay tồn, script có thể báo lệch đúng thiết kế, không xóa dữ liệu để ép test pass.

## Công cụ trên máy phát triển

Go theo `go.mod`, goose v3.27.3, sqlc v1.31.1:

```powershell
go install github.com/pressly/goose/v3/cmd/goose@v3.27.3
go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
node scripts/db.mjs up
node scripts/db.mjs seed
node scripts/db.mjs status
cd apps/api
sqlc generate
```

`goose` phải nằm trong PATH hoặc đặt `GOOSE_BIN`. Script Node đọc root `.env`, không in mật khẩu. `dbtool` truyền DSN qua environment cho goose, không đặt password trong command arguments. Trên CI và image dùng các build tag loại driver không dùng; runtime API không kéo toàn bộ driver migration vào go.mod.

Commit SQL nguồn và mã Go sinh trong `internal/platform/dbgen`; không sửa tay generated code. Khi đổi query/schema, chạy `sqlc generate`, test PostgreSQL rồi kiểm git diff. Migration đã phát hành không sửa ngược; thêm file mới có số thứ tự tăng dần.

## Thử đảo migration — chỉ database dùng thử

```powershell
docker compose stop api web
docker compose run --rm dbtools down --confirm-destructive
docker compose run --rm dbtools up
docker compose run --rm dbtools seed
docker compose up -d --wait
```

**DOWN 00001 XÓA DỮ LIỆU ba bảng.** Chỉ dùng trên database disposable đã biết rõ, hoặc có backup/restore đã xác minh. CLI từ chối production và yêu cầu cờ xác nhận. Up sau down chỉ dựng lại schema; seed chỉ tạo lại mẫu, **không phải khôi phục dữ liệu đã mất**. Không dùng `docker compose down -v` để chữa lỗi mật khẩu hay migration.

## Quy trình phục hồi dữ liệu thật

Trước migration, dừng các writer, dùng pg_dump định dạng custom và lưu backup ngoài volume DB; ghi app/schema version. Nếu lỗi SQL trong một migration transaction, goose rollback DDL và không đánh version đã áp dụng; kiểm trạng thái trước khi chạy lại. Nếu cần phục hồi sau migration đã commit, tạo database mới, pg_restore backup vào đó, kiểm count/balance/constraint và API, sau đó mới đổi cấu hình trỏ sang DB phục hồi. Giữ nguyên DB cũ để điều tra. Không restore đè hoặc down dữ liệu production trong script tự động.

Bộ test tích hợp chạy up/down/up và migration có DDL rồi cố ý lỗi chia cho 0, xác minh DDL/version/dữ liệu cũ được rollback. Đây là kiểm phục hồi migration trong DB test, **chưa phải nghiệm thu backup/restore production** (mốc 25/11).

## An toàn test

`go test -race -tags=integration ./...` yêu cầu `APP_ENV=test`, `DB_*`, goose và quyền tạo schema. Mỗi test mới dùng schema ngẫu nhiên `datt_test_*`, tự dọn đúng schema đó. Không chạy với thông tin production; không dùng mock/SQLite thay PostgreSQL. Test kết nối cũ vẫn giữ; test mới kiểm schema/seed/read/constraint và rollback.
