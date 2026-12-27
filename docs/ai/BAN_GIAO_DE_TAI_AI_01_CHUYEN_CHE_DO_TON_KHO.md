# Bàn giao hướng đồ án · AI-01 và đồng bộ tồn kho đa kênh

> **Cập nhật 27/12/2026 về tên gọi.** Bàn giao này gọi chung cả dự báo và chọn chế độ tồn là “AI-01”. Hiện nay nhóm, giao diện và báo cáo tách tên: **AI-01** là dự báo nhu cầu 24 giờ theo SKU, **AI-02** dùng dự báo đó để chọn tồn chung hay chia riêng và tính hạn mức, **AI-03** là đối chiếu, ghép SKU giữa các kênh. Nội dung bên dưới giữ nguyên. Cách hoạt động hiện tại xem [tồn chung hoặc chia riêng](stock-mode/README.md).

**Tên đề tài** <br>
Nghiên cứu và xây dựng nền tảng đồng bộ tồn kho đa kênh thích ứng dựa trên nhu cầu bằng học máy

**Dành cho** agent tiếp nhận, nhóm phát triển và người hướng dẫn. Tài liệu trình bày hướng đã thống nhất để thiết kế và kiểm chứng. Trạng thái triển khai từng chức năng cần được đối chiếu với mã nguồn và bằng chứng chạy thực tế.

## 1. Đọc trước khi tiếp nhận

Một shop quần áo có một kho thật nhưng nhận đơn độc lập từ nhiều kênh. Nếu từng kênh cùng được bán toàn bộ phần hàng còn lại, hai kênh có thể cùng nhận bán một chiếc cuối. Nếu chia trước cho từng kênh, khách có thể gặp thông báo hết hàng trong khi kho vẫn còn. Nhóm xây dựng hệ thống quản lý cả hai chế độ và nghiên cứu **SKU nào cần chuyển, chuyển lúc nào và khi nào có thể mở lại tồn chung**.

| Nội dung | Quyết định của nhóm |
|---|---|
| Trọng tâm sản phẩm | Quản lý tồn theo biến thể, tiếp nhận đơn, công bố tồn và đối soát trên các kênh bán thực tế. |
| Trọng tâm nghiên cứu | Đánh giá việc dùng dự báo nhu cầu kết hợp điều kiện đồng bộ để chọn chế độ tồn theo từng SKU. |
| Chức năng AI | **Một AI-01** trả về một đề xuất có lý do. Dự báo và ra đề xuất là các bước của cùng chức năng. |
| Khi dùng tồn riêng | Chia hạn mức theo kênh và hỗ trợ tự điều chuyển, kể cả chiếc cuối khi có thể thu hồi quyền bán an toàn. |
| Điều cần chứng minh | Khi nào cách chuyển hai chiều giảm bán vượt, ảnh hưởng đến số giao được ra sao, và phần lợi ích nào thực sự đến từ mô hình học máy. |
| Chưa chốt | Bộ dữ liệu chính thức, mô hình cuối cùng, ngưỡng tối ưu, mức đánh đổi chấp nhận được, phạm vi kênh nghiệm thu và cơ chế phê duyệt mặc định. |

**Yêu cầu của giảng viên.** Hoàn thiện giao diện, backend và các tính năng của sản phẩm. Đồng bộ được lên sàn thương mại điện tử và kênh bán hàng thực tế. Huấn luyện và đánh giá mô hình theo quy trình nghiên cứu có thể kiểm tra lại. Tích hợp chính mô hình đã đánh giá vào sản phẩm và chứng minh nó tham gia tạo đề xuất.

## 2. Mạch trình bày đề tài

### 2.1. Hiện trạng

Xét một shop bán cùng chiếc áo thun đen, size M trên Shopify, Lazada và một kênh khác. Mỗi kênh có mã niêm yết riêng, cùng trỏ về biến thể `AO-DEN-M` của một kho. Tại thời điểm xét, kho có 20 chiếc khả dụng cho ba kênh.

| Chế độ | Shopify | Lazada | Kênh khác | Ý nghĩa |
|---|---:|---:|---:|---|
| Tồn chung | 20 | 20 | 20 | Mỗi kênh có thể nhận bán tới 20 chiếc trước khi được cập nhật. Kho chỉ có 20 chiếc. |
| Tồn riêng | 10 | 6 | 4 | Mỗi kênh có hạn mức riêng. Tổng quyền bán là 20 chiếc. |

Đây là ví dụ minh họa nghiệp vụ. Khi viết phần hiện trạng, nhóm cần dùng khảo sát người bán, quan sát quy trình hoặc tài liệu tích hợp để xác nhận cách công bố tồn và mức độ phổ biến. Tên kênh trong ví dụ chưa xác nhận nhóm đã tích hợp thành công.

