# Số lượng bán theo ngày của 183 SKU

[daily_units.csv](daily_units.csv) có 41.005 dòng và 199.838 đơn vị bán. Ba cột được dùng trong kiểm tra dự báo và mô phỏng phân bổ.

| Cột | Ý nghĩa |
|---|---|
| `date` | Ngày bán ghi trong bộ dữ liệu H&M |
| `sku` | Mã S001 đến S183 theo thứ tự sắp xếp mã gốc, giữ nhất quán giữa các ngày |
| `qty` | Tổng số đơn vị bán theo ngày và SKU |

Bản công bố giữ nguyên ngày, số lượng và thứ tự dòng. Mã hàng gốc, giá, số đơn, lượng trả và ảnh sản phẩm được giữ cục bộ. Không có dữ liệu nhận diện người mua trong bảng này.

Thí nghiệm dùng 84 ngày cuối từ 01/07 đến 22/09/2020 với 7.132 đơn vị bán. Ngày thiếu quan sát được điền số 0. Không thể suy ra trạng thái hết hàng từ riêng số lượng bán. Xem mã SHA-256 của bảng trong [pilot.json](../allocation/octoflow-allocation-research-20261212/pilot.json).
