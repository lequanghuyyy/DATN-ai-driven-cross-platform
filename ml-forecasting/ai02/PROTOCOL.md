# Protocol nghiên cứu AI-02 · giữ phần riêng của từng kênh cho đúng chỗ

Viết ngày 20/12/2026, TRƯỚC khi xem kết quả validation của AI-02. Mục 6 (các lựa chọn) do `chon.py` điền tự động từ validation theo đúng quy tắc ở mục 5. Toàn bộ tệp này, các tệp code và `out/chon.json` được ghi mã băm vào `out/KHOA_PROTOCOL.json` trước khi chạy bất kỳ phép tính nào trên tập test.

## 1. Bối cảnh và câu hỏi

AI-01 chọn mỗi sáng: để tồn chung hay chia riêng cho từng SKU. Khi đã chia riêng, mỗi kênh chỉ bán được phần của mình; khách tới kênh đã hết phần thì mất đơn dù kênh khác còn hàng. AI-02 lo phần này.

Đọc code sản phẩm (`syncing/allocation_core_sync.go`, ngày 20/12): khi đang chia riêng, bán một chiếc chỉ trừ phần của kênh bán; **không có chia lại mỗi sáng, không có chuyển trong ngày**. Hàng nhập thêm chia theo tỉ lệ của lần chia đầu. Tính năng AI-02 hiện có (`sku_transfer.go`) gợi ý mỗi sáng một lần chuyển tối đa 2 chiếc, kênh nguồn giữ ít nhất 1, khi lợi ích kỳ vọng ≥ 0,25 chiếc, và cần quản trị viên duyệt trong 60 phút đầu. Bộ mô phỏng AI-01 lại giả định chia lại mỗi sáng, nên các con số "không tự chuyển" của AI-01 lạc quan hơn sản phẩm thật.

- **RQ1.** Cách giữ phần hiện tại của sản phẩm làm mất bao nhiêu so với các cách khác, trong cả hệ thống có luật AI-01?
- **RQ2.** Chuyển trong ngày (khi một kênh hết, hoặc sớm hơn khi còn 1–2 chiếc) có đáng không, tính cả số lần phải ghi lên kênh?
- **RQ3.** Dự báo (và học máy) giúp gì cho việc chia phần: chia tối ưu theo dự báo có hơn chia theo tỉ lệ bán không; LightGBM có hơn trung bình 7 ngày không?
- **RQ4.** Tỉ lệ bán của từng kênh nên ước lượng thế nào?

## 2. Dữ liệu

Giữ nguyên dữ liệu, mã, mô hình và độ phân tán đã khoá của AI-01 (`ai01/PROTOCOL.md`, `ai01/out/KHOA_PROTOCOL.json`). Không train lại mô hình nào.

| | H&M (2 kênh thật) | M5 (cửa hàng trong cùng bang: California 4, Texas 3, Wisconsin 3) |
|---|---|---|
| Validation (chọn mọi tham số) | 1/7 – 28/7/2020 | d_1858 – d_1885 |
| Test của AI-02 | 29/7 – 22/9/2020 (56 ngày) | **d_1942 – d_1969 (28 ngày)** |
| Tình trạng test | **Đã mở một lần cho AI-01** (và các lần thăm dò trước đó) | **Chưa ai mở**: tệp `sales_test_evaluation.csv` đọc lần đầu ngày 20/12 ở `b1_du_lieu.py`, không in chỉ số nào trước khi khoá |
| Mã mô phỏng | 8.505 | 2.473 / 2.577 / 2.566 (cùng danh sách của AI-01) |

- Kết luận chính của AI-02 dựa trên **M5 d_1942 – d_1969**. H&M test là bằng chứng phụ: trên đó AI-01 đã báo cáo "luôn chia riêng, có/không tự chuyển" và luật AI-01 có/không tự chuyển, nên người viết đã biết trước "tự chuyển khi hết có ích" trên H&M test. Không chỉnh gì trên H&M test.
- Dự báo cho d_1942 – d_1969 dùng mô hình M5 đã khoá của AI-01; đặc trưng của ngày t chỉ dùng các ngày trước t.
- THẬT: số bán mỗi ngày của từng nơi bán. GIẢ LẬP (như AI-01): mức tồn, lịch nhập 14 ngày, giờ đặt đơn, độ trễ, sự cố.