### 2.2. Hai vấn đề đối nghịch

**Tồn chung có thể dẫn đến bán vượt.** Giả sử kho còn 5 chiếc và hai kênh đều đang hiện 5.

| Mốc thời gian | Diễn biến | Kết quả |
|---|---|---|
| 10h00m00s | Shopify nhận mua 4 chiếc | Còn 1 chiếc có thể giao cho đơn mới. |
| 10h00m10s | Lazada chưa nhận cập nhật và nhận mua 3 chiếc | Tổng đã nhận là 7 chiếc, vượt khả năng giao 2 chiếc. |
| 10h00m30s | Cập nhật tồn đến Lazada | Hệ thống phải xử lý 2 chiếc đã nhận vượt trước đó. |

Rủi ro nằm ở khoảng thời gian quyền bán tại các kênh chưa phản ánh hết các đơn đã nhận. Một SKU bán nhiều trong ngày vẫn có thể không bán vượt nếu các đơn cách nhau đủ lâu hoặc chỉ đến một kênh.

**Tồn riêng có thể làm mất cơ hội bán.** Giả sử Shopify còn hạn mức 0, Lazada còn 2 và kho vẫn có 2 chiếc. Khách vào Shopify có thể không mua được trong lúc chờ chuyển hạn mức. Hai chiếc đó vẫn có thể bán qua Lazada sau này. Vì vậy phải đo riêng số yêu cầu bị chặn và số chiếc thực sự giao ít hơn trong cả kỳ.

### 2.3. Giải pháp của nhóm

Duy trì sổ tồn tập trung. Với từng **biến thể × nguồn tồn × nhóm kênh cùng bán**, hệ thống chọn một chế độ tại mỗi thời điểm. Áo đen size M có thể dùng tồn riêng trong khi áo đen size L vẫn dùng tồn chung.

1. Dùng tồn chung khi rủi ro đủ thấp để khách ở bất kỳ kênh nào cũng có thể mua phần hàng khả dụng.
2. Đề xuất chuyển sang tồn riêng trước khi rủi ro tăng cao. Phân bổ hạn mức nguyên và tự điều chuyển khi một kênh bán hết phần được cấp.
3. Đề xuất mở lại tồn chung khi điều kiện bán đã thay đổi, chẳng hạn sau nhập hàng, và các kênh đã đối soát xong.
4. Giữ nguyên khi chưa có lý do đủ mạnh để chuyển. Nếu trạng thái kho chưa xác minh được, chặn cấp thêm quyền bán và chuyển sang đối soát.

Không cấp đồng thời toàn bộ S cho một kênh và chia thêm chính S đó cho các kênh khác. Nếu sau này có nhiều nhóm kênh, mỗi nhóm phải có phần quyền bán được hạch toán rõ ràng.

### 2.4. Bài toán cần giải

> Với cùng một luồng khách mua và lịch nhập hàng, trong những điều kiện nào chính sách chuyển đổi hai chiều dựa trên dự báo theo SKU giúp giảm số chiếc nhận bán vượt, đồng thời duy trì lượng giao được và chi phí vận hành ở mức chấp nhận được?

| Mã | Câu hỏi | Phép so sánh |
|---|---|---|
| RQ1 | Mô hình nào dự báo tốt hơn số bán và khả năng chạm tồn của từng SKU? | Mean7, hồi quy Poisson và hồi quy nhị thức âm NB2 trên cùng mã, ngày và mức tồn. |
| RQ2 | Dự báo có giúp chọn thời điểm chuyển tốt hơn luật đơn giản? | So các mô hình với nhau và với luôn chung, luôn riêng có tự chuyển, ngưỡng tồn cố định. |
| RQ3 | Khi nào chuyển hai chiều có ích và khi nào nên giữ một chế độ? | Thay đổi độ trễ, mức tồn, độ dồn đơn, sự kiện bán hàng. So thêm trường hợp chuyển sang riêng rồi giữ riêng để đo giá trị mở lại. |

## 3. Chức năng AI-01 · Đề xuất chế độ tồn theo SKU

**Câu hỏi của người bán** là “Với lượng hàng còn lại và tình hình bán hiện tại, tôi nên tiếp tục bán chung, chia riêng hay mở lại tồn chung cho mã này?”

### 3.1. Đầu vào và đầu ra

