# AI-03 · Đọc danh mục và đơn từ bốn kênh

Kiểm tra ngày 13/12/2026 bằng các kết nối đang có. Tất cả thời điểm dưới đây quy về giờ Việt Nam, năm 2026. Đây là biên bản quan sát API, không lưu payload khách hàng. Không tạo đơn, chạy nhập đơn vào Core hoặc thay đổi tồn của SKU hiện có.

## Sản phẩm

| Nguồn | Hành động trên giao diện | Đọc lại bằng API |
|---|---|---|
| WooCommerce local | WordPress xác nhận Published cho Áo thun xanh navy M – OF03-1312 (Demo) | GET /wp-json/wc/v3/products/106 trả HTTP 200, SKU WC-OF03-1312-M, publish, outofstock |
| Shopify development | Shopify Admin xác nhận tạo OF03-1312 Navy Tee – M (Demo) | GraphQL product trả đúng ID 15548478947635, tên, ACTIVE và totalInventory 0 |
| Lazada production, kết nối 12/11 | Chỉ đọc qua API | GET /products/get trả 6 sản phẩm trong 6 sản phẩm |
| Lazada production, kết nối 16/11 | Kiểm tra danh sách và màn hình tạo trong Chrome, chưa đăng | GET /products/get trả 20 sản phẩm trang đầu, tổng do API báo 403 |
| Tiki production | Kiểm tra màn hình tạo, chưa đăng | GET /integration/v2.1/products trả 7 sản phẩm trong 7 sản phẩm sau khi xác minh tài khoản qua /integration/v2/sellers/me |

Hai mẫu demo dùng tên khác nhau. Chưa chứng minh đủ thuộc tính để ghép biến thể tự động. Chưa chạy quét toàn bộ 403 sản phẩm, tạo liên kết hay xử lý ghi tồn.

### Đối chiếu trực tiếp với Seller Center

- Lazada đang mở trên Chrome hiển thị mã sản phẩm `13539931308`, trùng với bản ghi đọc từ kết nối 16/11 (403 sản phẩm). Màn quản lý có tab Bản nháp.
- Tiki hiển thị 3 nhóm sản phẩm với 4, 2 và 1 biến thể. Cả 7 cặp SKU Tiki và mã người bán đều trùng với phản hồi API. Ví dụ `4058426187175` ứng với `TT-4`, `2673879227074` ứng với `1235`. Màn quản lý còn có 1 bản nháp riêng. Danh mục API chỉ có 7 biến thể đã đối chiếu, không có bản ghi thứ 8 cho bản nháp. Không dùng lưu nháp làm bằng chứng đã đăng và đọc được sản phẩm mới qua API.

## Thử nghiệm bổ sung sau khi lưu hai bản nháp ngày 13/12

Chỉ lưu nháp trong Seller Center. Không gửi duyệt, không mở bán, không nhập vào danh mục hoặc ghi tồn Core. Các mã OF03 trong tên là dấu nhận diện thử nghiệm, không phải SKU người bán. Dùng các client Go của OctoFlow để đọc riêng qua API, chưa tích hợp vào giao diện.

### Tiki

