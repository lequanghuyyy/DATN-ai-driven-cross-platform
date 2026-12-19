# AI-01 · Dự báo số bán và xác suất chạm tồn trong 24 giờ

**Đề xuất thử nghiệm tiếp với hồi quy nhị thức âm (NB2)** nếu đầu ra dùng để chuyển giữa tồn chung và tồn riêng là xác suất số bán ngày mai đạt mức tồn S. NB2 có điểm Brier thấp nhất trong cả bốn giai đoạn trên mẫu H&M 183 mã. Với mục tiêu giảm sai số tuyệt đối của số lượng dự báo, trung bình 7 ngày thuần lại tốt nhất. Đây là kết quả thăm dò trên số bán quan sát được.

## 1. So sánh với hai phương pháp của dự án

Giai đoạn kiểm tra chính từ 29/07 đến 22/09/2020 có 10.248 cặp mã hàng và ngày, tổng cộng 4.159 chiếc. Có 85,43% cặp không phát sinh bán. Ba phương pháp dự báo trên cùng các cặp. Đã tái tạo kết quả [đối chứng trước đây](../ket_qua_ai01_hm183.json) với sai số tuyệt đối dưới 10⁻⁸ ở cả bốn chỉ số.

| Phương pháp | Brier | NLL | MAE (chiếc) | WAPE |
|---|---:|---:|---:|---:|
| Mean7 làm trơn | 0,024335 | 0,481400 | 0,369438 | 91,03% |
| Hồi quy Poisson | 0,024098 | 0,480288 | 0,372792 | 91,86% |
| Hồi quy nhị thức âm (NB2) | 0,023388 | 0,457961 | 0,361723 | 89,13% |

Các chỉ số càng thấp càng tốt. Brier đo sai số bình phương giữa xác suất dự báo và sự kiện số bán đạt S. Mỗi cặp mã hàng và ngày được chấm ở sáu mức S giả định có trọng số bằng nhau. NLL là trung bình của âm log xác suất gán cho số bán thực tế. MAE là sai số tuyệt đối trung bình của lượng bán kỳ vọng. WAPE chia tổng sai số tuyệt đối cho tổng số bán, nên cùng thứ hạng với MAE trên cùng tập.

NB2 giảm Brier tương đối **3,89% so với Mean7 làm trơn** và **2,94% so với Poisson**. Mức giảm MAE tương ứng là 0,0077 và 0,0111 chiếc mỗi mã mỗi ngày. Cả ba đều dự báo cao hơn số bán bình quân, với độ lệch +0,0660 chiếc ở NB2, +0,0811 ở Poisson và +0,0844 ở Mean7 làm trơn.

### Độ bất định của chênh lệch

Khoảng tin cậy 95% từ 2.000 lần lấy mẫu lại theo 120 nhóm sản phẩm, giữ ghép cặp giữa các dự báo. Dấu âm có lợi cho NB2.

| Chênh lệch | Brier | NLL | MAE |
|---|---:|---:|---:|
| NB2 trừ Mean7 làm trơn | -0,001428 đến -0,000488 | -0,032460 đến -0,016054 | -0,014012 đến -0,002746 |
| NB2 trừ Hồi quy Poisson | -0,000938 đến -0,000491 | -0,027458 đến -0,017756 | -0,014209 đến -0,007214 |

Các khoảng trên phản ánh biến thiên giữa các nhóm sản phẩm trong 56 ngày này. Phép lấy mẫu giữ nguyên trục thời gian, không điều chỉnh cho việc đã xem nhiều kết quả.

## 2. Hai phép kiểm tra bổ sung

**Bỏ làm trơn Mean7.** Đối chứng của dự án tính (tổng bán 7 ngày + 0,5) / 7. Trung bình thuần dùng tổng bán 7 ngày / 7. Hai cách chênh nhau 0,0714 chiếc mỗi ngày, đáng kể với mã ít bán.

