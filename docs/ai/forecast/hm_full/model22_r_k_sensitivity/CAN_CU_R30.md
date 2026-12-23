# Có thể bảo vệ giả định chi phí r = 30 đến đâu?

**Đề xuất.** Giữ r = 3 là kịch bản cơ sở đã dùng để so sánh các phiên bản. Báo cáo r = 30 như một kịch bản bổ sung cho hàng có lãi đóng góp thấp, với chi phí hủy đơn cao. Chưa tìm thấy nghiên cứu hoặc sổ đối soát đo được tỷ lệ 30 lần cho cùng một shop, kênh và nhóm sản phẩm. Cả hai giá trị r đều là giả định của thí nghiệm H&M.

## Bằng chứng và giới hạn

| Nguồn | Bằng chứng có thể dùng | Giới hạn |
|---|---|---|
| [Shopee Mall Việt Nam, Điều khoản dịch vụ, mục 2.11, dòng 1](https://help.shopee.vn/portal/4/article/77262), hiệu lực 08/05/2026 | Mức phí 196.360 đồng mỗi đơn thuộc trường hợp người bán Mall chủ động hủy do hết hàng. | Áp dụng theo điều kiện và theo đơn. Phải kiểm tra khoản thực thu. Không gán mức này cho shop thường, Shopify, Lazada hoặc mọi chiếc bán vượt. |
| [Báo Nhà báo và Công luận, 13/06/2025](https://congluan.vn/shopee-thu-them-3-000-dong-phi-ha-tang-moi-don-nguoi-ban-nho-le-nghet-tho-lieu-nguoi-dung-co-bat-dau-quay-lung-post295023.html) | Một chủ cửa hàng phụ kiện trang trí tại Hà Nội chia sẻ mức lãi 5.000–7.000 đồng mỗi đơn sau một số khoản phí và thuế, vào thời điểm trước khi áp thêm phí hạ tầng. | Đây là lời kể của một người bán. Chưa xác nhận shop thuộc Mall, có chịu phí hủy trên hay cách tính lãi có đúng định nghĩa lãi đóng góp. |
| [Tuổi Trẻ, 17/08/2025](https://tuoitre.vn/loi-nhuan-bi-bop-chet-vi-san-tang-phi-cao-tieu-thuong-ban-it-de-giu-loi-20250817002415933.htm) | Một người bán đồ gia dụng ở TP.HCM cho biết còn lãi khoảng 5.000 đồng mỗi đơn sau nhiều khoản chi phí. | Có chi phí vận hành và nhân công, có thể gồm chi phí cố định. Không đủ căn cứ quy đổi trực tiếp thành lãi đóng góp. |
| [Das, Ravi và Sridhar, 2023, Manufacturing & Service Operations Management](https://doi.org/10.1287/msom.2022.1164) | Nghiên cứu phân biệt chi phí hủy đơn đã chấp nhận với bỏ lỡ cơ hội bán. Trong [thí nghiệm nhiều đơn ở trang 26 bản PDF](https://s3.amazonaws.com/www.srisridhar.com/msom22.pdf#page=26), hai mức giả định tương ứng là 15 và 10 USD. | Tỷ lệ giả định trong bài là 1,5. Bài hỗ trợ cách phân biệt chi phí, không xác nhận hệ số 30 của đề tài. |

## Từ biểu phí tới kịch bản

Quy ước r = F / M. F là chi phí phát sinh thêm bình quân trên **mọi chiếc bán vượt**, kể cả chiếc không bị thu phí. M là phần lãi đóng góp của một chiếc giao thành công, tức doanh thu thuần trừ giá vốn và chi phí biến đổi tránh được nếu không giao. Điểm đã bao gồm hụt giao ròng nên không tính lại khoản lãi này vào F.

**Giả định minh họa.** Mỗi đơn một chiếc. Mỗi chiếc bán vượt làm phát sinh một lần hủy bị thu đủ 196.360 đồng. Bỏ qua chi phí khác. Dùng khoảng 5.000–7.000 đồng làm khoảng giả định cho M. Phí 2026 và mức lãi được kể năm 2025 đến từ nguồn khác nhau. Đây là cách dựng tình huống giả định sau khi đã xem kết quả, không phải một quan sát ghép cặp.

| Lãi đóng góp giả định | Tỷ lệ khi mọi đơn bán vượt đều chịu phí | Tỷ lệ khi chỉ 50% chịu phí |
|---:|---:|---:|
| 5.000 đồng | 39,27 | 19,64 |
| 6.500 đồng | 30,21 | 15,10 |
| 7.000 đồng | 28,05 | 14,03 |

Mốc r = 30 tương ứng M khoảng 6.545 đồng khi chịu toàn bộ khoản phí. Với M = 6.500 đồng, nếu chỉ tính phí này thì cần khoảng 99,3% số chiếc bán vượt dẫn đến hủy có thu phí để đạt r = 30. Với nhiều kênh, tính tổng phí thực chịu trên mọi kênh chia cho tổng số chiếc bán vượt. Với đơn nhiều chiếc, mỗi phí theo đơn chỉ ghi nhận một lần.

## Liên hệ với thí nghiệm

- [Lưới 18 tỷ lệ](PLAN.md) đã bao gồm r = 30. Đây là mốc duy nhất trong lưới nằm trong khoảng minh họa 28,05–39,27. Nhóm tìm các nguồn kinh tế nói trên sau khi đã thấy kết quả. Giữ đầy đủ các mức r khi công bố.
- [Kết quả ở r = 30](README.md) với k được chọn lại theo r trên 8 đợt đầu cho thấy cả Mean7 và LightGBM chọn k = 50, mức cao nhất đã thử. Trong 224 ngày kiểm tra, LightGBM giảm 174 chiếc bán vượt, giao ít hơn 1.214 chiếc và giảm 4.006 điểm so với Mean7. p Holm = 0,00136 ở khối 14 ngày. Trên toàn kỳ, p Holm là 0,04888 ở khối 14 ngày và 0,06344 ở khối 7 ngày. Đây là bằng chứng có điều kiện theo r giả định.
- [Đối chứng luôn chia riêng](../model22_r_k_bands/README.md) có điểm thấp hơn LightGBM trên toàn kỳ nếu r vượt khoảng 38,21. Vì vậy ngay trong khoảng minh họa, lợi thế trước Mean7 không đủ để kết luận AI là giải pháp tốt nhất.
- Để lấy r = 30 làm tỷ lệ thực tế cho một shop, cần đối soát cùng kỳ, cùng nhóm SKU và kênh. Ghi nhận số chiếc bán vượt, phí hủy đã trừ hoàn phí, chi phí xử lý tăng thêm và lãi đóng góp theo đơn giao thành công. Nếu nhóm dùng nhiều kênh có chi phí khác nhau, nên báo cáo cả tỷ lệ theo kênh và cách tính bình quân.

## Trả lời khi phản biện

> Nhóm em dùng r = 30 để kiểm tra tình huống phí hủy cao và lãi đóng góp thấp. Biểu phí Shopee Mall và các trường hợp người bán lãi vài nghìn đồng mỗi đơn giúp minh họa vì sao có thể xét mức này. Hai nguồn khác đối tượng và thời điểm, nên nhóm không coi 30 là tỷ lệ đã đo của shop. Nhóm công bố kết quả trên toàn dải chi phí, kể cả các trường hợp Mean7 hoặc luôn chia riêng có lợi hơn.
