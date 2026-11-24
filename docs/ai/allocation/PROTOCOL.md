# Giao thức EX-ALLOC: chia tồn theo nhu cầu và độ trễ từng kênh

Viết 2026-11-18, **trước khi chạy bất kỳ mô phỏng nào**. Mã mô phỏng: `apps/api/cmd/allocsim` (gọi thẳng `ProposeAllocation` trong `apps/api/internal/modules/ai/allocation.go`, tức là đo đúng mã sẽ chạy trong ứng dụng). Mọi tham số dưới đây được cố định ở đây; kết quả không được dùng để chỉnh lại giao thức.

## 1. Câu hỏi

> Khi một SKU bán trên nhiều kênh, chia tồn theo nhu cầu bán gần đây và theo độ trễ đồng bộ của từng kênh có bán được nhiều hơn và bán vượt tồn ít hơn so với chia đều không? Ở độ trễ đồng bộ nào thì có lợi?

Đề tài của thầy là đồng bộ tồn kho đa kênh. Câu hỏi này đo phần AI dùng để quyết định phân bổ, không đo độ chính xác dự báo.

## 2. Các nhánh so sánh (policy)

| Nhánh | Là gì |
|---|---|
| `equal` | Chia đều tồn còn lại cho các kênh (cách hiện tại khi chưa cấu hình tỉ lệ). Mốc so sánh. |
| `recent_share` | `ProposeAllocation(recent_share)`: tỉ lệ theo số bán 28 ngày gần nhất của từng kênh. |
| `forecast_risk` | `ProposeAllocation(forecast_risk)`: tỉ lệ theo số bán có trọng số thời gian (bán nửa sau 7 ngày), cộng một lượng hàng đệm giữ lại theo độ trễ p95 của từng kênh. |
| `oracle` | Chia theo tỉ lệ nhu cầu thật của tương lai. **Chỉ để biết trần**, không phải một phương pháp có thể dùng. |

Ở `forecast_risk`, dự báo dùng trong mô phỏng là **tổng bán 7 ngày gần nhất** (dự báo ngây thơ), không phải SES hay LSTM. Lý do: mô phỏng đo chính sách chia, và một dự báo đơn giản làm rõ phần đóng góp của chính sách. Kết quả vì thế không nói gì về lợi ích của mô hình dự báo tốt hơn.

## 3. Mô hình mô phỏng

- 3 kênh (`a`, `b`, `c`) dùng chung một kho. Bước thời gian 1 phút, 14 ngày mỗi lượt chạy. Có 28 ngày lịch sử bán trước đó.
- Nhu cầu mỗi kênh là Poisson với tốc độ theo kịch bản. Một khách đến một kênh: nếu số lượng **kênh đang hiển thị** còn > 0 thì bán, nếu không thì mất đơn.
- Cứ 24 giờ, hệ thống tính lại hạn ngạch từ tồn còn lại và đẩy sang từng kênh. Lần đẩy đến kênh sau một độ trễ lấy mẫu từ phân phối log-chuẩn (σ = 0,8, trung vị = p95 / 3,73). Trong thời gian chờ, kênh vẫn hiển thị số cũ (số cũ). Khi lần đẩy đến, số hiển thị là `max(0, hạn ngạch − số đã bán tại kênh kể từ lúc tính)`.
- Một đơn đến kênh khi kho thật đã hết thì **bán vượt tồn**: không tính vào số đã bán.
- Chỉ có hạn ngạch dư thừa (hàng đệm của `forecast_risk`) mới được giữ lại không chia, và được chia lại ở lần tính tiếp theo.

## 4. Kịch bản

Tổng nhu cầu 60 đơn vị/ngày.

| Kịch bản | Tỉ lệ lịch sử (a/b/c) | Tỉ lệ tương lai | Ghi chú |
|---|---|---|---|
| `balanced` | 34/33/33 | 34/33/33 | Chia đều là tối ưu; mọi nhánh nên bằng nhau |
| `skewed` | 60/30/10 | 60/30/10 | Lệch ổn định |
| `shift` | 34/33/33 | 60/30/10 | Nhu cầu đổi hướng giữa chừng; kiểm tra độ nhạy |
| `skewed_live` | 60/30/10 | 60/30/10 | Thêm livestream: kênh `a` nhân 6 lần trong 90 phút vào 20:00 ngày 3 và ngày 9 |

Tồn ban đầu: **sát** (800, bằng khoảng 95% nhu cầu kỳ vọng 14 ngày là 840, nên mỗi khách bị từ chối sớm khi kho vẫn còn hàng gần như là một đơn mất) và **dư** (1000).

Độ trễ đồng bộ (p95):

| Chế độ | a | b | c |
|---|---|---|---|
| `fast` | 15 giây | 15 giây | 15 giây |
| `medium` | 5 phút | 5 phút | 5 phút |
| `slow_one` | 15 giây | 15 giây | 60 phút |

Mô phỏng coi **độ trễ đo được bằng độ trễ thật** (đo hoàn hảo). Điều này có lợi cho `forecast_risk`; ứng dụng thật chỉ có số đo gần đúng.