Mở lại [bản nháp Tiki](https://sellercenter.tiki.vn/new/products/listing/update/request/2045489602936406126) và xác nhận tiêu đề **Áo thun nam xanh navy size M OF03-1312-TK Demo** có nhãn Nháp.

| Phép đọc | Quan sát |
|---|---|
| GET /integration/v2.1/products | 7 biến thể như trước, không có mẫu mới |
| GET /integration/v2/requests?include=products | 6 yêu cầu, tìm thấy đúng mã yêu cầu và tên mẫu |
| GET /integration/v2/requests/2045489602936406126 | kind = create_product, state = drafted. Trong products có product_id 279895788, SKU Tiki 2766514729904, original_sku rỗng, price 0 và đúng tên |
| GET /integration/v2.1/products/279895788 | HTTP 404 tại thời điểm thử |

Có thể đọc nháp bằng API yêu cầu. Nếu bổ sung vào AI-03, giữ riêng trạng thái nháp theo mã yêu cầu dạng chuỗi. Chưa được coi ID trong yêu cầu là bằng chứng listing đã hoạt động.

### Lazada

Mở lại [bản nháp Lazada](https://sellercenter.lazada.vn/apps/product/publish?draftId=9670301231) từ tab Bản nháp và kiểm tra đúng tên **Áo thun nam cổ tròn tay ngắn màu xanh navy size M OF03-1312-LZ Demo**. Dùng ảnh áo xanh sẵn trong thư viện gian hàng cho mẫu thử.

- GET /products/get với filter=all, limit=50, offset từ 0 đến 400. Đọc 9 trang có 403 ID riêng biệt, có sản phẩm đối chứng 13539931308. Không tìm thấy OF03-1312 hoặc draftId 9670301231 trong các bản ghi.
- Thử filter=draft trả mã lỗi API 36. Chưa có bằng chứng [GetProducts](https://open.lazada.com/apps/doc/api?path=%2Fproducts%2Fget) đọc được bản nháp này. Không suy rộng sang mọi API hoặc mọi tài khoản.

## Kiểm tra thêm bản nháp Shopify và WooCommerce ngày 13/12

Tạo riêng hai bản nháp trong giao diện quản trị, giữ nguyên hai sản phẩm đã đăng ở lần đầu. Cả hai bản nháp đều để trống SKU. Mã OF03 dùng để tìm theo tên.

| Kênh | Kết quả xác minh qua API |
|---|---|
| [Shopify development](https://admin.shopify.com/store/octoflow-store/products/15548496445747) | Hàm AllProductVariants của OctoFlow đọc 44 biến thể, có Navy Blue Crew Neck Tee Size M OF03-1312-SH Demo, product ID 15548496445747, variant ID 68278595518771, trạng thái DRAFT. |
| [WooCommerce local](http://localhost:8090/wp-admin/post.php?post=107&action=edit) | Dùng OAuth của dự án gọi GET /wp-json/wc/v3/products. Cả status=any (20 sản phẩm) và status=draft (3 sản phẩm) đều trả về Áo thun nam xanh navy size M OF03-1312-WC Demo. GET /wp-json/wc/v3/products/107 xác nhận cùng ID 107, trạng thái draft, loại simple. Cả ba lần đều HTTP 200. |

Hai kênh trả nháp ngay trong danh sách sản phẩm hoặc biến thể. Quy trình liên kết hiện tại ở [Shopify](../../../apps/api/internal/modules/shopify/mapping.go) và [WooCommerce](../../../apps/api/internal/modules/woocommerce/catalog.go) vẫn yêu cầu trạng thái ACTIVE hoặc publish tương ứng. Chỉ kiểm tra chiều đọc, chưa nhập vào Core hoặc kích hoạt đồng bộ.

## Đơn hàng

So ngày tạo tại nguồn với thời điểm kết nối lưu trong OctoFlow. Mốc tạo shop Core là 17/10 lúc 19:55:58. Mốc này không chứng minh ngày đầu người bán sử dụng phần mềm.

| Kênh | Kết nối | Kiểm tra lịch sử trước kết nối | Ví dụ sau kết nối |
|---|---|---|---|
| WooCommerce | 30/10 23:33:05 | Bộ lọc before theo UTC trả 1 đơn ngày 30/10 16:26:08, 1 dòng, on-hold. Tổng không lọc là 11 đơn. | 09/12 14:00:18, 1 dòng |
| Shopify | 27/10 08:57:03 | GraphQL orders lọc created_at trước mốc này không trả đơn. Đơn sớm nhất đọc được là đơn test 04/11 16:51:13. | 09/12 14:00:18, đơn test, 1 dòng |
| Lazada 1 | 12/11 15:09:48 | 0 đơn trong 30 ngày trước kết nối | 16/11 10:13:59, 1 dòng |
| Lazada 2 | 16/11 10:15:10 | API báo 82 đơn trong 30 ngày trước kết nối, lấy 10 đơn trang đầu và đọc 1 dòng của đơn 15/11 14:55:01. Truy vấn riêng 29 ngày trước mốc tạo shop Core báo 151 đơn, lấy 10 đơn trang đầu và xác minh 3 dòng của đơn 16/10 17:45:14. | 11/12 16:40:23, 6 dòng |
| Tiki | 29/11 17:37:22 | Ba cửa sổ 30 ngày liên tiếp trước kết nối đều trả 0 đơn | 07/12 20:50:07 theo nguồn, 1 dòng |

Dùng WooCommerce GET /orders với OAuth, Shopify GraphQL orders, Lazada /orders/get và /order/items/get, Tiki /integration/v2/orders và chi tiết theo mã. Các số tổng có thể thuộc các khoảng thời gian chồng nhau, không được cộng lại. Chọn mẫu theo mốc thời gian để kiểm tra lịch sử. Không suy ra độ phủ tất cả đơn từ một mẫu hoặc coi kết quả trống là từ chối quyền.

## Điểm cần kiểm tra trước khi tích hợp

- Tiki trả TIKI_SINGLE_SHOP_REQUIRED qua luồng repository do database có hai shop. Phép thử đọc trực tiếp API dùng đúng kết nối, kiểm tra định danh người bán và cấu hình. Không sửa guard, không thay đổi shop. Cần xử lý phạm vi tenant trước khi coi luồng OctoFlow hoạt động đầu cuối.
- WooCommerce trả 401 khi dùng Basic trên HTTP local. OAuth ký bằng client của dự án trả 200.
- Phép thử dùng mã Go tạm thời qua go test -overlay, không đưa credential, thông tin người mua hoặc ID đơn vào biên bản. Các phép đọc không gọi luồng bán hàng. Cần kiểm thử riêng tính đầy đủ, chống trùng và bất biến tồn khi triển khai nhập lịch sử.
