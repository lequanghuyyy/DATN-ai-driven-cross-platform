# AI-01 · So sánh dự báo 24 giờ trên toàn bộ giao dịch H&M

> **Kết luận hiện tại** · [So sánh phân bổ với bốn mô hình trên 224 ngày](../../stock-mode/rolling224/README.md) · [Nghiên cứu bốn mô hình và quyết định k = 5 cho LightGBM](final/README.md) · [Mô hình và hướng dẫn bàn giao](final/HANDOFF.md). Phần dưới ghi nhận thí nghiệm ban đầu với Mean7 và hai hồi quy dùng **12 đặc trưng**. Báo cáo đồ án dùng bản sau với **22 đặc trưng**, vì vậy số của Poisson và NB2 khác nhau: WAPE của Poisson là 67,48% ở đây và 63,47% trong báo cáo, của NB2 là 72,74% và 65,28%. Mean7 không đổi, 79,57%.

**NB2 đạt điểm xác suất tốt nhất trên toàn bộ mã đủ lịch sử. Poisson có sai số số lượng thấp hơn NB2.** Trên 224 ngày kiểm tra, NB2 giảm điểm Brier 7,16% so với Mean7 làm trơn và 0,48% so với Poisson. Nếu chỉ xét những ngày mà mã hàng có bán trong 28 ngày trước đó, lợi thế so với Poisson còn 0,061%. Hiệu quả kinh doanh của việc chuyển chế độ tồn kho vẫn cần được đo riêng.

## 1. Dữ liệu và phạm vi

