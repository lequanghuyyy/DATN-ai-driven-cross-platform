# Danh mục H&M dùng chung

Cùng một `variant_id` đi từ mã màu H&M đến sản phẩm, số dư kho, phiếu nhập, POS, dòng đơn hàng, đăng bán, báo cáo và dự báo. Bảng `hm_catalog_items` gắn `article_id` dạng chuỗi 10 chữ số với `master_sku`, `sku`, `product_id` và `variant_id`. Mỗi liên kết kênh ở `channel_listings` giữ mã ngoài sàn riêng. Khi đối chiếu, tra cả ID biến thể và ID kênh. Không ghép theo tên hoặc màu gần giống.

| Danh mục | Sản phẩm | SKU |
|---|---:|---:|
| APPAREL | 93 | 148 |
| ACCESSORIES | 19 | 23 |
| FOOTWEAR | 8 | 12 |
| **Tổng** | **120** | **183** |

## Chạy demo trên máy cá nhân

Dùng Python có Pillow, Docker Compose v2 và Node 22+ để chạy kiểm thử. Mở PowerShell tại gốc worktree. Cổng web là `127.0.0.1:15179`, cổng PostgreSQL phục vụ test là `127.0.0.1:15439`. Tên dự án Docker là `hm-unified` và volume mặc định là `hm-unified_hm_pg`.

```powershell
python scripts/catalog-hm/prepare_demo.py --src D:/DATNCNTT/DATT-ai-driven-cross-platform/octoflow_hm_products
$demo = @('compose', '--env-file', '.hm-demo/runtime.env', '-p', 'hm-unified', '-f', 'compose.hm.yaml')
docker @demo up -d --build
docker @demo ps
node scripts/catalog-hm/smoke.mjs
```