| Thành phần | Thông tin cần dùng | Vai trò |
|---|---|---|
| Lịch sử bán | Số chiếc bán theo SKU, ngày, lượng bán gần đây và cùng thứ tuần trước | Ước lượng nhu cầu kỳ tới. Có thể cộng các kênh cùng nguồn tồn để dự báo tổng. |
| Trạng thái kho | Tồn khả dụng S, chế độ hiện tại, phiên bản tồn, đơn đã nhận, hàng đang giữ | Xác định số chiếc có thể cấp cho đơn mới. Mỗi khoản giữ hoặc trừ chỉ được tính một lần. |
| Trạng thái kênh | Hạn mức, lượng công bố đã xác nhận, đơn chưa đối soát, thời gian áp dụng thay đổi | Xác định mức rủi ro do nhiều kênh có thể cùng nhận đơn và khả năng chuyển an toàn. |
| Bối cảnh bán | Tốc độ đơn gần đây, lịch Flash Sale đã biết, thời điểm đánh giá | Phát hiện khi điều kiện hiện tại khác so với lúc lập dự báo. |

**Đầu ra người bán cần thấy** gồm SKU và kho, thời điểm đánh giá, chế độ hiện tại, tồn khả dụng, nhu cầu dự báo và kỳ dự báo, chỉ báo rủi ro được sử dụng, hành động đề xuất, lý do và điều kiện áp dụng. Nếu không đủ căn cứ, hiển thị lý do và thời điểm cần đánh giá lại.

| Hành động của AI-01 | Diễn giải |
|---|---|
| Giữ nguyên | Tiếp tục chế độ hiện tại theo chính sách đang có hiệu lực. |
| Chuyển sang riêng | Đề nghị thu hẹp quyền bán từng kênh và áp dụng bộ hạn mức riêng. |
| Mở lại chung | Đề nghị cho các kênh cùng bán từ phần tồn khả dụng sau khi xác minh điều kiện an toàn. |

Hết hàng, thiếu dữ liệu và đang đối soát là các trạng thái xử lý của hệ thống. Khi S bằng 0, backend thực hiện quy trình hết hàng ngay, không chờ mô hình dự báo.

### 3.2. Phần học máy và phần quyết định

| Bước trong cùng AI-01 | Cách thực hiện |
|---|---|
| Dự báo | Ước lượng phân phối số lượng bán của SKU trong kỳ tới. Mean7 là đối chứng tính trực tiếp. Poisson và NB2 học hệ số từ lịch sử. |
| Tính chỉ báo | Với S > 0, tính xác suất lượng bán dự báo đạt hoặc vượt tồn. |
| Đánh giá điều kiện | Xét chế độ đang dùng, diễn biến đơn, độ trễ đồng bộ, chương trình bán hàng và mức tin cậy của trạng thái kho. |
| Đề xuất | Trả về một hành động có lý do. Ghi rõ mô hình nào đã chạy và quy tắc nào quyết định hành động. |

Backend chịu trách nhiệm kiểm tra quyền, tồn thực, khả năng áp dụng, phân bổ, điều chuyển và ghi lên kênh. Các thao tác này dùng chung cho mọi mô hình. Không tách quyết định chuyển đổi thành một AI-02. Dự báo riêng từng kênh để chia hàng là thí nghiệm phụ.

### 3.3. Phân biệt chạm tồn và bán vượt

Gọi D là số chiếc khách muốn mua trong kỳ và S là số chiếc khả dụng đầu kỳ. Trong thử nghiệm chỉ có giao dịch, số bán quan sát được dùng làm đại diện cho D. Nếu từng hết hàng, nhu cầu thực có thể cao hơn số bán.

- **Khả năng chạm tồn** được ước lượng bằng `p_cham = P(D trong 24 giờ ≥ S)`. Chỉ báo này giúp nhận diện mã có thể sớm cạn hàng nếu không nhập thêm.
- **Rủi ro bán vượt khi tiếp tục bán chung** là khả năng ít nhất một kênh nhận bán quá lượng có thể giao trước khi quyền bán giữa các kênh được cập nhật. Muốn công bố xác suất này phải xác định kỳ đánh giá, cách tạo nhãn và kiểm chứng với thời điểm đơn, lượng mua, trạng thái từng kênh và độ trễ.

Ví dụ kho có 10 chiếc, tổng nhu cầu ngày là 12. Nếu hai kênh lần lượt nhận 6 yêu cầu một chiếc, mỗi yêu cầu cách nhau 30 phút và cập nhật xong sau 30 giây, 2 yêu cầu cuối có thể bị từ chối đúng lúc. Nếu mỗi kênh nhận mua 6 chiếc trong cùng 10 giây trước khi cập nhật, kho có thể nhận vượt 2 chiếc. Tổng nhu cầu ngày giống nhau, kết quả vận hành khác nhau.

**Cách trình bày đúng trên giao diện** là “Xác suất chạm tồn trong 24 giờ”. Chỉ hiển thị “Xác suất bán vượt” khi nhóm đã kiểm chứng riêng đại lượng đó. Việc học trực tiếp xác suất bán vượt là phương án nghiên cứu mở, chưa phải chức năng đã được huấn luyện.