## 3. Mô phỏng

Máy mô phỏng `may_ai02.py` chép từ `ai01/may_mo_phong.py`, thêm ba thứ; phần chép cho ra đúng từng con số của AI-01 trên validation H&M (`kiem_may.py`, 144/144 ô). Cùng 24 điều kiện (3 mức tồn × 2 kiểu đơn × 4 tình trạng đồng bộ), cùng seed (validation 1–3, test 11–14).

**Đầu kỳ, khi SKU vẫn đang chia riêng:**

| Mã | Cách làm |
|---|---|
| `giu` | Như sản phẩm: giữ phần cuối ngày hôm trước; hàng nhập thêm chia theo tỉ lệ của lần chia đầu |
| `sang<t>` | `giu` + một lần chuyển buổi sáng đúng luật AI-02 của sản phẩm (Poisson, ≤ 2 chiếc, nguồn giữ 1, lợi ích ≥ t), coi như được duyệt ngay |
| `chialai` | Chia lại theo tỉ lệ bán mỗi sáng (mỗi kênh ít nhất 1 khi đủ hàng), như AI-01 |
| `toiuu` | Chia lại mỗi sáng tối ưu theo dự báo: mỗi kênh 1 chiếc khi đủ hàng, rồi từng chiếc giao cho kênh có P(nhu cầu kênh ≥ phần + 1) lớn nhất; nhu cầu kênh ~ nhị thức âm(tổng dự báo × tỉ lệ kênh) |

**Trong ngày:** `khong`; `het` (một kênh hết phần thì chuyển từ kênh còn nhiều nhất, như AI-01); `som1`, `som2` (gọi chuyển khi kênh còn ≤ 1 hoặc ≤ 2 chiếc, đưa cặp kênh về đúng tỉ lệ, không lấy chiếc cuối của nguồn khi đích chưa hết). Mỗi lần chuyển: giảm nguồn, đọc lại, tăng đích (mất 2L), 2 lượt ghi. Chia riêng không bao giờ bán vượt (đã kiểm 384 cấu hình).

**Hai khung:**

- `R|…` luôn chia riêng: tách riêng tác dụng của cách giữ phần (mô tả, không dùng để chọn).
- `Q|…` cả hệ thống: luật chi phí AI-01 chọn chung/riêng mỗi sáng (bản 1 khi không chuyển trong ngày, bản 2 khi có), hệ số luật ∈ {5, 10, 20, 40, 80}, mô hình `lgbm_nb`.

**Chi phí** (như AI-01) trên 1.000 chiếc khách muốn mua = hệ số × bán vượt + (số giao của luôn tồn chung − số giao). Mức chính hệ số 3; báo cáo thêm 1 và 10. Báo cáo thêm: lượt ghi kênh trên mỗi đơn, số lần chuyển trong ngày và buổi sáng trên 100 mã-ngày.

**Khoảng tin cậy 95%:** lấy lại mẫu theo cụm sản phẩm (H&M: 7 chữ số đầu của mã; M5: từng item), ghép cặp, 2.000 lần, seed 20261220. Kết quả mỗi SKU lấy trung bình các seed rồi cộng qua 24 điều kiện.

## 4. Ước lượng tỉ lệ kênh (RQ4)

`b2_ti_le.py`: điểm log âm trên mỗi chiếc của luật nhân bội, các SKU-ngày có bán. Cách: chia đều; cộng có trọng số nửa đời h ∈ {3, 7, 14, 999} + 0,5 mỗi kênh (`rw7` là cách đang dùng); kéo về tỉ lệ chung của bộ dữ liệu với sức kéo k ∈ {1, 3, 10, 30}. Chọn cách tốt nhất trên validation; trên test báo cáo chênh so với `rw7`. Cách tốt nhất được thử thêm trong mô phỏng ở cấu hình đề xuất (độ nhạy), không thay `rw7` trong các so sánh chính.

## 5. Quy tắc chọn (chỉ dùng validation, áp dụng máy móc bởi `chon.py`)

Sản phẩm chỉ cài được một cách làm, nên mọi lựa chọn là **một cấu hình chung cho cả hai họ dữ liệu**. Điểm của một cấu hình trên validation = trung bình của hai tỉ số "chi phí hệ số 3 / chi phí của sản phẩm hiện tại": một cho H&M, một cho M5 (trung bình tỉ số của ba bang). Chi phí của mỗi bộ là trung bình 24 điều kiện. Thấp hơn là tốt hơn.

