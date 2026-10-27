# Giao thức EX02-seeds – độ ổn định theo seed huấn luyện của LSTM (viết 2026-10-25 TRƯỚC khi chạy)

**Lý do.** `RESULTS_EX02.md` chỉ có một seed huấn luyện (0). 30 lần rút đo biến thiên do chọn shop, không đo biến thiên do khởi tạo LSTM. Phép đo này chỉ trả lời: kết quả "LSTM tốt hơn SES" có bền khi đổi seed không.

**Thiết lập (không đổi so với PROTOCOL_EX02).** Cùng cấu hình LSTM (32 đơn vị, lr 2e-3, batch 1024, tối đa 40 epoch, dừng sớm 5), cùng panel B để huấn luyện, cùng panel D và 30 lần rút seed 101–130 để kiểm. Chỉ đổi **seed huấn luyện = 0, 1, 2, 3, 4, 5** (huấn luyện lại cả seed 0 trong notebook để mọi seed chạy cùng một môi trường). Chỉ chạy naive, SES, LSTM (bỏ ARIMA và MA91 vì đã đo, không liên quan câu hỏi). Không đổi cấu hình, không chọn seed tốt nhất.

**Tiêu chí đặt trước (theo từng nguồn dữ liệu).**
1. "LSTM bền" nếu **ít nhất 5 trong 6 seed** thoả "tốt hơn SES" (trung vị tỉ lệ WAPE < 1 và CI 90% của hiệu không chứa 0).
2. Báo cáo khoảng giá trị (min, trung vị, max) của trung vị tỉ lệ WAPE theo seed. Nếu max − min > 0,05 thì ghi "nhạy với seed" dù tiêu chí 1 đạt.
3. Ghi thêm độ lệch (bias) trung vị theo seed, vì M5 có bias âm ~ −7,5% ở seed 0.

Trượt tiêu chí nào thì báo đúng tiêu chí đó và không đưa LSTM vào dịch vụ cho nguồn đó.

**Không chứng minh.** Vẫn là M5/H&M, không phải thời trang Việt; không kiểm xem mức thắng trên H&M do hiệu ứng vòng đời hay do thứ khác.
