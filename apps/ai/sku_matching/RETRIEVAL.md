# AI03-04 · Retrieval B0–M1 1.0.0

Thư viện/CLI offline dùng dataset 02 (pipeline 0.1.2, schema 1.0.0) và gate 03 (1.0.1), không sửa chúng. Không có HTTP endpoint, kết nối sàn, DB, upload dữ liệu hoặc tự approve. Python chỉ xếp hạng IDs trong một scope do Go cấp. Go vẫn phải kiểm quyền, scope/revision và xung đột trước lệnh nghiệp vụ ở task 15.

## CLI

Tại apps/ai, môi trường đã có `.venv-ai12` Python 3.12.1. [requirements-retrieval.txt](requirements-retrieval.txt) ghi các version đã chạy; nếu tái lập ở máy mới, dùng venv riêng thay vì thay dependency AI-01/02. Toàn bộ đường dẫn input/output là tham số.

```powershell
.\.venv-ai12\Scripts\python.exe -m sku_matching.retrieval_cli fit --dataset data/sku_matching/ai03-02-v0.1.2-a --out data/sku_matching/retrieval-v1-final-index-a
.\.venv-ai12\Scripts\python.exe -m sku_matching.retrieval_cli retrieve --input sku_matching/fixtures/retrieval-scope-v1.json --index data/sku_matching/retrieval-v1-final-index-a --out results/ai03-04/fixture-retrieve
.\.venv-ai12\Scripts\python.exe -m sku_matching.retrieval_cli evaluate --dataset data/sku_matching/ai03-02-v0.1.2-a --index data/sku_matching/retrieval-v1-final-index-a --model-dir data/sku_matching/models/minilm-e8f8c211226b --cache-dir data/sku_matching/retrieval-v1-final-cache --out results/ai03-04/final-validation-a
.\.venv-ai12\Scripts\python.exe -m pytest -q tests/test_sku_matching_retrieval.py
```

Output directory phải mới/rỗng; không thay source/index/model/cache đầu vào. Dữ liệu H&M, state IDF/vocabulary, vector cache và predictions chỉ ghi ngoài Git hoặc vào data/results đã ignore. Report tổng hợp và hash được phép chia sẻ, không đưa raw records, routing IDs, path, per-image hash hoặc ảnh vào Git. Fixture scope nhỏ là tự viết, không lấy payload sàn/H&M.

`fit` load_bundle qua checksum + semantic leakage gate 02 trước khi học. Vocab/IDF chỉ fit các listing split=train, không dùng target nhãn same/different/uncertain để học lexical model. Đây là fit unsupervised trên text train; chưa là pair learner task 05. JSON state gồm vocab/IDF/hash train text, hash dataset, config và runtime versions, không có pickle/joblib. Load kiểm checksum, train policy, versions và dataset hash ở evaluate. Đổi package version cần refit trên train.

`retrieve` đọc scope JSON và ghi report.json + predictions.jsonl. Rank entry chứa ID/rank/score/decision; candidate_details giữ score từng mốc, evidence và gate một lần cho mỗi ứng viên. blocked_candidates giữ lý do bị loại. Score luôn similarity_not_probability. M1 không có/không hợp lệ hoặc lỗi inference thì cờ lý do rõ ràng, M1 NOT_RUN và fallback exact/lexical/manual; không giả M1 bằng điểm B2.

`evaluate` mặc định validation và hai mode cross_channel,to_core_proxy, báo từng cohort riêng. K mặc định 20, evaluate cần K≥20 để đo Recall@20; retrieve cho K=1..100. Test split bị khóa trừ khi người vận hành chủ động dùng --allow-heldout-test sau khi đóng băng cấu hình. Task 04 không chạy tùy chọn đó, không chỉnh config bằng test.

## Scope và nguồn bằng chứng

Xem [fixture scope](fixtures/retrieval-scope-v1.json). Top-level gồm version/shop_id/session_id/session_revision/connection_ids/allowed_ids/query_ids/candidate_ids/verified_ids/mode/records. Không nhận truth hoặc field dư. IDs/revision đều string, records phủ chính xác allowlist, mỗi record đúng shop/session/revision/connection. Mode to_core chỉ cho target channel=core; source không là Core. cross_channel so các platform khác nhau.

