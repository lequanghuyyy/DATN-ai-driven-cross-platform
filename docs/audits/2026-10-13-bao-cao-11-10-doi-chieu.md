# Đối chiếu báo cáo tiến độ 11/10/2026 với mã nguồn

Ngày đối chiếu: 13/10/2026 · Căn cứ: `Docs/Bao_Cao_Tien_Do_11_10_2026.docx` và trạng thái
`apps/api` + `apps/seller` tại cùng thời điểm.

## Vì sao có tài liệu này

Báo cáo 11/10 khai bốn hạng mục là **"Đã xong"**. Khi đối chiếu mã nguồn, ba trong bốn hạng
mục đó không có dòng code tương ứng nào:

| Hạng mục trong báo cáo 11/10 | Trạng thái khai trong báo cáo | Thực tế tại thời điểm đối chiếu |
| --- | --- | --- |
| 4. Luồng sự kiện đồng bộ runtime phát ra từ Inventory Core | Đã xong | Không có bảng sự kiện, không có dispatcher, không có route đọc sự kiện. Sync Center chỉ đọc fixture TypeScript. |
| 5. Retry, lỗi và lệch dữ liệu; đưa dữ liệu runtime vào Sync Center | Đã xong; thay dữ liệu mô phỏng | Không có cơ chế retry, không có dead-letter, không có phát hiện lệch. Màn Sync Center vẫn hiển thị `fixture events`. |
| 6. Lớp trung gian gọi mô hình (AI provider adapter) | Đã xong lớp adapter | Không có package gọi provider, không có route dự báo. `/api/v1/ai/recommendations` không hề tồn tại. |
| 8. Chuyển hướng mô hình AI sang mô hình tự host | Đã xong | Không có mô hình tự host, không có hạ tầng suy luận, không có bằng chứng chạy. Vẫn bị chặn bởi điều kiện cấp quyền. |

Hai hạng mục còn lại trong nhóm bốn (1, 2, 3) là phần đã có thật từ trước và giữ nguyên kết luận.

## Nguyên tắc đã áp dụng

Báo cáo 11/10 là một tài liệu đã theo dõi theo thời gian; nhóm **không sửa lại lịch sử**. Thay
vào vậy, tài liệu này ghi lại khoảng cách giữa khai báo và bằng chứng, và trạng thái mới được
đối chiếu lại ở mục dưới.

## Trạng thái sau khi bổ sung (đã kiểm chứng bằng chạy thật)

| Hạng mục | Trạng thái mới | Bằng chứng |
| --- | --- | --- |
| 4. Luồng sự kiện đồng bộ runtime | **Đã xong, có kiểm chứng** | `apps/api/internal/modules/syncing`, `db/migrations/00016_sync_outbox.sql`. `scripts/smoke-sync.mjs` PASS trên API đang chạy: sự kiện ghi trong cùng transaction với thay đổi tồn, dispatcher fan-out tới hai kênh. |
| 5. Retry, lỗi, lệch dữ liệu; Sync Center | **Đã xong, có kiểm chứng** | Cùng smoke: một kênh lỗi vận chuyển được thử lại theo backoff, một kênh từ chối bị đưa vào dead-letter, và `channel_listings` phát hiện lệch giữa tồn core, tồn đã gửi và tồn kênh báo lại. Sync Center đọc `/api/v1/sync-events`. |
| 6. Lớp trung gian gọi mô hình AI | **Đã xong ở mức lớp adapter, chưa có provider** | `apps/api/internal/modules/ai`: `HTTPProvider` gọi endpoint tương thích OpenAI, kiểm tra dải dự báo, từ chối phản hồi không dùng được. Route `/api/v1/ai/recommendations`. Test dùng stub server thật. **Chưa có quyền provider nên `ready` vẫn `false`.** |
| 7. Giao diện lựa chọn mô hình theo tính năng | **Chưa làm** | Màn AI hiện đọc nhu cầu quan sát từ API. Chưa có registry chọn mô hình theo tính năng; phần "Models" vẫn là fixture. Ghi rõ để không bị hiểu là xong. |
| 8. Mô hình AI tự host | **Vẫn bị chặn** | Không có hạ tầng, không có trọng số, không có bằng chứng chạy. Điều kiện ngoài chưa được đáp ứng. |
| 9. Channel Adapter trên sandbox | **Vẫn bị chặn; đã có simulator thay thế** | `scripts/smoke-sync.mjs` chứng minh đường giao tới *kênh mô phỏng* chạy đúng. Chưa có bất kỳ request nào tới nền tảng thật. Issue #2 vẫn chưa có quyền. |
| 10. Kiểm thử Web/Android, bằng chứng chạy thật | **Một phần** | Playwright 34/34 xanh trên desktop 1440×900 và mobile 390×844; 5 script smoke PASS; `go test -race -tags=integration ./...` xanh 17 package; 301 test Vitest. **Chưa có bản build native Android/iOS** vì máy là Linux. |

## Bổ sung sau đối chiếu (13/10/2026)

Ngoài bốn hạng mục trên, hai khoảng trống còn lại trong phạm vi đã triển khai cũng đã đóng và có
bằng chứng:

