# Đánh giá chia tồn có tính quầy: quy tắc đặt trước khi chạy

Viết ngày 27/12/2026, trước khi chạy bất kỳ kết quả nào của thử nghiệm này.

## Câu hỏi

Trước 27/12/2026, OctoFlow dự báo và chia tồn chỉ cho các kênh online, trong khi quầy vẫn bán từ cùng số hàng đó. Coi quầy là một nơi bán ngang hàng các kênh online có giảm thiệt hại so với cách cũ không?

## Dữ liệu và những gì được mô phỏng

- Số bán hằng ngày của H&M, 29/07–22/09/2020 (56 ngày), 28 ngày trước đó làm lịch sử. Cùng bộ lọc và cùng 8.505 SKU, 4.637 nhóm sản phẩm như đánh giá hai kênh ở `../evaluation`.
- `sales_channel_id = 1` đóng vai quầy, `sales_channel_id = 2` đóng vai bán online. H&M không công bố chính thức ý nghĩa hai mã này; đây là cách hiểu phổ biến và phù hợp với việc kênh 1 gần như ngừng bán khi cửa hàng đóng cửa đầu năm 2020.
- Đơn online được chia ngẫu nhiên cho hai kênh A và B theo từng đơn, tỷ lệ 60/40. H&M không có dữ liệu hai kênh online nên bước này là mô phỏng.
- Tồn kho, giờ đặt đơn, độ trễ và gián đoạn kênh là mô phỏng, cùng 24 điều kiện: 3 mức hàng × 2 kiểu giờ đặt đơn × 4 mức trễ (30 giây, 300 giây, 3.600 giây, 30 giây kèm gián đoạn 3 giờ), lặp với 4 hạt giống 11–14.
- Quầy bán thẳng trên tồn của hệ thống: đơn tại quầy trừ tồn ngay, rồi mới đẩy lên kênh online. Đơn online mất nửa độ trễ để về hệ thống và nửa còn lại để tới kênh kia.

## Các phương án

| Mã | Phương án |
| --- | --- |
| `S0` | Mọi nơi luôn bán chung một số tồn |
| `OLD` | Cách cũ: dự báo chỉ từ đơn online, chia toàn bộ tồn cho các kênh online, quầy bán từ tồn chung |
| `FIX` | Khi nhập hàng, giữ riêng cho quầy đúng tỷ trọng bán 28 ngày; phần còn lại chia online theo cách cũ |
| `NEW` | Cách mới: dự báo tính cả quầy, quầy được chia phần như một kênh |
| `S1` | Như `NEW` nhưng luôn chia riêng, không dùng quy tắc chọn chế độ |

Mỗi phương án tự tích lũy lịch sử bán và tồn của chính nó. Hàng nhập về giống nhau ở mọi phương án.

## Chỉ số

Điểm thiệt hại trên 1.000 lượt mua: `1000 × [3 × số bán vượt + (số giao của S0 − số giao của phương án)] / số lượt mua`. Càng thấp càng tốt. Công thức, hệ số r = 3, k = 5 và alpha giữ nguyên từ đánh giá trước, **không chỉnh lại trong thử nghiệm này**.

- So sánh chính: `NEW − OLD`, hai kênh online 60/40 và quầy, gộp 24 điều kiện × 4 hạt giống.
- So sánh phụ: `NEW − FIX`, `NEW − S0`, `NEW − S1`; một kênh online và quầy; tỷ lệ 50/50 và 80/20; r = 1, 10, 30.
- Khoảng tin cậy 95% bằng bootstrap theo nhóm sản phẩm, 9.999 lần, hạt giống 20261224. Bốn so sánh ở cấu hình chính được hiệu chỉnh Holm.

## Giới hạn biết trước

- Tập 56 ngày này đã được dùng trong các đánh giá trước. Thử nghiệm không chọn lại tham số nào trên nó, nhưng cũng không phải tập chưa từng xem.
- Kết quả là mô phỏng trên số bán thật, không phải kết quả vận hành tại shop.

## Thay đổi sau khi xem kết quả

Kết quả gộp cho thấy mức chênh thay đổi nhiều theo độ trễ. Vì vậy nhóm tính thêm khoảng tin cậy riêng cho từng mức trễ (các dòng có `delay` khác `all` trong `paired.csv`). Đây là phân tích mô tả, không nằm trong so sánh chính. Quy tắc, tham số và bộ mô phỏng giữ nguyên.
