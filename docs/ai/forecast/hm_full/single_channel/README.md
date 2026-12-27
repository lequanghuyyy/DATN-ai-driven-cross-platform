# Kiểm tra mô hình H&M khi chỉ có lịch sử bán của một kênh

**Kết luận.** Giữ nguyên LightGBM 22 đặc trưng đã học trên tổng hai kênh, rồi chỉ dùng lịch sử kênh 2 để dự báo lượng bán kênh 2. Trong 56 ngày đánh giá, WAPE đạt **69,34%** so với **97,98%** của Mean7 làm trơn. Với các SKU có bán trong 28 ngày trước ngày dự báo, mức giảm WAPE là **7,43 điểm phần trăm**. Đây là bằng chứng hồi cứu cho việc dùng mô hình khi phạm vi đầu vào thu hẹp.

## Cách trả lời hội đồng

> Nhóm em huấn luyện mô hình trên tổng lượng bán theo SKU của H&M. Trong phần mềm, số bán của một SKU gồm các kênh online đang tham gia và quầy, cùng phạm vi với tổng hai kênh này. Với SKU không bán tại quầy, đầu vào chỉ còn kênh online. Vì phạm vi khi đó hẹp hơn lúc huấn luyện, nhóm giữ nguyên mô hình và kiểm tra lại bằng lịch sử lẫn số bán thực tế của riêng kênh 2, được dùng làm đại diện cho online. Trên các SKU có bán trong 28 ngày gần nhất, WAPE của LightGBM là 67,49%, của Mean7 là 74,92%. Kết quả này ủng hộ việc dùng mô hình để dự báo trên phạm vi hẹp hơn. Hiệu quả của việc chia tồn khi quầy cùng bán được đánh giá riêng bằng mô phỏng, xem [kết quả tính quầy](../../../stock-mode/counter/README.md).

## Kết quả từ 29/07 đến 22/09/2020

