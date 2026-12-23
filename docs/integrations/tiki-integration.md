# Kết nối Tiki

OctoFlow kết nối một gian hàng Tiki bằng app nội bộ (In-house App). Mọi thao tác ghi đều tắt mặc định và phải bật riêng.

## 1. Làm được gì

| Khả năng | Trạng thái | Ghi chú |
|---|---|---|
| Kết nối và kiểm tra gian hàng | Đã có | Token được mã hóa và tự gia hạn trước khi hết hạn |
| Đọc danh mục, ghép SKU | Đã có | Ghép theo mã SKU chính xác, xem trước rồi mới xác nhận |
| Tạo sản phẩm, theo dõi duyệt, bật hoặc tắt bán | Đã có | Từ 1 đến 50 SKU mỗi lần, một kho của người bán, tồn ban đầu bằng 0 |
| Đồng bộ giá | Đã có | Từng SKU, có đọc lại |
| Ghi tồn | Đã có | Theo kế hoạch phân bổ, một kho đã xác minh, có đọc lại |
| Nhận đơn | Đã có | Qua hàng đợi sự kiện của Tiki, có đọc bù đơn cũ |
| Ghi trạng thái đơn lên Tiki | Chưa có | Xác nhận và giao đơn làm trên Seller Center |
| Hàng do Tiki giữ và giao (FBT) | Chưa hỗ trợ | Hệ thống chặn tạo sản phẩm theo mô hình này |

Ngày 23/12/2026, SKU HM-634426-WHITE được đổi từ 12 xuống 1 chiếc trên Tiki theo kế hoạch đã duyệt và đọc lại khớp. Lần thử đó không có đơn của khách.

## 2. Chuẩn bị

