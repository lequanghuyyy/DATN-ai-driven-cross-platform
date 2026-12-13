# Onboarding identity rules 1.0.1

Thư viện thuần của AI03-03: NormalizeSnapshot, ComparePair và CompareGroup. Go thực thi độc lập với Python; không gọi Python hoặc tin điểm AI để bỏ qua conflict. Không có route, DB repository hoặc transaction trong package hiện tại.

Hợp đồng evidence, policy và giới hạn ở [NORMALIZATION.md](../../../../ai/sku_matching/NORMALIZATION.md). Fixture chung tại root `docs/ai/listing-allocation/ai03/normalization/fixtures-v1.json`. Version này chuẩn bị gate thuộc tính cho task 15, chưa cung cấp phiên/quyền/allowlist/revision hoặc lệnh duyệt.

Tại apps/api, chạy `go test -count=1 ./internal/modules/onboarding ./cmd/variantcheck`. Công cụ offline `go run ./cmd/variantcheck --input <batch.json>` đọc batch version 1.0.1 và xuất UTF-8 JSON. Bản sửa R1–R3 giữ dấu model, kiểm raw pack nguyên dương và đọc size title có colon/equal/system-hyphen, không nâng trust của title. Không dùng raw output dữ liệu thật làm fixture public. x/text v0.43.0 đã có trong go.mod, không thêm dependency hoặc thay toolchain.
