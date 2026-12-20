# Protocol nghiên cứu AI-01 · chọn chế độ tồn theo từng SKU

Bản này được khoá (ghi mã băm vào `out/KHOA_PROTOCOL.json`) TRƯỚC khi chạy bất kỳ phép tính nào trên tập test. Mọi lựa chọn dưới đây chỉ dùng tập train và validation.

## 1. Câu hỏi

- **RQ1.** Mô hình nào dự báo tốt hơn số bán 24 giờ và xác suất chạm tồn của từng SKU?
- **RQ2.** Dùng dự báo để chọn chế độ tồn có tốt hơn luôn tồn chung, luôn tồn riêng và ngưỡng tồn cố định không? Phần lợi nào đến từ mô hình học máy?
- **RQ3.** Lợi ích phụ thuộc thế nào vào độ trễ đồng bộ, độ dồn đơn và mức tồn?

## 2. Dữ liệu

| | H&M | M5 |
|---|---|---|
| Nguồn | `transactions_train.csv` (Kaggle), đã gộp ngày × mã × kênh | `sales_train_evaluation.csv` (M5, Walmart) |
| Một SKU | một `article_id` | một `item_id` trong một bang |
| Nơi bán cùng một kho | 2 kênh thật của H&M | cửa hàng trong cùng bang: California 4, Texas 3, Wisconsin 3 |
| Train (ngày đích) | 27/9/2018 – 30/6/2020 | d_1128 – d_1857 |
| Validation | 1/7 – 28/7/2020 (28 ngày) | d_1858 – d_1885 (28 ngày) |
| Test | 29/7 – 22/9/2020 (56 ngày) | d_1886 – d_1941 (56 ngày) |
| Mã để mô phỏng | 8.505 | 2.473 / 2.577 / 2.566 |

- Chọn mã chỉ bằng 56 ngày ngay trước validation: bán trung bình ≥ 0,2 chiếc/ngày và mỗi nơi bán ≥ 3 chiếc. H&M thêm 6.000 mã ngẫu nhiên (seed 20261219) chỉ để train.
- M5 còn 28 ngày d_1942 – d_1969 trong tệp `sales_test_evaluation.csv`. Nghiên cứu này KHÔNG đọc tệp đó, để dành cho lần kiểm tra sau.
- **Đã bị nhìn trước:** 56 ngày test của H&M từng được dùng trong các lần thăm dò trước ngày 19/12/2026 với 1.400 mã (top 200 và mix 1.200). Phần M5 d_1886 – d_1941 chưa từng được mở.
- THẬT: số bán mỗi ngày của từng nơi bán. GIẢ LẬP: mức tồn, lịch nhập, giờ đặt đơn trong ngày, độ trễ, sự cố.

## 3. Mô hình dự báo (RQ1)

Đích: tổng số chiếc của một SKU trong ngày kế tiếp, cộng mọi nơi bán. Đầu vào giống ứng dụng: tối đa 28 ngày bán gần nhất của chính SKU và thứ trong tuần; cần ít nhất 7 ngày lịch sử.

| Tên | Giá trị trung bình | Phân phối |
|---|---|---|
| `tb7` | (tổng 7 ngày + 0,5) / 7, không train | Poisson |
| `tb7_nb` | như trên | nhị thức âm, độ phân tán ước lượng trên 28 ngày cuối của train |
| `pois` | hồi quy Poisson, 12 cột đặc trưng của ứng dụng | Poisson |
| `pois_nb` | như trên | nhị thức âm, độ phân tán ước lượng như `tb7_nb` |
| `nb2` | hồi quy nhị thức âm NB2, 12 cột | nhị thức âm, một hệ số phân tán ước lượng cùng mô hình |
| `lgbm_nb` | LightGBM mục tiêu Poisson, 22 đặc trưng từ cùng 28 ngày | nhị thức âm, độ phân tán ước lượng như `tb7_nb` |

