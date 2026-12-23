# AI-02 · Giữ phần riêng của từng kênh cho đúng chỗ (kết quả nghiên cứu)

Làm ngày 20/12/2026. Quy tắc chọn được viết và khoá (mã băm) trước khi mở tập test; test chạy đúng một lần. Code, protocol và bảng số đầy đủ: `ml-forecasting/ai02/` (`PROTOCOL.md`, `out/KET_QUA_TEST.md`).

## 1. Tóm tắt

1. **Cách sản phẩm giữ phần (trước bản sửa 20/12/2026) làm mất nhiều hàng.** Khi một SKU đang chia riêng, sản phẩm không bao giờ chia lại: kênh nào bán hết phần thì đứng ở 0 tới lần nhập hàng sau, dù kênh khác còn hàng. Trên test, cách này tốn **5,9 điểm** (H&M) và **7,1–9,8 điểm** (M5) trên 1.000 cái khách muốn mua. Luôn tồn chung, tức không làm gì, chỉ tốn 0,77 và 1,95–2,29 điểm.
2. **Đề xuất:** mỗi sáng chia lại phần cho các kênh theo dự báo, và trong ngày khi một kênh còn ≤ 2 chiếc thì tự chuyển hàng từ kênh còn nhiều sang. Chi phí còn **0,14** (H&M) và **0,49–0,58** (M5): thấp hơn sản phẩm hiện tại 14–43 lần, thấp hơn luôn tồn chung 3,6–5,6 lần. Số cái bán vượt ít hơn luôn tồn chung 8–13 lần. Số lần ghi lên kênh còn ít hơn luôn tồn chung.
3. **AI-02 hiện có** (mỗi sáng gợi ý chuyển tối đa 2 chiếc, quản trị viên duyệt) chỉ gỡ được khoảng một nửa thiệt hại (2,9 điểm H&M; 3,7–5,6 điểm M5), dù trong mô phỏng đã coi mọi gợi ý được duyệt ngay.
4. **Phần lớn lợi ích đến từ việc chia lại mỗi sáng.** Chỉ cần chia lại mỗi sáng, chưa chuyển trong ngày, chi phí đã còn 0,22 (H&M) và 0,71–0,78 (M5). Chuyển sớm trong ngày giảm thêm 25–38% nữa.
5. **Học máy đóng góp ít.** Chia "tối ưu theo dự báo" chỉ hơn chia theo tỉ lệ bán một chút (0,003–0,013 điểm). LightGBM hơn trung bình 7 ngày rõ ở 2/3 bang M5 nhưng rất nhỏ. Kết luận chạy được bằng mô hình đơn giản.

## 2. Câu hỏi, bằng một ví dụ

Áo A còn 10 cái, đang chia riêng: Shopee 6, Lazada 4. Hôm nay Shopee bán 6, Lazada bán 1.

- **Sản phẩm bây giờ:** Shopee 0 / Lazada 3. Sáng mai vẫn 0 / 3 vì không ai chia lại. Khách vào Shopee thấy hết hàng, mất đơn, trong khi kho còn 3 cái. Tình trạng này kéo dài tới lần nhập hàng sau. Khi nhập thêm, hàng mới lại được chia theo tỉ lệ của lần chia đầu (6 : 4), không theo tỉ lệ bán gần đây.
- **Chia lại mỗi sáng:** sáng mai còn 3 cái, chia lại theo dự báo, ví dụ Shopee 2 / Lazada 1.
- **Chuyển sớm trong ngày:** trưa nay Shopee còn 2 cái, hệ thống tự chuyển bớt từ Lazada sang để hai kênh về đúng tỉ lệ bán, trước khi Shopee chạm 0.

Câu hỏi: làm cách nào thì ít mất đơn nhất vì hàng nằm sai kênh, mà không phải ghi lên kênh quá nhiều lần?

## 3. Dữ liệu và cách làm

- **Tập test chính:** 28 ngày cuối của M5 (23/5 – 19/6/2016), 3 bang (California 4 cửa hàng, Texas 3, Wisconsin 3), khoảng 2.500 sản phẩm mỗi bang. Tệp chứa 28 ngày này chưa ai đọc trước ngày 20/12. Dự báo cho các ngày đó dùng đúng mô hình đã khoá của AI-01, không train lại.
- **Tập test phụ:** H&M (2 kênh, 8.505 sản phẩm, 29/7 – 22/9/2020). Tập này đã mở một lần cho AI-01.
- **Chọn cách làm trên validation:** H&M 1/7 – 28/7/2020, M5 d_1858 – d_1885. Chỉ chọn **một** cấu hình chung cho mọi bộ dữ liệu, vì sản phẩm chỉ cài được một cách.
- **Phần thật:** số bán từng ngày của từng kênh. **Phần giả lập** (như AI-01): mức tồn, lịch nhập 14 ngày, giờ khách đặt, độ trễ đồng bộ (30 giây, 5 phút, 60 phút, có sự cố). Có tất cả 24 điều kiện; mỗi điều kiện chạy 4 lần với hạt ngẫu nhiên khác nhau.
- **Điểm thiệt hại** (như AI-01): một cái bán trùng (bán vượt tồn) tính 3 điểm; một cái bán được ít hơn so với luôn tồn chung tính 1 điểm. Tính trên 1.000 cái khách muốn mua, thấp hơn là tốt hơn. Khoảng tin cậy 95% lấy lại mẫu theo cụm sản phẩm.
- **Mọi cấu hình đều dùng luật AI-01** để chọn mỗi sáng: tồn chung hay chia riêng. Chỉ khác nhau ở cách giữ phần khi đang chia riêng.

