# Giao thức Reservation Lock (session-aware soft lock) – viết 2026-10-25 TRƯỚC khi chạy tập kiểm

**Mô phỏng.** Module làm hai việc: (A) **phát hiện đợt sóng đơn** (ví dụ phiên livestream bắt đầu) trên luồng đơn theo từng biến thể; (B) khi phát hiện thì mở một **session lock** giữ hạn ngạch tồn của biến thể đó cho kênh đang có sóng, có ngân sách và thời hạn (TTL). Module chỉ đề xuất/áp dụng thay đổi hạn ngạch trong ATS; **không bao giờ tạo tồn hay bán vượt ATS**, và không cộng trùng với `reserved` hoặc `safety_buffer`.

## A. Phát hiện sóng đơn
**Luồng đơn mô phỏng** (`reservation_lock/stream.py`): cửa sổ 3 giờ, 466 biến thể, tốc độ nền mỗi biến thể lấy từ phân phối lognormal của bộ sinh dự báo (trung vị 0,3 đơn vị/ngày, σ=1,3; nhân hệ số quy mô `scale`, mặc định 1). Bộ phát hiện nhận **tốc độ nền dự kiến của từng biến thể** từ dự báo (λ̂ = tốc độ thật nhân nhiễu lognormal σ=0,3), đúng cách mô-đun này dùng dự báo ở hệ thống thật.
* **Sóng (dương)**: `livestream` – 1–3 biến thể, tăng tốc trong 30–60 giây tới đỉnh U(3, 20) đơn/phút, giữ 5–25 phút rồi giảm dần; `ramp` – tăng chậm 10–20 phút tới đỉnh U(1, 6) đơn/phút, giữ 20 phút (khó hơn).
* **Âm tính khó**: `sale` – mọi biến thể ×4 trong 30–60 phút (khuyến mãi toàn shop, không tập trung); `blip` – 3–5 đơn của một biến thể trong 20 giây rồi hết.
* Mỗi đơn có kênh (A 40%, B 35%, POS 25%).

**Đặc trưng** (bước 10 giây, chỉ tính khi biến thể có hoạt động trong 10 phút gần nhất): `log1p(c30)`, `log1p(c120)`, `log1p(c600)` (số đơn 30 giây/2 phút/10 phút), `lr120 = log((c120/120+ε)/(λ̂+ε))`, `lr600` tương tự, `share` (tỉ trọng đơn của biến thể trong toàn shop 2 phút qua), `accel`. ε=1e-4.
**Bộ phát hiện**: (1) **Kiểm Poisson** (baseline thống kê; báo khi −log10 P(Poisson(λ̂·120 + 0,5) ≥ c120) ≥ 6); (2) **Isolation Forest** (300 cây, `max_samples=1024`, tỉa 5% rồi huấn luyện lại, ngưỡng = phân vị 99,99 điểm trên các cửa sổ bình thường, cần 2 bước 10 giây liên tiếp); (3) luật cứng (≥ 5 đơn trong 60 giây, không dùng dự báo).
**Chia dữ liệu theo ngày chạy**: huấn luyện seed 1–20 (không nhãn, có lẫn sóng), hiệu chuẩn seed 21–30 (sạch), tập xác thực seed 901–940 (dùng để sửa thiết kế nếu cần, không phải tập kiểm), **kiểm seed 101–160, mở một lần**.
**Chỉ số**: tỉ lệ phát hiện sóng theo loại (có báo cho đúng biến thể trong [bắt đầu, kết thúc + 60 giây]), độ trễ phát hiện (giây), báo sai/giờ (đợt báo trên biến thể không có sóng), tỉ lệ báo trên `sale` và `blip`.
**Độ nhạy khối lượng** (chỉ báo cáo): `scale` = 0,3 và 5.