Mỗi record chỉ có metadata trên, channel/listing_kind, features đúng whitelist 02 và attribute_sources. Go phải cung cấp danh sách verified_ids đầy đủ, đã mở rộng mọi member nhóm đã xác minh; engine loại cả query và candidate trong danh sách đó khỏi tìm mới. Engine không suy nhóm verified từ ground truth benchmark. Không self-match, không target ngoài candidate_ids/allowed_ids hoặc cùng platform channel. Đây là ranh giới DTO offline, chưa chứng minh server có kiểm quyền/generation thật.

Features được lấy qua feature_record; embedding/TF-IDF chỉ nhận title/description/brand/category/model/color/size/size_system/pack/gtin. SKU tách riêng cho exact baseline. IDs, truth, split/cohort, ảnh/path/hash và provenance không vào encoder. Gate feature đối chiếu inventory IDs của scope cùng marker 02; load_bundle có inventory nguồn/asset đầy đủ hơn cho đường dataset. Không vector hóa nguyên DTO/raw snapshot.

attribute_sources gắn field với source và verified do trusted Go adapter xác minh. rule_snapshot được dựng từ đúng raw feature đang chấm, không có bản attribute khác để model tráo nguồn. Size giữ size_state/size_system. Dataset 02 không có bằng chứng vật lý verified nên adapter nghiên cứu để attribute_sources rỗng; FREE/synthetic không bị nâng trust. Candidate có thể được xếp hạng để người bán kiểm tra, nhưng không đủ điều kiện approve chỉ từ score. Fixture có evidence verified tự tạo để chứng minh mọi phương pháp, kể cả cosine/exact, đều bị hard gate chặn.

## Các mốc và pool chung

Config cố định trước đo validation: char_wb n-gram 3–5; B2=0.85×TF-IDF cosine +0.15×SequenceMatcher(title); hybrid lexical weight 0.6, embedding 0.4 khi M1 sẵn có; route_k=20, batch_size=16, max_length=128. Không tuning bằng held-out, không có ngưỡng high/auto.

- **B0**: raw SKU equality, phân biệt case và whitespace bao quanh; whitespace-only/null/rỗng coi thiếu. Không normalize mã lưu.
- **B1**: raw SKU hoặc GTIN valid/canonical duy nhất trong toàn candidate pool tĩnh đã cấp, trước hard filtering. GTIN kiểm định dạng/check digit theo 03. Cần kiểm độc lập gate; thiếu evidence vẫn review, format đúng chưa chứng minh GTIN đáng tin. Mã trùng không được làm duy nhất giả bằng cách bỏ trước các đối thủ bị conflict.
- **B2**: TF-IDF fit train, cosine sparse + string similarity. Không fit IDF trên query/candidates validation.
- **M1**: mean pooling attention mask + L2 trên encoder đa ngôn ngữ cục bộ, cosine. Đã thử ONNX quint8, không coi cosine là xác suất.
- **HYBRID**: max(B1 exact unique, 0.95×B0 raw exact, weighted B2/M1); thiếu M1 thì dùng B2, luôn báo fallback. Đây là ranking heuristic cố định, chưa phải decision model.

Lấy top 20 riêng từ exact/lexical/cosine/token-title/model/category, hợp union không dùng đáp án. Sau đó chạy gate 03 độc lập trên mọi ứng viên union; hard conflict bị loại khỏi tất cả bảng xếp hạng. Giữ review/confirmation flags. Gate cache chứa nguyên verdict 03, key có raw snapshot/evidence và normalization version, copy khi trả, không cache quyền hay scope.

