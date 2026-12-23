# AI-01 · Dự báo nhu cầu 24 giờ và đề xuất chế độ tồn kho theo SKU

**Đề cương nghiên cứu và nghiệm thu sản phẩm đề xuất cho nhóm.** Giữ một chức năng AI-01. Mỗi lần dự báo tạo ra một đề xuất giữ nguyên, chuyển sang tồn riêng hoặc mở lại tồn chung. Người bán xem được căn cứ của đề xuất và kết quả áp dụng trên từng kênh. Hồi quy Poisson là mô hình học máy. Quy tắc quyết định dùng kết quả dự báo và trạng thái kho.

## 1. Nội dung trình giảng viên

> Nhóm nghiên cứu liệu hồi quy Poisson có dự báo tốt hơn phương pháp trung bình 7 ngày về khả năng số bán của từng SKU chạm tồn trong 24 giờ tiếp theo hay không. Nhóm đưa hai dự báo qua cùng một quy tắc chuyển giữa tồn chung và tồn riêng để đo số chiếc bán vượt tồn và tỷ lệ đáp ứng. Sau đó nhóm tích hợp mô hình đã đánh giá vào ứng dụng, truy vết từ dự báo tới quyết định và kiểm chứng tồn thực tế trên từng kênh sau khi chuyển.

| Yêu cầu | Bằng chứng nghiệm thu |
|---|---|
| Có nghiên cứu | Giao thức chốt trước tập kiểm tra, nguồn dữ liệu, mã huấn luyện, đối chứng, dự báo từng ngày, kết quả ghép cặp và khoảng tin cậy. |
| Tích hợp mô hình nghiên cứu | Mã phiên bản và mã băm tệp mô hình, cùng bộ tạo đặc trưng, dữ liệu vào mẫu, kết quả đối chiếu ngoại tuyến → API → backend → giao diện, phương pháp thực thi và lý do dùng dự phòng. |
| Hoàn thiện sản phẩm, đồng bộ thực tế | Bản chạy trên giao diện, đơn kiểm thử và nhật ký trước/sau từng lần ghi, số đọc lại ở đúng biến thể trên từng kênh thật. Ghi riêng trạng thái chưa xác minh, mô phỏng, sandbox và tài khoản thật. |

## 2. Thiết kế để tách tác dụng của học máy

**Đơn vị quan sát** là một SKU của một nguồn tồn, đúng tập kênh và một kỳ. Trong ứng dụng, ví dụ chốt 08:00 đến 08:00 hôm sau. Với H&M và M5 chỉ dùng ngày lịch theo nguồn. Mọi biến đầu vào phải sẵn có trước mốc dự báo.

| Thành phần | Phương án đối chứng | Phương án nghiên cứu |
|---|---|---|
| Ước lượng số chiếc kỳ vọng μ | Mean7 đã làm trơn, bằng (tổng số bán 7 ngày trước + 0,5) / 7 | Hồi quy Poisson liên kết log, học từ mức bán gần đây, ngày liền trước, cùng thứ tuần trước, tỷ lệ ngày có bán, độ dài lịch sử và thứ trong tuần |
| Phân phối giả định | Poisson với trung bình μ của Mean7 | Poisson với trung bình μ của hồi quy |
| Quyết định | Cùng quy tắc hai ngưỡng | Cùng quy tắc hai ngưỡng |

Mean7 là phương pháp dự báo đơn giản, không cần huấn luyện. Số 0,5 được cộng vào tổng để tránh dự báo bằng 0 tuyệt đối sau một tuần không bán. Phải mô tả đúng biến thể này trong báo cáo. Có thể kiểm tra độ nhạy thêm bằng trung bình thuần với MAE. Không chọn đối chứng sau khi biết phương án nào dễ bị đánh bại.

Với S là tồn khả dụng, tính p = P(D ≥ S) cho nhu cầu D trong kỳ. Ban đầu dùng chung → riêng khi p > 10%, riêng → chung khi p < 1% và đối soát đạt. Ở giữa giữ chế độ cũ. S = 0 thì công bố hết hàng. Thiếu lịch sử hoặc dữ liệu không tin cậy thì ghi nhận không đủ căn cứ. Tách chạm tồn khỏi nhận đơn vượt tồn. Xem [ví dụ chuyển hai chiều](../PHAN_TICH_CHUYEN_TON_CHUNG_RIENG_THEO_SKU.md).