- Độ phân tán của `*_nb`: log(alpha) = a + b·log(mu); dạng (hằng số hay phụ thuộc mu) chọn bằng điểm log trên validation.
- LightGBM: số vòng chọn bằng dừng sớm trên 28 ngày cuối của train, sau đó train lại trên toàn bộ train.
- Mô hình KHÔNG train lại sau validation. Tệp mô hình dùng cho test là tệp đã lưu ở bước validation (mã băm trong tệp khoá).
- Chỉ số: điểm log âm trung bình (chính), sai số tuyệt đối, WAPE, độ lệch, tỉ lệ rơi trong P10–P90, độ đúng của xác suất đuôi quanh 10% và 1%.
- Khoảng tin cậy 95%: lấy lại mẫu theo cụm sản phẩm (H&M: 7 chữ số đầu của mã; M5: item trong bang), ghép cặp, 2.000 lần, seed 20261219.

## 4. Mô phỏng (RQ2, RQ3)

Máy mô phỏng theo sự kiện ở `may_mo_phong.py`; kiểm tra ở `kiem_may_mo_phong.py` (trùng bản mô phỏng cũ trên 8.000 ca; tồn riêng không bao giờ bán vượt; trễ 0 không bán vượt).

- Mỗi chiếc bán thật trong ngày là một yêu cầu mua 1 chiếc ở đúng nơi bán đó, giờ đặt ngẫu nhiên.
- Kênh nhận đơn khi số đang hiện ≥ 1. Kênh khác thấy đơn này sau L = I + P (đọc đơn I, đẩy tồn P, I = P = L/2).
- Tồn chung: mỗi kênh hiện toàn bộ tồn mà nó biết. Tồn riêng: chia theo tỉ lệ bán 28 ngày (nửa đời 7 ngày), đủ hàng thì mỗi kênh ít nhất 1 chiếc; chia lại mỗi đầu kỳ.
- Tự chuyển phần (khi bật): kênh vừa bán hết phần của mình được chuyển từ kênh còn nhiều nhất, kể cả chiếc cuối; mất I + P + I + P = 2L.
- Quyết định chế độ một lần đầu mỗi kỳ, áp dụng ngay (giả định mọi việc của kỳ trước đã xong).
- Tồn: mức = nhu cầu 14 ngày (theo 28 ngày trước) × hệ số ngẫu nhiên; nhập bù lên mức đó mỗi 14 ngày; tồn đầu = 10–100% mức.
- Đơn được nhận khi kho thật đã hết = 1 chiếc bán vượt. Yêu cầu bị từ chối khi kho thật còn = 1 lượt bị chặn.

**24 điều kiện** = 3 mức tồn × 2 kiểu đơn × 4 tình trạng đồng bộ:

- Tồn: khan (0,6–1,1 lần nhu cầu 14 ngày), vừa (1,0–1,6), nhiều (1,6–2,4).
- Đơn: rải đều cả ngày; dồn dập (60% số đơn rơi vào một giờ).
- Đồng bộ: trễ 30 giây; trễ 5 phút; trễ 60 phút; trễ 30 giây kèm sự cố (20% số ngày có một kênh mất kết nối 3 giờ, hệ thống biết sau 5 phút).

Seed mô phỏng: validation 1–3, test 11–14. Kết quả mỗi SKU lấy trung bình các seed rồi mới lấy lại mẫu theo cụm.

## 5. Chính sách so sánh

| Mã | Chính sách | Tham số chỉnh trên validation |
|---|---|---|
| A | Luôn tồn chung | không |
| A+ | Tồn chung, có sự cố thì tạm chia riêng tới khi hết sự cố | không |
| B0 | Luôn tồn riêng, không tự chuyển | không |
| B1 | Luôn tồn riêng, tự chuyển | không |
| C | Ngưỡng tồn cố định: chia khi tồn ≤ K, mở lại khi tồn > 2K | K ∈ {1, 2, 3, 5, 8, 12, 20, 30, 50} |
| D | Xác suất chạm tồn: chia khi P(nhu cầu 24h ≥ tồn) > p, mở lại khi < p/10 | bản định trước p = 10%; bản chỉnh p ∈ {0,5% … 70%} |
| G | Luật chi phí theo độ trễ: chia khi (hệ số × bán vượt kỳ vọng nếu để chung) > (số bán mất kỳ vọng nếu chia riêng) | hệ số ∈ {0,25 … 640} |

