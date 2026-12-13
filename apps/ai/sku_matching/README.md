# AI03-02 · Dataset đối chiếu listing

Pipeline offline v0.1.2 (sửa AI03-02-R1/R2), dataset schema 1.0.0; tham chiếu hợp đồng onboarding **2.0.0**. Dataset nghiên cứu tách riêng với payload API. Không có kết nối DB, API sàn hoặc tải dữ liệu mạng. Chỉ fixture tự tạo trong thư mục này được đưa vào Git.

## Chạy trên Windows

Từ `apps/ai`, Python 3.12.1. Môi trường data đã kiểm: Pillow 10.1.0, pytest 8.4.2. Nếu cần môi trường riêng: `py -3 -m pip install -r sku_matching/requirements-data.txt`.

```powershell
py -3 -m sku_matching prepare --source hm-local --catalog ../../octoflow_hm_products/octoflow_hm_products/catalog.json --csv ../../octoflow_hm_products/octoflow_hm_products/san_pham.csv --images-root ../../octoflow_hm_products/octoflow_hm_products/anh_san_pham --out data/sku_matching/run-a
py -3 -m sku_matching prepare --source hm-local --catalog ../../octoflow_hm_products/octoflow_hm_products/catalog.json --csv ../../octoflow_hm_products/octoflow_hm_products/san_pham.csv --images-root ../../octoflow_hm_products/octoflow_hm_products/anh_san_pham --out data/sku_matching/run-b
py -3 -m sku_matching manifest --dataset data/sku_matching/run-a
py -3 -m pytest -q tests/test_sku_matching_data.py
```

Đối chiếu `logical_sha256` giữa hai lần; cùng seed/đầu vào/cấu hình cho cùng hash logic và checksum từng file dữ liệu. Thư mục output phải mới hoặc rỗng, không ghi đè kết quả cũ. Seed mặc định `20261213`; `--seed N`, `--split 0.7,0.15,0.15`, `--no-size-branch` là cấu hình tường minh và được ghi manifest. Hash logic bỏ absolute read_path của ảnh; file checksum vẫn phản ánh chính xác byte artifact tại máy chạy. Không có timestamp ngẫu nhiên trong kết quả.

`prepare --source synthetic --catalog sku_matching/fixtures/catalog.json --images-root sku_matching/fixtures/images --out data/sku_matching/fixture` chạy bộ nhỏ hoàn toàn tự tạo. Source synthetic phải khai báo rõ trên từng product; không đổi nhãn H&M thành synthetic để phát hành lại.

## Chia tập, identity và nhãn

1. Đọc UTF-8/BOM, giữ ID string; đối chiếu CSV/catalog về ID/thuộc tính/giá/độ phủ. Duplicate family/variant/article/SKU nguồn bị từ chối. Không đọc hoặc phân chia doanh số.
2. Trước mọi augmentation/pair generation, nối các family dùng cùng byte ảnh **hoặc cùng decoded RGB pixels**, rồi chia component theo seed. Mục tiêu 70/15/15, largest remainder theo số family; component lớn giữ nguyên nên tỷ lệ thực tế có thể lệch, được báo rõ. Không tách family/ảnh để làm đẹp tỷ lệ. Tập nhỏ thiếu một split không đủ để kết luận mô hình.
3. Cohort `base`: bốn cách đăng Anh/Việt theo Shopify/Woo/Lazada/Tiki cho mỗi biến thể màu gốc. FREE là quy ước nguồn, không phải size vật lý đã xác minh. Title/description đổi thứ tự, alias màu, lời mô tả nhiễu; SKU là token chữ độc lập hoặc null, không encode source ID. Ảnh luôn đánh dấu parent, không tự gán bằng chứng ảnh biến thể.
4. Cohort `size`: S/M/L/XL tự tạo chỉ cho Garment Upper/Lower/Full body và Nightwear, chung ảnh với các size khác, nằm trong cùng split của family. Không sửa FREE/seed/lịch sử; không nhân doanh số sang size. Không gán nhãn different giữa FREE chưa xác minh và S/M/L/XL: các cohort có granularity khác nhau được đánh giá trong pool riêng.
5. Cohort `hard`: tập bổ sung riêng mỗi split, gồm model/pack/size khác, SKU exact khác hàng, biến thể chỉ một kênh (no-match), và observation không xác định variant. Truth của observation mơ hồ là null; cặp liên quan uncertain và không vào fit. Pack nhiều đơn vị chỉ là ca negative nghiên cứu, không cấp quyền vận hành combo.

Nhãn `same/different` dùng identity nguồn có khai báo granularity hoặc identity vật lý **giả lập có kiểm soát**; không phải nhãn do hai người thật xác minh. Main H&M chỉ có ground truth cấp article/màu, không chứng minh cùng size ngoài thực tế. Positives lấy trong nhóm định danh đã biết; negatives lấy từ identity khác đã xác định (dễ và khó), không mặc định mọi cặp chưa gán nhãn là different. Cặp chưa sinh vẫn chưa có nhãn.

Mọi cặp bắt buộc cùng split ở **cả hai đầu** và cùng cohort. Validator từ chối nhãn ngược, cặp đảo/trùng, uncertain được bật fit, family/nguồn/ảnh chéo tập. Report no-match theo cohort: không trộn no-match của bộ hard vào khả năng tìm đáp án của toàn bộ pool rồi kết luận chất lượng.

## Ranh giới feature và dữ liệu riêng

