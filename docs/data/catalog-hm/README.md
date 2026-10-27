# Danh mục thời trang từ dataset H&M

**120 sản phẩm, 183 biến thể (theo màu), 175 ảnh.** Nguồn: *H&M Personalized Fashion Recommendations* (Kaggle). Giá VND đã quy đổi (xem dưới).

| Loại | Sản phẩm |
|---|---|
| APPAREL (áo, quần, đầm, đồ lót, đồ bơi, đồ ngủ) | 93 biến thể |
| ACCESSORIES (phụ kiện, tất) | 19 biến thể |
| FOOTWEAR | 8 biến thể |

Số sản phẩm theo nhóm và số mã đủ điều kiện mỗi nhóm: `selection.json`.

## Nạp vào database
```
cd apps/api
go run ./cmd/dbtool seed-hm        # chỉ dev/test; chạy lại bao nhiêu lần cũng được
```
Chỉ upsert sản phẩm/biến thể/giá; tồn kho bắt đầu bằng 0 và không bị ghi đè khi chạy lại. Nhập hàng bằng `POST /api/v1/inventory/adjust`.

## Cách chọn (xem `scripts/catalog-hm/select_hm_catalog.py`)
* Chỉ lấy từ **nhóm mã sản phẩm "D"** (cùng cách chia B/C/D với `PROTOCOL_v6`), tức các mã mà mô hình tiền huấn luyện (chỉ thấy nhóm B) chưa từng thấy.
* Mã đủ điều kiện: bán ≥ 60 đơn vị trước 330 ngày cuối và ≥ 50 trong 330 ngày cuối. Mỗi sản phẩm tối đa 4 màu bán chạy nhất. Lấy ngẫu nhiên (seed cố định) theo hạn mức mỗi nhóm, **không** lấy top bán chạy, để phân bố tốc độ bán giống thực tế.
* SKU: sản phẩm `HM-<product_code>`, biến thể `HM-<product_code>-<MÀU>`. `color_description` giữ tên màu gốc.

## Khác với dữ liệu thật
* **Không có size.** Dataset chỉ có mã theo màu, nên size = `FREE`. Không bịa size vì sẽ làm giả doanh số từng size.
* **Giá là quy đổi.** Giá trong dataset đã bị chuẩn hoá. Nhân một hệ số (`price_factor_vnd_per_unit` trong `selection.json`) để giá trung vị là 390.000 đ, rồi làm tròn nghìn và chặn ở 79.000–1.990.000 đ.
* Tên và mô tả bằng tiếng Anh, thương hiệu ghi H&M.
* Lịch sử bán giữ ngày gốc 2018-09-20 → 2020-09-22 (199.838 đơn vị, 41.005 dòng). Bán online của H&M tại châu Âu, không phải Việt Nam.

## Bản quyền và những gì không nằm trong git
Dữ liệu và ảnh thuộc H&M và điều khoản cuộc thi Kaggle; chỉ dùng trong đồ án môn học, không phát hành lại.
* Ảnh (`apps/seller/public/catalog/`) **được gitignore**; tạo lại bằng notebook `scripts/catalog-hm/octoflow_hm_catalog.ipynb` rồi `python scripts/catalog-hm/build_seed.py --src <hm_catalog>`.
* Lịch sử bán (`sales_daily.csv`) không nằm trong repo.