## 4. Kết quả trên test

Điểm thiệt hại (hệ số 3), trung bình 24 điều kiện:

| Cách làm | H&M | California | Texas | Wisconsin |
|---|---:|---:|---:|---:|
| Luôn tồn chung (không làm gì) | 0,765 | 2,285 | 2,083 | 1,951 |
| **Sản phẩm hiện tại**: giữ phần, không chuyển | 5,934 | 9,839 | 8,404 | 7,123 |
| AI-02 hiện có: giữ phần + chuyển buổi sáng (duyệt ngay) | 2,907 | 5,564 | 4,463 | 3,702 |
| Chia lại theo tỉ lệ mỗi sáng (cách AI-01 đã giả định) | 0,231 | 0,802 | 0,793 | 0,720 |
| Chia lại tối ưu mỗi sáng, không chuyển trong ngày | 0,222 | 0,770 | 0,781 | 0,710 |
| Giữ phần + chuyển buổi sáng (ngưỡng 0,05) + chuyển khi kênh còn ≤ 2 | 0,203 | 0,868 | 0,761 | 0,654 |
| **Đề xuất**: chia lại tối ưu mỗi sáng + chuyển khi kênh còn ≤ 2 | **0,137** | **0,554** | **0,582** | **0,490** |

Các phép so đã định trước (đề xuất trừ cách so sánh; âm là đề xuất tốt hơn). "Rõ" nghĩa là khoảng tin cậy 95% không chứa 0.

| So với | H&M | California | Texas | Wisconsin | Kết luận |
|---|---:|---:|---:|---:|---|
| K1 Sản phẩm hiện tại | −5,80 | −9,29 | −7,82 | −6,63 | rõ tốt hơn ở cả 4 |
| K2 AI-02 hiện có | −2,77 | −5,01 | −3,88 | −3,21 | rõ tốt hơn ở cả 4 |
| K3 Tốt nhất khi không chuyển trong ngày | −0,086 | −0,216 | −0,199 | −0,219 | rõ tốt hơn ở cả 4 |
| K4 Chia tối ưu trừ chia theo tỉ lệ | −0,004 | −0,013 | −0,005 | −0,003 | rõ tốt hơn ở cả 4, nhưng rất nhỏ |
| K5 LightGBM trừ TB7 + nhị thức âm | −0,001 | −0,022 | −0,013 | −0,004 | rõ ở California, Texas; không rõ ở H&M, Wisconsin → chưa đủ bằng chứng (tiêu chí cần cả 3 bang M5) |
| K5 phụ: LightGBM trừ TB7 + Poisson | −0,012 | −0,026 | −0,022 | −0,037 | rõ tốt hơn ở cả 4, nhỏ |

Với hệ số 1 và hệ số 10 (bán trùng tính nhẹ hơn hoặc nặng hơn), K1, K2, K3 vẫn rõ ở cả 4 bộ.

**Công sức (K6):**

| | H&M | California | Texas | Wisconsin |
|---|---:|---:|---:|---:|
| Lượt ghi lên kênh / đơn: luôn tồn chung | 0,91 | 2,69 | 1,83 | 1,83 |
| Lượt ghi lên kênh / đơn: sản phẩm hiện tại | 0,79 | 2,33 | 1,58 | 1,60 |
| Lượt ghi lên kênh / đơn: **đề xuất** | **0,75** | **2,11** | **1,47** | **1,48** |
| Lần chuyển trong ngày / 100 sản phẩm-ngày: đề xuất | 0,5 | 7,0 | 3,7 | 3,8 |
| Ngày ở chế độ chia riêng: sản phẩm hiện tại / đề xuất | 5,4% / 9,9% | 9,3% / 16,1% | 7,3% / 11,8% | 7,6% / 12,5% |

Đề xuất ghi ít hơn cả luôn tồn chung, vì khi chia riêng, một đơn bán ra không phải cập nhật các kênh khác. Đề xuất dùng bản luật AI-01 có tính tới việc chuyển trong ngày, nên chọn chia riêng nhiều ngày hơn.