| Việc | Bằng chứng |
|---|---|
| Nhập danh mục bằng CSV | `POST /api/v1/products/import`, migration `00018_product_import`. `dry_run` mặc định **true**. Một dòng bị từ chối thì **cả tệp không được ghi**. Sản phẩm mới luôn vào `draft`; biến thể nhập vào không có số tồn. `scripts/smoke-import.mjs` PASS |
| Cập nhật biến thể (SKU, màu, kích cỡ, cờ active) | `PATCH /api/v1/products/{productId}/variants/{variantId}`, migration `00017_variant_update`, `variant_update_audit`. `scripts/smoke-variants.mjs` PASS: đổi SKU không có lý do → 400, đổi màu không cần lý do → 200, `on_hand` đứng yên qua lúc sửa catalogue, replay trả về response đã lưu, key tái sử dụng với nội dung khác → 409, SKU trùng → 409 |
| Giao diện lựa chọn mô hình theo tính năng AI | **Đã xong, có kiểm chứng.** `GET /api/v1/ai/features` đọc cấu hình thật (`AI_MODEL_<TÍNH NĂNG>`, `AI_MODELS_<TÍNH NĂNG>`). Tính năng chưa cấu hình trả `ready=false` và **mảng ứng viên rỗng**, nên UI không vẽ dropdown — một danh sách mô hình mà backend sẽ không gọi trông giống hệ thống đã cấu hình xong. `scripts/smoke-analytics.mjs` kiểm tra điều này |

## Bốn lỗi thật phát hiện khi chạy, không phải khi đọc

Những lỗi dưới đây đều lọt qua kiểm tra bằng mắt và qua phần lớn test, chỉ lộ ra khi chạy
stack thật. Chúng được ghi lại vì bằng chứng "test xanh" là loại bằng chứng yếu hơn "chạy được".

1. **`ai_ready` trả về `true` khi không có provider.** `NewHTTPProviderFromEnv()` trả về
   `*HTTPProvider` nil, đưa vào tham số kiểu interface tạo ra interface **không nil chứa con
   trỏ nil**. `provider != nil` vì vậy đúng, cờ trạng thái bật lên, và mọi lời gọi qua nó sẽ
   panic. Sửa bằng kiểm tra typed-nil trong `NewService`; có test hồi quy.
2. **Chuỗi ngày trong báo cáo lệch một ngày và mất ngày cuối.** `date_trunc('day', timestamptz)`
   cắt theo **timezone của session**. Trên kết nối `+08`, chuỗi bắt đầu lúc 00:00 giờ địa
   phương, nhãn UTC lùi một ngày, và ngày cuối của cửa sổ rơi ra ngoài. Sửa bằng cách bước
   đúng `interval '1 day'` từ mốc đã là tròn ngày UTC.
3. **`average_order_value_minor` không có trong JSON.** Trường được khai trong hợp đồng
   OpenAPI và trong kiểu TypeScript nhưng thẻ json không được gắn vào cấu trúc Go. Kiểm tra
   hợp đồng không bắt được vì hợp đồng đúng — cấu trúc Go sai. Bổ sung kiểm tra phản hồi.
4. **`check:secrets` không chạy được.** Script dùng `git ls-files`, mà bản sao làm việc này
   không có `.git`. Cổng chặn không chạy không phải là cổng chặn. Bổ sung duyệt cây thư mục với
   **cùng chính sách**, không nới lỏng quy tắc.

## Việc còn bị chặn bởi điều kiện bên ngoài

| Việc | Điều kiện | Bằng chứng hiện tại |
| --- | --- | --- |
| Tích hợp marketplace thật | Quyền Development Shop/Sandbox (Issue #2) | `marketplace_connected: false`. Chưa có request nào rời khỏi máy. |
| Dự báo từ mô hình | Quyền truy cập nhà cung cấp | `ai_ready: false`, `reason: no_ai_provider_configured`. |
| Mô hình tự host | Hạ tầng suy luận và trọng số | Chưa có. |
| Bản build native iOS | macOS + Xcode | Máy hiện tại là Linux. |
| Bản build native Android | Android SDK/Gradle | `npm run mobile:verify` chưa chạy được ở đây. |
| Xác thực và RBAC | Chưa có trong phạm vi đã triển khai | Các route ghi bị chặn ở `APP_ENV=production` thay vì bằng phân quyền. Chưa tính là xong. |

## Cách kiểm chứng lại từ đầu

```bash
# Backend trên PostgreSQL thật
cd apps/api && APP_ENV=test go test -race -tags=integration -count=1 ./...

# Frontend
cd apps/seller && npm run typecheck && npm test && npm run build

# Hợp đồng, sinh client, quét bí mật
npm run validate:contracts && npm run api:generate && npm run check:secrets

# Luồng ghi thật (API phải đang chạy)
ALLOW_INVENTORY_WRITES=1 node scripts/smoke-reservations.mjs
ALLOW_INVENTORY_WRITES=1 node scripts/smoke-orders.mjs
node scripts/smoke-sync.mjs
node scripts/smoke-analytics.mjs
```

Mọi dòng trạng thái trong tài liệu này đều ứng với một lệnh trong danh sách trên. Hạng mục nào
không có lệnh tương ứng thì không được ghi là đã xong.