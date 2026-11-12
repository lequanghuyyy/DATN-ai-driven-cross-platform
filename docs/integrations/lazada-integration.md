# Lazada Open Platform trong OctoFlow

## Phạm vi hiện tại

Connector dành cho Seller In-house APP tại Việt Nam. OctoFlow đã có OAuth, lưu token mã hóa, refresh có khóa hàng trong PostgreSQL, đọc catalog thật, xem trước và nhập mapping từng SKU, đọc tồn từ Lazada qua `syncing.AdapterRouter`, và polling đơn qua `orders.InboundService`. Không có dữ liệu Lazada giả trong các màn hình kết nối thật.

Các thao tác **đăng sản phẩm, ghi tồn, ghi tiến trình đơn và Push webhook chưa được triển khai**. Các cờ ghi mặc định `false`; bật cờ không tự mở API ghi. UI và adapter hiển thị `BLOCKED_BY_PLATFORM_PERMISSION` cho các khả năng chưa được xác minh, và không coi enqueue là đồng bộ thành công. Cần hoàn thiện các luồng ghi và kiểm chứng trên gian hàng được cấp quyền trước khi đưa kênh vào phân bổ tồn.

## Kiến trúc và dữ liệu

- `lazada_connections` lưu seller ID, venture VN, trạng thái, capability đã kiểm chứng, hạn token và access/refresh token dạng AES-256-GCM. Khóa mã hóa đến từ môi trường, không có trong Git. Khóa hàng `FOR UPDATE` bao trọn thao tác refresh và lưu token mới để tránh refresh token rotation đồng thời.
- `lazada_oauth_states` lưu hash state ngẫu nhiên, hạn 10 phút, chỉ dùng một lần. Callback công khai chỉ nhận state hợp lệ; các lệnh quản trị yêu cầu auth, role admin và CSRF.
- `channel_listings` lưu từng Core Variant UUID với `external_product_id`, Lazada `SkuId` trong `external_variant_id`, và `SellerSku` trong `external_sku`. `lazada_listing_metadata` giữ venture, trạng thái product/SKU từ remote và lần đọc gần nhất. Không ghép bằng tên. Mapping mới có `allocation_state=excluded`, không tự gửi tồn sau OAuth hay import.
- `lazada_mapping_issues` lưu lý do SKU trùng, thiếu Core SKU, biến thể không hợp lệ hoặc xung đột mapping. Preview đọc hết catalog trong giới hạn an toàn; import đọc lại và so fingerprint trước khi ghi.
- `lazada_order_poll_checkpoints` giữ cursor bền vững. `lazada_order_receipts` và `lazada_order_item_snapshots` giữ trạng thái nhận đơn, lỗi an toàn và danh tính từng order item; không giữ payload khách hàng. Khóa định danh là channel cộng external order/item ID.
- `InventoryAdapter.ReadStock` đọc `sellableQuantity`, hoặc `quantity` cho mô hình một kho theo tài liệu Lazada, từ `/product/item/get` cho listing có danh tính đã ghép. Adapter từ chối FBL, nhiều kho, tồn bị giữ cho campaign và dữ liệu không rõ; không dùng trường `Available` làm bằng chứng sellable. `Push` và `RepairEnabled` bị chặn. Core là nguồn tồn, remote snapshot không ghi ngược vào Core.

## OAuth và cấu hình

1. Tạo Seller In-house APP tên **OctoFlow Inventory Sync** trong Lazada Developer Console. Thêm đúng seller VN vào whitelist và xin các quyền Products/Orders cần thiết. Kiểm tra trạng thái app trước khi ủy quyền.
2. Đăng ký chính xác HTTPS callback `https://<api-public-host>/api/v1/integrations/lazada/oauth/callback` trong console; đặt cùng URL vào `LAZADA_CALLBACK_URL`. Không nhận redirect tùy ý từ trình duyệt.
3. Cấu hình biến môi trường ở server, chạy migrations `00095`–`00098`, sau đó bật `LAZADA_ENABLED=true`. Đăng nhập OctoFlow bằng tài khoản admin, vào **Kênh bán → Lazada → Kết nối gian hàng**.
4. Sau callback, bấm **Kiểm tra kết nối**. OAuth thành công chỉ chứng minh token và seller identity từ token response; lần đọc `/products/get` thành công mới xác minh quyền Products API.