[DATA-DICTIONARY.md](DATA-DICTIONARY.md) mô tả bốn JSONL + manifest. Chỉ `feature_record(listing)` được đưa vào bộ dựng đặc trưng/text encoder. ID listing, source ID, family/variant truth, split, label, reason, image_refs và read_path đều ở ngoài projection đó. Gate kiểm whitelist, token ID nguồn/truth/asset và dấu vết path/answer trong text. Text/SKU sinh không dùng ID làm nội dung. Pipeline này chưa tính embedding; encoder ảnh về sau phải đọc pixel qua asset lookup, không vector hóa ID/path/hash.

H&M/WDC và mọi artifact dẫn xuất chỉ ghi ngoài Git hoặc dưới thư mục được Git ignore (đã có `apps/ai/data`, `apps/ai/results`). `images.jsonl` chứa read_path local riêng để đọc ảnh; không copy ảnh vào repo. Không đưa raw/derived listings, pairs, truth, source manifest chứa IDs/paths vào Git. Biên bản chỉ ghi số tổng, hash và môi trường.

### Gate feature sau review AI03-02-R1

`leakage.py` kiểm từng giá trị string, không chỉ token của JSON. Known listing/pair/truth/source/asset UUID bị chặn cả khi gắn prefix/suffix hoặc viết hoa; source ID có cấu trúc được so literal với inventory private. Byte/pixel hash ảnh bị chặn khi có đủ 64 ký tự đã biết, kể cả dính prefix/suffix hex. Full read_path private được so sau NFKC/casefold và chuẩn hóa slash (kể cả backslash lặp), chỉ để kiểm tra, không sửa feature hoặc mã gốc.

Để tránh false positive, không cấm mọi UUID/hash trông giống identifier hoặc mọi URL: chỉ đối chiếu inventory private. Mã nguồn số ngắn giữ so token/digit-run nguyên vẹn, không coi việc trùng một đoạn số trong GTIN dài hơn là rò rỉ. Regression có SKU/model/GTIN hợp lệ, UUID/digest không thuộc inventory và URL public. Đây là guard các giá trị đầy đủ cùng biểu diễn phổ biến, không là chứng minh chống mọi cách mã hóa/che giấu tùy ý.

UUID dùng regex hình dạng cố định rồi tra set; không dựng alternation cho hàng nghìn UUID hoặc lặp mọi ID trên từng feature. Pattern literal/path được cache, hash dùng cửa sổ chồng chỉ trên hex-run dài. Cả `save_bundle` và `load_bundle` chạy gate; regression load cố ý tính lại file checksum/logical hash/summary để tránh PASS do checksum cũ.

Review R2 (0.1.2) sửa candidate UUID chồng lấn: inventory vẫn dùng consuming `UUID.fullmatch`, còn tìm trong feature dùng `UUID_SEARCH` lookahead với capture `uuid`. Prefix `aaaaaaaa-bbbb-cccc-dddd-eeee` tạo một UUID không biết chồng lên tám ký tự đầu của UUID private; tìm không chồng lấn có thể bỏ sót ID thật. Tìm bằng capture ở mọi vị trí chồng lấn chặn cả variant_id/family_id đó qua memory/save/rehashed-load. Chuỗi chồng lấn chỉ chứa UUID không thuộc inventory vẫn hợp lệ; không thay các positive control SKU/GTIN/hash/path của R1.

## Nguồn mở rộng tùy chọn, báo riêng

Không cần `articles.csv` để chạy nguồn cục bộ hiện có. Khi đã có metadata H&M gốc được cấp quyền:

```powershell
py -3 -m sku_matching prepare --source hm-original --articles C:/authorized-hm/articles.csv --images-root C:/authorized-hm/images --limit-families 120 --out data/sku_matching/hm-original
```

Giữ `article_id/product_code` có zero đầu, đọc metadata dạng chuỗi, group theo product_code; không tải ảnh hay transactions. Không gọi script select/build seed cũ từ pipeline này. Limit chỉ để smoke/sample metadata, không được báo như đánh giá toàn bộ H&M.

[WDC Products chính thức](https://webdatacommons.org/largescaleproductcorpus/wdc-products/index.html) cung cấp paired JSON lines (có thể gzip), các field offer có hậu tố `_left/_right`, label và cluster. Chỉ dùng **một variant benchmark** với ba file gốc:

```powershell
py -3 -m sku_matching prepare --source wdc --train C:/authorized-wdc/train.json.gz --validation C:/authorized-wdc/validation.json.gz --test C:/authorized-wdc/test.json.gz --out data/sku_matching/wdc-original
```

Policy riêng `official_offer_disjoint`: giữ split gốc, từ chối offer lặp qua split hoặc đổi thuộc tính; entity/family có thể xuất hiện ở nhiều split theo thiết kế seen/unseen của benchmark, báo family_overlap thay vì tự chia lại. Không trộn kết quả với protocol H&M family-disjoint. Không suy no-match retrieval từ tập pairs WDC; chỉ giữ những nhãn được nguồn cung cấp. Dữ liệu WDC thật và H&M mở rộng chưa được chạy nếu chưa có file được cấp quyền; fixture importer là synthetic smoke riêng.

## Gán nhãn độc lập và bàn giao

Làm theo [ANNOTATION.md](ANNOTATION.md), có mẫu viết tay độc lập và template để hai người đánh giá. Tool kiểm số reviewer, không chứng minh họ độc lập hoặc thay việc kiểm chứng thực tế. Các human review ở task này là **NOT_RUN**. Pipeline không train/tune model; task AI03-04 trở đi chỉ fit bằng train + fit_eligible, validation để chọn cấu hình, khóa trước khi chạm test.