- Mean7 thuần đạt MAE **0,313636** và WAPE **77,28%**, thấp hơn NB2. Trong cả bốn giai đoạn, Mean7 thuần đều có MAE thấp nhất. Các giá trị dùng chấm MAE đều là trung bình dự báo, chưa tối ưu riêng cho MAE.
- Dùng phân phối Poisson với trung bình thuần cho Brier **0,023748**. Chênh lệch Brier của NB2 trừ Mean7 thuần là −0,000360, khoảng 95% từ −0,000842 đến +0,000071. Riêng 56 ngày cuối chưa đủ bằng chứng để kết luận NB2 hơn Mean7 thuần theo Brier.
- Có 189 lượt thực tế bán được hàng sau một tuần bán bằng 0. Mean7 thuần kết hợp Poisson gán xác suất 0 cho số bán dương ở những lượt này, khiến NLL vô hạn. Trong tệp JSON, NLL được ghi là `null` kèm số lượt như vậy.

**Giữ nguyên lượng bán kỳ vọng do NB2 dự báo.** Nếu dùng chính kỳ vọng đó với phân phối Poisson, Brier là 0,023760. Dùng phân phối NB2 cho Brier 0,023388. Khoảng 95% của hiệu số từ −0,000624 đến −0,000142. Điều này cho thấy cách tính xác suất từ cùng một kỳ vọng có đóng góp vào kết quả. Đây là phép phân tích bổ sung sau khi huấn luyện.

## 3. Mức tồn nào có lợi cho NB2?

Mỗi hàng dưới đây giả sử tồn khả dụng luôn bằng S trong toàn bộ 10.248 lượt kiểm tra chính. D là số bán quan sát trong ngày. Các cột điểm đều là Brier.

| S (chiếc) | Số lượt D ≥ S | Mean7 làm trơn | Poisson | NB2 |
|---:|---:|---:|---:|---:|
| 1 | 1493 | 0,082209 | 0,081726 | 0,078171 |
| 2 | 665 | 0,031239 | 0,030972 | 0,030511 |
| 3 | 404 | 0,017016 | 0,016803 | 0,016676 |
| 5 | 217 | 0,007399 | 0,007470 | 0,007565 |
| 10 | 91 | 0,004219 | 0,003923 | 0,003899 |
| 12 | 67 | 0,003927 | 0,003691 | 0,003511 |

NB2 đứng đầu ở 5/6 mức so với hai phương pháp của dự án. Mức S = 1 đóng góp khoảng 71% tổng cải thiện Brier so với Mean7 làm trơn và 84% so với Poisson. Ở S = 5, Mean7 làm trơn có điểm tốt nhất trong ba phương pháp. Thứ hạng chung có thể thay đổi nếu phân bố tồn thực tế khác cách gán trọng số đều.

**Tác động của ngưỡng 10%.** Giả sử đang dùng tồn chung và S = 1. Nếu xác suất vượt 10% thì đề xuất chuyển sang tồn riêng. Trong 1.493 lượt thực tế bán ít nhất một chiếc, Poisson phát tín hiệu cho 1.409 lượt và NB2 cho 1.385 lượt. Tổng số tín hiệu lần lượt là 5.488 và 4.808. NB2 giảm 680 tín hiệu, đồng thời bỏ sót thêm 24 lượt có bán. NB2 vẫn dự báo tổng cộng khoảng 2.031 lượt có bán, cao hơn 1.493 lượt quan sát.

Các tín hiệu được tính riêng từng ngày, chưa xét chế độ hôm trước hay việc cấp lại tồn. Số bán đạt tồn và số đơn nhận vượt khả năng đáp ứng là hai sự kiện khác nhau. Cần đo cả số chiếc bán vượt, số bán mất do chia tồn, tỷ lệ đáp ứng và số lần chuyển thực tế khi chạy cùng quy tắc hai ngưỡng, lịch nhập và độ trễ đồng bộ.

## 4. Độ ổn định theo thời gian

Brier ở bốn giai đoạn kiểm tra, mỗi giai đoạn 56 ngày trong năm 2020. Mỗi lượt huấn luyện lại mô hình bằng dữ liệu quá khứ và chọn hệ số phạt trên 28 ngày ngay trước giai đoạn kiểm tra.

