# ai01 · nghiên cứu "chọn tồn chung hay tồn riêng cho từng SKU"

Làm ngày 19/12/2026. Kết quả: [KET_QUA_TEST.md](out/KET_QUA_TEST.md). Quy tắc đã khoá trước khi mở test: [PROTOCOL.md](PROTOCOL.md).

Đây là nghiên cứu trên mẫu H&M và M5, tương ứng Bảng 5.10–5.11 của báo cáo. Ứng dụng dùng mô hình huấn luyện sau đó trên toàn bộ H&M, xem [kết luận và mô hình đã chọn](../../docs/ai/forecast/hm_full/final/README.md).

## Thứ tự chạy

Dùng Python của `ml-forecasting/.venv` (đã cài thêm `numba`). Chạy trong thư mục này.

| Bước | Lệnh | Ra gì |
|---|---|---|
| 0. Tải và gộp H&M theo ngày | Tải theo [hướng dẫn dataset](../../datasets/README.md), rồi `python a0_gop_hm.py` | `../data/hm_raw/daily_article_channel.parquet` |
| 1. Gộp dữ liệu | `python a1_du_lieu.py` | `out/hm_panel.npz`, `out/m5_panel.npz` |
| 2. Train + chấm validation | `python a2_train.py hm val` rồi `python a2_train.py m5 val` | `out/hm_models/`, `out/m5_models/`, `out/*_pred_val.npz`, `out/*_du_bao_val.json` |
| 3. Thử lưới chính sách trên validation | `python a3_mo_phong.py hm val` (và `m5ca`, `m5tx`, `m5wi`) | `out/*_sim_val.npz`, `out/*_chon.json` |
| 4. Khoá | `python khoa_protocol.py` | `out/KHOA_PROTOCOL.json` (từ chối nếu đã có tệp test) |
| 5. Test, một lần | `bash chay_test.sh` | `out/KET_QUA_TEST.md`, `out/ket_qua_test.json` |

Kiểm tra: `python kiem_may_mo_phong.py` (máy mô phỏng), `python kiem_dac_trung.py <đường dẫn apps/ai>` (đặc trưng khớp ứng dụng).

Xem validation: `python xem_val.py hm`, `python xem_ho.py hm m5ca m5tx m5wi`.

## Tệp

- `a1_du_lieu.py` gộp H&M và M5 thành bảng ngày × mã × nơi bán.
- `a2_train.py` đặc trưng, hồi quy Poisson, NB2, LightGBM, độ phân tán, chấm điểm.
- `may_mo_phong.py` máy mô phỏng theo sự kiện và các luật quyết định (numba).
- `a3_mo_phong.py` 24 điều kiện, lưới tham số, chọn tham số trên validation, chạy test.
- `a4_bao_cao.py` bảng kết quả + khoảng tin cậy.
- `out/hm_models/pois.json`, `out/m5_models/pois.json`: cùng định dạng `sku24h.v1` với ứng dụng, nạp được bằng `PoissonModel.load`.
- `out/*/nb2.json`, `out/*/lgbm.txt`, `out/*/phan_tan.json`: tệp của riêng nghiên cứu này. Ứng dụng nạp mô hình khác tại `apps/ai/models/sku24h_lgbm_hm.txt`.

## Dữ liệu gốc

- H&M: `ml-forecasting/data/hm_raw/daily_article_channel.parquet` (bản đã gộp ngày × mã × kênh, tạo bằng `a0_gop_hm.py` ở bước 0), sha256 `6cb41661…76acf`.
- M5: `ml-forecasting/data/m5/m5.zip` (tải theo [hướng dẫn dataset](../../datasets/README.md)), sha256 `cc704ba1…d774`. Tệp `sales_test_evaluation.csv` (d_1942 – d_1969) trong zip không dùng cho AI-01; ngày 20/12/2026 nó được mở lần đầu làm tập test của AI-02 (`../ai02`).
- Mã băm đầy đủ ở `out/du_lieu.json`.