## 4. Luồng hoạt động từ đơn hàng đến quyết định

```mermaid
flowchart TD
    A["Đến kỳ dự báo, nhận đơn, nhập hàng hoặc có sự kiện bán"] --> B["Backend cập nhật sổ kho và đối soát theo SKU"]
    B --> C{"Đã xác minh tồn và quyền bán?"}
    C -->|Chưa| D["Chặn tăng hạn mức, xử lý sai lệch"]
    C -->|Rồi| E{"Còn hàng khả dụng?"}
    E -->|Hết| F["Đưa lượng công bố về 0 và kiểm tra từng kênh"]
    E -->|Còn| G["AI-01 kiểm tra dự báo và điều kiện vận hành"]
    G --> H{"Đủ căn cứ để đề xuất?"}
    H -->|Không| I["Ghi lý do, dùng quy tắc dự phòng đã duyệt nếu có"]
    H -->|Có| J{"Hành động đề xuất"}
    J -->|Giữ| K["Tiếp tục đồng bộ theo chế độ hiện tại"]
    J -->|Chung sang riêng| L["Lập kế hoạch chia hạn mức"]
    J -->|Riêng sang chung| M["Lập kế hoạch mở lại tồn chung"]
    L --> N["Kiểm tra phê duyệt, phiên bản tồn và đơn phát sinh"]
    M --> N
    N --> O["Thu hồi quyền cũ, xác nhận rồi mới cấp quyền mới"]
    O --> P{"Đọc lại từng kênh có khớp?"}
    P -->|Có| Q["Ghi nhận chế độ có hiệu lực và lưu lịch sử"]
    P -->|Không| D
    K --> R["Theo dõi đơn mới và điều chuyển nếu đang riêng"]
    Q --> R
```

### 4.1. Ba mốc thời gian cần phân biệt

| Mốc | Câu hỏi | Cách áp dụng |
|---|---|---|
| Kỳ dự báo | Muốn dự báo nhu cầu trong bao lâu? | Mốc nghiên cứu ban đầu là 24 giờ. |
| Thời điểm đánh giá | Khi nào xem lại quyết định? | Theo lịch và khi có đơn, nhập hàng, thay đổi tốc độ bán, chiến dịch hoặc chất lượng đồng bộ. |
| Độ trễ đồng bộ | Kênh kia mất bao lâu để thực sự áp dụng tồn mới? | Đo từ lúc kênh nguồn nhận đơn đến lúc kênh đích áp dụng thay đổi. Nếu chỉ đo được từ thời điểm hệ thống nhận thông báo, phải ghi rõ phần thời gian thiếu. |

Khi có đơn, backend luôn cập nhật quyền bán theo chế độ hiện hành. Việc đánh giá lại đề xuất không được làm chậm trừ tồn hoặc đẩy cập nhật cần thiết. Không cần huấn luyện lại mô hình sau mỗi đơn.

Nếu dự báo lập lúc 08h cho 24 giờ tới, đến 16h phải dùng dự báo mới phù hợp với mốc 16h hoặc ước lượng cho thời gian còn lại có căn cứ. Khi chỉ có số liệu theo ngày, giữ quyết định theo kỳ và dùng các quy tắc bảo vệ trong ngày. Không lấy nguyên dự báo lúc 08h so với tồn lúc 16h rồi coi đó là dự báo mới.

### 4.2. Quy tắc tham chiếu để tái lập nghiên cứu

Bảng dưới áp dụng khi S > 0, có dự báo đúng kỳ, không có cảnh báo an toàn và đủ quyền áp dụng. Các ngưỡng 10% và 1% là tham số thử nghiệm của chỉ báo chạm tồn, chưa được xác nhận tối ưu cho người bán.

| Xác suất chạm tồn | Đang chung | Đang riêng |
|---|---|---|
| Trên 10% | Đề xuất chuyển sang riêng | Giữ riêng |
| Từ 1% đến 10%, kể cả hai đầu mút | Giữ chung | Giữ riêng |
| Dưới 1% | Giữ chung | Đề xuất mở chung sau khi đối soát |

Dùng hai ngưỡng để tránh đổi qua lại khi xác suất dao động nhẹ. Ví dụ minh họa ba lần đánh giá có dự báo hợp lệ, cùng giả định Poisson với trung bình 8 chiếc trong kỳ.

| Lần đánh giá | Tồn khả dụng | Xác suất chạm tồn | Trạng thái và hành động |
|---|---:|---:|---|
| 1 | 12 | 11,19% | Đang chung, đề xuất chia riêng. |
| 2 | 14 | 3,42% | Nếu đã chia riêng thì tiếp tục giữ riêng. |
| 3 | 16 | 0,82% | Sau khi nhập hàng, đề xuất mở chung nếu đối soát đạt. |

