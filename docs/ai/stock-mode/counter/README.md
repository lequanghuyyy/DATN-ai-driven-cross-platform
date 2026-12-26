# Tính quầy là một nơi bán: kết quả đánh giá

Chạy ngày 27/12/2026 trên 8.505 SKU H&M trong 56 ngày, theo [quy tắc đặt trước](PROTOCOL.md). Quầy lấy số bán của `sales_channel_id = 1`, kênh online lấy của `sales_channel_id = 2`. Tồn, giờ đặt đơn, độ trễ và cách chia đơn online cho hai kênh là mô phỏng.

## Kết quả chính

Điểm thiệt hại trên 1.000 lượt mua, r = 3, càng thấp càng tốt. "Bán vượt" là tổng số chiếc bán ra khi đã hết hàng trong 96 lượt mô phỏng, tức 79,8 triệu lượt mua.

| Phương án | Hai kênh online và quầy | Bán vượt | Một kênh online và quầy | Bán vượt |
| --- | ---: | ---: | ---: | ---: |
| Luôn dùng chung | 1,5606 | 41.535 | 0,5184 | 13.798 |
| Cách cũ: chỉ tính kênh online | 0,9663 | 25.558 | 0,5184 | 13.798 |
| Giữ cố định cho quầy theo tỷ trọng 28 ngày | 32,2559 | 16.470 | 31,6262 | 0 |
| **Cách mới: quầy là một nơi bán** | **0,7681** | **19.859** | **0,2502** | **6.369** |
| Luôn chia riêng, có tính quầy | 2,0280 | 0 | 0,9095 | 0 |

Cách mới giảm điểm thiệt hại 20,5% so với cách cũ khi có hai kênh online (khoảng tin cậy 95% từ 17,2% đến 23,5%, p hiệu chỉnh Holm = 0,0004). Khi chỉ có một kênh online và quầy, mức giảm là 51,7% (từ 48,4% đến 54,6%). Cách cũ không đưa ra gợi ý nào cho trường hợp sau vì chỉ thấy một kênh.

Tỷ lệ chia đơn online 50/50 và 80/20 cho kết quả cùng hướng: giảm 19,8% và 25,3%.

## Lợi ích phụ thuộc độ trễ

| Độ trễ | Hai kênh online và quầy | Một kênh online và quầy |
| --- | ---: | ---: |
| 30 giây | +0,6% (−0,3% đến +1,6%) | −0,8% (−2,7% đến 0,0%) |
| 300 giây | **+2,8% (+0,8% đến +5,0%)** | −11,6% (−14,0% đến −9,2%) |
| 3.600 giây | −27,0% (−30,8% đến −23,1%) | −59,5% (−62,7% đến −55,8%) |
| 30 giây kèm gián đoạn 3 giờ | +0,6% (−0,1% đến +1,4%) | −1,6% (−2,9% đến −0,6%) |

Số âm là cách mới tốt hơn. Đọc bảng này cùng kết quả chính:

- Phần lớn mức giảm đến từ lúc đồng bộ chậm. Với trễ một giờ, cách mới tốt hơn rõ ở cả hai cấu hình.
- Với hai kênh online và trễ 300 giây, cách mới **kém hơn một chút**: 0,6040 so với 0,5875 điểm, tức 0,016 điểm trên 1.000 lượt mua.
- Với trễ 30 giây và hai kênh online, hai cách không khác nhau có ý nghĩa.

Không nên nói cách mới tốt hơn trong mọi điều kiện.

## So với giữ hàng cố định cho quầy

Phương án giữ cố định đặt phần của quầy khi hàng về và giữ đến lần nhập sau, trung bình 14 ngày. Nó tránh được bán vượt nhưng để hàng nằm sai chỗ, nên giao thiếu khoảng 3,2% số lượt mua. Một người bán theo dõi và sửa phần này hằng ngày sẽ làm tốt hơn phương án mô phỏng ở đây.

## Độ nhạy theo giá của một đơn bán vượt

Khi một đơn bán vượt tốn gấp 10 hoặc 30 lần một lượt bán bị lỡ, luôn chia riêng cho điểm thấp hơn cách mới ở cấu hình hai kênh online. Hệ số k = 5 của OctoFlow phù hợp khi giá đó ở mức r = 3. Đầy đủ số liệu nằm trong [`paired.csv`](paired.csv).

## Giới hạn

- H&M không công bố ý nghĩa chính thức của hai mã kênh. Coi mã 1 là cửa hàng là cách hiểu phổ biến, chưa được xác nhận.
- Tập 56 ngày này đã dùng trong các đánh giá trước. Thử nghiệm không chọn lại tham số nào.
- Đây là mô phỏng trên số bán thật, chưa phải kết quả vận hành tại một shop.

## Tệp và cách chạy lại

| Tệp | Nội dung |
| --- | --- |
| [`summary.csv`](summary.csv) | Tổng theo cấu hình và phương án |
| [`strata.csv`](strata.csv) | Tách theo độ trễ, mức hàng và kiểu giờ đặt đơn |
| [`paired.csv`](paired.csv) | Chênh lệch, khoảng tin cậy và giá trị p |
| `paired_counts.csv.gz` | Số đếm ẩn danh theo nhóm sản phẩm, đủ để tính lại `paired.csv` |
| [`checks.json`](checks.json) | Quy mô, mã băm mô hình và số đếm |

Kiểm tra lại phần thống kê, không cần dữ liệu H&M:

```powershell
python ml-forecasting/stock-mode-eval/counter_report.py --verify
```

Chạy lại toàn bộ, cần bảng số bán theo ngày, sản phẩm và kênh dựng từ dữ liệu H&M:

```powershell
python ml-forecasting/stock-mode-eval/prepare_counter.py <daily_article_channel.parquet> <thư mục tạm>
cd apps/api
go run ./cmd/stockeval -counter -root <thư mục tạm> -workers 8
cd ../..
python ml-forecasting/stock-mode-eval/counter_report.py <thư mục tạm>
```

Bộ mô phỏng nằm ở `apps/api/cmd/stockeval/counter.go`. Nó gọi thẳng quy tắc và phép chia đang chạy trong OctoFlow. Kiểm thử đi kèm xác nhận hai điều: khi không có đơn tại quầy, kết quả trùng từng chiếc với bộ mô phỏng hai kênh trước đó; phép chia theo trọng số trùng với cách OctoFlow lưu kế hoạch phân bổ.