**Điều kiện công bằng** là cùng SKU, kỳ, ngưỡng, cách chia, lịch nhập, trạng thái ban đầu, thời gian duyệt và quy trình đồng bộ. Ở thí nghiệm chính chỉ đổi cách ước lượng μ. Nếu thử tối ưu ngưỡng riêng, cả hai được dùng cùng tập hiệu chỉnh và cùng phạm vi tìm kiếm. Ghi đó là thí nghiệm phụ.

## 3. Hai phép kiểm chứng cho cùng AI-01

### A. Xác suất và lượng bán có được dự báo tốt hơn?

- Trên thử nghiệm cũ giữ nguyên chỉ số chính là điểm log âm trung bình (NLL). Báo thêm MAE theo chiếc, WAPE và độ lệch dự báo. WAPE được tính trên tổng, không chia từng ngày cho số bán bằng 0.
- Với thí nghiệm mới, đề xuất chọn **Brier score** cho sự kiện số bán chạm S làm chỉ số dự báo chính vì quy tắc ra quyết định dùng xác suất. Mỗi quan sát nhận điểm (p − z)² với z bằng 1 nếu số bán đạt S, bằng 0 nếu thấp hơn. Điểm thấp hơn tốt hơn. Dùng cùng trạng thái S để so hai mô hình. Chấm riêng các mức tồn, báo số ca và tỷ lệ chạm ở từng mức để tránh tình huống phần lớn mẫu đều rất dễ.
- Kiểm tra xem nhóm có dự báo quanh 10% và 1% thực tế chạm tồn với tần suất nào. Dùng cùng khoảng xác suất đã định trước, ghi số mẫu. Khi không đủ mẫu ở đuôi 1% thì chưa kết luận về độ tin cậy của ngưỡng mở chung.
- Với dữ liệu chỉ có số bán, sự kiện quan sát là số bán lịch sử đạt S giả định. Không thể quan sát nhu cầu đã bị mất do từng hết hàng. Đánh dấu ngày bị giới hạn tồn khi nguồn có ghi nhận. Học máy có thể ước lượng trung bình tốt mà phần đuôi Poisson vẫn sai.

### B. Chuyển chế độ có tạo lợi ích vận hành?

| Nhánh | Quyết định | Phép so sánh |
|---|---|---|
| A | Luôn chung | Mức bán vượt khi mọi kênh cùng dùng một kho |
| B | Luôn riêng, tự chuyển hạn mức khi kênh sắp hết | Đối chứng với cách xử lý chủ động bằng quy tắc |
| C | Chuyển theo ngưỡng tồn cố định chọn trên tập hiệu chỉnh | Mức lợi ích của ngưỡng theo từng SKU |
| D | Chuyển hai chiều bằng Mean7 | D so với C đo tác dụng của dự báo đơn giản |
| E | Chuyển hai chiều bằng hồi quy Poisson | **E so với D đo đóng góp riêng của học máy** |

Cho các nhánh đang chia riêng cùng quyền điều chuyển. Nếu cần đo tác dụng riêng của chiều mở chung, thêm một nhánh giống E nhưng giữ riêng sau lần chuyển đầu. Phát lại cùng luồng nhu cầu và điều kiện trễ. Trong mô phỏng nhiều ngày, mỗi nhánh chỉ dùng lịch sử nó quan sát được. Giữ thêm phép so trên cùng trạng thái đầu kỳ để phân tích các lần hai mô hình chọn khác nhau.