Ví dụ thứ nhất có thể hiển thị trên màn hình như sau.

> **Áo đen size M · Kho chính · Đề xuất chia riêng** <br>
> Còn 12 chiếc khả dụng. Dự báo bán 8 chiếc trong 24 giờ tới. Xác suất chạm tồn 11,19%, cao hơn ngưỡng chia 10%. <br>
> Hạn mức dự kiến cho hai kênh là 7 và 5 chiếc. Chờ xác nhận trước khi áp dụng.

### 4.3. Bổ sung điều kiện vận hành

Đây là phần cần thiết kế và thử tiếp. Thử nghiệm theo ngày đã có chưa chứng minh hiệu quả của các quy tắc thời gian thực dưới đây.

| Tình huống | Cách xử lý đề xuất |
|---|---|
| Có lịch Flash Sale | Trước giờ bắt đầu, tính thời gian cần để thu hồi và xác nhận hạn mức trên tất cả các kênh. Có thể áp dụng quy tắc riêng đã duyệt cho các SKU tham gia. Sau sự kiện, nhận các đơn còn chờ, đối soát rồi đánh giá lại. |
| Đơn tăng bất ngờ hoặc đồng bộ chậm | Đánh giá lại ngay các SKU chịu ảnh hưởng. Xét lượng mua gần đây trên nhiều kênh trong khoảng thời gian tương ứng với độ trễ đã đo. Nếu có quy tắc bảo vệ thì ghi rõ quyết định đến từ quy tắc này. |
| Nhập thêm hàng | Ghi nhận hàng thực nhập, tính lại tồn khả dụng và kiểm tra điều kiện mở chung. Nhập hàng không tự động đồng nghĩa với mở chung. |
| Mã mới, thiếu lịch sử hoặc mô hình lỗi | Ghi trạng thái thiếu căn cứ. Có thể dùng phương pháp dự phòng đã được cấu hình. Hiển thị đúng phương pháp thực thi và không tự mở rộng quyền bán khi trạng thái chưa chắc chắn. |
| Kênh lỗi, chậm phản hồi hoặc chưa đọc lại được | Chặn phần tăng quyền có nguy cơ cấp trùng. Đối soát đơn và lượng công bố trước khi tiếp tục. |

Một phép thử quan trọng là giữ nguyên tổng số bán trong ngày, thay đổi cách đơn tập trung trong vài giây, vài phút hoặc rải đều. So sánh chính sách chỉ dùng dự báo ngày với chính sách bổ sung điều kiện vận hành. Cùng một cơ chế bảo vệ phải được áp dụng cho các nhánh khi muốn tách riêng đóng góp của AI.

## 5. Triển khai trên sản phẩm

### 5.1. Trách nhiệm từng thành phần

| Thành phần | Việc cần thực hiện |
|---|---|
| Giao diện người bán | Kết nối kênh, ánh xạ SKU, xem tồn thật và lượng từng kênh đang hiển thị, xem dự báo, lý do, hạn mức trước và sau, duyệt và theo dõi lịch sử. |
| Backend và sổ kho | Nhận đơn, giữ chỗ, trừ tồn, nhập, hủy và hoàn hàng đúng trạng thái. Tập hợp dữ liệu cho AI-01, quyết định quyền áp dụng và quản lý phiên bản thao tác. |
| Dịch vụ dự báo | Nạp đúng phiên bản mô hình nghiên cứu, dựng cùng đặc trưng, trả dự báo theo SKU và thông tin mô hình thực thi. |
| Bộ thực thi chính sách | Kết hợp dự báo, mức tồn, chế độ, quy tắc bảo vệ. Lập kế hoạch chuyển hoặc giữ nguyên và xác minh lại trước khi ghi. |
| Kết nối kênh | Nhận sự kiện, đọc và ghi đúng biến thể, vị trí kho, lưu thời điểm gửi, xác nhận, đọc lại và đối soát. |

Có thể bắt đầu với người bán duyệt từng đề xuất. Nếu bật tự động, quản trị viên xác định phạm vi SKU, kênh, điều kiện và phiên bản quy tắc được phép chạy. Ghi lại người duyệt hoặc quy tắc đã cấp quyền. Không suy ra quyền ghi lên sàn chỉ từ kết quả mô hình.

### 5.2. Các luồng thay đổi quyền bán

**Chung → riêng**

1. Đọc tồn khả dụng mới nhất, danh sách kênh và đơn đã giữ chỗ. Lập hạn mức nguyên sao cho tổng quyền bán không vượt S.
2. Thu hẹp quyền bán cũ. Đọc lại trạng thái từng kênh và tiếp nhận đơn đến trong lúc chuyển.
3. Nếu phiên bản tồn thay đổi, tính lại kế hoạch trước khi cấp thêm. Khi đã xác nhận, mới đánh dấu chế độ riêng có hiệu lực.

