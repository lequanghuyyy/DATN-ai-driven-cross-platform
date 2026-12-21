# ai02 · nghiên cứu "giữ phần riêng của từng kênh cho đúng chỗ"

Làm ngày 20/12/2026. Báo cáo dễ đọc: `docs/ai/listing-allocation/AI-02-NGHIEN-CUU.md` trong repo (bản sao `D:\Coding\Js\DATN\Docs\AI02_NGHIEN_CUU_KET_QUA.md`). Quy tắc đã khoá trước khi mở test: `PROTOCOL.md`; khoá lúc 2026-12-20 12:08 (`out/KHOA_PROTOCOL.json`); test chạy một lần 12:08–12:26.

Dùng lại dữ liệu, mô hình và máy mô phỏng của `../ai01` (cần `../ai01/out/*.npz` và `../ai01/out/m5_models/`). Python của `ml-forecasting/.venv` (numba, lightgbm, scipy). Chạy trong thư mục này.

| Bước | Lệnh | Ra gì |
|---|---|---|
| 1. Nối 28 ngày M5 cuối (d_1942–d_1969) + dự báo bằng mô hình AI-01 | `python b1_du_lieu.py` | `out/m5x_panel.npz`, `out/m5_pred_test2.npz`, `out/du_lieu.json` |
| Kiểm | `python kiem_du_lieu.py`, `python kiem_may.py` | trùng AI-01 từng số; chia tối ưu = vét cạn; khớp ca mẫu của `sku_transfer_test.go`; chia riêng không bán vượt |
| 2. Tỉ lệ kênh | `python b2_ti_le.py val` | `out/ti_le_chon.json` |
| 3. Lưới validation (133 cấu hình × 24 điều kiện × 4 bộ) | `bash chay_val.sh` | `out/*_sim_val.npz` |
| 4. Chọn theo quy tắc | `python chon.py them`, chạy `python b3_mo_phong.py <bộ> val_them <danh sách>` cho từng bộ, rồi `python chon.py` | `out/them_val.json`, `out/chon.json`, mục 6 của `PROTOCOL.md` |
| 5. Chạy thử báo cáo trên validation | `python b4_bao_cao.py thu` | `out/THU_BAO_CAO_VAL.md` |
| 6. Khoá | `python khoa.py` | `out/KHOA_PROTOCOL.json` (từ chối nếu đã có tệp test) |
| 7. Test, một lần | `bash chay_test.sh` (kiểm mã băm trước) | `out/KET_QUA_TEST.md`, `out/ket_qua_test.json`, `out/ti_le_test.json` |
| Ca đối chiếu cho sản phẩm | `python xuat_golden_chia.py <tệp ra>` | 600 ca của `alloc_opt` (chia tối ưu theo dự báo) cho `apps/api/internal/modules/ai/testdata/stock_split_golden.json`; bản Go `ForecastSplit` phải ra đúng từng cái |

## Tệp

- `may_ai02.py`: máy mô phỏng chép từ `../ai01/may_mo_phong.py`, thêm giữ phần qua đêm (như sản phẩm), chuyển buổi sáng (luật `sku_transfer.go`), chia tối ưu theo dự báo, chuyển sớm trong ngày.
- `b3_mo_phong.py`: tên cấu hình `<khung>|<đầu kỳ>|<trong ngày>|<mô hình>[@hệ số][#tỉ lệ kênh]`, ví dụ `Q|toiuu|som2|lgbm_nb@20.0` (đề xuất).
- Tệp `.npz` (dữ liệu và kết quả từng mã) không đưa lên git; chạy lại các bước trên để có.
