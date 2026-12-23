# AI03-05 · M2a/M2b 1.0.0

Pipeline CPU offline: Logistic Regression (M2a), LightGBM binary log loss (M2b), sigmoid calibration và policy chọn ngưỡng. Dùng dataset 02 0.1.2, normalizer/gate 03 1.0.1 và lexical/M1/pool 04 1.0.0. Không có API/service, DB, request sàn hoặc auto approve. Không đổi 02–04.

## Feature schema

pair_features.py định nghĩa schema 1.0.0, thứ tự 38 cột, dtype float64 và null policy; artifact lưu feature-schema.json và hash. Các cột là TF-IDF cosine, embedding cosine + missing flag, title/SKU/model similarities, raw SKU exact/missing, bốn trạng thái cho mỗi brand/model/color/size/pack/GTIN và cờ hệ size/convention/verification. Similarity SKU không sửa SKU gốc. Raw model giữ dấu theo 03. So sánh cặp đối xứng; tie ID chỉ dùng routing/rank, không vào X.

Field match/conflict/missing/ambiguous là so giá trị canonical, **conflict ở feature là tín hiệu mềm**, không đồng nghĩa source verified. Gate 03 kiểm độc lập dữ liệu thật được cấp; model không được override hard conflict. Không đưa duplicate channel hoặc danh tính listing/family vào feature. Giá, tồn, doanh số, ảnh/path/hash, truth, label, split/cohort và provenance nằm ngoài X. Label y là mảng riêng. Routing metadata trong cache riêng không được fit như feature.

Null tạo similarity=0, field missing/ambiguous và embedding_missing khi cần. Ma trận thiếu cột, sai thứ tự/dtype, NaN/infinite hoặc ngoài bounds bị từ chối trước predict. Dataset load qua checksum + semantic leakage gate 02, builder kiểm lại logical hash trước encoding. Chỉ train pairs split=train, fit_eligible và label same/different; uncertain không đổi thành negative. TF-IDF chỉ fit train từ 04, M1 không fine-tune. Cosine không là xác suất.

## Mô hình và class balance

M2a: p=sigmoid(wᵀx+b), regularization L2 qua C=1/l1_ratio=0, lbfgs, max_iter1000, tol1e-8, seed20261213. Dùng các cột có bounds sẵn, không fit scaler trên validation. M2b: binary objective/log loss, 120 boosting rounds tối đa, learning_rate0.05, num_leaves15, min_data_in_leaf30, lambda_l2=1, deterministic + force_col_wise, CPU2 threads, seed20261213. Không early-stop/tune bằng validation hoặc test.

Train dùng balanced weight n/(2*n_class), không nhân bản/oversample. Evaluation/calibration giữ nguyên tất cả cặp đủ điều kiện trong population tương ứng, weight=1; không báo đó là prevalence production. Importance của LR gồm signed/absolute coefficient; LightGBM gồm gain/split. Model state không chứa raw catalog/vocab; các artifact dẫn xuất vẫn đặt trong data bị ignore.

## Calibration và policy

Chia validation theo nguyên component family/ảnh (byte hoặc RGB pixel hash), thứ tự hash seed cố định, không stratify bằng label. Hai đầu pair phải cùng role calibration hoặc selection; cross-role pairs giữ ngoài cả hai bước. Pair learner chỉ fit train; sigmoid chỉ fit calibration role, không fit lại classifier. Sigmoid trên logit(raw model probability), C=1000, class_weight=None; cần ≥50 mỗi class và ≥5 family, không đủ thì identity/INSUFFICIENT_CALIBRATION_DATA, không gọi là đã hiệu chuẩn.

Reliability báo Brier/log loss, ECE 10 bins, số/mean/fraction positive mỗi bin và ROC-AUC/AP. Selection role là ngoài fit calibrator nhưng vẫn dùng chọn ngưỡng, chưa là held-out test. Full validation có chứa calibration rows nên chỉ descriptive; không lấy kết quả đó làm unbiased test.

Ngưỡng review và top1–top2 gap chọn riêng cross_channel/to_core_proxy trên selection query pools giới hạn cùng role ở cả query và target. Baseline 04 chạy lại đúng cùng pool, không chèn đáp án. Grid review p=.25/.4/.5/.6/.75/.85, gap=0/.05/.1, cần precision point ≥.8 và ≥5 family; tối đa số query đúng, ưu tiên ít gợi ý hơn khi hòa. Thiếu dữ liệu dùng fallback .5/0 có reason. Khi tính gap không dùng truth để gộp các target cùng variant; gap0 có thể được chọn vì nhiều counterpart hợp lệ gần bằng nhau.

