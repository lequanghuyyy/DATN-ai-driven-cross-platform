# Giao thức đánh giá Sync Health Monitor (viết 2026-10-25 TRƯỚC khi chạy tập kiểm)

Module phát hiện đồng bộ tồn kho giữa lõi và kênh bán bị lỗi, học "thế nào là bình thường" từ log đồng bộ, không đặt ngưỡng tay (Isolation Forest, Local Outlier Factor). Cảnh báo chỉ để người dùng xem: **monitor không tự sửa tồn** (ghi trong kế hoạch, EX04: định nghĩa trước monitor chỉ cảnh báo).

## Dữ liệu (MÔ PHỎNG, ghi rõ `simulated`)
Không có log đồng bộ thật từ sàn. Bộ sinh `sync_health/simulate.py` tạo một ngày log của một kênh (chu kỳ đồng bộ 5 giây), trong đó:
* Độ trễ đẩy bình thường lấy từ log thật của harness (`evidence/experiments/*/polling-attempts.jsonl`, 142 lần thành công): lognormal(μ=5,484; σ=1,026) mili-giây. Tỉ lệ bỏ qua "snapshot bị thay thế" ≈ 13% theo log thật. Xác suất lỗi nền 0,3% (giả định).
* Đơn hàng theo Poisson trung bình 12 đơn/phút, nhịp ngày 0,4–1,6× (giả định của bộ sinh). Mỗi đơn đổi tồn của một trong 40 listing; chu kỳ đồng bộ đẩy các listing đang chờ. **Độ nhạy (chỉ báo cáo, không là tiêu chí)**: chạy lại tập kiểm với 3 đơn/phút để mô phỏng shop nhỏ.
* `staleness_s` = số giây kể từ lần cuối kênh có tiến triển (đẩy thành công hoặc không còn việc chờ), nên đêm vắng đơn không tự bị coi là bế tắc.
* **Lỗi được tiêm** (nhãn do bộ sinh gán): `outage` (mọi lần đẩy lỗi 2–10 phút), `latency` (độ trễ ×3–15, 3–15 phút), `stuck` (worker không đẩy 2–10 phút), `drift` (đẩy "thành công" nhưng kênh báo lại số khác, 5–40%, 5–20 phút), `storm` (đẩy lặp ×4 kèm lỗi 30–70%, 3–10 phút), `partial` (lỗi 15–50%, 5–20 phút).
* **Âm tính khó** (không phải lỗi, không được báo): đợt đơn tăng đột biến ×5–15 trong 5–20 phút (độ trễ tăng 1,2–1,5), tạm dừng triển khai 20–45 giây.
Mức độ lỗi lấy ngẫu nhiên, có cả mức nhẹ chồng lấn vùng bình thường.

## Cửa sổ và đặc trưng
Cửa sổ 60 giây. 10 đặc trưng, không dùng khối lượng đơn thô (để đợt đơn tăng không tự bị coi là lỗi): `fail_rate, skip_rate, retry_share, lat_mean_ms, lat_p95_ms, mismatch_rate, staleness_s, queue_age_s, fail_streak, pending_depth`. Đặc trưng nặng đuôi lấy log1p; chuẩn hoá bằng trung vị/IQR chỉ học trên tập huấn luyện.

## Chia dữ liệu theo từng ngày chạy (không chia ngẫu nhiên từng dòng)
* Huấn luyện: seed 1–20, **không nhãn**, có lẫn lỗi như log thật (mô hình không được biết nhãn).
* Hiệu chuẩn ngưỡng: seed 21–30, chỉ cửa sổ không có lỗi và không có âm tính khó. Ngưỡng = phân vị 99,9 của điểm trên tập này, rồi **cần 2 cửa sổ liên tiếp** vượt ngưỡng mới báo (áp dụng cho mọi bộ phát hiện).
* Kiểm: seed 101–160 (60 ngày chạy), mở một lần sau khi khoá siêu tham số.
Siêu tham số khoá trước: IF `n_estimators=200, max_samples=256`; LOF `n_neighbors=35, novelty=True`; mọi seed mô hình cố định.