- **Đề xuất** = cấu hình `Q|…|lgbm_nb@g` có điểm thấp nhất.
- **Sản phẩm hiện tại** = `Q|giu|khong|lgbm_nb@20` (cố định: đúng hệ số mặc định 20 của sản phẩm).
- **AI-02 hiện tại** = `Q|sang0.25|khong|lgbm_nb@20` (cố định; giả định quản trị viên duyệt ngay mọi gợi ý, tức là cận trên của tính năng hiện có).
- **Như AI-01 giả định** = tốt nhất trong `Q|chialai|khong|…`.
- **Tốt nhất không chuyển trong ngày** = tốt nhất trong `Q|…|khong|…`.
- **Tốt nhất không chia lại mỗi sáng** = tốt nhất trong `Q|giu|…` và `Q|sang…|…` có chuyển trong ngày (gần sản phẩm nhất: chỉ thêm chuyển trong ngày).
- **Tiết kiệm lượt ghi** = tốt nhất trong các cấu hình có lượt ghi / đơn không quá của luôn tồn chung trên cả bốn bộ.
- **Chia tối ưu** và **chia theo tỉ lệ** cùng cách trong ngày với đề xuất: tốt nhất trong `Q|toiuu|<x>|…` và trong `Q|chialai|<x>|…`.
- **Đề xuất với TB7 + nhị thức âm** và **với TB7 Poisson**: cùng đầu kỳ và trong ngày với đề xuất; hệ số luật chọn lại trên validation cho từng mô hình (lượt chạy thêm `val_them`, vẫn chỉ trên validation, theo cùng điểm).
- **Đề xuất với tỉ lệ kênh tốt nhất** của mục 4 (cách tốt nhất của từng bộ), cùng hệ số.

Hoà điểm (chênh < 1e-9) thì lấy cấu hình đứng trước trong danh sách lưới. Tập test chạy: luôn tồn chung, 32 cấu hình `R|…` và các cấu hình trên. Không thêm cấu hình nào sau khi xem test.

## 6. Lựa chọn đã khoá

(điền bởi `chon.py` từ validation; bản đầy đủ ở `out/chon.json`)

| Vai trò | Cấu hình | Điểm (tỉ số so với sản phẩm hiện tại) | H&M | CA | TX | WI |
|---|---|---|---|---|---|---|
| de_xuat | `Q|toiuu|som2|lgbm_nb@20.0` | 0.043 | 0.133 | 0.577 | 0.574 | 0.472 |
| san_pham_hien_tai | `Q|giu|khong|lgbm_nb@20.0` | 1.000 | 5.193 | 9.953 | 8.835 | 8.541 |
| ai02_hien_tai | `Q|sang0.25|khong|lgbm_nb@20.0` | 0.560 | 3.063 | 5.401 | 4.617 | 4.485 |
| nhu_ai01 | `Q|chialai|khong|lgbm_nb@20.0` | 0.064 | 0.226 | 0.801 | 0.796 | 0.704 |
| tot_nhat_khong_chuyen_trong_ngay | `Q|toiuu|khong|lgbm_nb@20.0` | 0.062 | 0.215 | 0.779 | 0.780 | 0.686 |
| tot_nhat_khong_chia_lai | `Q|sang0.05|som2|lgbm_nb@20.0` | 0.061 | 0.198 | 0.907 | 0.747 | 0.655 |
| tiet_kiem_luot_ghi | `Q|toiuu|som2|lgbm_nb@20.0` | 0.043 | 0.133 | 0.577 | 0.574 | 0.472 |
| chia_toi_uu | `Q|toiuu|som2|lgbm_nb@20.0` | 0.043 | 0.133 | 0.577 | 0.574 | 0.472 |
| chia_ti_le | `Q|chialai|som2|lgbm_nb@20.0` | 0.043 | 0.137 | 0.585 | 0.586 | 0.478 |
| de_xuat_tb7_nb | `Q|toiuu|som2|tb7_nb@20.0` | 0.043 | 0.136 | 0.588 | 0.582 | 0.478 |
| de_xuat_tb7 | `Q|toiuu|som2|tb7@40.0` | 0.044 | 0.138 | 0.578 | 0.586 | 0.512 |
| luôn tồn chung | `chung` | | 0.669 | 2.130 | 1.986 | 1.922 |