- D và G chạy với từng mô hình dự báo. C, D, G mặc định có tự chuyển; có thêm bản không tự chuyển (`_kc`).
- G dùng thêm độ trễ L của kênh và tỉ lệ bán theo kênh; khi phát hiện sự cố, G tính lại cho các SKU đang để chung.
- G có ba bản, khác nhau ở cách ước lượng hai vế:
  - **Bản 1 (`cp`)**: bán vượt = P(nhu cầu > tồn) × số đơn lọt trong lúc trễ (theo tốc độ bán trung bình, hệ số giờ cao điểm 2), không quá phần nhu cầu vượt tồn. Bán mất khi chia riêng có tự chuyển = phần chờ chuyển (2L).
  - **Bản 2 (`cp2`)**: như bản 1, cộng thêm vào vế bán mất phần "chiếc cuối chỉ hiện ở một kênh, khách còn lại đều tới kênh khác".
  - **Bản 3 (`cp3`)**: như bản 2, và số đơn lọt tính theo tốc độ bán của đúng ngày bán hết.
- Mỗi họ có đúng một tham số được chỉnh. Hai cách chỉnh: một giá trị chung cho cả 24 điều kiện (chính), và giá trị riêng cho từng điều kiện (đối chứng mạnh, coi như biết trước môi trường).
- **Chi phí** trên 1.000 chiếc khách muốn mua = hệ số × bán vượt + (số giao của tồn chung − số giao). Hệ số = một chiếc bán vượt tệ bằng mấy chiếc bán mất. Mức chính là 3; báo cáo thêm 1 và 10.

## 6. Lựa chọn đã khoá (chỉ dùng validation)

**Bản của luật chi phí: bản 2.** Chi phí hệ số 3 trên validation, trung bình 24 điều kiện, mô hình `lgbm_nb`, tham số tốt nhất của từng họ (tham số → chi phí):

| Bộ | Luôn chung | Luôn riêng, tự chuyển | Ngưỡng tồn | Xác suất | Chi phí bản 1 | Chi phí bản 2 | Chi phí bản 3 |
|---|---:|---:|---:|---:|---:|---:|---:|
| H&M | 0,669 | 0,383 | 50 → 0,384 | 35% → 0,258 | 10 → 0,173 | **40 → 0,148** | 10 → 0,170 |
| M5 California | 2,130 | 1,517 | 50 → 1,553 | 20% → 0,993 | 4 → 0,833 | **20 → 0,651** | 6 → 0,676 |
| M5 Texas | 1,986 | 1,769 | 50 → 1,916 | 50% → 1,193 | 6 → 0,823 | **20 → 0,638** | 6 → 0,689 |
| M5 Wisconsin | 1,922 | 1,374 | 50 → 1,448 | 35% → 1,017 | 6 → 0,676 | **20 → 0,526** | 6 → 0,558 |

Bản 2 thấp nhất ở cả bốn bộ và ở cả ba hệ số chi phí.

**Mô hình của đề xuất: `lgbm_nb`**, chọn theo RQ1 (điểm log validation tốt nhất ở cả H&M và M5). Trên validation, đổi mô hình trong cùng luật chi phí bản 2 chỉ làm chi phí đổi vài phần trăm:

| Bộ | tb7 | tb7_nb | pois | pois_nb | nb2 | lgbm_nb |
|---|---:|---:|---:|---:|---:|---:|
| H&M | 0,151 | 0,152 | 0,148 | 0,151 | 0,148 | 0,148 |
| M5 California | 0,627 | 0,664 | 0,615 | 0,647 | 0,669 | 0,651 |
| M5 Texas | 0,635 | 0,652 | 0,636 | 0,653 | 0,646 | 0,638 |
| M5 Wisconsin | 0,552 | 0,533 | 0,547 | 0,536 | 0,532 | 0,526 |

Vì vậy dự đoán trước khi mở test: K5 nhiều khả năng ra "chưa đủ bằng chứng".

**Đề xuất chạy trên test** = `cp2:lgbm_nb`, hệ số chỉnh trên validation của chính bộ đó, một giá trị cho cả 24 điều kiện:

