# Catalogue sản phẩm local brand Việt

Bộ sản phẩm của shop trong dự án: **91 sản phẩm, 466 biến thể (màu × size)**, giá VND, 272 ảnh.

| Nguồn | Sản phẩm | Ghi chú |
|---|---|---|
| Teelab (teelab.vn) | 50 | Streetwear: áo thun, khoác, hoodie, quần, polo, sơ mi, phụ kiện |
| YaMe (yame.vn) | 41 | Áo/quần basic, jeans, quần tây, khoác, nón, túi, ví, dép, giày |

Theo loại: APPAREL 72, ACCESSORIES 16, FOOTWEAR 3. Giá 40.000 – 800.000 đ (trung bình ~394.000 đ).

## Nạp vào database

```
cd apps/api
go run ./cmd/dbtool seed-vn        # chỉ dev/test; chạy lại bao nhiêu lần cũng được
```

- Chạy được sau `dbtool up`. Không đụng `catalog.sql` gốc (fixture và test vẫn dùng bộ cũ).
- Chỉ upsert sản phẩm/biến thể/giá. Tồn kho (`inventory_balances`) tạo bằng 0 và **không bao giờ bị ghi đè** khi chạy lại.
- Nhập hàng bằng `POST /api/v1/inventory/adjust` (delta dương) như mọi tồn kho khác.

## File

| File | Vai trò |
|---|---|
| `apps/api/internal/platform/seed/catalog_vn.sql` | Dữ liệu nạp DB (embed vào `dbtool`) |
| `docs/data/catalog-vn/catalog.json` | Cùng dữ liệu dạng JSON + URL nguồn + danh sách ảnh của từng sản phẩm |
| `apps/seller/public/catalog/<MASTER_SKU>/<n>.webp` | Ảnh (tối đa 3/sản phẩm, rộng ≤ 900px). Vite phục vụ tại `/catalog/<MASTER_SKU>/1.webp` |
| `scripts/catalog-vn/build_catalog.py` | Tạo lại toàn bộ từ feed công khai (`--fetch` để tải mới) |

Quy ước SKU: sản phẩm `TLB-<mã>` (Teelab) hoặc `YM-<mã>` (YaMe); biến thể `<MASTER_SKU>-<MÀU>-<SIZE>`.
`product_variants.color_description` giữ tên màu tiếng Việt gốc; `color` là dạng ASCII để qua ràng buộc định dạng.
UUID sinh theo uuid5 từ SKU nên ổn định giữa các lần build.

## Nguồn dữ liệu và bản quyền

Dữ liệu lấy từ endpoint `/products.json` công khai của hai website, giãn nhịp request. Tên sản phẩm, mô tả,
hình ảnh và nhãn hiệu thuộc về Teelab và YaMe. Bộ dữ liệu này chỉ dùng để **demo trong đồ án môn học**; không đưa
lên cửa hàng thật hay phát hành công khai. `catalog.json` có `source_url` cho từng sản phẩm để dẫn nguồn trong báo cáo.

## Giới hạn cần biết

- Chưa có cột/bảng ảnh trong DB và chưa có UI hiển thị ảnh; ảnh hiện chỉ nằm trong thư mục public và `catalog.json`.
- Mô tả Teelab ngắn (chất liệu, form, màu); mô tả YaMe dài hơn (đã cắt ~700 ký tự).
- Chỉ có 3 sản phẩm giày dép; muốn nhiều hơn cần thêm nguồn (Ananas, Biti's Hunter không có feed công khai dùng được).
- Đây là **danh mục**, không phải lịch sử bán: chưa có dữ liệu doanh số cho mô hình dự báo.
- Tên YaMe được rút gọn tự động từ tiêu đề quảng cáo dài (một vài tên đã sửa tay trong `NAME_FIX`).