**Tiêu chí đề xuất trước kiểm tra chính thức.** Đếm số chiếc bán vượt và số chiếc giao được trên 1.000 chiếc khách muốn mua. So E với D theo cặp. Để kết luận E cải thiện theo mục tiêu giảm bán vượt, cận trên 95% của chênh lệch bán vượt E − D phải dưới 0 và cận dưới 95% của chênh lệch giao được phải ít nhất −δ. Chọn δ theo mức đánh đổi người bán chấp nhận và chốt trước với giảng viên. Báo cả mức thay đổi tuyệt đối, số lần đổi chiều, thời gian giữ riêng, lượt ghi API và chênh lệch ở cùng tỷ lệ thời gian giữ riêng. Nếu chưa đủ bằng chứng, kết luận theo dữ liệu.

## 4. Dữ liệu và tính độc lập

1. **H&M** dùng cho bối cảnh thời trang. Mẫu 183 mã bán thưa và mẫu 200 mã bán chạy đã được xem nên ghi thăm dò. Mẫu H&M không có size gốc trong quy trình này. Kết luận về dự báo dừng ở mã hàng thực sự quan sát được. Việc ánh xạ tới màu và size phải kiểm tra riêng trong sản phẩm.
2. **M5** có thể dùng để kiểm tra bổ sung với bốn chuỗi cùng mặt hàng ở bốn cửa hàng. Có thể giữ kế hoạch huấn luyện tới d_1857, hiệu chỉnh d_1858–d_1885, kiểm tra d_1886–d_1941 sau khi rà lại lịch sử sử dụng. [Dự án từng chấm dự báo trên M5](../../../ml-forecasting/README_v2.md). Nếu tập này trùng với phần đã dùng để chọn phương pháp, ghi rõ và dành một tập mã hoặc thời kỳ độc lập khác. Bốn cửa hàng không xác minh hành vi của bốn sàn.
3. **Kiểm tra cuốn chiếu** bằng cách dự báo ngày t từ dữ liệu đủ điều kiện trước t, chỉ cập nhật lịch sử sau khi số bán được biết. Khóa danh sách mã, ngưỡng, đặc trưng, phương pháp xử lý ngày trống và tiêu chí kết luận. Huấn luyện riêng cho mỗi nguồn. Không dùng doanh số tương lai để chọn mã bán chạy hay tính lượng nhập tại thời điểm chốt.
4. **Độ bất định** dùng chênh lệch ghép cặp và lấy mẫu lại theo cụm sản phẩm, giữ các biến thể và kênh liên quan trong cùng cụm. Kiểm tra độ nhạy theo khối thời gian. Các lần sinh giờ đơn khác nhau không tạo thêm cửa hàng thật. Công bố riêng kết quả ở độ trễ đo được và kịch bản giả lập bất lợi.

## 5. Bằng chứng đã chạy lại trong lần phân tích này

Mã nguồn tại `f863c06f` trên nhánh nghiên cứu `origin/feat/ai-24h-poisson-full-hm`. Huấn luyện lại bằng mẫu H&M 183 mã, chọn hệ số theo NLL trên 28 ngày hiệu chỉnh, chấm 56 ngày cuối từ 29/07 đến 22/09/2020. Đây là một lần huấn luyện thăm dò riêng, khác tệp mô hình huấn luyện trên danh mục 1.200 mã của nhánh nghiên cứu.

| Chỉ số, càng thấp càng tốt | Mean7 | Hồi quy Poisson | Khoảng 95% cho hồi quy trừ Mean7 |
|---|---:|---:|---|
| NLL | 0,481400 | 0,480288 | −0,006111 đến +0,003257 |
| Brier | 0,024335 | 0,024098 | −0,000565 đến +0,000064 |
| MAE (chiếc) | 0,369438 | 0,372792 | −0,005887 đến +0,010464 |

Brier được tính trung bình đều trên các mức tồn giả định 1, 2, 3, 5, 10, 12 chiếc cho mỗi SKU-ngày. Mức tồn này đã được khảo sát trước, nên đây là phân tích bổ sung. 2.000 lượt lấy mẫu lại theo 120 cụm sản phẩm. Cả ba khoảng đều chứa 0. Chưa đủ bằng chứng cho ưu thế của mô hình nào. Chưa đo được số bán vượt tránh được từ ba chỉ số này.