**Theo tình trạng đồng bộ:** đề xuất hơn sản phẩm hiện tại ở cả bốn tình trạng (trễ 30 giây, 5 phút, 60 phút, có sự cố), ở mọi bộ dữ liệu. Chênh lớn nhất là khi trễ 5–60 phút.

**Theo mức bán:** với mã bán ít (0,2–1 cái/ngày) trên M5, đề xuất chỉ nhỉnh hơn luôn tồn chung một chút (2,14–2,16 so với 2,31–2,42). Lợi ích lớn nằm ở mã bán từ 1 cái/ngày trở lên.

**Tỉ lệ bán của từng kênh (K7):** kéo tỉ lệ của từng mã về tỉ lệ chung của cửa hàng đoán tốt hơn cách đang dùng một chút trên cả 3 bang M5, và hạ thêm 0,005–0,014 điểm. Trên H&M, cách chọn được ở validation (ưu tiên ngày gần) lại kém hơn trên test, không đổi gì về chi phí. Kết luận: giữ cách đang dùng là được, đây chỉ là chỉnh nhỏ.

## 5. Ý nghĩa cho sản phẩm

1. **Phải sửa trước tiên: chia lại mỗi sáng cho SKU đang chia riêng.** *(Đã làm ngày 20/12/2026: sản phẩm chia lại theo dự báo, đúng cấu hình `Q|toiuu|khong|lgbm_nb@20`; xem `docs/ai/stock-mode/README.md` mục 2–3. Đoạn dưới đây tả lỗi trước khi sửa.)* Hiện tại `applyPendingStockModes` chỉ áp dụng khi khuyến nghị **khác** chế độ đang chạy (`SKUModeDecisionsToApply`: `recommended_mode <> stock_mode`; `ApplyStockMode` trả về ngay khi `in_effect`). Vì vậy SKU ở chế độ chia riêng giữ mãi phần cũ. Chỉ cần mỗi sáng tính lại phần theo dự báo (cùng tỉ lệ AI-01 đang lưu) và áp dụng, chi phí giảm từ 5,9 xuống khoảng 0,22 (H&M). Đây cũng là điều AI-01 đã giả định khi báo cáo con số 0,231: **con số đó chỉ đúng khi sản phẩm có bước chia lại mỗi sáng.**
2. **Sau đó: tự chuyển trong ngày khi một kênh còn ≤ 2 chiếc.** Giảm thêm 25–38%. Cần cơ chế tự động (không chờ duyệt), đọc lại tồn của kênh trước khi cộng sang kênh nhận, như bộ thực thi chuyển phần của AI-02 đang làm cho từng lần duyệt.
3. **Chuyển buổi sáng có duyệt (AI-02 hiện có)** nên để làm công cụ phụ cho quản trị viên. Riêng nó không đủ.
4. Mô hình dự báo đơn giản (trung bình 7 ngày + nhị thức âm) đã đủ cho phần chia; LightGBM chỉ hơn rất ít.

## 6. Hạn chế

1. Tồn, lịch nhập, giờ đặt, độ trễ và sự cố là giả lập. Chưa đo trên kênh thật.
2. Chuyển trong ngày được mô phỏng là tự động và đúng luật. Sản phẩm chưa có cơ chế này (chia lại mỗi sáng thì đã có từ 20/12/2026).
3. AI-02 hiện có được mô phỏng như được duyệt ngay lúc 8:00, nên con số của nó là cận trên.
4. M5 là hàng tạp hoá và nơi bán là cửa hàng. H&M chỉ có 2 kênh. Tỉ lệ bán giữa các nơi là thật.
5. Khách bị chặn không quay lại, không sang kênh khác.
6. Test M5 chỉ có 28 ngày. H&M test đã mở trước cho AI-01, và người làm đã biết kết quả AI-01 khi thiết kế AI-02.

## 7. Chạy lại

Trong `ml-forecasting/ai02/`, dùng Python có `numba`, `lightgbm`, `scipy`. Cần dữ liệu và kết quả AI-01 ở `ml-forecasting/ai01/out/`; dữ liệu bán H&M không có trong repo, xem `ml-forecasting/ai01/README.md`.

| Bước | Lệnh |
|---|---|
| Dữ liệu M5 nối dài + dự báo bằng mô hình AI-01 | `python b1_du_lieu.py` |
| Kiểm dữ liệu, kiểm máy mô phỏng | `python kiem_du_lieu.py`, `python kiem_may.py` |
| Tỉ lệ kênh trên validation | `python b2_ti_le.py val` |
| Lưới validation | `bash chay_val.sh` |
| Chọn theo quy tắc | `python chon.py them`, chạy `b3_mo_phong.py <bộ> val_them …`, rồi `python chon.py` |
| Khoá | `python khoa.py` |
| Test một lần + báo cáo | `bash chay_test.sh` |