End-to-end của từng mốc dùng route của nó rồi gate, HYBRID dùng union. Common-pool ranking chấm các mốc trên **cùng union sau gate**, không chèn true target. Báo union gold coverage và ranking conditional on gold in union bên cạnh denominator toàn bộ answerable queries; không lấy kết quả conditional để che miss của retrieval. Tie score dùng listing ID string tăng dần. Trường hợp đáp án nằm ngoài union có regression Recall@20=0, không được thêm đáp án để test pass.

## M1 cố định và cache

[Model card](https://huggingface.co/sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2) công bố Apache-2.0. Revision đã kiểm qua model API: **e8f8c211226b894fcb81acc59f3b34ba3efd5f42**. [Pin manifest](retrieval-model-pin.json) khóa cả weights/tokenizer/config/pooling/card hashes. Bản thử là **onnx/model_quint8_avx2.onnx** (118.453.870 bytes), khác float32; không tuyên bố hai bản cho kết quả giống nhau. CPUExecutionProvider, intra-op 2/inter-op 1, sequence length 128, mean pooling 384 chiều. Không Torch, không remote code hoặc tải model trong inference.

Weights/tokenizer/config đã tải về thư mục data bị ignore. Để tái lập ở máy được phép tải, đọc pin JSON và lấy từng file từ URL dạng `https://huggingface.co/<repo_id>/resolve/<revision>/<filename>`, kiểm SHA-256 đúng manifest trước sử dụng; có thể bỏ --model-dir để chạy fallback rõ ràng. Không tải H&M/ảnh qua mạng. Dữ liệu sản phẩm chỉ xử lý local, không gửi sang Hugging Face.

Embedding cache npz dùng allow_pickle=False, key gồm text đầy đủ theo projection, model hash/revision, encoder/projection/normalization versions, config và NumPy/ONNX/tokenizer versions. Kiểm shape/finite/content checksum khi đọc, sai cache thì tính lại và báo rebuild. Cache chỉ ở ignored directory/ngoài Git, không chứa quyền hoặc mapping; đổi model/text/version phải miss cache. Cache integrity không là chữ ký chứng thực chống người có quyền sửa toàn bộ local artifact.

## Đánh giá và giới hạn

dataset_scope dùng split/cohort của protocol 02 để chọn population chung, không dùng family/variant identity để tìm target cho mỗi query. Truth chỉ đọc sau khi ranking đã tạo. Các cặp sampled pairs không làm pool oracle hoặc nguồn mặc định negative. WDC paired subset không phải catalog retrieval đầy đủ nên evaluate từ chối; chưa báo WDC retrieval như đã đo.

Dataset không có Core thật. to_core_proxy chỉ gán role Core cho listing Shopify trong view nghiên cứu, giữ nguyên IDs/features, query là ba kênh còn lại; không sửa nguồn, thêm record hoặc nhân truth. Không diễn giải đó thành kết quả tích hợp Core thực tế.

Recall@1/5/20 là tỷ lệ query answerable có ít nhất một target known cùng variant trong top K; báo thêm set recall để thấy bao phủ nhiều counterpart. MRR lấy vị trí target đúng đầu tiên, top-1=hit Recall@1. Unknown-identity queries không có denominator chất lượng. No-match ở đây là **không có counterpart đã biết** trong pool; nếu top-1 có identity chưa rõ thì ghi unresolved, không tự gán negative. False-suggestion numerator chỉ đếm top-1 đã biết khác identity, kèm tử/mẫu và abstention.

P95 per query gồm scoring/union/gate, chưa gồm setup/encoding; setup và encode_seconds báo riêng. RAM là peak RSS process lấy mẫu 10ms, gồm loading/encoding/retrieval/evaluation/hash output, không gồm file IO cuối. Hai lần chạy có cold/warm cache khác nhau; không là p95 production hoặc benchmark tải đồng thời.

Dataset synthetic/article-color có phạm vi nhỏ, thuộc tính không verified vật lý và số no-match validation rất ít; Recall@20 cao không chứng minh precision mức cao. Chưa human labels hai reviewer, actual Core/sàn, scale benchmark, size chart, threshold/calibration, model classifier hoặc API E2E. Xem biên bản AI03-04 cho số thực đo và NOT_RUN.