Mở [Seller](http://127.0.0.1:15179/ai). Tài khoản demo `admin@hm.example` dùng mật khẩu ngẫu nhiên `HM_ADMIN_PASSWORD` trong tệp cục bộ `.hm-demo/runtime.env`. Giữ tệp này cùng bản sao lưu bảo mật của môi trường. Không dán vào log, chat hay Git. Dùng `docker @demo stop` để tạm dừng riêng demo. Giữ nguyên volume khi cập nhật.

- Script kiểm tra nội dung `catalog.json` và SHA-256 của `sales_daily.csv` theo `selection.json` trước khi tạo tệp cục bộ. Chỉ đọc thư mục nguồn. Ảnh được chuyển sang JPEG theo đúng thứ tự ảnh màu của bản xuất đã chọn và đặt tên theo `article_id`.
- Bản xuất có tối đa ba ảnh đầu mỗi sản phẩm. Có 175 ảnh đúng màu và 8 SKU thiếu ảnh. Xem `.hm-demo/missing-images.txt`. SKU thiếu ảnh vẫn có mặt ở kho và dự báo. Bổ sung ảnh đúng màu trong Sản phẩm trước khi đăng.
- Khởi tạo yêu cầu DB `hm_demo` mới. `dbtool init-hm-demo` chạy migration trước qua dịch vụ `migrate`, tạo tài khoản, nhập danh mục, ảnh vào `product_media`, 60 ngày bán gần nhất, tồn mô phỏng và hai kênh A/B cho 5 SKU. Cờ `ready` ngăn nạp lại đơn, tồn, liên kết và kết quả đã duyệt khi chạy lại. Có thể chạy `docker @demo run --rm --no-deps init` sau khi bổ sung nguồn ảnh hợp lệ. Khi lỗi giữa các bước, xử lý nguyên nhân và chạy lại trên cùng volume.
- Mạng của API và các dịch vụ AI là mạng nội bộ. Chỉ web và DB có cổng loopback. Không truyền thông tin xác thực sàn. Chế độ demo từ chối các connector thật và onboarding, cơ sở dữ liệu chặn mọi kênh ngoài hai simulator. Cờ build `VITE_HM_DEMO` chỉ điều khiển giao diện. API kiểm tra môi trường, vai trò, CSRF và dấu nhận diện trong DB.

## Thử bán và dự báo

1. Tìm một SKU H&M ở Sản phẩm, Kho và POS. Trang tạo phiếu nhập nhận `/receipts/new?sku=HM-742400-WHITE`. Hai màn hình phiếu nhập đọc các trang kho theo con trỏ. Nếu SKU có nhiều màu cùng tên, so khớp cả phần hậu tố.
2. Vào **AI → Dự báo 24 giờ → Mô phỏng H&M** bằng quản trị viên. Chọn SKU, ngày đầu trong 28 ngày trước kỳ 08 giờ Việt Nam, mức tồn, số bán mỗi ngày, hệ số flash sale cho ngày cuối, tỷ trọng A/B và độ trễ nhận đơn tính theo giây. Hệ thống cộng thêm độ trễ đẩy tồn đo được. Thanh tỷ trọng chia từng đơn vị một lần và giữ phần lẻ cho ngày sau.
3. Với SKU chưa đăng có thể giữ 0, mở 1 hoặc 2 kênh mô phỏng. Kênh đã có được giữ cố định. Chọn một SKU chưa đăng khác khi cần cấu hình kênh khác. Thay đổi tồn dùng nghiệp vụ điều chỉnh kho trong giao dịch của kịch bản. SKU đang giữ hàng, đã duyệt, đang chuyển hoặc đã thay đổi phiên bản cần kiểm tra lại trước khi chạy.
4. Biểu đồ ghi mã lượt khi dùng đường bán giả lập. Đường này chỉ thay đầu vào tính toán SKU của kỳ đã chọn. Nó không ghi đơn, không tăng doanh thu và không thay chuỗi bán trong báo cáo nhiều ngày. Mỗi lượt lưu cấu hình và ảnh chụp kết quả trước đó trong `hm_demo_batches`. Tồn kho demo và kênh đã mở vẫn còn sau kỳ.
5. **Tồn chung / chia riêng** hiển thị lý do, lượng trước và sau trên từng kênh. Nếu còn chờ đồng bộ, kiểm tra ở Đồng bộ rồi bấm tính lại. Chỉ quản trị viên duyệt ở kỳ hiện tại. Đối chiếu SKU, ngày, lượng từng kênh rồi xác nhận. Kế hoạch cần đạt `completed`. Khi dùng chung, hai kênh có thể cùng hiển thị một mức tồn. Không cộng hai con số này thành tồn vật lý.
6. Kiểm thử có ghi dữ liệu riêng trong demo bằng `node scripts/catalog-hm/smoke.mjs --exercise-demo`. Mỗi lần chạy cần ba SKU chưa có kênh hoặc lượt thử. Script đặt 30 đơn vị mỗi SKU, mở hai kênh, tạo một đơn một sản phẩm trên mỗi kênh và gửi lại cùng sự kiện. Kiểm tra sáu đơn, tồn 28 mỗi SKU, các ID và bốn số lượng mục tiêu, đã đẩy, báo về, thực tế. Chờ tối đa bốn phút. Không dùng tuỳ chọn này trên DB cần giữ nguyên trạng thái. Chạy không tham số chỉ đọc sau đăng nhập.

Dự báo ngày dùng bản LightGBM 22 đặc trưng + NB2 `hm_x22_last_walk_f0`, k=5 cho nguồn đã bàn giao, dự phòng Mean7. Không huấn luyện lại. 183 SKU đều có hàng kết quả. Thiếu lịch sử cho kết quả chưa đủ dữ liệu. Không có kênh hoặc chỉ có một kênh vẫn có thể dự báo khi có đủ lịch sử trong phạm vi. Quyết định chuyển cần 2–4 kênh tham gia khác nhau, có bằng chứng bán, đủ ngân sách sau phần dành cho POS và phần đang giữ, hạn mức hợp lệ và đồng bộ. Bản demo chỉ gợi ý, không tự áp dụng. Tỷ trọng kênh, báo cáo, phân bổ và điều chuyển dùng dữ liệu trong DB đang kết nối. Ghép SKU bằng mô hình ngoài và trợ lý cần tài nguyên mô hình riêng. Stack này không cấp khóa LLM, không kết nối dịch vụ ghép SKU từ môi trường khác.

## Nguồn và đối soát

`order_data_origin` phân loại theo tiền tố tham chiếu và môi trường. Danh sách cùng chi tiết đơn trả `data_origin` và `data_batch`. Mã lô của kho demo nhận diện lần khởi tạo dữ liệu. Mã lượt dự báo một SKU được trả riêng qua `demo_batch` trên lịch sử 24 giờ.

| Nguồn | Cách nhận biết | Tác động |
|---|---|---|
| `HM_HISTORICAL` | `hmhist:%` hoặc kênh `hm-history`, ưu tiên trước kiểm tra simulator | Mỗi dòng là tổng hợp ngày và SKU, dịch theo tuần trọn vẹn, không lặp ngày để bù. Không trừ tồn và không phát sự kiện đẩy kho. |
| `SIMULATED` | Đơn thử, kể cả POS trong DB demo | Tác động đến tồn và báo cáo demo theo nghiệp vụ đơn. |
| `LIVE` | Đơn của môi trường sử dụng thật không có dấu nguồn thử H&M | Chỉ dùng trong DB live tách riêng. |

Một phần lịch sử được gán cho A/B để có bằng chứng về tỷ trọng. Việc gán đổi mã kênh của bản ghi, không sao chép số bán. Dashboard và báo cáo demo gồm cả lịch sử và các đơn thử đủ điều kiện của khoảng ngày tương ứng. Đừng so trực tiếp số đơn tổng hợp với số đơn khách thực tế.

```sql
SELECT d.source, d.batch_id, count(*) AS orders, sum(o.item_count) AS units
FROM order_data_origin d JOIN orders o ON o.id=d.order_id
GROUP BY d.source,d.batch_id;

SELECT count(*) AS historical,
       count(*) FILTER (WHERE channel_code IN ('hm-demo-a','hm-demo-b')) AS reassigned
FROM orders WHERE reference LIKE 'hmhist:%';

SELECT h.article_id,h.sku,b.on_hand,c.code,l.external_variant_id,
       l.target_quantity,l.pushed_quantity,l.reported_quantity,s.actual_quantity
FROM hm_catalog_items h JOIN inventory_balances b USING(variant_id)
LEFT JOIN channel_listings l USING(variant_id) LEFT JOIN channels c ON c.id=l.channel_id
LEFT JOIN simulated_channel_inventory s ON s.listing_id=l.id
ORDER BY h.sku,c.code;
```

## Chạy chung với lịch sử H&M cũ trên máy phát triển

Với database đã có đơn H&M từ trước khi tách kho demo, đặt `HM_LEGACY_HISTORY=true` trong `.env` cục bộ rồi chạy Compose với `compose.yaml` và `compose.ai03.yaml`. Mặc định tùy chọn này tắt. API yêu cầu `APP_ENV=development` và không có dấu kho demo chuyên dụng. Các chỉ số doanh thu và dự báo có thể bao gồm doanh số mô phỏng.

Để đẩy tồn khi đăng mới, đặt `INVENTORY_SYNC_MODE=eda`, `ORDER_LOAD_ENABLED=false` và bật quyền `*_INVENTORY_WRITE_ENABLED` cho từng kênh đã kết nối. Với Shopify Dev Store, cấu hình địa điểm, quyền ghi sản phẩm, tạo ấn phẩm, kích hoạt tồn và `SHOPIFY_SANDBOX_ALLOW_WRITES`. Có thể giữ `SHOPIFY_WRITE_ENABLED=false` khi chỉ cần ghi tồn bằng `SHOPIFY_INVENTORY_WRITE_ENABLED=true`. Kiểm tra số lượng bán được trước khi đăng, đặc biệt khi số dư ban đầu được tạo từ dữ liệu mẫu. Hệ thống không tự xác minh được tồn vật lý.

Trong chế độ này, API khóa đường bơm đơn mô phỏng. Chỉ sau khi xác nhận đăng bán thành công, hệ thống mới ghi nhận SKU trong `verified_stock_publications` cùng phiên bản tồn. Tạo nháp và quét danh mục không mở quyền đồng bộ. Khi chuyển một SKU chỉ có trên hai kênh H&M thử nghiệm sang bán lần đầu, hệ thống ngừng phân bổ cho hai kênh này và giữ lịch sử. Tồn chung được tính sau khi trừ hàng giữ chỗ, mức dự phòng, phần dành riêng cho POS và phần giữ trực tuyến. Các lần đồng bộ sau vẫn tuân theo quyết định chia tồn đã được duyệt. SKU cũ chưa có lần đăng được xác nhận kể từ migration 158 không tự phát lại các yêu cầu ghi tồn trước đây.

API kiểm tra mã SKU trên từng đơn lịch sử với dòng đơn và biến thể. Các đơn này phải có tham chiếu dạng `hmhist:YYYYMMDD:HM-…`, không gắn ID đơn hay ID kênh bên ngoài. Các kênh H&M thử nghiệm chỉ được ở môi trường mô phỏng. Chế độ này không cấp quyền bơm lịch sử, không bật các thao tác kho demo và không thay đổi quy trình phê duyệt AI03. Tạo nháp lần đầu vẫn phải qua kiểm tra trùng SKU và tài khoản của từng kênh. Muốn dùng tồn thật trên sàn, thực hiện đối soát và di chuyển như hướng dẫn dưới đây.

## Di chuyển và quay lui

1. Trước thay đổi, dùng kết nối PostgreSQL đã xác nhận đúng môi trường. Sao lưu cục bộ vào nơi bảo mật ngoài Git. Ví dụ sau dùng các dịch vụ kết nối PostgreSQL do người vận hành thiết lập, không đưa mật khẩu vào dòng lệnh. Khôi phục thử vào DB rỗng mới, tắt connector và worker trong lúc kiểm tra.

```powershell
pg_dump --format=custom --file="$backupFile" --dbname="service=source_reviewed"
pg_restore --list "$backupFile" | Select-Object -First 8
pg_restore --exit-on-error --no-owner --dbname="service=empty_restore_test" "$backupFile"
```

2. Chạy truy vấn `historical` ở trên kể cả với bản cũ chưa có migration. Trường hợp cũ đã ghi nhận 1.710 đơn `hmhist:` có 772 đơn gán A/B, cần đếm lại trên bản sao. Không chỉ lọc theo mã kênh. Giữ DB cũ nguyên trạng để bảo toàn đơn, tồn, liên kết và lịch sử. API mới từ chối dùng DB bị trộn làm live. Ưu tiên bản sao sạch trước khi bơm dữ liệu, đối chiếu từng biến động thật sau mốc sao lưu. Nếu không có bản sạch, cần dựng và đối chiếu bản sao riêng theo sổ kho và ID gốc trước khi chuyển. Không tự xoá hàng loạt theo tiền tố hoặc sao chép số dư đã bị can thiệp.
3. Để chỉ nhập danh mục vào DB sạch đã duyệt, từ `apps/api` chạy `go run ./cmd/dbtool up`, sau đó `go run ./cmd/dbtool import-hm-catalog --confirm-catalog <ADMIN_ID> <IMAGE_DIRECTORY>` với ID quản trị viên hoạt động và đường dẫn tuyệt đối tới thư mục ảnh JPEG đã chuẩn bị. Lệnh này không tạo đơn, mở kênh, nạp tồn hay đăng sản phẩm. ID có sẵn được giữ. Xung đột định danh phải đối soát. Giá, tồn, ảnh đã gắn và liên kết hiện có được giữ khi chạy lại. Hai bước danh mục và ảnh có giao dịch riêng. Có thể chạy lại khi ảnh lỗi.
4. So sánh số SKU, từng `variant_id`, tồn, giá, liên kết ngoài và đơn trước khi đổi kết nối. Để quay lui, trỏ ứng dụng cũ về DB gốc chưa bị sửa hoặc DB rỗng vừa khôi phục từ bản trước thay đổi. Kiểm tra các phát sinh sau mốc sao lưu trước khi chuyển. Migration chặn hạ phiên bản khi còn dấu dữ liệu demo.
5. Môi trường thật cần thẩm định quyền dùng nội dung, ảnh, thương hiệu, danh mục, giá và số đo bao gói thực tế. Mở **Thông tin sản phẩm** để điền khối lượng (g), dài, rộng, cao (mm). Kiểm tra ở màn xem trước từng kênh. Shopify cần bản nháp, địa điểm và quyền quản lý tồn. WooCommerce cần các quyền ghi phù hợp. Tiki và Lazada cần thuộc tính ngành hàng, thương hiệu và ảnh được nền tảng chấp nhận. eBay cần địa điểm, chính sách và marketplace hợp lệ. Các giới hạn môi trường của adapter vẫn được giữ. Đối chiếu SKU, ID sản phẩm, biến thể và tồn đọc lại trước khi cho tham gia phân bổ. Sau đơn kiểm thử, đối chiếu sự kiện trùng, kho và từng kênh. Chỉ thử với tài khoản, quyền và môi trường đã được phép. Không dùng stack demo để kết nối sàn.

## Phạm vi bộ dữ liệu

`scripts/catalog-hm/select_hm_catalog.py` chọn nhóm D bằng seed cố định, tối đa bốn màu mỗi sản phẩm. Dataset không có size nên toàn bộ biến thể dùng `FREE`. Không nhân lịch sử theo size. Giá được quy đổi với hệ số trong `selection.json`, trung vị 390.000 đồng, làm tròn nghìn và giới hạn trong 79.000–1.990.000 đồng. Giá này cần người bán xác minh. Bản xuất lịch sử gốc có 41.005 dòng, 199.838 đơn vị từ 2018-09-20 đến 2020-09-22. Tên và mô tả giữ tiếng Anh.

Nguồn *H&M Personalized Fashion Recommendations* trên Kaggle. Dùng trong phạm vi đồ án theo điều khoản nguồn dữ liệu. Không đưa dataset gốc, ảnh, bản sao DB hoặc thông tin đăng nhập vào Git.