**Điều chuyển khi đang riêng**

Ví dụ Lazada vừa bán hết hạn mức, Shopify còn đúng 1 chiếc. Nếu chính sách cho phép, thu hồi quyền bán chiếc cuối của Shopify, xác minh đã giảm về 0 và không có đơn mới chiếm chiếc đó, sau đó mới tăng Lazada lên 1. Nếu Shopify đã bán chiếc cuối trong lúc chờ, hủy phần cấp sang Lazada. Tổng quyền bán ở hai kênh không được cùng tăng vì một chiếc đang chuyển.

Đối chứng ban đầu chia theo tỷ trọng bán 28 ngày, ưu tiên ngày gần đây. Nếu đủ hàng thì mỗi kênh nhận tối thiểu một chiếc, phần còn lại chia theo tỷ trọng và làm tròn bảo toàn tổng. Khi một kênh bán hết phần của mình, có thể khởi tạo điều chuyển. Việc một khách nhìn thấy hết hàng chưa chắc tạo ra sự kiện để hệ thống biết khách muốn mua.

**Riêng → chung**

Xác nhận không còn lệnh chuyển chưa rõ kết quả, đối soát đơn đến muộn, tính lại S, xác minh chính sách cho phép mở chung rồi công bố phần tồn chung. Đọc lại và lưu kết quả trên từng kênh. Tổng lượng hiển thị ở chế độ chung có thể cao hơn S vì cùng tham chiếu một nguồn hàng.

**Ghi một phần hoặc sự kiện lặp**

Dùng mã thao tác và phiên bản tồn để tránh áp dụng hai lần. Không ghi đè số mới bằng lệnh cũ. Nếu một phần thao tác thất bại, giữ trạng thái chờ đối soát, hiển thị kênh còn lỗi và kiểm tra lại trước khi thử tiếp. Phân biệt rõ đề xuất, đã duyệt, đang áp dụng, đã xác nhận và chưa xác minh.

### 5.3. Bằng chứng tích hợp phải có

Một lần chạy cần truy vết được từ mã hàng, thời điểm chốt lịch sử, tồn và phiên bản kho đến mô hình đã dùng, dự báo, quy tắc, người duyệt, từng lệnh ghi và kết quả đọc lại. Cùng đầu vào mẫu phải cho kết quả ngoại tuyến và kết quả trả về qua ứng dụng khớp trong sai số số học cho phép.

Trong kho mã, xem [tổng quan dự án](../../README.md), [giao diện người bán](../../apps/seller/), [API Go](../../apps/api/internal/modules/), [dịch vụ dự báo](../../apps/ai/forecast/) và [đề cương kiểm tra tích hợp](forecast/AI_01_NGHIEN_CUU_VA_TICH_HOP_24H.md). Các tài liệu cũ có thể mô tả chia hàng, giám sát đồng bộ hoặc dự phòng như các chức năng riêng. Khi tiếp nhận, phân biệt chức năng sẵn có với phạm vi AI-01 của hướng này.

## 6. Cách đánh giá khoa học

### 6.1. Tách chất lượng dự báo khỏi hiệu quả vận hành

| Cấp đánh giá | Chỉ số cần báo cáo | Câu hỏi được trả lời |
|---|---|---|
| Dự báo số lượng | MAE theo chiếc, WAPE trên tổng lượng bán, độ lệch dự báo | Dự báo lệch bao nhiêu và thiên về cao hay thấp? |
| Dự báo xác suất | Brier cho sự kiện chạm từng mức S, NLL cho phân phối số lượng, tần suất thực tế quanh các ngưỡng quyết định | Xác suất dự báo có đáng tin cậy để dùng trong quy tắc không? |
| Vận hành | Số chiếc nhận vượt, số giao trên 1.000 chiếc khách muốn mua, số yêu cầu bị chặn khi vẫn còn hàng, số từ chối vì thực sự hết hàng | Khách mua được hàng không và kho có giao đủ phần đã nhận không? |
| Chi phí thực thi | Số lần chuyển mỗi chiều, thời gian giữ riêng, số lần điều chuyển, lượt ghi và thử lại, thời gian chờ xác nhận | Phương án tạo thêm bao nhiêu công việc và phụ thuộc vào đồng bộ đến mức nào? |

Trong mô phỏng, một chiếc được xếp vào đúng một nhóm kết quả cuối cùng. Phân biệt chiếc giao được, chiếc đã nhận vượt phải hủy, yêu cầu bị chặn khi vẫn còn hàng và yêu cầu bị từ chối vì kho hết. So sánh lượng giao thành công giữa các chính sách để tính hụt ròng. Nhiều yêu cầu có thể cùng bị chặn vì một chiếc, nên không đồng nhất số lượt bị chặn với số chiếc mất ròng hay doanh thu mất.