High cần nhãn độc lập verified, ≥30 family selection, ≥50 query known-no-match, ≥200 đề xuất resolved và lower 95% Wilson của **family all-correct** ≥.98. Báo cả query Wilson (mô tả) và family CI, không giả các posting cùng family là độc lập. Không gộp hai protocol chồng nhau để tăng n. High tắt thì threshold/margin/precision/CI không xác định được ghi null, selected=0, có reason. Nếu high được phép trong control đầy đủ, source gate vẫn phải eligible và kết quả chỉ là đề xuất cần seller confirmation.

Dataset 02 chỉ có nhãn mô phỏng/source article-color, chưa verified vật lý, không đủ no-match/family. **M2a/M2b high đều tắt** trong artifact hiện tại. Các số p đã hiệu chuẩn thuộc sampled pair domain, không là xác suất top1 đúng trên gian hàng hoặc độ tin cậy production. Threshold review chỉ phục vụ nghiên cứu; calibrated score không vượt thiếu bằng chứng thuộc tính.

## Artifact và load tin cậy

LR lưu coefficient/intercept JSON; LightGBM lưu native text, không pickle/joblib. Mỗi model có manifest/checksum state, calibration, policy; root có feature-schema và registry.json gắn versions/runtime/source context. Root registry SHA phải lấy từ kênh tin cậy bên ngoài (log training hoặc manifest triển khai đã duyệt), không tự tin hash đọc từ cùng file untrusted.

TrustedRegistry(root, trusted_sha, require_frozen=True) do server/operator cấu hình. Predict chỉ chọn model ID enum M2a/M2b và matrix đúng schema; không nhận đường dẫn client. Model path không thoát registry, kiểm hash/schema/freeze state trước native loader. CLI local operator được chỉ rõ artifact root/hash; đây không là endpoint cho request truyền path. Task 07/15 phải giữ ranh giới đó khi tích hợp.

Train lưu cache NPZ allow_pickle=False với X/y riêng, metadata routing riêng có checksum. Calibrate đọc cache từ registry được pin, kiểm row/split identity và y đúng dataset; output là registry mới frozen, không sửa trained registry. Save/reload cả raw/calibrated được so tại atol=1e-12. Artifact đóng băng trước test, CLI 05 chỉ cho evaluate validation; test evaluation để protocol đã duyệt ở task sau, không có lựa chọn tuning trên test.

## CLI

Từ apps/ai, Python 3.12.1; môi trường đã có .venv-ai12, dependency cố định ở [requirements-pairs.txt](requirements-pairs.txt). Nếu cần máy mới, dùng venv riêng; không thay dependency AI-01/02 đang dùng.

```powershell
.\.venv-ai12\Scripts\python.exe -m sku_matching.pair_cli train --dataset data/sku_matching/ai03-02-v0.1.2-a --index data/sku_matching/retrieval-v1-final-index-a --model-dir data/sku_matching/models/minilm-e8f8c211226b --cache-dir data/sku_matching/pair-v1-cache --out data/sku_matching/pair-v1-trained-a
.\.venv-ai12\Scripts\python.exe -m sku_matching.pair_cli calibrate --dataset data/sku_matching/ai03-02-v0.1.2-a --index data/sku_matching/retrieval-v1-final-index-a --model-dir data/sku_matching/models/minilm-e8f8c211226b --cache-dir data/sku_matching/pair-v1-cache --artifact data/sku_matching/pair-v1-trained-a --trusted-registry-sha <TRAIN_REGISTRY_SHA> --out data/sku_matching/pair-v1-calibrated-b
.\.venv-ai12\Scripts\python.exe -m sku_matching.pair_cli evaluate --dataset data/sku_matching/ai03-02-v0.1.2-a --index data/sku_matching/retrieval-v1-final-index-a --model-dir data/sku_matching/models/minilm-e8f8c211226b --cache-dir data/sku_matching/pair-v1-cache --artifact data/sku_matching/pair-v1-calibrated-b --trusted-registry-sha <FROZEN_REGISTRY_SHA> --baseline-report results/ai03-04/final-validation-a/report.json --baseline-predictions results/ai03-04/final-validation-a/predictions.jsonl --out results/ai03-05/validation-a
.\.venv-ai12\Scripts\python.exe -m pytest -q tests/test_sku_matching_pairs.py
```

Output phải mới/rỗng, ngoài Git hoặc bị ignore. Registry hash in cuối mỗi command; biên bản lưu hash cụ thể. Cache/model/feature arrays/predictions vẫn private. Evaluation xác minh hash predictions 04 và dataset/index/scope, giữ đúng union 04, chỉ rerank; không khôi phục hard-blocked candidate hoặc thêm gold. Báo B0/B1/B2/M1/HYBRID cùng split/pool, nêu Core vẫn là Shopify proxy, 3 known-no-match/protocol là cùng quan sát.

Chưa human labels, Core/sàn/DB thật, API/UI, calibration production, M1 float32/ảnh hoặc held-out test. Dataset small/augmented và family correlation không đủ bằng chứng bật high. Đã dừng trước 06.
