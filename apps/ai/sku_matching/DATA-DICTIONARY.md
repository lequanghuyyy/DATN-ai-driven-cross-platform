# Từ điển dataset v1.0.0

Các file có format JSON Lines UTF-8, một object mỗi dòng. ID ngoài/ID nguồn và version luôn là string; lượng pack là integer hoặc null. Tên field dataset không là endpoint Go; liên hệ onboarding contract 2.0.0 qua identity family/variant/listing và raw evidence.

| File / field | Ý nghĩa | Được đưa vào model? |
|---|---|---|
| listings.jsonl / listing_id | UUID opaque, key tra cứu trong pairs/truth | Không |
| channel | Kênh mô phỏng; WDC không biết shop ghi wdc_unknown_shop | Không |
| features.title, description, brand, category | Text/thuộc tính nguồn đã loại token ID/provenance, thêm biến đổi mô phỏng khi là H&M | Có qua feature_record |
| features.color, size, size_state, size_system | Raw alias, FREE convention hoặc size synthetic; missing là null | Có; evidence không được suy thành size đã xác minh |
| features.model, pack, gtin | Thuộc tính identity, null là chưa có; hard set có model/pack tự tạo | Có |
| features.sku | Token chữ ngẫu nhiên độc lập hoặc null; có ca trùng mã khác hàng | Có; exact SKU không là truth |
| image_refs, image_level | Asset UUID opaque, mức parent/unknown | Không vào text/numeric feature; chỉ lookup pixel cho thí nghiệm ảnh sau |
| group_truth.jsonl / family_id, variant_id | Identity opaque thuộc pool/cohort; variant_id=null là chưa giải quyết | Chỉ target/evaluation, tuyệt đối không feature |
| source, source_family_id, source_variant_id, source_article_id | Provenance riêng của dữ liệu gốc, giữ chuỗi ID | Không |
| split, cohort | train/validation/test; base/size/hard hoặc wdc_official; định nghĩa pool so khớp | Điều khiển phép thử, không feature |
| identity_granularity, identity_attributes | Truth cấp màu nguồn, variant giả lập, hoặc entity của benchmark; canonical attrs để phân loại negative đúng nguyên nhân | Không |
| size_synthetic, annotation | Phân biệt dữ liệu giả lập/nhãn nguồn/unknown; không giả làm human review | Không |
| pairs.jsonl / pair_id, left_id, right_id | Routing opaque tới listings, hai đầu phải cùng split/cohort | Không |
| label | same/different/uncertain theo identity; WDC theo nhãn/cluster được cung cấp | Target |
| fit_eligible | False với uncertain; còn phải filter split=train khi fit | Điều khiển, không feature |
| hard_negative, reason, label_origin | Audit cách chọn cặp, nguyên nhân xung đột và nguồn nhãn | Không |
| images.jsonl / asset_id | Routing key tới ảnh, không encode source article | Không |
| read_path | Đường dẫn private tới file nguồn đã có quyền đọc; không copy ảnh | Không |
| byte_sha256, pixel_sha256, split | Hash byte và RGB/size, split của component ảnh; chống rò rỉ cả ảnh khác encoding | Không; cache/kiểm tra toàn vẹn |
| split_manifest.json | seed, versions, source audit, ratios/actual counts, family assignments, forbidden tokens, file SHA-256, logical SHA-256, validation và summary | Không |

`logical_sha256` bao listings/truth/pairs, asset metadata trừ read_path, family assignment và seed; JSON canonical dùng sort keys/UTF-8/no NaN. File checksums kiểm byte artifact đầy đủ, manifest CLI tái kiểm schema logic/labels/leakage và summary; không chỉ đọc số cũ.

Audit CSV/catalog ghi encoding, hash, rows, zero duplicate IDs/SKU (thất bại trước khi xuất nếu có), fields thiếu, image references/files/unique pixel và thống kê category. No-match chỉ tính query có variant xác định và không có counterpart ở channel khác **trong cùng split/cohort**; uncertain loại khỏi mẫu số. WDC không có pool retrieval đầy đủ nên no-match=None, không biến thiếu dữ liệu thành zero.

Pipeline chỉ tạo sampled pairs có bằng chứng truth, không tạo ma trận mặc định toàn negative. Với source color-variant và size chưa biết, không diễn giải kết quả như đã xác minh mọi size vật lý. Model/schema features ở task sau phải dùng projection và load_bundle đã xác minh checksum, không vector hóa nguyên JSON hoặc sidecar.

Từ pipeline 0.1.1, gate đối chiếu ID đầy đủ nhúng trong string với inventory UUID/structured IDs, cùng byte/pixel hash và read_path private của asset. Kiểm tra trên từng giá trị đã chuẩn hóa để không phụ thuộc JSON escaping/backslash. UUID/hash/URL không thuộc inventory và GTIN dài chỉ trùng đoạn mã nguồn số ngắn được giữ hợp lệ. Giá trị feature lưu trên đĩa không bị chỉnh sửa bởi gate; chỉ từ chối artifact rò rỉ. Không xem checksum hợp lệ là thay thế cho kiểm nội dung: load kiểm lại sau khi đọc bytes.

Từ 0.1.2, tìm UUID trong string là phép tìm chồng lấn (lookahead với capture riêng); phép fullmatch xác định inventory giữ nguyên consuming pattern. Một UUID không biết ở trước không được làm mất candidate private bắt đầu bên trong match đó. Cả memory/save/load có phản ví dụ variant/family và positive control UUID chồng lấn không thuộc inventory.