### 6.2. Các phương án đối chứng và mô hình nghiên cứu

| Nhánh | Cách chọn chế độ | Lý do đưa vào |
|---|---|---|
| A | Luôn chung | Đo mức nhận vượt khi không chia hạn mức. |
| B | Luôn riêng và tự chuyển cả chiếc cuối | Kiểm tra liệu giải pháp đơn giản đã đủ cho mục tiêu kinh doanh chưa. |
| C | Chuyển theo ngưỡng tồn cố định | Đo giá trị của việc cá nhân hóa ngưỡng theo SKU. |
| D | Chuyển theo Mean7 có làm trơn | Đo hiệu quả dự báo đơn giản, không huấn luyện. |
| E | Chuyển theo Poisson Regression | Kiểm tra đóng góp của hồi quy dữ liệu đếm. |
| F | Chuyển theo Negative Binomial Regression | Kiểm tra lợi ích khi cho phép phương sai lớn hơn kỳ vọng. |

So sánh E và F với D để tách đóng góp của học máy. So sánh với A để đo mức giảm nhận vượt, với B để đo số giao tăng và rủi ro phát sinh thêm. Nếu B đã có 0 chiếc nhận vượt trong mô phỏng, không thể tuyên bố AI giảm nhận vượt so với B.

- Dùng cùng mã, luồng mua, lịch nhập, tồn ban đầu, thời gian duyệt, cách phân bổ, quyền điều chuyển và độ trễ. Mỗi nhánh chỉ cập nhật lịch sử của mình từ các lượt đã phục vụ.
- Tách theo thời gian, chọn tham số và ngưỡng trên tập hiệu chỉnh. Khóa tiêu chí trước đợt kiểm tra chính thức. Nếu tối ưu ngưỡng riêng, cho các phương pháp cùng cơ hội hiệu chỉnh.
- Báo chênh lệch tuyệt đối, tương đối và khoảng tin cậy ghép cặp theo nhóm sản phẩm. Kiểm tra theo giai đoạn, tốc độ bán, độ trễ, mức tồn và mức độ dồn đơn.
- Chốt trước với giảng viên mức giảm tỷ lệ đáp ứng có thể chấp nhận và cách cân nhắc chi phí hủy đơn, điều chuyển, ghi lên sàn. Khi chưa có mức đánh đổi, trình bày ưu và nhược điểm của từng chính sách.
- Có thể kết luận giải pháp đơn giản phù hợp hơn, hai phương pháp chưa khác biệt rõ hoặc mô hình chỉ có lợi trong một số điều kiện. Giá trị nghiên cứu nằm ở câu hỏi, phương pháp đối chứng và bằng chứng có thể kiểm tra lại.

### 6.3. Kết quả thăm dò đã có và cách đọc

Đây là số liệu mô phỏng ngoại tuyến trên lịch sử H&M để agent hiểu lý do chọn bài toán. Giờ mua, lượng tồn, lịch nhập và độ trễ được giả lập. Các con số sau không phải thống kê bán vượt thực tế của shop.

**Chuyển chế độ.** Trong kịch bản `move_last / all`, phát lại 31.788.324 yêu cầu mua đơn vị trên hai kênh, trễ 5 phút, cho phép chuyển cả chiếc cuối. Các nhánh dự báo dùng chung khi thiếu lịch sử. Nhánh luôn riêng chia từ đầu.

| Phương án | Nhận vượt | Giao thành công | Chặn khi kho còn hàng |
|---|---:|---:|---:|
| Luôn chung | 5.887 | 27.126.518 | 0 |
| Luôn riêng và tự chuyển | 0 | 27.112.968 | 328.800 |
| Ngưỡng cố định 3 và 6 chiếc | 4.493 | 27.115.053 | 138.825 |
| Mean7 | 2.709 | 27.117.677 | 168.458 |
| Poisson | 2.843 | 27.118.346 | 154.684 |
| NB2 | 1.691 | 27.117.067 | 215.741 |

NB2 giao thêm 4.099 chiếc so với luôn riêng nhưng phát sinh 1.691 chiếc nhận vượt. Khi đồng nhất giai đoạn khởi động và chỉ xét 27.778.995 yêu cầu đủ điều kiện trong `matched_move_last / eligible`, chênh lệch tương ứng còn 3.362 chiếc giao thêm và 995 chiếc nhận vượt thêm. Hai phép tính có phạm vi khác nhau. Không chọn mô hình chỉ vì nó có điểm dự báo tốt nhất.

