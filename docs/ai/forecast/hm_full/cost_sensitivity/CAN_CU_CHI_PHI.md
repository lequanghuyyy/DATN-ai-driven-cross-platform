# Căn cứ xác định chi phí bán vượt tồn và mất bán

Tài liệu hỗ trợ phản biện AI-01 · Đối chiếu nguồn ngày 20/12/2026

## Kết luận có thể bảo vệ

Các tài liệu dưới đây cho thấy hủy đơn vì hết hàng có thể phát sinh phí trực tiếp và ảnh hưởng đến lần mua sau. Trong các nguồn đã đối chiếu, chưa có nghiên cứu đo trực tiếp một tỷ lệ chung cho hai biến của mô phỏng H&M là số chiếc nhận bán vượt và số chiếc giao hụt ròng. Các tỷ lệ 3, 5, 10 hay 20 đều cần ghi là kịch bản nếu chưa đo tại shop.

## Bằng chứng và phạm vi áp dụng

| Nguồn | Kết quả sử dụng được | Giới hạn |
|---|---|---|
| [Điều khoản dịch vụ Shopee Mall Việt Nam](https://help.shopee.vn/portal/4/article/77262), mục 2.11, dòng 1, bản có hiệu lực từ 08/05/2026 | Phí 196.360 đồng cho mỗi đơn bị hủy thuộc trường hợp quy định, gồm người bán Mall chủ động hủy vì hết hàng. | Phí theo đơn. Phải xác nhận loại tài khoản, điều kiện thu và số tiền sau khiếu nại. Không áp cho mọi shop hoặc mọi sàn. |
| [Chiaki, thông báo từ 01/07/2026](https://seller.chiaki.vn/help-center/news/cap-nhat-ve-chinh-sach-va-phi-danh-cho-nguoi-ban-tu-ngay-01-07-2026), mục 4 | Trong trường hợp người bán hủy, phí được công bố là 5% giá trị đơn, tối thiểu 5.000 và tối đa 50.000 đồng mỗi đơn. | Cùng một tổn thất hàng hóa có thể phát sinh mức phí khác nhau theo kênh. |
| [Tiki, hướng dẫn xử lý đơn tự vận hành](https://hocvien.tiki.vn/faq/huong-dan-xu-ly-don-hang-mo-hinh-nha-ban-tu-van-hanh-sd/) và [điểm chất lượng vận hành](https://hocvien.tiki.vn/faq/gioi-thieu-diem-chat-luong-van-hanh/) | Chọn hết hàng để hủy được ghi nhận lỗi nhà bán. Bảng điểm có quy định trừ điểm khi nhà bán hủy. | Chưa có số tiền tương ứng mỗi điểm. |
| [TikTok Shop Việt Nam, SFCR](https://seller-vn.tiktok.com/university/essay?knowledge_id=4260207925872400&lang=vi-VN) | Hết hàng thuộc lỗi người bán. Chính sách có mục tiêu dưới 2,5% trong 7 ngày và biện pháp giới hạn đơn hàng tùy ngưỡng. | Chỉ số theo đơn và cửa sổ 7 ngày. Không lấy số chiếc bán vượt chia cho toàn bộ nhu cầu H&M để suy ra vi phạm. |
| [Anderson, Fitzsimons & Simester (2006), Management Science, bảng 7](https://people.duke.edu/~gavan/bio/GJF_articles/measuring_stockouts_mngtsci_06.pdf) | Thử nghiệm bán hàng qua catalog ước tính lợi nhuận ngắn hạn giảm 13,13 USD khi một mặt hàng đại diện trong đơn hết hàng. Trong 13 tháng tiếp theo, lợi nhuận giảm 9,56 USD. | Khách có thể chờ hàng. Hai số đo hai khoảng thời gian của một tình huống, không đại diện cho hai loại chi phí đang so sánh. |
| [Li, Lu, Lu & Huang (2023), Manufacturing & Service Operations Management](https://doi.org/10.1287/msom.2022.1135) · [Tóm tắt và dữ liệu mẫu](https://ideas.repec.org/a/inm/ormsom/v25y2023i2p468-488.html) | Với giày nam ở 217 cửa hàng, ước tính 28,1% nhu cầu chưa được đáp ứng ở SKU hết hàng trở thành doanh số mất đi. Nhiều khách đổi cỡ hoặc mẫu. | Nghiên cứu cửa hàng vật lý. Không lấy 28,1% làm tỷ lệ mất đơn của H&M hay tự động nhân thêm vào số giao hụt ròng. |
| [Amorim, Eng-Larsson & Rooderkerk (2025), Journal of Retailing](https://doi.org/10.1016/j.jretai.2025.04.008) · [Bản toàn văn](https://pure.eur.nl/files/199158686/Navigating_online_order_fulfillment_failures.pdf) | Với bán lẻ thực phẩm trực tuyến, sau sự cố thực hiện đơn, thời gian đến đơn kế tiếp tăng trung bình 7,22% và chi tiêu đơn kế tiếp giảm 0,84% theo ước lượng. | Sự cố có thể gồm giao thiếu, thay thế hoặc hoàn tiền. Phần trăm chi tiêu không phải tỷ lệ lợi nhuận hay hệ số phạt. |

## Cách quy đổi theo dữ liệu của shop

Chọn đơn vị chung là đồng trên mỗi chiếc. Giữ cố định cùng kỳ theo dõi.

- **M** là lãi góp bình quân của một chiếc giao thành công, tức giá bán thực thu trừ giá vốn và chi phí biến đổi gắn với lần bán. Xem [OpenStax, Principles of Managerial Accounting, mục 3.1](https://openstax.org/books/principles-managerial-accounting/pages/3-1-explain-contribution-margin-and-calculate-contribution-margin-per-unit-contribution-margin-ratio-and-total-contribution-margin). Cần M dương để chuẩn hóa.
- **F** là tổng chi phí tăng thêm do bán vượt, chia cho tổng số chiếc bán vượt cùng kỳ. Tính phí bị thu thực tế sau hoàn, nhân công xử lý phát sinh, bồi thường, phí thanh toán không được hoàn nếu có. Đơn hủy nhiều chiếc chỉ tính phí theo đơn một lần. Kể cả các chiếc không bị thu phí trong mẫu số. Tách riêng tác động dài hạn và chỉ cộng nếu đã ước lượng được phần tăng thêm do hủy đơn.
- **O** là số chiếc bán vượt phải hủy. **G** là số chiếc giao ít hơn phương án luôn tồn chung trên cùng luồng nhập và nhu cầu. Với lãi góp đồng nhất và G đo đúng chênh lệch số giao, chi phí so sánh là **F × O + M × G**. Chia cho M được **r × O + G**, với **r = F/M**. Không cộng thêm giá bán hoặc lãi góp vào F nếu tác động đến số giao đã nằm trong G. Tiền hoàn lại cho khách không mặc nhiên là toàn bộ chi phí.
- **B** là số lượt bị chặn khi còn tồn. Nếu dùng B thay cho G, cần ước lượng chi phí kỳ vọng trên mỗi lượt bị chặn, kể đến mua lại, đổi mẫu hoặc đổi kênh. Lúc đó mẫu số của r thay đổi. Không cộng đồng thời B và G cho cùng một tổn thất.

## Ví dụ có thể tái tính

Giả sử mỗi chiếc bán vượt làm hủy đúng một đơn Shopee Mall, mọi đơn đều bị thu đủ mức phí nêu ở mục 2.11. Chỉ tính phí sàn, bỏ qua chi phí khác. Mức lãi góp trong bảng là giả định minh họa. [Kết quả mô phỏng](README.md) dùng 734 ngày, hệ số quyết định k = 20 và không điều chuyển trong ngày.

| M giả định | F theo kịch bản | r = F/M | Mô hình có điểm thấp nhất trong bốn mô hình theo G |
|---|---|---|---|
| 60.000 đồng | 196.360 đồng | 3,273 | Mean7 |
| 40.000 đồng | 196.360 đồng | 4,909 | Poisson |
| 30.000 đồng | 196.360 đồng | 6,545 | LightGBM + NB2 |

Ví dụ đối chiếu khác kênh, một đơn Chiaki giá 300.000 đồng thuộc diện thu 5% phát sinh 15.000 đồng. Với M = 40.000 đồng và cùng giả định đơn một chiếc, r = 0,375. Do đó phải xác định kênh và cơ cấu đơn trước khi chuyển các mức phí thành một tỷ lệ chung.

Trong bốn mô hình, ngưỡng chính xác theo G là 423/112 và 609/121. Nếu xét cả hai đối chứng, luôn chung dẫn đầu dưới 643/578 và luôn riêng dẫn đầu trên 127198/3893. Hai phương án liền kề hòa điểm tại ngưỡng. Đây là các giao điểm của kết quả mô phỏng, không phải ước lượng chi phí thị trường. Hệ số k của thuật toán thay đổi quyết định. Tỷ lệ r dùng chấm điểm các kết quả đã có.

## Khi thu thập dữ liệu để kiểm chứng

1. Lấy nhật ký theo kênh, mã đơn, mã hàng, số chiếc bị hủy do bán vượt, số tiền phí thực thu, bồi thường, số phút xử lý và chi phí nhân công. Tách hủy do khách, sai giá và vận chuyển.
2. Đối chiếu với số tiền thực thu, giá vốn và chi phí biến đổi của đơn giao thành công cùng SKU và kênh. Khi mẫu đủ lớn, chấm theo chi phí riêng của từng kênh và nhóm sản phẩm. Nhân một phí sàn với toàn bộ số chiếc H&M chỉ có ý nghĩa minh họa.
3. Báo cáo cỡ mẫu, khoảng thời gian, mức phí bình quân và độ bất định. Nếu chưa quan sát được người mua bị chặn, giữ phần này ở dạng kịch bản. Mô tả riêng rủi ro giảm điểm shop và ảnh hưởng đến mua lại để tránh quy tiền tùy ý.

## Câu trả lời gợi ý khi phản biện

“Nhóm dùng biểu phí sàn làm căn cứ cho chi phí phát sinh khi hủy, và dùng lãi góp để đo phần mất đi nếu giao hụt một sản phẩm. H&M thiếu thông tin quyết toán của shop nên nhóm chưa thể xác định một tỷ lệ thực tế duy nhất. Nhóm báo cáo các khoảng chi phí mà từng mô hình có lợi thế, sau đó minh họa bằng mức phí công khai và lãi góp giả định. Khi có dữ liệu của shop, nhóm sẽ tính lại theo từng kênh.”
