# Chuẩn hóa và chặn xung đột 1.0.1 · AI03-03

`normalization.py` giữ nguyên raw snapshot, mã ngoài, ID API và từng evidence. Chỉ kết quả so khớp dùng giá trị đã chuẩn hóa. `rules.py` kiểm cặp/nhóm độc lập với điểm mô hình. Bản Go tương ứng ở `apps/api/internal/modules/onboarding`; chưa đăng ký handler, ghi DB hoặc gọi sàn. Version quy tắc **1.0.1** riêng với pipeline dataset **0.1.2** và hợp đồng onboarding **2.0.0**.

## Đầu vào và bằng chứng

Snapshot có listing_id, channel, listing_kind, external_sku, title và attributes. Các mã ngoài là string, không trim hoặc normalize giá trị lưu. channel là core/shopify/woocommerce/lazada/tiki; listing_kind=single xác nhận một đơn vị vật lý, combo/bundle bị chặn, kind chưa rõ cần review. Giá, tồn và ảnh chỉ được giữ ở raw; không quyết định identity. Đây là DTO của thư viện thuần, chưa là HTTP contract.

Mỗi attribute có name/raw/source (string), verified (boolean), system và size_state (string khi có). Alias Việt/Anh ánh xạ vào brand/model/color/size/pack/gtin. Raw/source luôn nằm trong evidence cùng value/state. Thuộc tính chưa biết vẫn ở raw snapshot; không suy thành bằng chứng đã xác minh.

Go adapter/policy phía server phải cấp verified và nguồn bằng chứng sau khi xác minh; không tin cờ do model hoặc client tự gửi. Ưu tiên chọn giá trị manual > option > catalog > title > description > nguồn lạ. Nguồn option/catalog/manual chỉ đáng tin khi verified=true; riêng size cần size_state=verified. synthetic không trở thành bằng chứng size vật lý. Hai evidence đáng tin mâu thuẫn vẫn hard block, không bị manual hoặc ưu tiên nguồn che mất.

NFKC, casefold, khoảng trắng và dấu câu dùng cho alias và văn bản so khớp. Model chỉ chuẩn hóa NFKC/case/whitespace, **giữ dấu phân biệt** như +, /, . và hyphen: Galaxy S24 và Galaxy S24+ không bằng nhau; fullwidth S24＋ và S24+ tương đương sau NFKC. Brand dùng ranh giới token, model không fuzzy match hoặc xóa dấu. Màu dùng bảng alias đóng, **white/trắng, cream/kem, beige/be là ba giá trị riêng**; màu ngoài bảng còn ambiguous. Không có thuật toán đoán mọi màu hoặc model từ tiêu đề.

Size có prefix/system EU/US/UK/CM hoặc alpha (INT). Giá trị numeric giữ thập phân chuẩn, không chuyển giữa hệ. Numeric thiếu hệ, hệ lạ, hệ khai báo trái prefix đều ambiguous. FREE luôn convention, kể cả cờ verified; không suy thành size vật lý. one size chỉ known/trusted khi explicit ONE_SIZE + size_state=verified + evidence đáng tin. Khác hệ size yêu cầu xác minh bảng quy đổi, chưa có bảng trong phiên bản này.

Pack kiểm full cú pháp nguyên dương sau NFKC/case/whitespace, **trước mọi phép bỏ dấu câu**. Nhận một đơn vị/chiếc/cái/pc/piece/unit hoặc pack of N, gói N chiếc; giữ 1 chiếc, 1 piece, fullwidth １ ｐｉｅｃｅ hợp lệ. Count âm ASCII/Unicode, zero, phân số, decimal, dấu cộng hoặc range đều ambiguous, cần xác minh; không biến -1 chiếc thành 1. Count >1 bị COMBO_UNSUPPORTED dù hai bên cùng count. Không quy đổi box, kilogram hoặc volume sang đơn vị kho. GTIN nhận 8/12/13/14 chữ số, cho phép khoảng trắng/hyphen và kiểm check digit. GTIN hợp lệ pad trái zero thành 14 chữ số để so UPC/EAN tương đương; raw không đổi. Giá trị sai không được coi là bằng chứng xung đột đáng tin.

Tiêu đề chỉ trích các cụm màu đã biết theo ranh giới từ (cụm dài trước) và size có marker size/cỡ/EU/US/UK/CM. Nhận Size: L, Size=L, Cỡ: L, Size EU-39 và marker đứng riêng EU-39; vẫn yêu cầu ranh giới từ để không đọc oversize=L như Size=L. Evidence tiêu đề luôn unverified. Mâu thuẫn với option thêm TITLE_OPTION_CONFLICT và field ambiguous; không tự chọn một nguồn rồi bỏ qua cảnh báo. Tên model/brand không được đoán từ free text.