| Biến | Ý nghĩa |
| --- | --- |
| `LAZADA_ENABLED` | Bật connector; mặc định `false` |
| `LAZADA_APP_KEY`, `LAZADA_APP_SECRET` | Credentials server-side do Lazada cấp |
| `LAZADA_CALLBACK_URL` | HTTPS callback cố định |
| `LAZADA_COUNTRY` | `vn` |
| `LAZADA_TOKEN_ENCRYPTION_KEY` | 32 byte ngẫu nhiên, mã hóa base64url không padding; sao lưu an toàn và không đổi tùy tiện |
| `LAZADA_WRITE_ENABLED` | Cờ chuẩn bị cho thao tác ghi; mặc định `false`, hiện chưa mở ghi |
| `LAZADA_PRODUCT_WRITE_ENABLED` | Cờ sản phẩm; mặc định `false`, hiện chưa mở ghi |
| `LAZADA_ORDER_WRITE_ENABLED` | Cờ fulfillment; mặc định `false`, hiện chưa mở ghi |

Không ghi secret/token vào log, tài liệu hoặc frontend. Nếu đổi khóa token, phải thiết kế luân chuyển khóa trước; đổi trực tiếp làm token cũ không giải mã được và cần kết nối lại.

## API và luồng đang chạy

- Authorization tại `https://auth.lazada.com/oauth/authorize`; trao đổi và refresh tại `/auth/token/create`, `/auth/token/refresh`. Request ký HMAC-SHA256 trên path và tham số đã sắp xếp; gọi VN endpoint `https://api.lazada.vn/rest`. HTTP timeout 15 giây, không theo redirect, lỗi trả về không chứa secret.
- Đọc catalog qua `/products/get` (trang tối đa 50), chi tiết qua `/product/item/get`. Màn hình hiển thị item, SKU, giá, trạng thái và stock remote; stock này không phải Core ATS.
- Đọc cây ngành hàng qua `/category/tree/get` và thuộc tính theo `/category/attributes/get` với locale `vi_VN`. Tìm theo tên hoặc đường dẫn; chỉ chọn leaf category. `/product/category/suggestion/get` được thử khi người dùng bấm lấy gợi ý; nếu API bị thu hồi hoặc seller thiếu quyền, cây ngành hàng vẫn dùng được.
- Form sản phẩm kế thừa tên, mô tả, thuộc tính phù hợp, màu và cỡ từ Core. Chỉ các giá trị Lazada do người dùng sửa mới được lưu trong `lazada_product_specifications`. `GET/PUT /channels/{channelId}/lazada/products/{productId}/specification` lưu category ID và đường dẫn, brand, attributes, override từng variant, Core version và metadata version. Trường `images` cũ vẫn được chấp nhận để tương thích nhưng luôn bị bỏ qua và lưu rỗng; không có URL ảnh Lazada thủ công trong cấu hình. Snapshot Core cho biết trường nào đổi; cấu hình cũ phải được kiểm tra lại trước khi lưu. `lazada_brand_mappings` lưu lựa chọn thương hiệu theo channel và tên brand Core.
- Tra cứu thương hiệu qua `/category/brands/query` theo trang. Chỉ tự chọn brand khi có đúng một tên khớp hoàn toàn trong danh sách đã đọc hết; danh sách chưa đọc hết yêu cầu người dùng chọn. `brand_id` được ưu tiên; không tự gán `No Brand`. Nếu API chưa được cấp quyền, form báo rõ và cho phép tiếp tục cấu hình các trường khác.
- Số đo Core là số đo sản phẩm, không mặc nhiên là kiện hàng. Form gợi ý chuyển mm→cm và gram→kg bằng phép tính số nguyên; người dùng xác nhận hoặc nhập override từng SKU. `package_source` lưu `core_confirmed` hay `manual`. Giới hạn thận trọng của preflight hiện là hai chữ số thập phân theo tài liệu CreateProduct phổ thông; tài liệu Market Ease nêu ba chữ số và giới hạn thực tế có thể phụ thuộc seller. Gợi ý cần ba chữ số được hiển thị nhưng không tự làm tròn hoặc xác nhận. Không điền số 0 hay số giả cho trường bắt buộc.
- Ảnh Core là dữ liệu riêng trong `product_media` (`bytea`) và không bao giờ được gửi như URL công khai. `POST /channels/{channelId}/lazada/products/{productId}/images/prepare` đọc media của đúng sản phẩm, chuẩn hóa JPEG/PNG (330–5000 px, tối đa 1 MB, tối đa 8 ảnh mỗi scope), tải bằng `UploadImage` multipart rồi lưu `lazada_image_mappings` gồm `core_media_id`, checksum, scope sản phẩm/SKU, URL CDN Lazada, hash, trạng thái, số lần thử và thời điểm xác minh. Mapping còn hiệu lực theo checksum được dùng lại, không tải lại. Lỗi ảnh là mã an toàn; không có token, URL ký hay bytes ảnh trong log. `MigrateImage`/`MigrateImages` chỉ dành cho URL HTTPS công khai và chặn localhost, IP riêng, metadata endpoint và host nội bộ.
- Preflight đọc **cấu hình đã lưu** thay vì body request, rồi trả `data_ready`, `media_ready`, `connection_ready`, `product_write_enabled`, `publish_ready` riêng biệt. Nó kiểm tra phiên bản Core và snapshot, category leaf, brand, thuộc tính bắt buộc/option `en_name`, sale properties theo `is_sale_prop`, SKU trùng, số đo kiện, giá riêng của kênh trong `channel_variant_prices`, ảnh đã được Lazada chấp nhận và xung đột mapping/listing. Lỗi trả `code`, `field`, `variant_id`. `connection_ready` còn xác minh token và quyền Product API bằng đọc category tree/attributes; mất kết nối không làm mất báo cáo dữ liệu/ảnh. `publish_ready` chỉ đúng khi cả bốn điều kiện trên đúng và cờ `LAZADA_PRODUCT_WRITE_ENABLED=true`. `/product/create` vẫn chưa được gọi; tác vụ này không mở ghi sản phẩm.
- Tab sản phẩm dùng endpoint tồn kho theo sản phẩm của Core để hiển thị từng mapping, ATS trước quota POS, target đã duyệt, số lượng đã báo cáo và bằng chứng sync. Tồn Lazada trên bảng chỉ hiện khi SKU nằm trong trang catalog vừa đọc; ô trống không được diễn giải là 0.
- Polling `/orders/get` theo `update_after`/`update_before`, 100 đơn/trang, offset tối đa 5000; đọc lại `/order/get` và `/order/items/get` cho từng order. Cửa sổ chồng 5 phút, lookback tối đa 30 ngày, checkpoint chỉ tiến sau khi xử lý xong. Poll mặc định 15 phút; manual poll dùng durable queue sẵn có. Poll thành công mới đánh dấu quyền `orders_read` đã xác minh. Receipt không nhận trạng thái cũ hơn `updated_at` đã lưu. Mỗi order item cùng SKU vẫn là một line riêng khi đưa vào inbound; Core gộp đúng số lượng để giữ/trừ tồn. Cờ FBL chấp nhận boolean, số hoặc chuỗi từ API và luôn cách ly đơn do Lazada quản lý tồn. Đơn thiếu mapping, mixed item statuses hoặc FBL được giữ ở trạng thái cần xử lý.
- Sau khi sửa mapping, quản trị viên có thể bấm **Tải lại đơn** trên receipt. OctoFlow đọc lại đúng order ID ở chính channel đó và dùng cùng khóa idempotency inbound; thao tác này không phụ thuộc cửa sổ checkpoint.
- Trạng thái item `pending/topack/toship` không tự đổi thành đã thanh toán. `packed/ready_to_ship` ánh xạ mốc đóng gói, `shipped/shipping` ánh xạ mốc giao, `delivered` chỉ khi Lazada trả về. `canceled` đi theo cancellation của inbound nếu Core order đã có. Returned, failed delivery và trạng thái pha trộn cần xử lý thủ công; không phát lệnh fulfillment giả.
- Các GET an toàn được thử lại tối đa ba lần khi có HTTP 429/5xx hoặc lỗi mạng tạm thời, với backoff tăng và có giới hạn. Token exchange/refresh không được tự thử lại khi kết quả không chắc chắn để tránh đổi code/token hai lần.

