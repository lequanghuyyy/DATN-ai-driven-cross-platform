# AI03-26 · Chạy và demo offline từ đầu

Không dùng DB/sàn vận hành. Đây là hướng dẫn fixture/test, không phải duyệt triển
khai production. ONBOARDING_ENABLED mặc định false; producer21 chưa có nguồn thật
và provider23 chưa có pause/conditional native writer. Chỉ runtime có provider
thật đủ chứng cứ mới được coi là chuyển giao vận hành; bản hiện tại BLOCKED.

## Chuẩn bị

1. Dùng checkout hiện tại và ghi HEAD/working-tree manifest trong evidence26.
2. Python: `.venv-ai12/Scripts/python.exe` (môi trường06 đã pin dependencies).
   Không đổi model/threshold. H&M chỉ ở data/results ignored, không copy/upload.
   Đặt OMP_NUM_THREADS/OPENBLAS_NUM_THREADS/MKL_NUM_THREADS/NUMEXPR_NUM_THREADS=1
   và TOKENIZERS_PARALLELISM=false trước chạy trên máy8GB. Ghi resource failures
   và lượt chạy lại riêng; không tăng deadline runtime để làm test qua.
3. Go: toolchain trong apps/api/go.mod. Không chạy server hoặc migration với file
   .env vận hành. PostgreSQL16 riêng bind127.0.0.1, user/taskDB riêng, xác minh
   port/path trước test. Integration helper tạo schema `datt_test_*` và dọn sau.
4. Các biến ví dụ trong `.env.test.example` chỉ cho shell test, không source file
   .env thật. Không credential/token/seller thật trong fixture hoặc log.
5. DB sạch dùng migrations toàn bộ; nâng cấp dùng migration tiến139/140/141 theo
   kết quả26, không sửa migration đã áp dụng. Không chạy goose với DB vận hành.

## Lệnh backend

```powershell
cd apps/api
$env:APP_ENV='test'
$env:DB_HOST='127.0.0.1'
$env:DB_PORT='<port-cluster-test>'
$env:DB_NAME='postgres'
$env:DB_USER='<task-test-user>'
$env:DB_PASSWORD='<test-only>'
$env:DB_SSLMODE='disable'
$env:CGO_ENABLED='0'
go test ./... -count=1 -json
go test -p 1 -parallel 1 -tags integration -count=1 -timeout 60m ./... -json
# Demo/guard trọng tâm, không live API:
go test -tags integration ./internal/modules/onboarding -run 'TestAcceptance26|TestCatalogAT01|TestHandoffFourChannels|TestHandoffLive|TestOrderR6' -count=1 -parallel 1 -v
```

Từ repo root có thể tổng hợp log đã chạy bằng:

```powershell
py -X utf8 docs/ai/listing-allocation/ai03/demo26/collect.py --out apps/ai/results/ai03-26/summary.json
```

Collector giữ cả FAIL cũ và lượt chạy lại, phân biệt test gốc/subcase, skip và
log còn dang dở. Ma trận `AT01-22.json` ghi assertion đã đọc trong code; không
dùng tên test hoặc sự tồn tại của tài liệu cũ để tự gán nghiệm thu.

Các test tạo dữ liệu authored và HTTP fake; không ACK queue/sàn thật. Native
adapter11–14 chạy HTTP fixture, không phải chứng cứ production đọc/ghi mới.
Unit OEM Tiki/skip/debt phải đối chiếu kết quả26, không bỏ qua để gọi full PASS.

## Demo5–7 phút, ghi rõ fixture trên màn hình

- 0:00–0:45: giới thiệu một shop/test DB, freeze model/high=false và phạm vi.
  Nhóm A = mapping đã có/lịch sử đã hạch toán; giữ nguyên. Nhóm B =4 listing
  độc lập SKU khác nhau, không xóa mapping A. Dùng fixture authored, không H&M.
- 0:45–2:00: quét nguồn, so candidate/core/metadata và duyệt catalog riêng.
  Chỉ ra khác size cùng ảnh bị block, thiếu size/SKU verify, no-match tạo mới
  có duyệt và duplicate-channel không bypass. Lazada drafts chưa chứng minh
  đọc native được; fixture draft chỉ minh họa contract, không khẳng định API thật.