## Kết luận

Normalized field có known/missing/ambiguous, value, trusted, evidence và warnings. Khi đối chiếu, **mỗi field** có match/conflict/missing/ambiguous:

- Hai giá trị bằng nhau và đều đáng tin: match. Bằng nhau nhưng chưa xác minh: ambiguous/UNVERIFIED.
- Giá trị đáng tin khác nhau: conflict/hard block; size khác hệ chỉ ambiguous vì chưa thể quy đổi.
- Một bên thiếu: missing; nếu field bắt buộc thì cần review. Policy mặc định bắt buộc color, size, pack; chỉ server được chọn policy theo loại hàng. Brand/model/GTIN thiếu là optional, nhưng xung đột đáng tin ở các field đó luôn chặn, kể cả required_fields rỗng.
- Evidence nội bộ mâu thuẫn, listing identity sai, combo hoặc nhiều listing cùng kênh là hard block. Mã ngoài trống và kind chưa xác minh yêu cầu review.

Reason code được sắp thứ tự ổn định; REASONS_VI (Python) và ReasonTextVI (Go) cung cấp giải thích tiếng Việt. Các họ code: FIELD_CONFLICT, FIELD_EVIDENCE_CONFLICT, FIELD_AMBIGUOUS, FIELD_UNVERIFIED, REQUIRED_FIELD_MISSING; thêm SIZE_SYSTEM_UNCOMPARABLE, TITLE_OPTION_CONFLICT, INVALID_GTIN, COMBO_UNSUPPORTED, DUPLICATE_CHANNEL, DUPLICATE_LISTING, INVALID_IDENTITY, EXTERNAL_SKU_MISSING, LISTING_KIND_UNVERIFIED và GROUP_TOO_SMALL.

compare_group/CompareGroup xét mọi cặp i<j, trả đầy đủ kết quả kể cả sau khi gặp hard block. Không dùng union/transitive match. Trong một nhóm variant chỉ một listing cho mỗi platform channel (kể cả Core), không phân biệt hai seller Lazada để bypass giới hạn đó. Snapshot connection/session/revision và quyền candidate thuộc tầng Go ở các task 08/15; thư viện này không chứng minh scope hoặc cho phép ghi.

`eligible=true` chỉ nghĩa **không vướng gate thuộc tính trên bằng chứng được cung cấp**. Không là prediction same, high confidence, quyền approve hoặc kích hoạt đồng bộ. Vẫn cần kiểm quyền/scope, generation, candidate allowlist, seller confirmation và gate nghiệp vụ tương ứng. Task này không sửa dataset 02 hoặc nâng nhãn synthetic thành dữ liệu thật.

Raw snapshot/evidence và routing IDs không được vector hóa nguyên khối. Task 04 phải load_bundle qua gate 02, chọn projection thuộc tính được phép rồi dùng normalized value/state; source IDs, mã file/path, truth và provenance riêng vẫn nằm ngoài feature mô hình. Các DTO quy tắc không thay thế kiểm leakage của dataset.

## Fixture và CLI cục bộ

[Fixture chung](../../../docs/ai/listing-allocation/ai03/normalization/fixtures-v1.json) ở root docs hiện version 1.0.1, chứa 84 snapshot tự viết, 66 kỳ vọng field, 70 cặp và 11 nhóm. Không chứa H&M hoặc payload sàn. Pairs/groups tham chiếu key snapshot trong batch, expected chỉ để test. CLI là công cụ chẩn đoán file local, chưa có endpoint. Batch phải khai báo version hiện hành.

Tại apps/ai:

```powershell
py -3 -m sku_matching.rules_check --input ../../docs/ai/listing-allocation/ai03/normalization/fixtures-v1.json
py -3 -m pytest -q tests/test_sku_matching_rules.py
```

Tại apps/api:

```powershell
go run ./cmd/variantcheck --input ../../docs/ai/listing-allocation/ai03/normalization/fixtures-v1.json
go test -count=1 ./internal/modules/onboarding ./cmd/variantcheck
```

Hai CLI xuất UTF-8 JSON gồm normalizations/pairs/groups. So JSON parse/canonical để tránh khác whitespace giữa Go/Python. Python test gọi Go CLI và so toàn bộ normalized evidence, warning và gate, không chỉ boolean cuối. Nếu thiếu Go thì test parity bị skip và phải báo NOT_RUN; hai bộ expected vẫn kiểm độc lập. CLI không tự tải ảnh hoặc gửi dữ liệu. Chỉ dùng fixture tự tạo khi lưu output vào Git; báo cáo dữ liệu hạn chế phải để ngoài Git hoặc thư mục bị ignore.
