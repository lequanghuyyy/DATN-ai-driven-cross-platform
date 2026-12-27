# EX03 – Dynamic Safety Buffer (MÔ PHỎNG)

> **Cập nhật 27/12/2026.** Nội dung bên dưới giữ nguyên theo lúc chạy EX03. Có hai điểm đã đổi:
> - EX02 đã chạy chính thức ngày 25/10/2026, xem [kết quả EX02](../forecast/RESULTS_EX02.md). Mô phỏng buffer dùng dự báo LSTM vẫn chưa có kết quả trong repo.
> - Câu “hai kênh online không thể cùng bán quá tồn” chỉ đúng khi chia riêng hạn mức. Từ 19/12/2026 hệ thống có thêm chế độ tồn chung, khi đó hai kênh có thể cùng bán chiếc cuối. Xem [tồn chung hoặc chia riêng](../stock-mode/README.md).

Giao thức: `PROTOCOL.md` (có hai sửa đổi ghi lại trước khi mở tập kiểm: cơ chế hạn ngạch đúng với `syncing/allocation.go`, và thêm chế độ `stress`). Bảng đầy đủ: `RESULTS_tables.md`. Số liệu thô: `buffer_select_*.json`, `buffer_test_*.json`. Mã: `apps/ai/buffer/sim.py`, `analyze.py`. Policy: `apps/ai/buffer/policy.py`.
Tập chọn seed 1–20, tập kiểm seed 101–200 (mở một lần), 466 biến thể, 14 ngày, Δ đồng bộ ∈ {1, 5, 15, 60} phút.

## Cơ chế đã mô phỏng
Hệ thống thật chia ATS giữa các kênh theo hạn ngạch (tổng đăng ≤ ATS), nên **hai kênh online không thể cùng bán quá tồn**. Bán quá tồn chỉ xảy ra khi tồn bị rút ngoài kênh (POS cửa hàng, điều chỉnh tay) trong lúc kênh còn thông tin cũ, hoặc khi đồng bộ gián đoạn. Mô phỏng: kênh A, B + POS (30% đơn ở chế độ `base`, 50% ở `stress`), gián đoạn đồng bộ ngẫu nhiên (3% / 10% mỗi kênh mỗi ngày), flash-sale.

## Kết quả (chi phí = 3 × đơn bán quá tồn/1000 đơn kênh + đơn bán hụt/1000 đơn kênh)
| | `base` | `stress` |
|---|---|---|
| Bán quá tồn khi **không buffer**, Δ=60 phút | 0,56 /1000 đơn | 1,18 /1000 đơn |
| Δ ≤ 5 phút: buffer động so với không buffer | y hệt | y hệt |
| Δ=60: buffer động giảm bán quá tồn | −15% | −31% |
| Δ=60: buffer động làm tăng đơn bán hụt | 37,0 → 40,9 /1000 | 44,6 → 54,0 /1000 |
| Buffer cố định (1 đơn vị) hoặc 5% tồn: đơn bán hụt | **158–179 /1000** (gấp 4–5 lần) | |
Ba tiêu chí đặt trước (buffer động giảm chi phí so với họ tốt nhất trong {không buffer, cố định, theo %}; giảm ≥ 50% bán quá tồn; bền với dự báo lệch) **đều không đạt**: ở chế độ `base` tiêu chí không áp dụng được (bán quá tồn < 5/1000 đơn); ở `stress` buffer động không thắng không-buffer ở Δ nào tại phạt 3.
Độ nhạy tỉ lệ phạt: buffer động chỉ thắng không-buffer khi Δ=60 phút ở chế độ `stress` và phạt ≳ 25–30 lần giá trị một đơn bán hụt.

## Kết luận và quyết định
1. **Mặc định `safety_buffer = 0`.** Với shop quy mô này và đồng bộ ≤ 15 phút, buffer chỉ làm mất đơn.
2. Buffer động chỉ đáng bật khi đồng bộ chậm (≥ 60 phút) **và** phạt bán quá tồn rất cao; `policy.py` mã hoá đúng quy tắc đó (mặc định tắt, đề xuất có hạn, luôn ≤ `on_hand − reserved`, dự báo hỏng/quá cũ/SKU mới → 0). 13 test.
3. **Không** dùng buffer cố định hoặc theo % tồn.
4. Giá trị của AI ở đây nằm ở dự báo kèm `q95` (lập kế hoạch nhập hàng) hơn là ở buffer đồng bộ.

## Giới hạn và phần chưa làm
* Mô phỏng: nhu cầu, POS, gián đoạn, flash-sale do mã sinh; chưa có số liệu sàn thật.
* Kế hoạch EX03 còn nêu LSTM và tối ưu hoá: chính sách "tối ưu hoá" (newsvendor, phân vị tới hạn) chính là công thức phân vị của `PD`; **buffer dùng dự báo LSTM chưa chạy** vì LSTM chỉ mới có harness EX02 (chưa chạy chính thức).
* `policy.py` được kiểm bằng test đơn vị; mô phỏng dùng cài đặt riêng của cùng công thức (có thêm nhịp ngày), chưa chạy lại mô phỏng qua `policy.propose`.
