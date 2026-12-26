# Hướng dẫn AI-03: đối chiếu và ghép sản phẩm giữa các kênh

## Test AI-03 trên Docker Desktop

Máy đã cấu hình AI-03 chỉ cần chạy `docker compose up` ở thư mục gốc. Mở
[AI → Đối chiếu sản phẩm](http://localhost:5173/ai?section=listing-review),
đăng nhập Seller, chọn shop, kênh và khoảng thời gian rồi tạo phiên quét.
Shop cần có kết nối hợp lệ trong **Kênh bán**. Stack dùng lại dữ liệu và cấu
hình kênh trong `.env`, bao gồm các quyền ghi đã bật. Hãy dùng shop thử nghiệm.
Lệnh khởi động chạy migration, không tự tạo đơn, tạo phiên quét hoặc reset kho.

Trên máy khác, chuẩn bị trước ba thư mục mô hình cục bộ dưới
`apps/ai/data/sku_matching/` (không nằm trong Git) rồi cấu hình một lần bằng
`node scripts/setup.mjs --ai03`. Các thư mục mặc định là `pair-v1-calibrated-b`,
`retrieval-v1-final-index-a` và `models/minilm-e8f8c211226b`. Có thể thay bằng
đường dẫn tuyệt đối qua `SKU_MATCHER_MODEL_ROOT`, `SKU_MATCHER_INDEX_ROOT` và
`SKU_MATCHER_TEXT_MODEL_ROOT`. Script tạo khóa nội bộ trong `.env` và chọn
`compose.yaml` cùng `compose.ai03.yaml`. Compose chạy mô hình ghép (M2b)
trong dịch vụ `forecast` trên mạng riêng, không cần mở cổng 8092 hoặc cài Python
trên máy chủ.

Nếu muốn cấp quyền trên máy phát triển, dùng
`node scripts/setup.mjs --ai03 --grant-single-admin`. Mỗi lần khởi động,
`ai03-access` chỉ thêm quyền còn thiếu khi có đúng một shop và một ADMIN
đang hoạt động. Không nâng quyền chỉ xem, không khôi phục quyền đã thu hồi.
Đặt `AI03_GRANT_SINGLE_ADMIN=false` trong `.env` để dừng cấp tự động.
Khi bật AI-03, trang **Đơn hàng** chỉ mở cho tài khoản đã được cấp cửa hàng. Tài khoản STAFF cũng cần được cấp.
Nếu có nhiều ADMIN hoặc có STAFF, cần [cấp quyền cụ thể](../../apps/api/internal/modules/onboarding/SESSION-API.md).

Kiểm tra bằng `docker compose ps -a` và `docker compose logs ai03-access forecast`.
`migrate` và `ai03-access` kết thúc với mã 0 là bình thường. API chờ M2b sẵn sàng.
Nếu `forecast` báo unhealthy, kiểm tra ba thư mục, tài nguyên Docker và log trước
khi khởi động lại. Dùng `docker compose -f compose.yaml up` để chạy bản cơ sở.
M2b đưa ra gợi ý cần người bán xác nhận. Chuyển giao tồn thực vẫn bị chặn
khi thiếu bộ điều khiển checkout của sàn.

## AI-03: quét sản phẩm và kiểm tra đơn riêng

Trong **Trợ lý AI → Đối chiếu sản phẩm**, gian hàng OctoFlow duy nhất có quyền
được chọn tự động. Chọn tài khoản kênh rồi quét sản phẩm; không cần ngày đơn.
Danh mục đọc đủ vẫn đối chiếu được nếu một luồng đơn cũ gặp lỗi.

Mở **Đơn hàng liên quan**, chọn sản phẩm/biến thể và tài khoản, rồi chọn khoảng
ngày để đọc xem trước. Kết quả này không nhập lịch sử hoặc cấp quyền đồng bộ.
Các phiên cũ có khoảng đơn vẫn giữ lịch sử và bước xác nhận vận hành riêng.
Migration 142 và [hợp đồng kiểm tra đơn](../../apps/api/internal/modules/onboarding/RELATED-ORDERS-API.md)
phân biệt rõ catalog readiness, preview pagination và order/cutover coverage.

## Sau khi ghép sản phẩm mới

Trong **Kiểm tra và ghép**, chọn bản đăng cùng màu và cỡ. Nếu giá khác nhau,
chọn **Giá trong OctoFlow** cho từng biến thể. Giá mặc định lấy từ kênh mẫu.
Kiểm tra nguồn giá trước khi xác nhận. Giá riêng của từng kênh được giữ nguyên.

Sau khi nhập, sản phẩm mới ở trạng thái **Bản nháp**, mỗi biến thể mới có tồn
ban đầu bằng 0. Một đôi giày có thể được đăng trên nhiều kênh nên cộng tồn các
kênh có thể đếm trùng. Kiểm kê theo mã hàng và đối chiếu đơn đang giữ trước
khi phân bổ. Chuyển sản phẩm sang **Đang bán** trong OctoFlow không tự bật
đồng bộ với các kênh đã ghép.

Từ kết quả nhập, chọn **Thêm ảnh** để xem ảnh từ kênh mẫu hoặc chọn tệp trên
thiết bị. Chọn ảnh rồi tải lên để lưu vào thư viện. Máy chủ chỉ lấy ảnh JPEG
hoặc PNG từ các tên miền trong `ONBOARDING_IMAGE_HOSTS`. Mặc định danh sách
trống. Xem [quy tắc lấy ảnh và giá](../../apps/api/internal/modules/onboarding/CATALOG-API.md).

Mở sản phẩm đã nhập và chọn **Hoàn thiện sản phẩm → Kiểm kê và đồng bộ**.
Nhập số đếm thật từng cỡ và số muốn bán trên từng bản đăng. Số liệu thử trên
màn hình chưa thay đổi kho. Chọn khoảng đọc đơn rồi kiểm tra phân bổ sau khi
các tài khoản đã đọc đủ. Kết thúc phiên quét cũ sẽ dừng đối chiếu trong phiên đó.
Chỉ xác nhận chuyển giao khi đã kiểm tra đơn mở, kho và số lượng trên từng kênh.
Đồng bộ thật cần [dịch vụ kiểm soát nhận đơn](../../apps/api/internal/modules/onboarding/HANDOFF-API.md).
Docker mặc định chưa có dịch vụ này.
