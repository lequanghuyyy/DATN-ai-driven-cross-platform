# Fixture chuẩn hóa 1.0.1

fixtures-v1.json là batch tự tạo có version, snapshots, pairs, groups và expected. Không có ID/file/ảnh H&M hoặc payload sàn thật. Python và Go đều đọc cùng file, kiểm kỳ vọng tự viết rồi so toàn bộ output thực tế.

84 snapshot; 66 kỳ vọng chuẩn hóa thuộc tính; 70 cặp; 11 nhóm. Các ca bao Unicode tổ hợp/fullwidth, dấu câu, alias Việt/Anh, trắng/kem/beige, EU39/EU40/US40/UK40/CM40, alpha, FREE và one size, missing/unknown size, GTIN đúng/sai/tương đương UPC-EAN, quy cách, source trust, title-option conflict, SKU/ảnh trùng, mã ngoài thiếu, combo, trùng kênh và identity sai. Nhóm cầu nối thiếu size kiểm đủ 3 cặp và cả 6 thứ tự thành viên trong hai test suite.

R1–R3 bổ sung 3 cặp model khác dấu (+, /, .), 8 cú pháp pack không hợp lệ, 4 title size mâu thuẫn và 9 cặp positive control mới. Giữ toàn bộ cặp/nhóm cũ; normalized model fullwidth AB-12 hiện giữ hyphen. Mục review trong JSON chỉ định tập regression/control, không là dữ liệu production.

Chi tiết policy/CLI ở [NORMALIZATION.md](../../../../../apps/ai/sku_matching/NORMALIZATION.md). File expected không phải nhãn physical identity từ sàn hoặc metric mô hình.