## B. Session lock và giá trị chính sách
**Vòng đời** (`reservation_lock/session.py`, đặc tả ở `SESSION_SPEC.md`): `active → released | expired`; ngân sách giữ `budget ≤ 0,9 × ATS` tại lúc mở; TTL mặc định 15 phút, gia hạn tối đa 3 lần mỗi lần 5 phút nếu sóng còn; nhả sớm khi tốc độ đơn ≤ 2× nền trong 2 cửa sổ 2 phút; không bao giờ làm ATS hiệu dụng âm: `ATS_eff = on_hand − reserved − safety_buffer − hold ≥ 0`.
**Mô phỏng giá trị** (`policy_sim.py`): một biến thể có sóng trên kênh A (hạn ngạch mặc định bằng nhau A:B, đúng `QuotaPolicy` khi không cấu hình trọng số), đồng bộ mỗi 15 giây, 2 giờ. Chính sách: **cố định** (không lock), **lock-oracle** (mở lock đúng lúc sóng bắt đầu, cận trên), **lock-IF**, **lock-Poisson** (mở theo thời điểm báo thật của bộ phát hiện, chịu cả báo sai trên các biến thể khác kênh). Chỉ số: đơn vị bán được, đơn vị mất ở kênh có sóng và ở kênh còn lại, tồn dư cuối kỳ, **bán quá tồn (phải = 0)**, số lần mở lock sai.
Tập kiểm của mô phỏng chính sách: 300 kịch bản seed 101–400; tham số lock (0,9 / TTL 15 phút) khoá trước, không chọn trên tập kiểm.

## Tiêu chí "đạt" (đặt trước, tập kiểm)
1. IF phát hiện ≥ 90% sóng `livestream` với độ trễ trung vị ≤ 120 giây và ≤ 1 báo sai/giờ.
2. IF phát hiện không kém Poisson hơn 5 điểm phần trăm ở `ramp`.
3. Báo trên `sale` ≤ 5% và trên `blip` ≤ 5%.
4. Lock-IF tăng số đơn vị bán được so với "cố định" (CI 90% paired của hiệu không chứa 0) và **không có bán quá tồn nào** ở mọi chính sách.
5. Lock-IF thu được ≥ 50% mức tăng của lock-oracle.
Trượt tiêu chí nào thì báo đúng tiêu chí đó. Không đổi tham số sau khi xem tập kiểm.

## Không chứng minh
Luồng đơn, sóng và hạn ngạch do mô phỏng; chưa có dữ liệu livestream thật. Giả định bộ phát hiện thấy các đơn bị kênh từ chối (nhiều sàn có webhook thử đặt), nếu chỉ thấy đơn được nhận thì tốc độ quan sát thấp hơn thật khi hạn ngạch cạn. Lock chỉ đổi cách chia ATS giữa các kênh, không tạo thêm tồn.

## SỬA ĐỔI 1 (2026-10-25, sau khi chạy tập xác thực seed 901–940, TRƯỚC khi mở tập kiểm)
* Lỗi bộ sinh: đợt `sale` không bao giờ được đặt vì 2–5 sóng lấp kín cửa sổ 3 giờ. Sửa: đặt `sale` trước các sóng. Chỉ thay đổi dữ liệu mô phỏng, không đổi tham số bộ phát hiện.
* Tiêu chí 4 viết lại cho đúng cơ chế: "Lock-IF tăng đơn vị bán được so với cố định (CI 90% paired của hiệu không chứa 0) **và số đơn bán quá tồn của lock-IF không lớn hơn của chính sách cố định**". (Bản đầu nói "không có bán quá tồn nào", nhưng POS rút tồn giữa hai lần đồng bộ nên cả chính sách cố định cũng có thể có bán quá tồn.)
* Tiêu chí 5: nếu lock-oracle không tăng bán được so với cố định (hiệu ≤ 0) thì tiêu chí 5 coi là **không áp dụng** (ghi "chính sách lock không có lợi ở chế độ này").
* **Bản đồ chế độ chính sách (chỉ báo cáo, không phải tiêu chí)**: chạy lại mô phỏng chính sách trên cùng 300 kịch bản của tập kiểm với (chu kỳ đồng bộ, hệ số đỉnh sóng) ∈ {(15,×1) mặc định, (60,×1), (60,×5), (300,×5), (60,×15)} để chỉ ra khi nào lock có lợi. Lý do: trên tập xác thực, hạn ngạch mỗi kênh được tính lại mỗi 15 giây bằng 50% tồn còn lại nên hầu như không bao giờ chặn tốc độ đơn ≤ 20 đơn/phút.
* Kiểm độ nhạy khối lượng shop `scale` = 0,3 và 5: chỉ phần phát hiện (không chạy mô phỏng chính sách).