Dùng toàn bộ giao dịch của [H&M Personalized Fashion Recommendations trên Kaggle](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data?select=transactions_train.csv) qua [bản Parquet trên Hugging Face](https://huggingface.co/datasets/dinhlnd1610/HM-Personalized-Fashion-Recommendations). Đã đối chiếu SHA-256 của [bảy tệp giao dịch](https://huggingface.co/datasets/dinhlnd1610/HM-Personalized-Fashion-Recommendations/tree/main/transactions) và một tệp danh mục theo [phiên bản tải về](source.json). Hình ảnh và hồ sơ khách hàng không tham gia dự báo.

| Chỉ tiêu đã kiểm tra | Kết quả |
|---|---:|
| Thời gian | 20/09/2018 – 22/09/2020, 734 ngày |
| Dòng giao dịch | 31.788.324 |
| Kênh 1 và kênh 2 | 9.408.462 và 22.379.862 |
| Mã hàng trong danh mục | 105.542 |
| Nhóm sản phẩm | 47.224 |
| Mã từng có giao dịch | 104.547 |
| Mã đủ lịch sử để chấm ít nhất một ngày | 103.880 |

Mỗi dòng giao dịch được tính là một chiếc, giữ cả lượt mua lặp và cộng hai kênh theo ngày và `article_id`. Mã hàng này không có thông tin kích cỡ gốc. Từ ngày đầu tiên thấy một mã, những ngày tiếp theo không có giao dịch được ghi nhận bằng 0. Trước ngày đó, trạng thái của mã chưa biết. Không lọc mã theo doanh số tương lai. Quy tắc cần ít nhất 7 ngày lịch sử giống [thí nghiệm 183 mã](../nb2_hm183/README.md), nên 995 mã chưa từng bán và 667 mã xuất hiện quá muộn chưa có dự báo đủ điều kiện. Không suy diễn nhu cầu bị mất khi hết hàng từ số bán.

## 2. Kết quả trên 56 ngày cuối

Tập huấn luyện từ 27/09/2018 đến 30/06/2020 có 41.711.454 lượt mã hàng theo ngày, thuộc 95.275 mã. Tập hiệu chỉnh 01/07 – 28/07/2020 có 2.699.791 lượt. Tập kiểm tra 29/07 – 22/09/2020 có **5.625.553 lượt** và 2.019.082 chiếc bán ra. Có 91,29% lượt không phát sinh bán. Mã đủ lịch sử trong giai đoạn kiểm tra được chấm từ ngày đủ điều kiện.

| Phương pháp | Brier | NLL | MAE (chiếc) | WAPE | Độ lệch (chiếc) |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 0,014608 | 0,334227 | 0,295332 | 82,29% | 0,0934 |
| Poisson | 0,013626 | 0,296086 | 0,249736 | 69,58% | 0,0319 |
| Nhị thức âm (NB2) | 0,013488 | 0,267697 | 0,269475 | 75,08% | 0,0734 |
| Mean7 thuần ¹ | 0,013885 | ∞ | 0,231894 | 64,61% | 0,0220 |

Brier, NLL, MAE và WAPE càng thấp càng tốt. Độ lệch là dự báo trung bình trừ số bán trung bình, càng gần 0 càng tốt.

- **Brier** đo sai số bình phương của xác suất số bán đạt mức tồn giả định S. Tính trung bình đều cho S bằng 1, 2, 3, 5, 10 và 12 chiếc trên từng lượt. NB2 giảm Brier 7,67% so với Mean7 làm trơn, 1,02% so với Poisson và 2,86% so với Mean7 thuần.
- **NLL** là trung bình âm log xác suất gán cho số lượng bán được. NB2 đạt kết quả tốt nhất. Phương sai có điều kiện của NB2 là μ + αμ² với α ước lượng bằng 0,510409 ở lượt chính.
- **MAE** là sai số tuyệt đối trung bình của số lượng kỳ vọng. **WAPE** chia tổng sai số tuyệt đối cho tổng số bán. Poisson đứng đầu trong ba phương pháp chính theo cả hai chỉ số. Ưu thế MAE trước đây của NB2 trên 183 mã không lặp lại trên toàn danh mục.

¹ Mean7 của dự án tính (tổng bán 7 ngày trước + 0,5) / 7. Dòng bổ sung dùng trung bình thuần để đo ảnh hưởng của việc làm trơn. Cả hai dùng phân phối Poisson để tính xác suất. Mean7 thuần có MAE thấp nhất, nhưng gán xác suất 0 cho lượng bán dương trong 37.408 lượt thực sự có bán sau một tuần không bán. Do đó NLL vô hạn, ghi là `null` trong JSON.

## 3. Kết quả theo thời gian

Điểm Brier cho bốn giai đoạn năm 2020. Hai cột cuối chỉ xét mã có bán ít nhất một chiếc trong tối đa 28 ngày liền trước ngày dự báo. Cách chọn này không dùng doanh số ngày đích.

| Ngày kiểm tra | Số lượt | Mean7 làm trơn | Poisson | NB2 | Mean7 thuần | Poisson, có bán gần đây | NB2, có bán gần đây |
|---|---:|---:|---:|---:|---:|---:|---:|
| 12/02 – 07/04 | 4.783.350 | 0,0167618 | 0,0156838 | 0,0156400 | 0,0160770 | 0,0446251 | 0,0447031 |
| 08/04 – 02/06 | 5.108.582 | 0,0165234 | 0,0153832 | 0,0152801 | 0,0158664 | 0,0552021 | 0,0550674 |
| 03/06 – 28/07 | 5.342.338 | 0,0183833 | 0,0171384 | 0,0171318 | 0,0177378 | 0,0521327 | 0,0522974 |
| 29/07 – 22/09 | 5.625.553 | 0,0146078 | 0,0136259 | 0,0134875 | 0,0138845 | 0,0464920 | 0,0462327 |

### Gộp 224 ngày, toàn bộ 20.859.823 lượt

| Phương pháp | Brier | NLL | MAE (chiếc) | WAPE | Độ lệch (chiếc) |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 0,016538 | 0,385143 | 0,342393 | 79,57% | 0,0870 |
| Poisson | 0,015428 | 0,345527 | 0,290380 | 67,48% | 0,0152 |
| Nhị thức âm (NB2) | 0,015353 | 0,304650 | 0,313007 | 72,74% | 0,0618 |
| Mean7 thuần ¹ | 0,015860 | ∞ | 0,279981 | 65,07% | 0,0156 |

### Gộp 224 ngày, 6.326.007 lượt có bán gần đây

| Phương pháp | Brier | NLL | MAE (chiếc) | WAPE | Độ lệch (chiếc) |
|---|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 0,051697 | 1,086042 | 0,958683 | 67,91% | 0,1300 |
| Poisson | 0,049421 | 1,042721 | 0,879836 | 62,32% | -0,0137 |
| Nhị thức âm (NB2) | 0,049391 | 0,935549 | 0,985169 | 69,78% | 0,1709 |
| Mean7 thuần ¹ | 0,051138 | ∞ | 0,916091 | 64,89% | 0,0586 |

Nhóm có bán gần đây chiếm khoảng 30,3% lượt dự báo và 99,5% số chiếc bán được trong thời gian kiểm tra. Poisson và NB2 mỗi mô hình có Brier thấp hơn ở hai giai đoạn trong nhóm này. Với số lượng, Poisson có MAE thấp nhất trong bảng này. NB2 dự báo dư trung bình 0,171 chiếc mỗi lượt.

### Độ bất định của chênh lệch Brier

Bootstrap ghép cặp 2.000 lần theo nhóm `product_code`, giữ cùng các mã màu và tất cả các ngày của từng nhóm khi lấy mẫu. Khoảng 95% cho hiệu số âm có lợi cho NB2.

| Tập chấm | NB2 trừ Mean7 làm trơn | NB2 trừ Poisson |
|---|---:|---:|
| 56 ngày cuối, toàn bộ | [-0,0011429 đến -0,0010976] | [-0,0001509 đến -0,0001259] |
| 224 ngày, toàn bộ | [-0,0011998 đến -0,0011682] | [-0,0000827 đến -0,0000655] |
| 224 ngày, có bán gần đây | [-0,0023550 đến -0,0022568] | [-0,0000572 đến -0,0000043] |

Khoảng trên phản ánh biến thiên giữa nhóm sản phẩm, giữ cố định thời gian và mô hình. Bốn đợt kiểm tra không trùng ngày, nhưng dùng lại nhiều mã và một phần tập huấn luyện. Kết quả gộp là kiểm tra độ ổn định. Các ngày kiểm tra đã từng dùng trên mẫu nhỏ, nên cần thận trọng khi diễn giải đây là một phép xác nhận độc lập.

## 4. Ý nghĩa cho quyết định chuyển tồn chung và tồn riêng

Brier theo từng mức tồn giả định trong 56 ngày cuối. Mỗi hàng dùng cùng 5.625.553 lượt, D là lượng bán thực tế của ngày đích.

| S (chiếc) | Lượt D ≥ S | Mean7 làm trơn | Poisson | NB2 | Mean7 thuần |
|---:|---:|---:|---:|---:|---:|
| 1 | 489.991 | 0,0395158 | 0,0344584 | 0,0338159 | 0,0355326 |
| 2 | 278.089 | 0,0195904 | 0,0191477 | 0,0189862 | 0,0193804 |
| 3 | 190.583 | 0,0134105 | 0,0133132 | 0,0131708 | 0,0133154 |
| 5 | 111.837 | 0,0081287 | 0,0081088 | 0,0080581 | 0,0080921 |
| 10 | 46.945 | 0,0038711 | 0,0037438 | 0,0038190 | 0,0038619 |
| 12 | 36.258 | 0,0031306 | 0,0029838 | 0,0030751 | 0,0031246 |

NB2 đạt điểm thấp nhất tại S bằng 1, 2, 3 và 5. Poisson đứng đầu ở S bằng 10 và 12. Thứ hạng này cũng xuất hiện khi gộp 224 ngày. Cách gán trọng số cho tồn thực tế của cửa hàng có thể ảnh hưởng lựa chọn mô hình.

Giả sử đang ở chế độ tồn chung, dùng ngưỡng đề xuất chuyển sang tồn riêng khi xác suất vượt 10%. Tại S bằng 3, Poisson phát 330.072 tín hiệu, trong đó 171.970 lượt có D ≥ 3. NB2 phát 374.220 tín hiệu, trong đó 176.697 lượt có D ≥ 3. Đổi sang NB2 tạo thêm **44.148 tín hiệu để nhận diện thêm 4.727 lượt chạm tồn**. Đây là so sánh số tín hiệu độc lập theo ngày. Số chuyển chế độ thực tế còn phụ thuộc chế độ trước đó và việc cấp lại hàng.

**Đề xuất cho AI-01.** Giữ NB2 làm ứng viên cho xác suất chạm tồn thấp và Poisson làm đối chứng. Cần đánh giá cùng quy tắc chuyển đổi trên dữ liệu có tồn, lịch nhập, trạng thái theo kênh và độ trễ đồng bộ để đo số chiếc bán vượt, doanh số mất do chia tồn và số lần chuyển. Brier giảm 7,16% chưa cho biết tỷ lệ giảm bán vượt.

## 5. Phương pháp và cách tái lập

Hai hồi quy dùng chung bộ 12 đặc trưng như thí nghiệm trước. Sáu biến số gồm trung bình 7 và tối đa 28 ngày, số bán cách 1 và 7 ngày, tỷ lệ ngày có bán, độ dài lịch sử. Sáu biến còn lại mã hóa thứ trong tuần. Dự báo từng ngày với dữ liệu sẵn có đến hết ngày trước đó. Mỗi đợt chuẩn hóa biến số trên tập huấn luyện và chọn riêng mức phạt L2 theo NLL của 28 ngày hiệu chỉnh. Cả hai mô hình chọn 0,0001 trong năm giá trị từ 0,0001 đến 1 ở cả bốn đợt. Mean7 được tính trực tiếp. Sau khi chốt mô hình, hệ số giữ cố định trong 56 ngày chấm.

Để tiết kiệm bộ nhớ, [mã tạo đặc trưng](design.py) gộp các quan sát có cùng đầu vào khi huấn luyện. Giữ số lượt và tổng số bán theo đầu vào cùng bảng tần số của biến đích cho các thành phần còn lại của hàm hợp lý. Lượt chính có 4.107.163 đầu vào phân biệt đại diện đủ 41.711.454 quan sát huấn luyện. Khi chấm điểm, mỗi cặp mã hàng và ngày được tính riêng.

**Kiểm tra đã thực hiện cục bộ.** Doanh số từng ngày của 183 mã trùng khớp toàn bộ 134.322 ô lịch. Khi huấn luyện lại trên mẫu đó, sai khác lớn nhất giữa các điểm của quy trình mới và quy trình trước dưới 0,000001. Phép kiểm chứng dựng lại đầu vào từng dòng trên toàn bộ lượt chính, kiểm tra điều kiện tối ưu và NLL hiệu chỉnh, rồi tính lại sai số và xác suất với SciPy trên 5.625.553 lượt kiểm tra. Các điểm đối chiếu nằm trong sai số tuyệt đối 10⁻¹⁰. Mã và báo cáo kiểm thử kỹ thuật được giữ cục bộ.

Chạy từ thư mục gốc dự án trong môi trường Python 3.12 đã cài các thư viện ở [requirements.txt](requirements.txt). Nếu đã có dữ liệu đệm khớp mã băm, bước tải sẽ dùng lại tệp hiện có.

```powershell
py -3.12 -B docs/ai/forecast/hm_full/download.py
py -3.12 -B docs/ai/forecast/hm_full/prepare.py
py -3.12 -B docs/ai/forecast/hm_full/train.py
py -3.12 -B docs/ai/forecast/hm_full/score.py
```

Dữ liệu đệm đặt tại `apps/ai/results/hm_all/`, nằm ngoài Git. [Quy trình chuẩn bị](prepare.py) tạo [thống kê dữ liệu](data.json). [Quy trình huấn luyện](train.py) lưu [hệ số và thông tin chọn mô hình của cả bốn lượt](models.json). [Quy trình chấm điểm](score.py) lưu [kết quả đầy đủ](results.json), gồm độ lệch, khoảng tin cậy, số tín hiệu và số lượt chạm từng mức tồn. Đây là các tệp của thí nghiệm ban đầu, không phải mô hình ứng dụng đang dùng. Ứng dụng dùng [LightGBM 22 đặc trưng](final/README.md).