**Phân bổ theo dự báo từng kênh.** Trong một thí nghiệm khác, tất cả phương án luôn riêng và tự chuyển cả chiếc cuối. NB2 giao thêm 99 chiếc so với tỷ trọng 28 ngày có trọng số. Khoảng tin cậy 95% của chênh lệch lượng giao chứa 0. Kết quả này giải thích vì sao dự báo tỷ trọng theo từng kênh chỉ là nhánh phụ. Không cộng số liệu giữa hai thí nghiệm.

**Tài liệu kiểm tra lại**

- [Dự báo 24 giờ trên danh mục H&M](forecast/hm_full/README.md) và [kết quả dự báo](forecast/hm_full/results.json).
- [Mô phỏng chuyển tồn hai chiều](forecast/hm_full/simulation/README.md) và [số liệu các kịch bản](forecast/hm_full/simulation/replay.json).
- [Thí nghiệm phụ về phân bổ từng kênh](forecast/hm_full/channel_allocation/README.md) và [khoảng tin cậy](forecast/hm_full/channel_allocation/paired.json).

## 7. Việc agent tiếp nhận cần nắm

### Thứ tự triển khai đề xuất

1. **Xác nhận hiện trạng.** Thu thập ví dụ thực tế về cách shop công bố tồn. Kiểm tra tính năng đã có, quyền của các kênh và khả năng đọc lại tồn. Lập danh sách phần còn thiếu so với luồng tại mục 4.
2. **Hoàn thiện đồng bộ cơ bản.** Ánh xạ cùng một biến thể trên các kênh, xử lý đơn và sổ kho, hỗ trợ chung và riêng, đối soát và chuyển hạn mức an toàn. Có thể kiểm thử hai chế độ trước khi tích hợp mô hình.
3. **Nối AI-01 vào sản phẩm.** Dùng đúng mô hình nghiên cứu, hiển thị đề xuất và lý do, kiểm tra phê duyệt, thực thi, đọc lại và cho phép tra cứu lịch sử. Đo độ trễ từ luồng thật.
4. **Đánh giá và bảo vệ.** So sánh các nhánh trong mục 6, phân biệt dữ liệu thực, mô phỏng và thao tác trên sàn. Báo cả trường hợp AI bất lợi. Lưu phiên bản mã, cấu hình và kết quả để tái lập.

### Bộ tình huống nghiệm thu tối thiểu đề xuất

| Tình huống | Bằng chứng cần có |
|---|---|
| Cùng SKU trên ít nhất hai kênh độc lập | Ánh xạ đúng biến thể, đúng kho, nhật ký đọc trước và sau khi công bố. |
| AI-01 phát hiện rủi ro tăng | Xem được dữ liệu đầu vào, mô hình thực thi, chỉ báo, đề xuất, kế hoạch hạn mức và kết quả chung → riêng. |
| Một kênh hết hạn mức, kênh kia còn một chiếc | Có bằng chứng thu hồi ở nguồn trước khi tăng ở đích. Nếu nguồn bán mất chiếc đó thì không cấp trùng. |
| Nhập thêm hàng và rủi ro giảm | Đối soát đơn còn chờ, tính lại S, đề xuất và chứng minh mở lại chung thành công. |
| Giá trị đúng biên 1% và 10% | Giữ chế độ cũ nếu không có quy tắc bảo vệ ưu tiên. |
| Hai SKU cùng sản phẩm nhưng khác màu hoặc size | Đổi chế độ một SKU không làm thay đổi hạn mức SKU khác. |
| Hết hàng, lỗi mô hình, sự kiện lặp, một kênh trả lỗi hoặc có đơn trong khi chuyển | Sổ kho không bị trừ lặp, không cấp quyền trùng, giao diện không báo thành công khi chưa xác minh. |
| Flash Sale hoặc đơn dồn dập | Phân biệt hành động do lịch sự kiện, quy tắc bảo vệ và dự báo. Ghi rõ kịch bản nào là giả lập. |

**Phần dữ liệu để quyết định sau.** Giữ yêu cầu về thông tin cần thu thập và các giới hạn đã biết. Chưa chọn bộ dữ liệu chính thức, chưa cần tìm hay tải thêm dữ liệu để hiểu hướng này. Không gán giờ mua giả lập, độ trễ giả lập hoặc nhãn bán vượt do mô phỏng thành quan sát thật.

**Điểm chốt để bàn giao.** Sản phẩm phải đồng bộ được tồn thực tế. AI-01 giúp người bán lựa chọn chế độ cho từng SKU và giải thích quyết định. Nghiên cứu phải trả lời được khi nào lựa chọn đó hữu ích so với các phương án đơn giản, kể cả khi kết quả cho thấy nên tiếp tục dùng tồn riêng có tự điều chuyển.