Tỉ lệ kênh tốt nhất trên validation: hm `rw3`, m5ca `co14_30`, m5tx `co7_10`, m5wi `co14_10`.
Số cấu hình chạy trên test: hm 43, m5ca 43, m5tx 43, m5wi 43.

**Quan sát trên validation, ghi trước khi mở test:** cách sản phẩm đang làm (giữ phần qua đêm, không chuyển) tốn hơn cả luôn tồn chung (H&M 5,19 so với 0,67; M5 8,5–10,0 so với 1,9–2,1), vì kênh đã hết phần đứng ở 0 tới lần nhập hàng sau. Cấu hình đề xuất cũng là cấu hình "tiết kiệm lượt ghi" (ghi ít hơn luôn tồn chung trên cả bốn bộ). Kiểm script báo cáo bằng `b4_bao_cao.py thu` (chạy trên validation). Kiểm dữ liệu `kiem_du_lieu.py`, kiểm máy `kiem_may.py`: tất cả đạt.

## 7. Tiêu chí kết luận định trước

Trên test, từng bộ (H&M, California, Texas, Wisconsin), chênh chi phí hệ số 3 của đề xuất trừ cấu hình so sánh. "Rõ" = khoảng tin cậy 95% không chứa 0. Kết luận chính dựa trên ba bang M5 (test chưa mở): "đạt" khi cả ba bang rõ cùng chiều; H&M là bằng chứng phụ.

- **K1 (so với sản phẩm hiện tại).** Đề xuất đạt nếu chi phí hệ số 3 rõ thấp hơn.
- **K2 (so với AI-02 hiện tại).** Như K1. Nếu không rõ: tính năng hiện có đã đủ.
- **K3 (giá trị của chuyển trong ngày).** Đề xuất (nếu có chuyển trong ngày) so với tốt nhất không chuyển trong ngày.
- **K4 (dự báo trong việc chia phần).** Chia tối ưu so với chia theo tỉ lệ, cùng cách trong ngày: rõ dưới 0 thì "có đóng góp", chứa 0 thì "chưa đủ bằng chứng", rõ trên 0 thì "không có lợi".
- **K5 (học máy).** Đề xuất với `lgbm_nb` so với `tb7_nb` (chính) và `tb7` (phụ): như K4.
- **K6 (công sức).** Báo cáo lượt ghi / đơn và số lần chuyển của đề xuất và của sản phẩm hiện tại. Nếu đề xuất ghi nhiều hơn luôn tồn chung, kết luận phải nêu cấu hình tiết kiệm lượt ghi cùng chi phí của nó.
- **K7 (tỉ lệ kênh).** Chênh điểm log của cách tốt nhất so với `rw7`, và chênh chi phí của đề xuất khi dùng cách đó.
- Kết quả bất lợi vẫn báo cáo đầy đủ.

## 8. Hạn chế đã biết

1. Tồn, giờ đặt, độ trễ, sự cố là giả lập (như AI-01). Không có độ trễ đo trên kênh thật.
2. Luật AI-02 hiện tại được mô phỏng như được duyệt ngay lúc 8:00; thực tế cần người duyệt trong 60 phút đầu, nên con số của nó là cận trên.
3. Hàng nhập thêm khi giữ phần được chia theo tỉ lệ của lần chia đầu, đúng như sản phẩm. Sản phẩm còn có thể chia lại khi danh sách kênh đổi; mô phỏng không có việc đó.
4. Chuyển trong ngày được mô phỏng là tự động. Sản phẩm hiện chưa có cơ chế này: nếu được chọn, cần xây thêm và cần kiểm trên kênh thật.
5. M5 là hàng tạp hoá, nơi bán là cửa hàng; H&M chỉ có 2 nơi bán. Tỉ lệ giữa các nơi bán là thật.
6. Khách bị chặn không quay lại, không sang kênh khác.
7. Test M5 của AI-02 chỉ có 28 ngày (ít hơn 56 ngày của AI-01).
8. Người viết đã biết kết quả test AI-01 (tự chuyển khi hết có ích trên H&M và trên M5 d_1886 – d_1941) khi thiết kế AI-02.