- 2:00–3:00: chọn khoảng lịch sử, giữ đủ multi-line/unresolved và giá lúc mua.
  Đọc Orders cùng registry, snapshot trước/sau balances/reservations/outbox không
  đổi. Không gọi backfill cũ có hạch toán. Nhóm A không Sell lại.
- 3:00–4:15: kiểm50 gồm hàng chưa giao; nghĩa vụ3 chưa hạch toán ->47. Nếu Core
  đã47 vẫn47. Remote18+15+20+12 không cộng thành65. Chỉ rõ cả quota ngoài scope,
  POS và unallocated. Preview chỉ đọc, actor/revision/digest/expiry hiện rõ.
- 4:15–5:15: chạy capability HTTP giả có pause/readback, consent Tiki0 riêng,
  giảm và xác minh trước tăng. Runtime main không có provider nên ca thật phải
  BLOCKED; không dùng UI checkbox thay pause receipt. Chọn partial/crash test
  để xem checkpoint/UNKNOWN, GET đích trước retry, không rollback số cũ.
- 5:15–6:15: một CanonicalOrderEvent mới đủ chứng cứ ở DB test, replay vẫn một
  Core order/Sell; refund không tự restock. Nhóm A, quotas cũ giữ nguyên.
- 6:15–7:00: chạy worker quét lại4 nguồn, xem capture và kiểm không thêm variant/order/movement; tổng hợp trạng
  thái chức năng offline, model nghiên cứu và runtime bị chặn. RQ1 human NOT_RUN,
  ΔF1 ảnh không cải thiện ở06/25. Không tuyên bố4 kênh production đã hoàn tất.

Không ghép các log test độc lập thành một giao dịch production tưởng tượng.
Ca `TestAcceptance26HistoryCutoverLiveRescan` chứng minh chuỗi fixture riêng;
`TestHandoffFourChannelsAndTikiZero` kiểm quota/giảm0/worker rescan/add-channel; catalog
và native fixture khác bổ sung nhóm A/case thiếu/no-match/multiline.
**R1 v1.0.1:** cùng fixture Acceptance26 sau live đã chạy worker thật bốn kênh
đến REVIEW_READY;4 staging COMPLETE/4 capture sealed. Nguồn Woo trả OPEN22,
DELIVERED22 và DEMO26-LIVE mới. Revision native2 có item status/fulfilled/cancelled
đầy đủ; canonical unknown đơn thuần vẫn bị chặn. List và detail được gọi qua
HTTP giả,3 receipt chu kỳ hiện hành trỏ latest observation, đúng1 đơn mới qty1
cùng Core identity. Worker và replay sau scan giữ tồn46/full operational hash.
Không còn dùng ReadVariant cuối chuỗi làm bằng chứng worker. HandoffFour riêng
vẫn là đối chứng consent Tiki/quota ngoài scope35, không thay thế chuỗi này.

Lệnh R1, từ apps/api với biến DB loopback mới riêng:

```powershell
go test -p 1 -parallel 1 -tags integration -run '^(TestAcceptance26HistoryCutoverLiveRescan|TestCatalogAT01FourLinksAndReplay|TestHandoffFourChannelsAndTikiZero)$' -count=1 -timeout 10m -json ./internal/modules/onboarding
```

AT01 chứng minh preview/commit và replay CatalogCommit bằng key cũ/mới. Nó không
khởi động worker; dẫn worker từ Acceptance26 ở trên. Không chạy lại full suite
hoặc dùng cluster26 cũ. R1 có PGDATA mới tại results/ai03-26-r1/data, cổng58778;
chỉ dùng binaries16.16 có sẵn ở chế độ đọc, không truy vấn/khởi động data cũ.

## Phục hồi partial

GET exact execution/checkpoints theo session/actor trước resume. Giữ key xác
nhận nếu mất reply. UNKNOWN cần observe đích; không tự PUT lại. Sau mất quyền,
đổi generation/mapping/version/event hoặc hết cửa sổ cần preview mới đủ bằng
chứng và `reconfirm`, CAS revision hiện tại; giữ receipt Core để không baseline/
Sell lại. Không xóa audit/fence/registry để ép thành công. Provider chưa được
cấu hình thì giữ BLOCKED/import-only. Không chạy tăng đích nếu chưa xác minh
nguồn giảm. Số cũ không phải rollback. Quarantine đơn mixed/partial thiếu chứng cứ.