## Bộ phát hiện so sánh
1. **Luật tay (baseline)**: báo nếu `fail_rate ≥ 0,5` hoặc `staleness_s ≥ 60` hoặc `lat_p95_ms ≥ 3000` hoặc `queue_age_s ≥ 60` hoặc `mismatch_rate ≥ 0,2` (ngưỡng đặt trước từ kinh nghiệm, không nhìn lỗi tiêm).
2. Isolation Forest. 3. Local Outlier Factor.

## Chỉ số
Theo sự kiện lỗi: tỉ lệ phát hiện (có báo trong [bắt đầu, kết thúc + 60 giây]) theo từng loại lỗi, độ trễ phát hiện (số cửa sổ). Báo sai trên ngày bình thường (báo/ngày/kênh) và tỉ lệ báo sai trên âm tính khó. Mức cửa sổ: AUROC/AUPRC của điểm (không áp dụng cho luật). Thời gian suy luận mỗi cửa sổ. Ma trận nhầm lẫn mức cửa sổ.

## Tiêu chí "đạt" (đặt trước, trên tập kiểm)
1. IF: phát hiện ≥ 90% sự kiện lỗi tổng thể với ≤ 2 báo sai/ngày/kênh.
2. IF phát hiện nhiều hơn luật tay ở nhóm lỗi tinh tế (`drift`, `partial`, `latency` mức nhẹ, `storm`), khoảng bootstrap 90% (lấy mẫu lại theo ngày chạy) của hiệu không chứa 0.
3. Tỉ lệ báo sai trên đợt đơn tăng đột biến ≤ 5%.
4. Độ trễ phát hiện trung vị ≤ 3 cửa sổ.
Trượt tiêu chí nào thì báo đúng tiêu chí đó. Không đổi lưới, ngưỡng hay đặc trưng sau khi xem tập kiểm.

## Không chứng minh
Bộ sinh tự gán nhãn lỗi nên "phát hiện" đo độ phủ các lỗi do chính bộ sinh tạo, không phải lỗi thật của sàn. Độ tin cậy thật cần log thật hoặc sandbox. Điểm bất thường không được trình bày như xác suất.

## SỬA ĐỔI 1 (2026-10-25, sau 3 lượt lặp trên tập xác thực seed 901–940, TRƯỚC khi mở tập kiểm seed 101–160)
Tập xác thực (không phải tập kiểm) cho thấy lỗi thiết kế ban đầu; sửa như sau và **khoá** từ đây:
* Các tỉ lệ và độ trễ gộp trên **cửa sổ trượt 5 phút** (5 cửa sổ 60 giây); trạng thái tức thời (`staleness_s`, `queue_age_s`, `pending_depth`) giữ nguyên. Lý do: mỗi cửa sổ 60 giây chỉ có vài lần đẩy nên độ trễ trung bình quá nhiễu.
* Chuẩn hoá: thang có sàn 0,5 × độ lệch chuẩn của tập huấn luyện (đặc trưng gần hằng số như `mismatch_rate` làm LOF cho điểm vô lý).
* Isolation Forest: `n_estimators=300, max_samples=1024`, **tỉa 5% cửa sổ bất thường nhất rồi huấn luyện lại** (log không nhãn có lẫn lỗi). LOF: tỉa 5% bằng điểm IF, nhiễu rất nhỏ (σ=0,02) ở dữ liệu huấn luyện, `n_neighbors=35`.
* Thêm bộ phát hiện **kết hợp** = báo khi IF *hoặc* luật tay báo. Chỉ để báo cáo (không nằm trong tiêu chí 1–4, vốn áp cho IF). Lý do: trên tập xác thực IF bỏ sót lỗi `latency` (chỉ lệch 2/10 đặc trưng) còn luật tay bắt gần hết; hai phương pháp bổ sung nhau.
* Luật tay giữ nguyên ngưỡng đặt trước (không chỉnh lại sau khi đổi sang cửa sổ trượt; ngưỡng cố định này báo sai nhiều hơn trên cửa sổ trượt, ghi nhận như một đặc tính của ngưỡng đặt tay).