1. Tạo In-house App trên [Tiki Open Platform](https://open.tiki.vn/docs/docs/current/getting-started/register-an-application/) và kết nối app với gian hàng trong Seller Center.
2. Chọn kiểu xác thực **Basic Header** (`client_secret_basic`). Hệ thống không dùng kiểu khác.
3. Điền cấu hình vào `.env` ở máy chủ. Không đưa khóa vào trình duyệt hoặc Git.
4. Chạy hết migration, khởi động lại API. Đăng nhập bằng quản trị viên, vào **Kênh bán → Tiki** để kết nối.

| Biến | Ý nghĩa |
|---|---|
| `TIKI_ENABLED` | Bật kết nối. Cần đủ bốn biến bên dưới |
| `TIKI_CLIENT_ID`, `TIKI_CLIENT_SECRET` | Thông tin app |
| `TIKI_EXPECTED_SELLER_ID` | Mã gian hàng được phép kết nối. Mã khác bị từ chối |
| `TIKI_TOKEN_ENCRYPTION_KEY` | 32 byte ngẫu nhiên, mã hóa base64url không có dấu `=` |
| `TIKI_MEDIA_PUBLIC_URL` | Địa chỉ HTTPS công khai để Tiki tải ảnh sản phẩm. Để trống thì dùng địa chỉ trong `SHOPIFY_WEBHOOK_PUBLIC_URL` |
| `TIKI_ORDER_IMPORT_ENABLED` | Cho phép nhận đơn |
| `TIKI_QUEUE_CONSUME_ENABLED` | Cho phép đọc hàng đợi sự kiện. Cần bật nhận đơn trước |
| `TIKI_WRITE_ENABLED` | Cờ ghi chung. Phải bật kèm ít nhất một cờ ghi cụ thể |
| `TIKI_PRODUCT_WRITE_ENABLED` | Tạo sản phẩm, bật hoặc tắt bán |
| `TIKI_PRICE_WRITE_ENABLED` | Cập nhật giá |
| `TIKI_INVENTORY_WRITE_ENABLED` | Cập nhật tồn. Cần bật cả nhận đơn và đọc hàng đợi |
| `TIKI_ORDER_WRITE_ENABLED` | Phải để `false`. API từ chối khởi động nếu bật |

Nếu các cờ không khớp nhau, API báo lỗi cấu hình và không khởi động.

## 3. Giới hạn

- Một cửa hàng OctoFlow, một gian hàng Tiki, một kênh. Có từ hai cửa hàng trở lên thì hệ thống trả lỗi `TIKI_SINGLE_SHOP_REQUIRED`.
- Kết nối gọi API thật của Tiki, không có môi trường thử riêng.
- Đọc danh mục tối đa 200 trang hoặc 10.000 sản phẩm. Đọc chưa đủ thì không ghép.
- Mỗi lần gọi API chờ tối đa 15 giây. Lệnh đọc được thử lại có giới hạn. Lệnh ghi không rõ kết quả được đối soát, không gửi lại ngay.

## 4. Ghép SKU

1. Mở danh mục Tiki, bấm xem trước. Hệ thống ghép khi mã `original_sku` trên Tiki trùng đúng một SKU đang dùng trong OctoFlow. Không ghép theo tên.
2. Kiểm tra danh sách rồi xác nhận. Hệ thống đọc lại danh mục và từng SKU. Nếu dữ liệu đã đổi so với bản xem trước, thao tác bị hủy và không ghi gì.
3. SKU mới ghép chưa tham gia phân bổ tồn. Việc ghép không làm thay đổi kho.

## 5. Đăng sản phẩm

Biểu mẫu Tiki lấy sẵn tên, mô tả, giá, số đo và ảnh từ sản phẩm trong OctoFlow. Người bán chọn ngành hàng, kho lấy hàng, mô hình vận hành và điền các thuộc tính còn thiếu.

- Các SKU khác màu hoặc cỡ trở thành lựa chọn trên Tiki, tối đa hai nhóm. Thiếu giá trị hoặc trùng tổ hợp thì bị chặn.
- Thương hiệu mặc định là OEM. Ngành hàng yêu cầu giấy tờ thì người bán phải tự cung cấp địa chỉ tài liệu.
- Ảnh JPG hoặc PNG, tối đa 12 ảnh. Cạnh ngắn dưới 500 px được phóng to khi gửi, ảnh gốc giữ nguyên.
- Sản phẩm được tạo ở trạng thái tắt bán, tồn bằng 0. Sau khi Tiki duyệt và hệ thống đọc lại đủ mọi SKU, người bán mới bật bán.
- Khi yêu cầu tạo không rõ kết quả, hệ thống tra cứu trạng thái, không tạo lần hai.

**Ảnh khi chạy trên máy cá nhân.** Tiki cần tải ảnh qua HTTPS công khai. Chạy hai lệnh sau ở hai cửa sổ:

```powershell
node scripts/tiki-media-gateway.mjs
cloudflared tunnel --no-autoupdate --protocol http2 --url http://127.0.0.1:5187
```

Đặt địa chỉ HTTPS vừa nhận vào `TIKI_MEDIA_PUBLIC_URL` rồi chạy `docker compose up -d --no-deps api web`. Cổng này chỉ cho tải ảnh qua đường dẫn có chữ ký và hết hạn sau 48 giờ. Không mở đường hầm tới cổng API 8080. Địa chỉ thay đổi mỗi lần chạy lại đường hầm.

**Khi Tiki trả lỗi 403.** Hệ thống kiểm tra lại danh tính gian hàng. Nếu danh tính vẫn đúng, lỗi là `TIKI_PERMISSION_DENIED` và kết nối được giữ. Nếu chỉ thiếu quyền đọc yêu cầu giấy tờ, biểu mẫu vẫn dùng được nhưng chưa cho gửi, vì chưa biết ngành hàng có cần giấy tờ hay không.

## 6. Ghi tồn

1. Quản trị viên xác minh kho của từng SKU đã ghép.
2. Kế hoạch phân bổ quyết định số lượng cho Tiki.
3. Hệ thống đọc tồn hiện tại, gửi `PUT /integration/v2.1/products/updateSku` với đúng kho đã xác minh, rồi đọc lại.

Lần ghi bị chặn khi SKU có nhiều kho, Tiki đang giữ hàng cho đơn, mã sản phẩm không khớp hoặc kết nối đã đổi từ lúc xác minh kho. Mỗi lệnh ghi được lưu lại, lệnh trùng không gửi lần hai.

## 7. Nhận đơn

1. Tạo sẵn hàng đợi trên Tiki với hai loại sự kiện `ORDER_CREATED_SUCCESSFULLY` và `ORDER_STATUS_UPDATED`. OctoFlow không tự tạo hàng đợi.
2. Quản trị viên nhập mã hàng đợi trong màn kênh Tiki rồi phê duyệt. Hệ thống kiểm tra hàng đợi đang hoạt động và đủ hai loại sự kiện.
3. Hệ thống lưu cả lô sự kiện trước khi xác nhận với Tiki, sau đó đọc chi tiết từng đơn và đưa vào OctoFlow. Đơn trùng không trừ tồn lần hai.

- Đơn ở trạng thái `queueing` hoặc `cho_in` được nhận là **Mới đặt**. Chỉ chuyển sang **Đã xác nhận** khi mọi dòng hàng đã được người bán xác nhận trên Tiki.
- Đơn thiếu SKU ghép hoặc trạng thái không rõ được giữ ở danh sách cần xử lý. Sửa xong thì bấm thử lại.
- Có thể đọc bù đơn cũ theo khoảng thời gian.

## 8. API nội bộ

Các đường dẫn dưới đây bắt đầu bằng `/api/v1`. Lệnh ghi cần quyền quản trị viên và mã CSRF.

| Phương thức | Đường dẫn | Tác dụng |
|---|---|---|
| GET | `/integrations/tiki/status` | Trạng thái kết nối |
| POST | `/integrations/tiki/connect` | Kết nối gian hàng |
| POST | `/channels/{channelId}/tiki/verify` | Kiểm tra lại kết nối |
| POST | `/channels/{channelId}/tiki/disconnect` | Ngắt kết nối |
| GET | `/channels/{channelId}/tiki/products` | Danh mục trên Tiki |
| GET | `/channels/{channelId}/tiki/publication-options` | Ngành hàng, thuộc tính, kho, mô hình vận hành |
| POST | `/channels/{channelId}/tiki/mappings/preview` | Xem trước ghép SKU |
| POST | `/channels/{channelId}/tiki/mappings/import` | Xác nhận ghép SKU |
| POST | `/channels/{channelId}/tiki/listings/{listingId}/verify-inventory` | Xác minh kho của SKU |
| GET | `/channels/{channelId}/tiki/orders` | Tình trạng nhận đơn |
| POST | `/channels/{channelId}/tiki/orders/configure` | Phê duyệt hàng đợi |
| POST | `/channels/{channelId}/tiki/orders/backfill` | Đọc bù đơn cũ |

Tạo sản phẩm, đồng bộ giá và phân bổ tồn dùng chung đường dẫn với các kênh khác.

## 9. Mã nguồn và kiểm thử

Mã nằm trong [apps/api/internal/modules/tiki](../../apps/api/internal/modules/tiki). Các bảng riêng của Tiki được tạo từ migration `00113` đến `00120`.

```powershell
cd apps/api
go test ./internal/modules/tiki
go test -tags=integration ./internal/modules/tiki   # cần PostgreSQL thử nghiệm
```

Kiểm thử dùng phản hồi giả lập, không gọi Tiki.

Tài liệu của Tiki: [xác thực](https://open.tiki.vn/docs/docs/current/oauth-2-0/auth-flows/client-credentials/), [sản phẩm](https://open.tiki.vn/docs/docs/current/api-references/product-api/), [tạo sản phẩm](https://open.tiki.vn/docs/docs/current/guides/products/create-new-product-request/), [đơn hàng](https://open.tiki.vn/docs/docs/current/api-references/order-api-v2/), [hàng đợi sự kiện](https://open.tiki.vn/docs/docs/current/guides/event-queues/event-queue-for-in-house-app/), [trạng thái đơn](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-status-v2/).
