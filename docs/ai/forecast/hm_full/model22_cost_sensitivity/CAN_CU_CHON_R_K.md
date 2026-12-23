# Chọn r và k cho bài toán chuyển giữa tồn chung và tồn riêng

**Đề xuất cho báo cáo hiện tại** — Giữ `r = 3` làm kịch bản chính và `k = 20` để đánh giá đúng luật mặc định trong sản phẩm. Báo thêm `k = 3` để kiểm tra trường hợp hệ số quyết định bằng tỷ lệ chi phí. Đặt cạnh kết quả này kịch bản tham khảo `r = 1,5` và kịch bản chi phí hủy rất cao `r = 20`. H&M không có dữ liệu để ước lượng chi phí thực của shop.

## Hai con số trả lời hai câu hỏi

| Câu hỏi | Cách xác định |
|---|---|
| **r** — Một chiếc bán vượt gây thêm thiệt hại bằng bao nhiêu chiếc hụt giao? | Khi chấm kết quả, dùng `r = F / M`, với F là chi phí phát sinh thêm bình quân trên một chiếc bán vượt, M là lãi đóng góp của một chiếc giao thành công. |
| **k** — Lúc nào hệ thống nên chia tồn? | [Luật Go](../../../../../apps/api/internal/modules/ai/stock_mode.go#L243) ưu tiên chia riêng khi `k × số chiếc dự kiến bán vượt nếu dùng chung` lớn hơn `số chiếc dự kiến mất bán nếu chia riêng`, có ngưỡng nhỏ để tránh đổi qua lại. Tăng k làm hệ thống dễ chuyển sang chia riêng hơn. |

Tính `điểm = r × O + G`, trong đó O là số chiếc bán vượt và G bằng số chiếc giao thành công khi luôn chung trừ số chiếc thực giao của phương án đang xét. Điểm thấp hơn tốt hơn. Nếu M cố định, nhân điểm với M sẽ cho chi phí quy đổi so với mốc giao hàng của phương án luôn chung. Bản thân phương án luôn chung cũng phải chịu chi phí bán vượt. Muốn tính tiết kiệm giữa hai phương án, lấy **chênh lệch** điểm nhân M.

- M bằng doanh thu thuần trừ giá vốn và các chi phí biến đổi tránh được khi không giao hàng. F gồm phí hủy thực chịu, công xử lý và khoản bồi hoàn tăng thêm. Không cộng lại phần lãi đã được phản ánh trong G. Nếu chỉ một số đơn bị thu phí, lấy tổng chi phí tăng thêm chia cho **tất cả** chiếc bán vượt, kể cả những chiếc không chịu phí.
- Một lượt bị chặn do kênh hết hạn mức có thể được bù bằng một lượt bán sau. Báo riêng chỉ số chặn để theo dõi trải nghiệm khách hàng. Nếu định giá mỗi lượt chặn, phải xác định lại mẫu số của r. [Kết quả theo hai cách đo](README.md) cho thấy thứ hạng có thể thay đổi.
- Nếu dự báo đúng hai loại thiệt hại trên cùng kỳ và chúng phản ánh trọn vẹn chi phí, `k = r` là mốc hợp lý. Luật hiện dùng ước lượng 24 giờ và rủi ro trong khoảng trễ đồng bộ. Điểm chấm tính trên nhiều ngày, có tồn chuyển tiếp. Vì vậy cần kiểm tra k trên dữ liệu riêng.

## Cơ sở để phản biện

1. **Tiền lệ khoa học cho cách đặt chi phí.** [Das, Ravi và Sridhar, Manufacturing & Service Operations Management, 25(2), 508–523](https://doi.org/10.1287/msom.2022.1164) nghiên cứu rủi ro nhận đơn rồi không lấy được hàng tại cửa hàng. Họ dùng biên lợi nhuận để định giá cơ hội bán bị bỏ qua. Trong [phần thiết lập thí nghiệm nhiều đơn, trang 26 của PDF](https://s3.amazonaws.com/www.srisridhar.com/msom22.pdf#page=26), họ đặt 15 USD cho hủy đơn và 10 USD cho mất bán, cho tỷ lệ 1,5. Đây là giả định thí nghiệm. Nghiên cứu dùng đơn hàng và cơ chế thực hiện khác nhóm, nên chỉ mượn mốc này để đối chiếu.
2. **Phí thực tế tại Việt Nam.** [Điều khoản Shopee Mall, mục 2.11, dòng 1, hiệu lực 08/05/2026](https://help.shopee.vn/portal/4/article/77262) quy định 196.360 đồng mỗi đơn thuộc diện thu phí khi nhà bán Mall chủ động hủy vì hết hàng. [Chiaki, chính sách từ 01/07/2026](https://seller.chiaki.vn/help-center/news/cap-nhat-ve-chinh-sach-va-phi-danh-cho-nguoi-ban-tu-ngay-01-07-2026) quy định phí người bán hủy bằng 5% giá trị đơn, tối thiểu 5.000 và tối đa 50.000 đồng. Mỗi kênh có quy định riêng. Cần kiểm tra loại tài khoản, thời điểm áp dụng, số chiếc mỗi đơn và số phí thực bị thu.
3. **Tác động dài hạn.** [Anderson, Fitzsimons và Simester, Management Science, 2006, bảng 7](https://people.duke.edu/~gavan/bio/GJF_articles/measuring_stockouts_mngtsci_06.pdf#page=10) ghi nhận thiệt hại lợi nhuận ngắn hạn và trong 13 tháng sau khi hết hàng. Nghiên cứu này không tách được phần thiệt hại tăng thêm do đã nhận rồi hủy so với từ chối bán ngay trong hệ thống của nhóm. Chưa có căn cứ cộng một khoản cố định cho mất uy tín.
4. **Cách chọn k.** [Theodorou, Spiliotis và Assimakopoulos, 2023](https://doi.org/10.1016/j.ejtl.2022.100103) so sánh nhiều cấu hình chính sách tồn kho theo hàm chi phí. Đây là căn cứ cho phương pháp hiệu chỉnh. Giá trị 20 đến từ [tài liệu sản phẩm](../../../stock-mode/README.md#L45), nơi nhóm ghi nhận đã chọn trên tập validation cho luật không tự điều chuyển trong ngày. [Nghiên cứu trước của nhóm](../../../stock-mode/README.md#L158) đã dùng tỷ lệ chấm 3 trên 1. Hai con số ấy giúp giữ cùng điều kiện so sánh qua các phiên bản.

### Vì sao có thể dùng 3 làm ví dụ?

Giả sử mỗi chiếc bán vượt dẫn đến hủy một đơn một chiếc, bị thu đủ phí và chỉ xét khoản phí này trong F. Giả sử đơn có giá trị 300.000 đồng và lãi đóng góp 65.000 đồng. Cả giá bán lẫn lãi đều **là giả định để minh họa**.

| Điều kiện | F | r = F / 65.000 |
|---|---:|---:|
| Shopee Mall, đơn thuộc diện thu phí nêu trên | 196.360 đồng | 3,02 |
| Chiaki, người bán hủy đơn nêu trên | 15.000 đồng | 0,23 |

Ví dụ cho thấy cùng một sản phẩm có thể có r rất khác nhau. Số 65.000 đồng chưa được đo ở H&M hay ở shop. Với phí 196.360 đồng và không có chi phí tăng thêm khác, r = 20 đòi hỏi M chỉ 9.818 đồng. Không dùng việc một mô hình thắng ở r cao để suy ngược ra r.

## Kiểm tra bằng số liệu của nhóm

Dùng [số đếm mô phỏng](scores.csv) cho 31.788.324 yêu cầu trong 734 ngày, trễ 300 giây, không tự điều chuyển trong ngày, mỗi yêu cầu một chiếc. Tồn kho và giờ đặt được giả lập. Cột r = 1,5 được tính thêm từ O và G để tham khảo. [Kế hoạch kiểm định](PLAN.md) chỉ gồm r = 3 và 20.

| k | Dự báo | O | G | Điểm r = 1,5 | Điểm r = 3 | Điểm r = 20 |
|---:|---|---:|---:|---:|---:|---:|
| 20 | Mean7 | 4.731 | 1.286 | 8.382,5 | 15.479 | 95.906 |
| 20 | Poisson 22 | 4.523 | 1.967 | 8.751,5 | 15.536 | 92.427 |
| 20 | NB2 22 | 4.118 | 4.666 | 10.843 | 17.020 | 87.026 |
| 20 | LightGBM 22 | 3.942 | 5.232 | 11.145 | 17.058 | 84.072 |
| 3 | Mean7 | 5.432 | 211 | 8.359 | 16.507 | 108.851 |
| 3 | Poisson 22 | 5.266 | 405 | 8.304 | 16.203 | 105.725 |
| 3 | NB2 22 | 5.545 | 185 | 8.502,5 | 16.820 | 111.085 |
| 3 | LightGBM 22 | 5.270 | 505 | 8.410 | 16.315 | 105.905 |
| — | Luôn chung | 5.887 | 0 | 8.830,5 | 17.661 | 117.740 |
| — | Luôn riêng | 0 | 132.561 | 132.561 | 132.561 | 132.561 |

**Nếu chỉ dùng LightGBM 22**, tăng k từ 3 lên 20 tránh 1.328 chiếc bán vượt, đồng thời giao ít hơn 4.727 chiếc. Điểm của k = 20 trừ điểm của k = 3 bằng `4.727 − 1.328 × r`. Hai cấu hình hòa khi `r = 4.727 / 1.328 ≈ 3,559`. Dưới ngưỡng này k = 3 có điểm thấp hơn, trên ngưỡng k = 20 có điểm thấp hơn. Ngưỡng chỉ mô tả hai cấu hình đã chạy.

**Nếu cố định k = 20 và chọn mô hình**, điểm thấp nhất trong bốn mô hình chuyển từ Mean7 sang Poisson 22 ở r ≈ 3,274 rồi sang LightGBM 22 ở r ≈ 5,620. Tại r = 3, Mean7 hơn Poisson 57 điểm. [Kiểm định ghép cặp, khối 14 ngày](tests.csv) chưa tìm thấy khác biệt có ý nghĩa trong 16 so sánh theo hụt giao ở r = 3 sau hiệu chỉnh Holm 5%. Riêng LightGBM, k = 3 thấp hơn k = 20 đúng 743 điểm, p hiệu chỉnh bằng 1. Chưa thể kết luận hai cấu hình tương đương hoặc một cấu hình tối ưu.

## Nếu triển khai tại một shop

Ước lượng F và M theo nhóm hàng và kênh từ đối soát, hóa đơn và nhật ký hủy đơn của kỳ trước. Chốt r và cách đo mất bán trước khi xem kết quả. Với từng mô hình, thử lưới k có cả r nếu hợp lệ và 20, chẳng hạn 1, 2, 3, 5, 10, 20, 30. Dùng các giai đoạn validation liên tiếp, chỉ lấy quá khứ để dự báo theo [nguyên tắc đánh giá cuốn chiếu, Hyndman và Athanasopoulos, mục 5.10](https://otexts.com/fpp3/toolbox.html#tscv). Chọn k có tổng chi phí thấp nhất trên validation, khóa cấu hình rồi đánh giá trên kỳ mới chưa xem. Nếu đổi sang tự điều chuyển trong ngày, cần đánh giá lại đề xuất.

> Nhóm giữ r = 3 để so sánh với thí nghiệm trước và k = 20 để đánh giá đúng sản phẩm đang chạy. Nhóm công bố cả kết quả khi đổi giả định chi phí và hệ số quyết định. Khi áp dụng cho shop, nhóm sẽ đo chi phí từ đơn thật và hiệu chỉnh k trên dữ liệu quá khứ của shop.