## Các phần còn bị chặn

| Khả năng | Trạng thái | Điều kiện để mở |
| --- | --- | --- |
| Publication đa kênh sang Lazada | Đã lưu spec, chuẩn bị ảnh Core và có báo cáo readiness; bước gửi bị khóa | Triển khai create idempotent, đọc lại item/SKU và QC; xác minh quyền Product API cùng seller model trước khi bật cờ ghi. |
| Gửi target allocation | `BLOCKED_BY_PLATFORM_PERMISSION` | Xác minh model kho và quyền viết của seller; pre-read, kiểm tra inbound chưa xử lý, read-back, chặn upward repair không giải thích được; tích hợp tuần tự thu hồi trước cấp thêm |
| Push webhook | `BLOCKED_BY_PLATFORM_PERMISSION` | Lazada cấp quyền Push, xác minh URL và chữ ký theo tài liệu, lưu receipt bền vững trước ACK; hiện dùng recovery polling |
| Ghi tiến trình đơn | `BLOCKED_BY_PLATFORM_PERMISSION` | Xác minh loại đơn, quyền Pack/ReadyToShip và điều kiện theo order item; đã giao dựa trên trạng thái Lazada |

Lazada phân biệt stock bán được, withheld, occupied, FBL và nhiều kho. `/product/price_quantity/update`, `/product/stock/sellable/update`, `/product/stock/sellable/adjust` không dùng chung cho mọi seller. Không bật production write chỉ từ OAuth. Với API không có compare-and-swap, pre-read/read-back vẫn không thể bảo vệ tuyệt đối một giao dịch mua phát sinh đúng lúc gửi tồn; cần quyết định chính sách giảm an toàn và đối soát trước khi mở.