| Bộ | Hệ số chi phí 1 | Hệ số chi phí 3 (chính) | Hệ số chi phí 10 |
|---|---:|---:|---:|
| H&M | 10 | 40 | 160 |
| M5 California | 4 | 20 | 80 |
| M5 Texas | 6 | 20 | 80 |
| M5 Wisconsin | 6 | 20 | 80 |

Hệ số chỉnh được lớn hơn hệ số chi phí nhiều lần: công thức ước lượng bán vượt thấp hơn thực tế mô phỏng (nhất là khi đơn dồn dập) nên cần hệ số lớn để bù. Trên test có chạy thêm cùng luật với hệ số đặt đúng bằng 1, 3, 10 (không chỉnh) và với hệ số chỉnh được trên bộ khác (20 và 40) để thấy độ nhạy.

Tham số của mọi họ khác nằm trong `out/*_chon.json`. Danh sách cấu hình chạy trên test do hàm `test_names` trong `a3_mo_phong.py` sinh ra từ các tệp đó và `out/de_xuat.json`; không có cấu hình nào được thêm sau khi xem test.

Bản không tự chuyển của đề xuất: `cp_kc:lgbm_nb` (bản 1 và bản 2 trùng nhau khi không có tự chuyển).

## 7. Tiêu chí kết luận định trước

Áp dụng trên test, từng bộ dữ liệu. "Rõ" nghĩa là khoảng tin cậy 95% không chứa 0.

- **K1 (dự báo).** `lgbm_nb` tốt hơn `tb7_nb` nếu chênh điểm log rõ dưới 0 trên cả H&M và M5.
- **K2 (so với luôn tồn chung).** Đề xuất đạt nếu chi phí hệ số 3 rõ thấp hơn và số giao giảm không quá 1 trên 1.000 (0,1%).
- **K3 (so với luôn tồn riêng có tự chuyển).** Báo cáo ở cả ba hệ số 1, 3, 10. Chỉ nói "tốt hơn" ở hệ số nào có chênh rõ dưới 0; nếu rõ trên 0 thì nói thẳng luôn tồn riêng tốt hơn ở hệ số đó.
- **K4 (so với ngưỡng tồn cố định đã chỉnh).** Chênh chi phí hệ số 3 rõ dưới 0.
- **K5 (đóng góp của học máy trong quyết định).** Cùng luật chi phí bản 2, `lgbm_nb` so với `tb7_nb` (chính) và so với `tb7`, `pois` (phụ): rõ dưới 0 thì "có đóng góp", chứa 0 thì "chưa đủ bằng chứng", rõ trên 0 thì "không có lợi".
- **K6 (luật chi phí so với luật xác suất).** Cùng mô hình, luật chi phí bản 2 so với luật xác suất đã chỉnh: như K5.
- Kết quả bất lợi vẫn được báo cáo đầy đủ.

## 8. Hạn chế đã biết trước khi chạy

1. Tồn, giờ đặt, độ trễ, sự cố là giả lập. Không có độ trễ đo trên kênh thật.
2. Số bán được coi là nhu cầu; những ngày H&M hay Walmart hết hàng thật thì nhu cầu bị ghi thấp.
3. Dự báo dùng lịch sử bán đầy đủ ở mọi nhánh; trong thực tế nhánh nào chặn nhiều thì lịch sử của nó cũng thấp đi.
4. Quyết định chỉ làm đầu kỳ và áp dụng tức thì; chưa mô phỏng rủi ro trong lúc đổi chế độ đầu kỳ.
5. Khách bị chặn không quay lại và không sang kênh khác.
6. H&M chỉ có 2 nơi bán và mã H&M là mẫu + màu, không tới size. M5 là hàng tạp hoá, nơi bán là cửa hàng thật chứ không phải sàn.
7. Luật chi phí được phát triển qua ba bản trên validation (bản 1 → 3 trên H&M, rồi so trên cả bốn bộ), nên con số validation của nó lạc quan hơn các họ khác; con số test không bị ảnh hưởng.
8. Hệ số của luật chi phí được chỉnh trong chính 24 điều kiện mô phỏng. Sang môi trường thật phải chỉnh lại bằng dữ liệu thật.
9. Chi phí là thước đo tự đặt (hệ số 1, 3, 10), không phải tiền.
