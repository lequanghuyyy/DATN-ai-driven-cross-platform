# Đối chiếu AT01–AT22

Nguồn kỳ vọng: ma trận cuối `AI03-PROMPTS.md`. Tất cả kết quả end-to-end hiện là **NOT_RUN**; AI03-01 chỉ bàn giao thiết kế/fixture. Không có AT nào được gán PASS vận hành bằng validator. Trạng thái/command đã chạy xem progress/AI03-01.md.

Sau review R1–R4, `V --review` kiểm từng phản ví dụ ở schema v2: AT14/22 bảo toàn 35 quota ngoài scope và chỉ cho Woo 12 khi ATS 47; AT07/18 kiểm generation/session/scope của mọi tham chiếu lồng và full coverage scope; AT18/19 kiểm source binding của candidate và manual target conflicts; AT09/12/13 giữ mixed item statuses, missing/unknown khác evidence tiếp quản. Kết quả theo case ở [AI03-01-review-results.txt](progress/AI03-01-review-results.txt). Đây vẫn là kiểm hợp đồng offline; end-to-end chưa chạy.

R5 bổ sung AT06: điều kiện ghi catalog áp dụng cho toàn bộ members + external target. Cấm target draft/missing SKU, hai snapshot cùng channel, member gốc trùng và self-only; giữ target đã có trong nhóm nhiều member hợp lệ, manual Woo → Shopify, một member → Core và skip. Chạy `python validate_contracts.py --review` trong thư mục này để kiểm tra R1–R5.

Lệnh dự kiến: `V = py -3 docs/ai/listing-allocation/ai03/validate_contracts.py` tại root; `G = go test -p 1 -tags=integration -count=1` tại apps/api, chỉ DB test được cấu hình/cô lập; `P = py -3 -m pytest -q` tại apps/ai; `U = npm test --` và `E = npm run test:e2e --` tại apps/seller. Path `onboarding`, `sku_matching`, `ai03` dưới đây là **test cần tạo trong task tương ứng**, không phải kiểm tra đã tồn tại. Test E2E phải chạy fake/test transport, không production.