Tổng: 4 kịch bản × 2 mức tồn (sát, dư) × 3 chế độ độ trễ = 24 ô, mỗi ô 4 nhánh, **30 seed (1–30)**. Cùng một seed cho mọi nhánh trong một ô, nên so sánh được ghép cặp.

## 5. Thước đo

Mỗi lượt chạy ghi: nhu cầu tổng, số bán, số bán vượt tồn, số mất đơn khi kho vẫn còn hàng (`lost_with_stock`), tồn dư cuối kỳ.

- **Hiệu suất** = số bán / min(tồn ban đầu, nhu cầu tổng). Tối đa 1.
- **Bán vượt tồn** = số đơn vị bị bán vượt tồn.
- **Giá trị ròng** (thước đo chính) = số bán − r × bán vượt tồn, với **r = 3** (mức mặc định của EX03). Phân tích độ nhạy với r = 25.

## 6. Giả thuyết và quy tắc kết luận (cố định trước)

So sánh ghép cặp theo seed. Với mỗi ô và mỗi cặp nhánh, tính hiệu trung bình của giá trị ròng (r = 3) và khoảng tin cậy 95% (phân phối t, n = 30). Một nhánh **thắng** một ô khi hiệu trung bình > 0 và khoảng tin cậy loại trừ 0; **thua** khi ngược lại; còn lại là **hoà**.

- **H1** — `recent_share` thắng `equal` ở `skewed`, `shift`, `skewed_live` khi tồn sát; **hoà** ở `balanced`.
- **H2** — `forecast_risk` có bán vượt tồn ít hơn `recent_share` ở chế độ `medium` và `slow_one`; **hoà** ở `fast`.
- **H3** — `forecast_risk` thắng `recent_share` về giá trị ròng ở `slow_one`, nhưng **không** thắng ở `fast`.

Một giả thuyết bị bác bỏ khi kết quả đi ngược dự đoán (thua, hoặc có sự khác biệt ở chỗ dự đoán là hoà). Báo cáo ghi mọi ô, kể cả ô âm. Không thêm kịch bản, không đổi tham số, không bỏ seed sau khi đã thấy kết quả. Nếu muốn thử điều khác, đó là thí nghiệm mới với giao thức mới.

## 7. Giới hạn đã biết (viết trước để không bị coi là phát hiện sau)

1. Đây là mô phỏng. Chưa có doanh số thật của shop; nhu cầu là Poisson độc lập giữa các kênh, không có huỷ đơn, trả hàng hay khuyến mãi.
2. Độ trễ đo hoàn hảo; không mô phỏng lỗi đẩy, đẩy thất bại hay kênh ngắt kết nối. Phần loại kênh lỗi được kiểm bằng test đơn vị và test tích hợp, không phải bằng thí nghiệm này.
3. Dự báo là tổng 7 ngày gần nhất.
4. Chu kỳ tính lại cố định 24 giờ; ứng dụng thật do người bán duyệt, có thể thưa hơn nhiều.
5. Kết quả không chứng minh lợi ích trên shop thật; chúng nói chính sách có lợi trong những điều kiện nào của mô hình.

## 8. Chạy lại

```
cd apps/api
go run ./cmd/allocsim -seeds 30 -out ../../docs/ai/allocation/results/allocsim.json -md ../../docs/ai/allocation/RESULTS.md
```

Đầu ra ghi hash của giao thức này và của cấu hình, nên một kết quả không khớp giao thức sẽ lộ ra.

## 9. Nhật ký sửa đổi

**Sửa đổi 1 (2026-11-18, trước khi chạy thí nghiệm chính).** Bản đầu của giao thức dùng tồn "khan hiếm" 500 (so với nhu cầu kỳ vọng 840) và tính lại hạn ngạch mỗi 6 giờ. Một test khói (một ô: `skewed`, tồn 500, độ trễ `fast`, 12 seed, chỉ so `equal` với `oracle`) cho thấy **cả hai đều bán đúng 500**. Lý do: khi nhu cầu thừa nhiều so với tồn, chia sai chỉ làm hàng bán chậm hơn chứ không làm mất doanh số cuối kỳ, và chia lại mỗi 6 giờ không để hàng kẹt lâu. Thước đo giá trị ròng bị bão hoà nên thí nghiệm không thể phân biệt các nhánh.

Đổi hai tham số: tồn "khan hiếm" 500 thành "sát" 800; chu kỳ tính lại 6 giờ thành 24 giờ (khớp với việc người bán duyệt tối đa một lần mỗi ngày). Giả thuyết H1–H3, thước đo, quy tắc kết luận, kịch bản, độ trễ và số seed **không đổi**. Chưa có kết quả nào của H1–H3 được xem trước khi sửa.

Nếu sau sửa đổi này `oracle` vẫn không hơn `equal` ở ô `skewed`/tồn sát/`fast`, thí nghiệm không có độ nhạy và kết luận ghi đúng như vậy, không chỉnh thêm.
