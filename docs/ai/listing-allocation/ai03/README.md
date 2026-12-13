# AI-03 · Hợp đồng triển khai

AI03-01, ngày 13/12/2026 (Asia/Ho_Chi_Minh), nguồn `4a7b2febb01d5fda3a9277060ca74fb2e06ba118`.
Nhánh: `ai03-multichannel-onboarding`. Đây là thiết kế v2.0.0 sau sửa R1–R5; chưa có endpoint, migration hoặc hành vi runtime AI-03 được triển khai. Các trường bắt buộc mới ở R1–R4 làm thay đổi hợp đồng nên tăng major version; R5 siết kiểm tra nhóm hiệu lực, không đổi wire schema. V1 chưa được đưa vào runtime.

- [Rà soát Core và các điểm tác động](CORE-AUDIT.md)
- [Hợp đồng, danh tính, quyền và luồng xử lý](CONTRACTS.md)
- [Bằng chứng API và những phần còn thiếu](API-EVIDENCE.md)
- [Ma trận AT01–AT22 và lệnh kiểm thử dự kiến](ACCEPTANCE.md)
- [Biên bản AI03-01](progress/AI03-01.md)
- `contracts.schema.json`: JSON Schema Draft 2020-12 cho sáu loại dữ liệu.
- `fixtures/`: dữ liệu tự tạo, không chứa credential, thông tin người mua hay payload thật.
- `source-audit.json`: các điểm tra cứu từ mã nguồn; không phải đồ thị call graph đã kiểm chứng runtime.

Chạy kiểm tra hợp đồng tại root repo bằng Python 3.12 và jsonschema 4.26.0:

```powershell
py -3 -m pip install -r docs/ai/listing-allocation/ai03/requirements.txt
py -3 docs/ai/listing-allocation/ai03/validate_contracts.py
py -3 docs/ai/listing-allocation/ai03/validate_contracts.py --review
```

Validator chỉ đọc file local. Kiểm tra schema, mẫu thiếu trường/sai phạm vi, liên kết bốn kênh, hai seller Lazada, đơn nhiều dòng/replay và phép tính preview. Sau review, kiểm thêm ngân sách toàn SKU (kể cả quota ngoài phạm vi ghi), toàn bộ tham chiếu lồng, binding candidate theo nguồn, trạng thái từng item và eligibility của nhóm gồm members + external target. `--review` in từng phản ví dụ R1–R5 cùng reason code. Kết quả PASS chỉ là bằng chứng về thiết kế, không thay thế kiểm thử DB, adapter, quyền hay cutover.

Điểm tiếp tục: AI03-02 dùng danh tính family/variant và quy tắc không rò rỉ đáp án trong CONTRACTS. AI03-03/08 trở đi dùng schema này nhưng vẫn phải triển khai kiểm tra Go và cập nhật OpenAPI/client. Không triển khai task tiếp theo trước khi người dùng xác nhận.