Quy ước kênh 2 đại diện cho online dựa trên [Bảng 1 của báo cáo TUM và inovex](https://www.mdsi.tum.de/fileadmin/w00cet/di-lab/pdf/TUM-DI-LAB___inovex_WS2022_Final_Report.pdf#page=8). Nhóm chưa xác minh được tên kênh từ tài liệu chính thức của H&M. Vì vậy, bảng giữ nguyên mã `sales_channel_id` và báo cáo riêng cả hai mã. Kết quả gộp dùng để kiểm tra lại quy trình.

| Phạm vi | Lượt SKU–ngày | Số chiếc | WAPE LightGBM | WAPE Mean7 | MAE LightGBM | MAE Mean7 |
|---|---:|---:|---:|---:|---:|---:|
| Kênh 2, đủ lịch sử | 5.295.393 | 1.295.909 | 69,34% | 97,98% | 0,1697 | 0,2398 |
| Kênh 2, có bán trong 28 ngày trước | 1.122.768 | 1.290.287 | 67,49% | 74,92% | 0,7756 | 0,8610 |
| Kênh 1, đủ lịch sử | 3.951.039 | 683.946 | 75,49% | 112,23% | 0,1307 | 0,1943 |
| Kênh 1, có bán trong 28 ngày trước | 1.056.634 | 675.715 | 72,93% | 81,95% | 0,4664 | 0,5241 |
| Tổng hai kênh, đủ lịch sử | 5.625.553 | 2.019.082 | 62,36% | 82,29% | 0,2238 | 0,2953 |

Mỗi hàng dùng cùng tập SKU–ngày cho cả hai phương pháp. WAPE bằng tổng sai số tuyệt đối chia tổng số chiếc bán, nên có thể vượt 100%. MAE là sai số tuyệt đối trung bình, tính bằng chiếc trên mỗi lượt SKU–ngày. Các hàng có lượng bán và điều kiện đủ lịch sử khác nhau. Không thể lấy 69,34% trừ 62,36% để quy phần chênh cho việc bỏ POS.

### Vì sao nên trình bày cả hai kết quả kênh 2?

- **Độ bao phủ.** Có 97.722 mã đủ lịch sử ít nhất một ngày. Hai phương pháp cùng chấm 1.295.909 trong 1.458.239 chiếc bán ở kênh 2 (88,87%). Có 162.330 chiếc thuộc các lượt chưa đủ 7 ngày lịch sử, nằm ngoài kết quả.
- **Ảnh hưởng của SKU lâu không bán.** Trong các lượt đủ lịch sử, 78,80% không bán chiếc nào trong cửa sổ 28 ngày trước. Với lịch sử toàn số 0, Mean7 làm trơn vẫn dự báo 0,5/7 chiếc. Nhóm này đóng góp 74,17% tổng mức giảm sai số tuyệt đối. Nhóm có bán gần đây chiếm 99,57% lượng bán được chấm và phản ánh rõ hơn mức cải thiện trên hàng đang bán.
- **Độ ổn định.** LightGBM có tổng sai số tuyệt đối thấp hơn Mean7 trong 55/56 ngày trên toàn bộ mẫu kênh 2 và 53/56 ngày với nhóm có bán gần đây. Mức giảm WAPE lần lượt là 28,64 và 7,43 điểm phần trăm, với khoảng tin cậy 95% tương ứng từ 26,45 đến 31,64 và từ 5,96 đến 9,20 điểm phần trăm.
- **Sai lệch còn lại.** Tổng lượng dự báo của LightGBM cao hơn tổng lượng bán quan sát được khoảng 8,53% trên mẫu kênh 2 đủ lịch sử. WAPE thấp hơn Mean7 chưa bảo đảm dự báo sát cho từng SKU.

## Phương pháp và giới hạn

1. Nạp [mô hình bàn giao](../final/HANDOFF.md) `hm_x22_last_walk_f0` với 240 cây, học đến 30/06/2020 và hiệu chỉnh đến 28/07/2020. Không huấn luyện lại, chọn lại đặc trưng hoặc thay đổi tham số. Kết quả 60,77% trong nghiên cứu gốc gộp bốn đợt, còn tệp bàn giao tương ứng với đợt cuối.
2. Với từng phạm vi, tính lịch sử từ ngày đầu tiên mã có bán trong chính phạm vi đó. Chỉ lấy 7–28 ngày trước ngày đích và thứ của ngày đích. Cập nhật lịch sử từng ngày từ số bán đã quan sát. Không dùng giao dịch kênh còn lại để xác định ngày bắt đầu hay tính đặc trưng. Mean7 bằng (tổng 7 ngày trước + 0,5) / 7.
3. Chấm dự báo trung bình của LightGBM và Mean7 với cùng lượng bán quan sát. Kiểm tra bổ sung trên nhóm có ít nhất một chiếc bán trong tối đa 28 ngày trước, chọn riêng cho từng ngày. H&M dùng `article_id` làm đại diện SKU và chỉ có ngày giao dịch. Chưa kiểm chứng được ranh giới kỳ 08:00 của sản phẩm hay nhu cầu bị che khi hết hàng.
4. Ước lượng khoảng tin cậy bằng bootstrap ghép cặp theo khối tròn 7 ngày, lấy 10.000 mẫu với seed 20261224. Mỗi mẫu dùng cùng ngày cho cả hai phương pháp, tính lại tỷ lệ từ tổng sai số và tổng số bán. Với khối 14 ngày, khoảng của nhóm có bán gần đây là 6,24–8,83 điểm phần trăm. Khoảng này chỉ mô tả biến động theo thời gian trong giai đoạn ngắn đã khảo sát.
5. Tập H&M này đã được xem trong nghiên cứu trước. Phép thử chỉ đánh giá dự báo điểm trên từng kênh của cùng bộ dữ liệu. Chưa đánh giá độ hiệu chỉnh NB2, hiệu quả của k = 5, chi phí vận hành, khả năng áp dụng cho một shop mới hoặc tương tác giữa quầy và nhiều sàn. Phần cuối có [đánh giá riêng](../../../stock-mode/counter/README.md) bằng mô phỏng.

## Tái lập

Chạy từ gốc repo với Python 3.12 và [thư viện nghiên cứu](../lightgbm_walk/requirements.txt). Dữ liệu đệm nằm ở `apps/ai/results/hm_all` hoặc thư mục do `HM_CACHE` chỉ định. Ba tệp đầu vào gồm [q.npy](../prepare.py), [channel1.npy](../simulation/prepare_replay.py) và [channel2.npy](../channel_allocation/fit_channels.py). Kênh 2 bằng tổng trừ kênh 1. Các tệp đệm lớn nằm ngoài Git.

```powershell
$env:OMP_NUM_THREADS = '4'
$env:OPENBLAS_NUM_THREADS = '1'
& 'apps/ai/.venv-ai12/Scripts/python.exe' -B 'docs/ai/forecast/hm_full/single_channel/evaluate.py'
```

[Mã đánh giá](evaluate.py) kiểm tra mã băm của ba ma trận và mô hình, đối chiếu tổng hai kênh theo từng ô, kiểm tra mẫu đặc trưng với mã sản phẩm và đối chiếu cả hai phương pháp trên dữ liệu gộp với [kết quả đợt cuối](../model22_significance/forecast_periods.json). Mỗi lần chạy ghi [kết quả tổng hợp](results.json) và [sai số theo ngày](daily.csv) sau khi các kiểm tra đạt.
