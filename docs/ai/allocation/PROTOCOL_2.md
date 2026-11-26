# Giao thức EX-ALLOC-2: bỏ hàng đệm, giữ trọng số theo ngày gần đây

Viết 2026-11-18, **trước khi chạy** nhánh mới. Đây là thí nghiệm tiếp theo của `PROTOCOL.md`; mô hình mô phỏng, kịch bản, độ trễ, tồn, thước đo và quy tắc thắng/thua/hoà **giữ nguyên** (mục 3–5 của giao thức 1). Chỉ đổi nhánh được thử và seed.

## 1. Vì sao có thí nghiệm này

EX-ALLOC (giao thức 1, seed 1–30) cho thấy:

- `recent_share` thắng `equal` ở mọi ô tồn sát (H1 được ủng hộ).
- Phần hàng đệm theo độ trễ của `forecast_risk` **không có tác dụng**: bán vượt tồn bằng 0 ở cả 24 ô, kể cả khi một kênh trễ 60 phút, nên hàng đệm chỉ làm mất đơn (H2, H3 không được ủng hộ).
- Ở ô `shift`/tồn sát/`fast` (nơi hàng đệm gần như bằng 0), `forecast_risk` thắng `recent_share`. Nghĩa là phần có ích, nếu có, là trọng số theo ngày gần đây chứ không phải hàng đệm.

Vì thế sản phẩm bỏ hàng đệm khỏi gợi ý chia hàng và giữ nhánh mới `recency_weighted` = `forecast_risk` không có hàng đệm (tỉ lệ theo số bán có nửa sau 7 ngày, giảm phần kênh đang chập chờn, loại kênh đang lỗi). Các dự đoán dưới đây **được gợi ý bởi lần chạy 1**, vì thế lần chạy này dùng **seed mới 101–130** để không dùng lại dữ liệu đã tạo ra giả thuyết.

## 2. Nhánh

`equal`, `recent_share`, `recency_weighted`, `oracle` (trần, không dùng được). Không có `forecast_risk`.

## 3. Giả thuyết (cố định trước khi chạy)

So sánh ghép cặp theo seed, giá trị ròng r = 3, 30 seed (101–130), quy tắc thắng/thua/hoà như giao thức 1.

- **H4** — `recency_weighted` **không thua** `recent_share` ở bất kỳ ô nào (thắng hoặc hoà), và **thắng** ở các ô `shift`/tồn sát (cả 3 độ trễ).
- **H5** — `recency_weighted` thắng `equal` ở `skewed`, `shift`, `skewed_live` khi tồn sát; hoà ở `balanced`.
- **H6** — bán vượt tồn của `recency_weighted` không khác `equal` (cả hai ≈ 0) ở mọi ô; tức là chia theo nhu cầu không gây thêm bán vượt tồn.

Một giả thuyết bị bác bỏ khi một ô đi ngược dự đoán. Báo cáo ghi mọi ô, kể cả ô âm.

## 4. Giới hạn

Như giao thức 1, mục 7. Thêm một điều: kết quả bán vượt tồn bằng 0 là hệ quả của mô hình (hạn ngạch chia từ tồn còn lại, nhu cầu 60 đơn vị/ngày, trễ tối đa 60 phút ở một kênh). Nó **không** chứng minh bán vượt tồn không xảy ra ở shop thật, nơi đơn dồn dập hơn, lần đẩy có thể thất bại và độ trễ có thể dài hơn nhiều. Quy mô shop lớn hơn hoặc đồng bộ chậm hơn nhiều giờ cần thí nghiệm riêng.

## 5. Chạy lại

```
cd apps/api
go run ./cmd/allocsim -experiment 2 -protocol ../../docs/ai/allocation/PROTOCOL_2.md \
    -out ../../docs/ai/allocation/results/allocsim2.json -md ../../docs/ai/allocation/RESULTS_2.md
```
