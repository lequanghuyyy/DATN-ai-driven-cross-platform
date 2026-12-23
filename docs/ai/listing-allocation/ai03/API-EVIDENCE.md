# Bằng chứng API và đầu vào còn thiếu

Nguồn quan sát là [biên bản được cung cấp ngày 13/12/2026](../AI03-API-EVIDENCE-2026-12-13.md). AI03-01 đọc lại nguồn và mã, **không gọi lại API, không đọc DB hiện hành**. Mỗi số đếm là ảnh chụp tại thời điểm thử, không là hằng số vận hành hay cam kết coverage. Tên API dưới đây được chép từ biên bản; quyền và version phải xác minh lại khi làm adapter.

| Connection quan sát | API đọc đã có chứng cứ | Giới hạn chứng cứ / việc tiếp theo |
|---|---|---|
| Shopify development | GraphQL product, `AllProductVariants` (44 biến thể, có DRAFT mã trống); GraphQL orders filter trước kết nối | Danh mục có nháp không chứng minh link/activation; không thấy đơn trước kết nối không chứng minh không có quyền. AI03-11 đọc scope `read_orders/read_all_orders`, version API config, quyền lịch sử và paging nested lines |
| Woo local | OAuth GET `/wp-json/wc/v3/products` any/draft, chi tiết simple; GET `/orders` before UTC | Basic qua HTTP 401, OAuth client 200 trong phép thử. Đã quan sát 1 đơn trước kết nối; chưa chứng minh mọi variation/parent managed stock/đủ mọi dòng và refund |
| Lazada seller A (kết nối 12/11 15:09:48) | `/products/get` trả 6/6; `/orders/get` cửa sổ 30 ngày trước kết nối trống | Không nhập cùng danh mục seller B; API rỗng không là từ chối quyền. Chưa xác minh draft/FBL/giới hạn theo account A |
| Lazada seller B (kết nối 16/11 10:15:10) | Lần đầu 20 trang đầu/tổng 403; sau đó 9 trang offset 0..400, 403 ID riêng; `/orders/get`, `/order/items/get` | Có mẫu 3 dòng trước ngày tạo Core shop và mẫu 6 dòng sau kết nối. 82/151 là hai window có thể chồng, không cộng. Nháp UI không xuất hiện qua GetProducts; filter=draft lỗi 36 chỉ chứng minh phép thử này |
| Tiki production | `/integration/v2/sellers/me`; `/integration/v2.1/products` 7 biến thể; `/integration/v2/orders` và detail | Repository đang bị TIKI_SINGLE_SHOP_REQUIRED vì hai shop (theo biên bản); gọi client trực tiếp không chứng minh end-to-end. Ba window 30 ngày trống không chứng minh thiếu quyền |
| Tiki draft request | `/integration/v2/requests?include=products`, `/integration/v2/requests/{id}` state drafted; product detail trả 404 | ID request phải string; product trong request chưa active, original_sku trống và price 0. Chưa có runtime reader ghép request; không dùng để mở bán |

## Hai Lazada seller và Tiki hai shop

Fixture dùng `seller-lz-a`/`seller-lz-b`, channel UUID khác nhau và cố ý trùng external IDs/SKU/order number. Validator chỉ chứng minh hợp đồng phân biệt được chúng. Các ID fixture đều tự tạo, không thay payload API đã ẩn danh và không chứng minh database vận hành. `lazada/repository.go:StatusForChannel("")` vẫn có fallback chọn connected/newest `LIMIT 1`; AI03 phải truyền channel explicit, không dùng fallback để chọn seller.

Tiki `repository.go:singleShop` khóa bảng shops, đọc tối đa hai ID rồi ErrTenant khi số lượng khác một. Có test sẵn trong `repository_integration_test.go` chèn shop thứ hai rồi kiểm `repo.Status` trả ErrTenant. Chưa chạy test DB này trong AI03-01. Không chọn shop đầu tiên, xóa shop, sửa dữ liệu hay gỡ guard. AI03-14 dùng DB test một shop cho happy path và hai shop cho fail-closed; không có membership principal thì không thể tuyên bố multi-shop đã được hỗ trợ.

## Cần xác minh trước các task adapter/cutover

- Version cụ thể và granted scopes của từng connection; source revision có đảm bảo ordering hay chỉ timestamp; giới hạn lookback/page/window/rate/retry-after. Không suy phiên bản từ ngày của biên bản.
- Shopify orders và lineItems pagination, lịch sử ngoài cửa sổ mặc định và dữ liệu tài chính/customer bị hạn chế; giới hạn 60 ngày là rủi ro coverage cần kiểm chứng theo quyền, không hardcode trong thiết kế reader.
- Woo simple/variation identity, quản lý tồn cha/con, deleted/trash/draft, timezone của date filters, completeness/refund line và OAuth transport local.
- Lazada GetProducts nháp có API khác hay không; seller A/B tách quyền và cursor; FBL/non-Core warehouses; status từng order item, pagination nhiều dòng, cửa sổ orders, quantity sellable vs total. Không tự thử API ghi để xác minh.
- Tiki draft request permissions/pagination, chuyển request thành active listing, warehouse ownership, seller SID/generation, queue ACK/replay/refetch boundary; pending refund không là hàng trả.
- Với mỗi sàn: chứng cứ checkout/exposure trong cửa sổ chuyển giao và đọc lại sau giảm. Catalog complete không đủ chứng minh không có đơn đang trễ.

Đọc bổ sung tài liệu công khai ngày 13/12/2026 (không gọi connection của người bán):

- [Shopify GraphQL order](https://shopify.dev/docs/api/admin-graphql/latest/queries/order) xác nhận cửa sổ mặc định 60 ngày và nhu cầu xin quyền đọc đơn cũ hơn. Trang hiển thị latest 2026-10; chưa đối chiếu granted scopes/version connection trong repo.
- [WooCommerce REST v3](https://woocommerce.github.io/woocommerce-rest-api-docs/) mô tả products, variations, quản lý tồn và OAuth qua HTTP. Chưa thử lại cấu hình variation/stock của store local.
- [Tiki Manage product request](https://open.tiki.vn/docs/docs/current/guides/products/manage-product-request/) mô tả đọc request qua `/integration/v2/requests/{request_id}`. Chưa xác minh lại quyền đọc draft của connection thực tế.
- [Lazada GetProducts](https://open.lazada.com/apps/doc/api?path=%2Fproducts%2Fget) mở được địa chỉ nhưng công cụ không lấy được nội dung trang. Không dùng SDK bên thứ ba để khẳng định API hỗ trợ draft; phần đó vẫn chưa xác minh.

Các nguồn công khai chỉ xác nhận mô tả API, không thay chứng cứ runtime theo từng seller.