## Callback và Cloudflare Tunnel

Trong môi trường phát triển, có thể đưa API ra HTTPS bằng Cloudflare Tunnel: chạy API tại cổng 8080, cấu hình tunnel hostname công khai trỏ tới `http://localhost:8080`, rồi đăng ký URL callback trên hostname đó. Đồng thời đặt `LAZADA_CALLBACK_URL` trùng tuyệt đối với console và cấu hình `WEB_ORIGINS` về origin HTTPS của frontend. Dùng hostname cố định; tunnel URL thay đổi sẽ làm callback mismatch. Chỉ mở path callback cần thiết qua tunnel và bảo vệ các API quản trị bằng auth/CSRF hiện có. Chưa có Push URL để khai báo; không đăng ký một URL Push giả.

## Kiểm chứng thực tế

1. Chạy migrations và test module: `cd apps/api && go test ./internal/modules/lazada ./internal/modules/channels ./internal/modules/syncing ./internal/transport` và `cd apps/seller && npm run typecheck`. Test ảnh dùng Lazada API giả để kiểm tra multipart upload, migrate, URL không tin cậy, checksum cũ và giới hạn ảnh.
2. Kết nối seller VN nằm trong whitelist, kiểm tra callback state dùng một lần và không tạo channel khi token exchange lỗi. Kiểm tra token refresh xoay vòng giữa hai API instances.
3. Đọc catalog có nhiều SKU; preview rồi import; xác nhận mapping đúng `item_id`, `SkuId`, `SellerSku` và UUID; thử SKU trùng, mất Core SKU và mapping xung đột.
4. Poll đơn có hai item cùng SKU, duplicate poll, đơn thiếu mapping, canceled, mixed status và FBL. Đối chiếu Core order, ledger, outbox và receipt; không để đơn lỗi biến mất.
5. Trong wizard Lazada, chọn sản phẩm nhiều SKU; thử gợi ý ngành hàng và thương hiệu, lưu spec, tải lại, đổi category và sửa Core để kiểm tra trạng thái stale. Bấm **Chuẩn bị ảnh Lazada**, tải lại trang và xác nhận ảnh không bị tải lại khi checksum không đổi; sửa ảnh Core để thấy trạng thái stale, thử ảnh quá nhỏ/không phải JPEG-PNG và sản phẩm có hơn 8 ảnh. Kiểm tra lỗi thiếu thuộc tính, hai SKU trùng sale properties, thiếu giá kênh và kích thước sai; xác nhận báo cáo tách `data_ready`/`media_ready`/`connection_ready` và không có request tạo sản phẩm.
6. Đọc stock remote; xác nhận listing FBL/multiwarehouse bị chặn. Không chạy kiểm chứng write cho đến khi những điều kiện trong bảng trên hoàn tất và seller đã được cấp quyền.

Tài liệu nền: [OAuth](https://open.lazada.com/apps/doc/doc?docId=108260&nodeId=10533), [signing](https://open.lazada.com/apps/doc/doc?docId=108068&nodeId=10400), [Create Product (2026)](https://open.lazada.com/apps/doc/doc?docId=120949&nodeId=30720), [Market Ease API](https://open.lazada.com/apps/doc/doc?docId=121541&nodeId=45661), [Get Order](https://open.lazada.com/apps/doc/doc?docId=121327&nodeId=29616), [fulfillment](https://open.lazada.com/apps/doc/doc?docId=121328&nodeId=43453).