| AT | Expected chính / component | Task thực hiện | Fixture/lệnh kiểm thử dự kiến và evidence cần giữ |
|---|---|---|---|
| AT01 | 1 variant, 4 mapping khác SKU, staging không push; catalog/matcher | 15–17 | V `variant-four-accounts`; G `./internal/modules/onboarding -run TestAI03FourChannels`; trước/sau counts, IDs, zero remote writes |
| AT02 | Cùng ảnh size khác phải block; normalizer/rules | 02–06,15–16 | P `tests/sku_matching -k size_conflict`; G `./internal/modules/onboarding -run TestAI03HardConflict`; mọi cặp nhóm |
| AT03 | Size thiếu review/abstain; ranker/UI | 03–07,15–16 | P `tests/sku_matching -k missing_size`; U `src/features/ai/onboarding`; không chọn sẵn mức high |
| AT04 | SKU exact khác màu block; Go verifier | 03,15,17 | G `./internal/modules/onboarding -run TestAI03ExactSKUColorConflict`; xác nhận bị từ chối |
| AT05 | No-match tạo mới có duyệt và dedup; catalog commit | 04,15–17 | G `./internal/modules/onboarding -run TestAI03CreateReplay`; 2 request concurrent → 1 variant |
| AT06 | Thiếu/trùng SKU, 2 listing/channel/variant stage; schema guard | 10–18 | V negative duplicate-channel case; G `./internal/modules/onboarding -run TestAI03MappingSchemaLimit`; constraint violation không bypass |
| AT07 | Thiếu trang/429/token đổi resume, stale reject; scan jobs | 08,10–17,24 | V stale-generation/coverage; G `./internal/modules/onboarding -run TestAI03ScanResume`; checkpoint và mapping trước/sau |
| AT08 | Import lịch sử đủ dòng/replay không tồn effects; registry/history | 09,19–20 | V multi-line/replay identity; G `./internal/modules/onboarding -run TestAI03HistoryNoStockEffects`; so balance/version/reservation/movement/stock outbox |
| AT09 | Giữ cả đơn, unresolved rõ, không sale một phần; history/UI | 09,11–14,19–21 | V đơn có mapped/unresolved; G `./internal/modules/onboarding -run TestAI03UnresolvedLine`; E `ai03-orders.spec.ts` |
| AT10 | Giá nguồn không tính lại từ Core; commercial projection | 12–13,19–20 | V zero/null tiền; G `./internal/modules/onboarding -run TestAI03CommercialSnapshot`; đổi giá Core rồi replay |
| AT11 | Đơn Core + backfill cùng identity, không Sell lại | 09,19–23 | V replay khác generation cùng seller; G `./internal/modules/onboarding -run TestAI03ExistingCoreIdentity`; unique registry/Core link |
| AT12 | Nghĩa vụ mở adopt một lần hoặc block SKU | 09,19,22–24 | V preview mới/đã phản ánh; G `./internal/modules/onboarding -run TestAI03OpenObligation`; movement evidence từng line |
| AT13 | Đơn trong phiên durable/dedup/latest/boundary | 09–14,19,21–24 | V live observation + stale watermark; G `./internal/modules/onboarding -run TestAI03Boundary`; crash sau receipt trước ACK, late event |
| AT14 | Remote tổng 65 không thành tồn Core; reduce/readback trước increase | 10,22–24 | V preview targets; G `./internal/modules/onboarding -run TestAI03Exposure`; trace API giả và pause chưa verify |
| AT15 | Khác SKU Lazada/Tiki vẫn đúng identity và fences | 13–14,18,23 | G `./internal/modules/lazada ./internal/modules/tiki ./internal/modules/syncing ./internal/modules/pricing ./internal/modules/orders -run TestAI03ExternalIdentity`; thử generation/version sai |
| AT16 | Woo parent/FBL/Tiki kho ngoài Core import-only | 10,12–14,18,22–24 | V warehouse negative; G `./internal/modules/onboarding -run TestAI03WarehouseScope`; 0 request ghi |
| AT17 | Refund replay không restock, nhận hàng hoàn một lần | 09,19–20,23 | G `./internal/modules/onboarding -run TestAI03ReturnReceipt`; tách financial status/physical receipt |
| AT18 | Không đọc/commit ngoài scope, không PII leak | 08–20,23–24 | V wrong shop/channel/seller/candidate cases; G `./internal/transport -run TestAI03Authorization`; 401/403/404 + logs/PII snapshot |
| AT19 | AI trả ID ngoài set/timeout → manual | 03–07,15–16 | V candidate allowlist negative; P `tests/sku_matching -k invalid_candidate`; G `./internal/modules/onboarding -run TestAI03MatcherFallback` |
| AT20 | Gap lịch sử hiển thị; missing khác zero; sales feed | 11,19–21,24 | V partial coverage; G `./internal/modules/onboarding -run TestAI03SalesCoverage`; P `tests -k coverage`; gross quantity, không nhân H&M vào 4 kênh |
| AT21 | Mất quyền giữa cutover partial/checkpoint, không tăng nguy hiểm | 10,22–24 | G `./internal/modules/onboarding -run TestAI03CutoverResume`; E `ai03-cutover.spec.ts`; receipt từng bước và readback |
| AT22 | Thêm kênh giữ balances/mapping/order/quota cũ | 08–10,14–24 | V existing-Core preview giữ 47; G `./internal/modules/onboarding -run TestAI03ExistingCorePreserved`; concurrency POS/live channel cũ |

Hồi quy sẵn có liên quan: `go test ./internal/modules/channels ./internal/modules/pricing ./internal/modules/publications ./internal/modules/tiki ./internal/modules/lazada ./internal/transport`; các integration Tiki `repository_integration_test.go` (hai shop), `mapping_integration_test.go`, `order_worker_integration_test.go`, `product_inventory_integration_test.go`, `price_worker_integration_test.go`; Shopify `publication_worker_integration_test.go`; Orders `lazada_time_integration_test.go`. Chạy lại khi sửa runtime tại task phù hợp. Đến AI03-26 cần full unit/contract/DB/OpenAPI/build/E2E, benchmark đã khóa, AI01/02 và POS; không kết luận từ test regex không chọn được test.