**Đối chiếu API Python.** Nạp tệp vừa huấn luyện vào router `POST /forecast/skus` bằng FastAPI TestClient cục bộ. 10.248 lượt SKU-ngày cho từng chế độ `poisson`, `mean7`, `auto`. Các phân vị P10, P50, P90 khớp. Chênh lệch tuyệt đối lớn nhất của trung bình dự báo là khoảng 1,07 × 10⁻¹⁴ ở Poisson và 0 ở Mean7. `auto` chọn Mean7. Đây là kiểm tra trong tiến trình Python. Chưa đánh giá luồng Go, giao diện, chuyển chế độ hoặc ghi sàn thật.

[Kết quả JSON](ket_qua_ai01_hm183.json) ghi mã băm, phiên bản thư viện và khoảng tin cậy của lần kiểm tra cục bộ. Quy trình tái lập so sánh Mean7, Poisson và NB2 được lưu trong [thí nghiệm 183 mã](nb2_hm183/README.md). Mã kiểm tra API được giữ cục bộ. Tệp mô hình thử nghiệm không được cài vào sản phẩm.

## 6. Bằng chứng tích hợp cần hoàn thành

1. Đóng gói đúng **tệp mô hình chọn để tích hợp**, danh sách đặc trưng, phiên bản, mã băm, mốc huấn luyện và bộ mẫu kiểm tra. Dùng lại đúng tệp đã chấm ở bước nghiệm thu. Nếu huấn luyện lại với dữ liệu khác, gắn phiên bản và đánh giá lại.
2. Trên nhánh sản phẩm, nối sổ bán theo biến thể → backend Go → Python → xác suất chạm tồn → đề xuất chế độ. Ghi cả phương pháp yêu cầu và thực thi. Ở mốc nghiên cứu, Go mặc định chọn Poisson nhưng Python khi nhận `auto` trả Mean7, và có thể dùng Mean7 dự phòng nếu không nạp được Poisson. Kiểm thử cả trường hợp thiếu mô hình.
3. Giao diện cho xem SKU, kỳ dự báo, số tồn, số bán dự kiến, xác suất chạm tồn, chế độ hiện tại, đề xuất và lý do. Ghi lại người duyệt hoặc phiên bản quy tắc được duyệt. Không tạo mục AI riêng cho quyết định chuyển chế độ.
4. Trên từng kênh thật mà nhóm cam kết, dùng mã hàng kiểm thử có kiểm soát, lưu mốc thời gian và phiên bản tồn. Chứng minh được một lượt chung → riêng, có đơn phát sinh và nhập hàng để thực hiện riêng → chung. Đọc lại số khả dụng của đúng biến thể và kho trên từng kênh. Thử lỗi ghi một phần trong môi trường an toàn, không cấp lại quyền chưa xác minh.
5. Dùng cùng mã truy vết để liên kết dự báo, đề xuất, kế hoạch gửi, phản hồi và kết quả đối soát. Lưu video hoặc ảnh cùng nhật ký đã che thông tin nhạy cảm. Nếu kênh chỉ chạy giả lập thì ghi rõ phần yêu cầu sàn thật còn thiếu.

## 7. Tài liệu phương pháp

- [Hyndman và Athanasopoulos, Forecasting: Principles and Practice](https://otexts.com/fpp3/toolbox.html) trình bày đối chứng dự báo và đánh giá ngoài mẫu theo thời gian.
- [Kolassa (2016)](https://www.sciencedirect.com/science/article/abs/pii/S0169207016000315) thảo luận cách đánh giá phân phối dự báo cho số lượng bán lẻ rời rạc.
- [Gneiting và Raftery (2007)](https://sites.stat.washington.edu/raftery/Research/PDF/Gneiting2007jasa.pdf) cung cấp cơ sở cho việc đánh giá dự báo xác suất bằng các quy tắc chấm điểm.
- [Theodorou, Spiliotis và Assimakopoulos (2025)](https://doi.org/10.1016/j.ejor.2024.12.033) phân tích quan hệ giữa độ chính xác dự báo và kết quả quản lý tồn kho trên M5. Đây là cơ sở để nhóm chấm riêng chất lượng dự báo và quyết định tồn kho.