| Khoảng ngày | Mean7 làm trơn | Poisson | NB2 | Mean7 thuần |
|---|---:|---:|---:|---:|
| 12/02 – 07/04 | 0,053139 | 0,052468 | 0,050896 | 0,052597 |
| 08/04 – 02/06 | 0,039858 | 0,038963 | 0,038010 | 0,039564 |
| 03/06 – 28/07 | 0,043826 | 0,042878 | 0,041626 | 0,043313 |
| 29/07 – 22/09 | 0,024335 | 0,024098 | 0,023388 | 0,023748 |

Gộp 40.992 lượt dự báo cho 26.723 chiếc bán ra trên 224 ngày.

| Phương pháp | Brier | NLL | MAE (chiếc) | WAPE |
|---|---:|---:|---:|---:|
| Mean7 làm trơn | 0,040290 | 0,744740 | 0,558081 | 85,61% |
| Hồi quy Poisson | 0,039602 | 0,734455 | 0,557579 | 85,53% |
| Hồi quy nhị thức âm (NB2) | 0,038480 | 0,692291 | 0,548024 | 84,06% |
| Mean7 thuần (bổ sung) | 0,039806 | ∞ | 0,510368 | 78,29% |

Trên dữ liệu gộp, hiệu Brier của NB2 trừ Mean7 thuần có khoảng 95% từ −0,001828 đến −0,000901. Bốn giai đoạn kiểm tra không trùng ngày, nhưng dùng lại các mã hàng và một phần dữ liệu huấn luyện. Chúng cho thấy độ ổn định theo thời gian trên mẫu này. Mẫu 183 mã và giai đoạn cuối đã được khảo sát trước, nên cần tập xác nhận chưa dùng để chọn mô hình.

## 5. Cách huấn luyện và chạy lại

- Mẫu cục bộ tại `octoflow_hm_products/octoflow_hm_products/du_lieu_ban_hang` dùng mã hàng H&M, thiếu kích cỡ gốc và tồn khả dụng thực tế. Mẫu được chọn sẵn nên có thể có thiên lệch chọn mã. Không thể suy ra nhu cầu bị mất khi hết hàng chỉ từ số bán. Phạm vi kết luận giới hạn ở 183 mã này, khác tập 1.200 mã trên nhánh nghiên cứu.
- Lượt chính có 80.008 quan sát huấn luyện từ 27/09/2018 đến 30/06/2020, 5.124 quan sát hiệu chỉnh từ 01/07 đến 28/07/2020. Giữ hệ số cố định trong mỗi đợt kiểm tra. Dự báo từng ngày với lịch sử cập nhật đến hết ngày trước đó, tối thiểu 7 ngày.
- Hai hồi quy dùng cùng 12 biến gồm mức bán 7 và 28 ngày, số bán cách 1 và 7 ngày, tỷ lệ ngày có bán, độ dài lịch sử và 6 biến thứ trong tuần. Chuẩn hoá biến số theo tập huấn luyện. Mỗi mô hình tự chọn mức phạt L2 theo NLL hiệu chỉnh từ cùng 5 giá trị từ 0,0001 đến 1. Cả hai chọn 0,0001 ở lượt chính.
- Poisson giả định phương sai có điều kiện bằng kỳ vọng μ. NB2 dùng liên kết log, phương sai μ + αμ². Tối ưu đồng thời hệ số hồi quy và log α trên tập huấn luyện với hai điểm khởi tạo. Ước lượng α ở lượt chính là 0,378495. Tham số này khác hệ số phạt L2.

Từ thư mục gốc dự án, chạy với Python 3.12 và phiên bản thư viện ghi ở [kết quả JSON](results.json). Mã đọc phiên bản Git cục bộ `f863c06fd635435f56ab44bfe6c152964a35ea1b` để giữ nguyên quy trình dựng dữ liệu và hai phương pháp đối chứng.

```powershell
py -3.12 -B docs/ai/forecast/nb2_hm183/compare.py
```

[Mã chạy so sánh](compare.py) gọi [mô hình NB2](negative_binomial.py), kiểm tra đạo hàm, đối chiếu kết quả cũ nếu có và xác nhận dự báo sau khi nạp lại tham số. Đầu ra gồm [tham số NB2 của lượt chính](model_nb2.json), [kết quả chi tiết](results.json) và `apps/ai/results/ai01_hm183_nb2/predictions.csv` được tạo cục bộ. Mô hình thử nghiệm chưa được cài vào ứng dụng.