## Giới hạn theo kênh

Shopify: ACTIVE/DRAFT, GID/inventoryItem/location và permission/version phải đúng;
60ngày lịch sử mặc định không phải full history; Core trong nghiên cứu chỉ proxy.
Woo: products/variations/headers/site identity; parent-managed/backorders block;
OAuth HTTP dev giữ guard host. Lazada: tách seller-0/seller-1,country/gen; item
status riêng, ID string; FBL ngoài Core, draft API chưa xác minh. Tiki: một shop,
SID/fingerprint/gen/warehouse, requestID19chữ số khác product; permission đọc tồn
không cấp ghi; zero consent/import flag riêng. Tất cả26 dùng fake, không production.

## Nghiên cứu và nợ

Model card06: `apps/ai/sku_matching/IMAGE-MODEL-CARD.md`. Protocol/kết quả25 ở
progress/AI03-25.md và study25/README.md. Không điều chỉnh theo test. User study
chưa chạy; hard cohort1component CI null; full-union ID hash06 không lưu nên
cùng pool chỉ kế thừa evaluator seal, không chứng minh độc lập ngoài top20.
Lượt benchmark26 trên cùng seal có sai khác floating point tối đa khoảng2.85e-7
và tie ordering ở top20, không trùng hash06. Không quyết định nào đổi nhưng
không được gọi là byte-identical reproduction; giữ kết quả06 làm nguồn RQ2.
Producer21 yêu cầu provenance thật/observations2h/cửa sổ đủ; non-test không suy
natural. Service matcher nội bộ không cấp quyền ghi. OEM Tiki nền và các FAIL/
SKIP mới phải liệt kê evidence26, không gắn PASS theo tên test.

Kết thúc:0 schema test/0 client khác, stop cluster riêng, kiểm absolute path trước
bất kỳ cleanup filesystem nào. Lượt26 đã dọn schema và stop; hệ thống phê duyệt
tự động chặn xóa đệ quy portable nên filesystem cleanup PARTIAL, không thử lại.
FE7502 cũng có rejection riêng, không xóa thay. Giữ log, không token/PII.

## AT19 R2 · real Go→HTTP Python, giữ resource budget

Dùng đúng `.venv-ai12/Scripts/python.exe`, cwd apps/ai, đặt HF_HUB_OFFLINE=1 và
TRANSFORMERS_OFFLINE=1 trước spawn worker. Model/index/text model là ba đường
absolute tương ứng pair-v1-calibrated-b/retrieval-v1-final-index-a/models/minilm-e8f8c211226b.
Giữ startup20s/inference2s/RSS768MiB và registry19f57df0…/high=false. Chỉ DB mới,
loopback và auth key tạm phía server; không dùng private.json/cluster cũ.

Harness local `apps/ai/results/ai03-26-r2/matcher_r2.py` thực hiện cold, warmup,
warm theo thứ tự bằng venv trên. Warmup là Worker.start/close,0inference.
Cold là fresh-process lượt đầu R2, cache OS/disk không bị xóa và đã được Lead
đọc trước; không gọi là benchmark cold-cache. Kết quả ready không đủ để PASS:
Go phải chạy TestReviewRealPythonMatcher, trả MATCHER_OK/MATCHER_OK, M2b với
calibrated_sampled_pair_probability và fingerprint nghiệp vụ bất biến.

R2 cold/warm đều PASS:4HTTP200 inference thật, completed_requests0→2 mỗi lượt,
M2b/1.0.0 high=false. Startup4.766/3.703s; inference0.125/0.016 và0.079/0.016s,
RSS568.14/566.61MiB. Đây là4request fixture, không SLO/benchmark production.
Service/worker và server đều đã dừng. Các startup FAIL trước R2 được giữ nguyên;
offline env+cwd+runtime mới có kết quả khác, chưa có A/B đủ để kết luận root cause.
Provider23/natural producer21 và native4kênh vẫn chưa được chứng minh.
