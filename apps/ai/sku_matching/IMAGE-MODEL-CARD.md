# AI03-06 · M3 image model card 1.0.0

**Kết luận:** giữ **M2b** làm phương án nghiên cứu mặc định. Ảnh không đạt tiêu chí cải thiện đã khóa. M3 chỉ là artifact đối chứng offline; `high=false`, không có tự động duyệt, không thay runtime. Chưa triển khai AI03-07.

## Nguồn và cấu hình

H&M cục bộ: 120 family, 183 biến thể màu, 175 ảnh; 2.776 listing và 11.414 cặp do AI03-02 sinh. Size S/M/L/XL, văn bản bốn kênh và nhãn là giả lập; không thay FREE hoặc doanh số gốc. Split family 84/18/18, seed 20261213. Logical dataset hash `e0bbf41022ac806806575fbe372a0444a5d13998fb0e2a843f5e7c0e5b08dfcd`.

M3a/b giữ Logistic Regression/LightGBM, 38 feature M2, trọng số lớp, 7.406 cặp train (2.666 same, 4.740 different), pool AI03-04 và luật AI03-03. Chỉ thêm 10 feature ảnh. Calibrate sigmoid trên đúng 1.081 cặp của 9 family calibration; 851 cặp thuộc 9 family selection; 273 negative nối hai role không dùng để chọn/calibrate. Ngưỡng review sao chép nguyên từ frozen M2: LR 0,25; tree 0,4; margin 0. Không chọn ngưỡng trên test, không fine-tune CLIP.

