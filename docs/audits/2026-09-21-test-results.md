# Bằng chứng chạy bản nền — 21/09/2026

## Lượt kiểm chứng nền đã quan sát

Run: https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform/actions/runs/35578120048

Commit đầu vào: `00cffbd0654a9d7edeac916b72d53c704445e97c`. Job `verify` và job ghi lockfile đều **success**. Commit ghi lockfile/định dạng: `98e01cc561f37c819c7578a56be1bc5bd4fcf531`.

- Go vet, build và `go test -race -tags=integration`: đạt. Log có 37 mục PASS, tính cả subtest; 4 package có test. Bao gồm kết nối PostgreSQL thật, route, CORS và kiểm lỗi không rò rỉ thông tin.
- Vitest: 9 test đạt ở lượt này. TypeScript và Vite production build đạt.
- Docker Compose: build/start API, PostgreSQL và nginx/web đạt; smoke API trực tiếp và qua web proxy đạt.
- Playwright: 4 test đạt trên Chromium desktop và mobile viewport. Có ảnh chụp từ browser chạy thật trong artifact.
- Audit npm ban đầu phát hiện chuỗi UUID có cảnh báo; được xử lý ở commit tiếp theo, xem `docs/DEPENDENCIES.md` và run tương ứng. Không ghi lượt audit ban đầu là sạch.

Artifact `foundation-evidence` lưu toolchain, test, smoke, ảnh và source ZIP không chứa `.env`. Thời hạn artifact trên GitHub hữu hạn; cần lưu bản bàn giao khi hoàn tất. Link run mới nhất trên trang Actions là nguồn trạng thái của các commit sau đó, không suy kết quả từ file này.

## Không được suy diễn

Test kết nối database không chứng minh chống oversell. Unit test số ID của xcode không chứng minh iOS đã build. Mobile viewport không phải APK/iOS. PowerShell helper có mã nguồn nhưng chưa được chạy trên máy Windows trong môi trường soạn code. Hôm nay chỉ nghiệm thu nền dự án của Hoàng; các nghiệp vụ tồn kho và công việc của Huy giữ đúng lịch.