[CLIP ViT-B/32 ONNX](https://huggingface.co/Xenova/clip-vit-base-patch32), MIT; revision `6b7c523703ae26e39be4b03774966f8571c7f523`. Trọng số public quantized 89.117.001 byte, SHA-256 `583fd1110a514667812fee7d684952aaf82a99b959760c8d7dca7e0ab9839299`; CPU 2/1 thread, vector 512 chiều. Processor, file hashes và policy tại `image-model-pin.json`, `IMAGES.md`.

Ảnh cha chỉ là tín hiệu phụ, không xác nhận màu/size. Ảnh thiếu/lỗi đọc hoặc không có vector dùng đúng xác suất M2 đã hiệu chuẩn. Hai ảnh thiếu không được đánh dấu trùng. Hash/path/ID nguồn không đi vào feature. Kiểm 175 ảnh thực bằng cả byte hash và decoded RGB hash: 0 lỗi, 0 bản sao chéo split. 149 ảnh train/validation được mã hóa trước seal; 26 ảnh test chỉ được mã hóa sau seal. Ảnh H&M không được upload, không đưa vào Git, không suy diễn quyền phân phối ngoài phạm vi nghiên cứu cục bộ.

## Khóa trước held-out

Protocol SHA-256 `52b1204a14e0483592a6fb4f9d614611b657fc0f93c9309a73ae6fc6aac4fa2a` khóa 22 file code, schema, encoder/index, dataset, registry và tiêu chí. Frozen M2 `19f57df088f5045f2449103be0e21e89c798e5999ecb71c0f14e1a85643c3f7d` giữ nguyên. Hai lượt train M3 cùng registry `d9f0a03ec9ea89b59ca84f856395b45b4c07708b4713ac217c53e3a0f0d2eb6c`; save/reload max error 0.

Tiêu chí chính: M3b−M2b sampled-pair F1@0,5 ≥0,005, cận dưới CI 95% >0 và không protocol nào giảm resolved review precision quá 0,01. Không đạt thì ưu tiên M2b. High vẫn tắt bất kể kết quả vì nhãn giả lập và mẫu no-match ít.

## Held-out H&M

1.783 cặp có nhãn: 643 same, 1.140 different; loại 2 uncertain. CI dùng 1.000 lần bootstrap 18 family/image component, xét cả hai đầu cặp và dùng cùng lượt lấy mẫu khi tính Δ. Các khoảng này chỉ mô tả bộ sinh hiện tại.

| Model | TP / FP / FN / TN | F1@0,5 | CI 95% F1 | Brier |
|---|---|---:|---|---:|
| M2a | 623 / 65 / 20 / 1075 | 0,936138 | [0,908516; 0,969075] | 0,039680 |
| M2b | 623 / 64 / 20 / 1076 | 0,936842 | [0,910712; 0,964446] | 0,035752 |
| M3a | 622 / 70 / 21 / 1070 | 0,931835 | [0,903177; 0,964042] | 0,039361 |
| M3b | 622 / 70 / 21 / 1070 | 0,931835 | [0,903568; 0,961459] | 0,038297 |

M3b−M2b ΔF1 **−0,005007**, CI **[−0,007890; −0,002217]**. M3a−M2a **−0,004303**, CI **[−0,012611; 0,003950]**. M3b còn giảm review precision ở Core proxy/base 2,532 điểm phần trăm. Không đạt cả ba điều kiện nhận ảnh.

Common-pool Recall@1 (số đúng trên tổng số truy vấn)

| Model | Cross/base | Cross/size | Core proxy/base | Core proxy/size |
|---|---:|---:|---:|---:|
| B0 | 0/108 | 0/320 | 0/81 | 0/240 |
| B1 | 0/108 | 0/320 | 0/81 | 0/240 |
| B2 | 104/108 | 302/320 | 72/81 | 209/240 |
| M1 | 100/108 | 223/320 | 69/81 | 138/240 |
| HYBRID | 105/108 | 285/320 | 72/81 | 204/240 |
| M2a | 106/108 | 305/320 | 78/81 | 224/240 |
| M2b | 104/108 | 302/320 | 77/81 | 224/240 |
| M3a | 100/108 | 300/320 | 76/81 | 221/240 |
| M3b | 103/108 | 302/320 | 75/81 | 225/240 |

Recall@20: B2/HYBRID/M2/M3 đạt 108/108, 320/320, 81/81, 240/240; M1 đạt 108/108, 320/320, 81/81, 239/240. B0/B1 không có SKU chính xác phù hợp nên abstain; đây không phải bằng chứng chúng kém trong mọi danh mục. Hard pool: M2/M3 đạt 2/2 cross và 1/1 Core proxy; quá ít mẫu để diễn giải độ tổng quát. Mỗi mode có cùng 3 known-no-match, không cộng thành 6 độc lập.

Review dùng cùng threshold đã khóa, precision chỉ trên target xác định; unresolved báo riêng:

| Protocol | M2b đúng/đã giải | M3b đúng/đã giải | Coverage M2b→M3b | Bootstrap CI precision M2b / M3b |
|---|---:|---:|---|---|
| Cross/base | 104/108 | 103/108 | 100%→100% | [0,8800;1] / [0,8750;1] |
| Cross/size | 302/320 | 302/320 | 100%→100% | [0,8221;1] / [0,8221;1] |
| Core proxy/base | 77/79 | 75/79 | 97,531%→97,531% | [0,9199;1] / [0,8902;1] |
| Core proxy/size | 223/235 | 223/234 | 97,917%→97,500% | [0,8611;1] / [0,8611;1] |

Hard review: cross 2/3, Core proxy 1/2 ở cả M2b/M3b. Raw top-1 known-no-match cross có 1 sai xác định, 1 unresolved và 1 abstain; Core proxy có 2 sai và 1 abstain. Các khoảng bootstrap hard có đúng 1 component nên suy biến; **không dùng chúng làm bằng chứng độ chắc chắn**. Xem Wilson/family counts trong JSON. High proposals =0 ở mọi ca; precision high ≥98% **NOT_ESTABLISHED**.

Cluster dùng complete-link, kiểm mọi cặp, cùng threshold review và mỗi kênh tối đa một listing:

| Protocol/model | Purity tử/mẫu | Pair TP/FP/FN | Pair precision / recall | Listing trong nhóm >1 |
|---|---|---|---|---:|
| Cross/base M2b | 104/108 | 150/8/12 | 0,949367 / 0,925926 | 108/108 |
| Cross/base M3b | 104/108 | 150/8/12 | 0,949367 / 0,925926 | 108/108 |
| Cross/size M2b | 310/320 | 431/22/49 | 0,951435 / 0,897917 | 319/320 |
| Cross/size M3b | 308/320 | 425/28/55 | 0,938190 / 0,885417 | 319/320 |

Hard cluster loại 1 unknown; known purity 5/5 nhưng chỉ 2 listing vào một nhóm và một positive edge, nên không khẳng định đạt 98%. Core proxy không chấm cluster vì chỉ có cạnh external→Core. CI cho cluster **NOT_RUN**; số trên là point estimates.

## Các lát cắt và đối chứng

- Cùng ảnh cha khác size: 373 cặp negative, lỗi phân loại M2a/M2b/M3a/M3b đều 0/373. Đây là nhãn size giả lập chưa xác minh, không tự nâng thành bằng chứng size thật. Fixture riêng xác minh size thì luật 03 block dù trùng ảnh.
- Khác image reference: 917 cặp, trong đó 217 positive; số lỗi M2a/M2b/M3a/M3b =47/44/45/50. Không mô tả đây là các góc máy đã xác minh.
- Tên khác dấu theo proxy Việt/Anh: 973 cặp, 429 positive; lỗi =60/61/60/64. Đây là heuristic dấu tiếng Việt, chưa có kiểm tra ngôn ngữ độc lập.
- Thiếu toàn bộ ảnh: M3a/b trở về đúng M2a/b, max probability error **0** trên toàn bộ 1.783 cặp; ranking/decision cũng trùng trong bản ghi dự đoán. Lỗi file, ảnh không tồn tại, trùng byte/pixel, cache hỏng và path ngoài root có regression riêng.
- Bỏ luật chỉ trong nghiên cứu: hard raw union cross 26→16 cạnh sau guard; Core proxy 5→4. M3b hard Recall@1 cross giảm 2/2→1/2 khi bỏ guard. Base/size không có hard conflict do thuộc tính nguồn chưa xác minh; không diễn giải chênh lệch 0 là guard không cần thiết. Fixture verified Galaxy S24/S24+ với score 0,999 và chuỗi A–B–C chứng minh kiểm nhóm không bị bypass.
- Bộ tự tạo: 12 cặp projection front/oblique CC0; CLIP cosine min/median/max 0,935178/0,948708/0,970806. Notebook chấm riêng 355 cặp có nhãn sinh tự động: F1 M2a/M2b 0,927203; M3a 0,923664; M3b 0,979757. Bộ hình có mẫu thiết kế đơn giản do chương trình vẽ, không phải nhãn độc lập và không thay đổi quyết định trên H&M. Kết quả chỉ kiểm luồng và tín hiệu ảnh hình vẽ; ảnh chụp thật khác góc **NOT_RUN**.

## Tài nguyên và giới hạn sử dụng

CPU local, Python 3.12.1, numpy 1.26.2, scikit-learn 1.9.1, LightGBM 4.7.0, ONNX Runtime 1.20.1, Pillow 10.1.0. LR/tree M3 fit khoảng 0,296/0,082 s. Lần đầu encode 149 ảnh mất 5,543 s; lặp lại 149 cache hits, 0 encode. Test encode 26 ảnh mất 0,956 s. Tổng test gồm load/encode/ranking/CI/ablation/cluster/report là 87,895 s, RSS peak 958,203 MiB.

M3b p95 rerank cross/base 17,770 ms (56,415 query/s), cross/size 27,375 ms (36,661 query/s); M2b tương ứng 17,758/27,376 ms. Đây là feature/model batch được phân bổ theo query cộng thời gian rank/gate; **không phải p95 HTTP end-to-end**. Retrieval p95 riêng 42,085/65,689 ms, setup 0,101/0,262 s. Không cộng các p95 thành một số end-to-end. Không gọi API inference ngoài, phí API $0; chi phí CPU/điện local chưa đo. Không suy ra SLO production từ số liệu offline.

Colab/GPU thật, WDC, H&M mở rộng, nhãn độc lập hai người, gian hàng/DB, online service/timeout/Go/UI, tải đồng thời và chi phí hạ tầng **NOT_RUN**. Shopify là **Core proxy nghiên cứu**, không phải catalog Core thật. Ảnh được dùng lại giữa các kênh giả lập trong cùng split làm bài toán dễ hơn dữ liệu độc lập ngoài đời; chặn trùng chéo split không loại bỏ giới hạn này. Không dùng artifact để tự liên kết hay ghi quota.

Bước sau chỉ nhận M2b frozen làm phương án đơn giản, kèm fallback/guard và các hạn chế trên; muốn nhận M3 cần một thí nghiệm mới có protocol trước test và dữ liệu ảnh/nhãn độc lập đủ mẫu. Không điều chỉnh ngưỡng dựa trên held-out vừa xem.
