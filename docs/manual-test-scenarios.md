# KỊCH BẢN KIỂM THỬ TRỰC TIẾP TRÊN TRÌNH DUYỆT (Manual Browser UAT)

Mục tiêu: tự tay bấm trên giao diện Seller App để xác nhận ứng dụng **hoạt động đúng, không lỗi, và các nghiệp vụ diễn ra đúng** (tồn kho, đơn hàng, nhập hàng được ghi xuống PostgreSQL).

- Áp dụng cho môi trường Docker Compose đang chạy tại `http://localhost:5173`.
- Mỗi ca kiểm thử có **Mã / Mục tiêu / Điều kiện / Bước / Kết quả mong đợi**.
- Ghi lại **PASS / FAIL** kèm ảnh chụp màn hình cho mỗi ca. Ghi chú thêm khi có cảnh báo ở Console (F12) hoặc request đỏ ở tab Network.

---

## 0. CHUẨN BỊ TRƯỚC KHI TEST

### 0.1 Kiểm tra môi trường đang chạy

| Bước | Thao tác | Kết quả mong đợi |
|---|---|---|
| 0.1.1 | Mở `http://localhost:8080/health/live` | Trả JSON `status: ok` |
| 0.1.2 | Mở `http://localhost:8080/health/ready` | Trả JSON `status: ready` |
| 0.1.3 | Mở `http://localhost:8080/api/v1/system` | `receiving_available: true`, `orders_available: true`, `inventory_read_available: true`, `service: datt-api` |
| 0.1.4 | Mở `http://localhost:5173` | Hiện màn hình **Đăng nhập**, không hiện dữ liệu bán hàng khi chưa đăng nhập |

> Nếu 0.1.x lỗi → chạy `docker compose up -d` và xem mục **7. Khắc phục sự cố**.

### 0.2 Chuẩn bị tab trình duyệt

1. Mở `http://localhost:5173` trên Chrome/Edge.
2. Nhấn **F12** → chọn tab **Network**, đánh dấu **Preserve log**.
3. Giữ Console đang mở để bắt lỗi JavaScript.

### 0.3 Tài khoản dùng cho test

| Vai trò | Email | Mật khẩu | Ghi chú |
|---|---|---|---|
| **ADMIN** | `admin@example.test` | `test-password-123456` | Có toàn quyền kể cả *Điều chỉnh tồn* |
| **STAFF** | `staff@example.test` | `staff-test-password-123` | Không thấy nút *Điều chỉnh tồn*; API chặn 403 |

Tạo lại nếu thiếu (chạy trong terminal):

```
docker compose run --rm -e AUTH_PASSWORD=test-password-123456 dbtools create-user admin@example.test ADMIN
docker compose run --rm -e AUTH_PASSWORD=staff-test-password-123 dbtools create-user staff@example.test STAFF
```

### 0.4 Dữ liệu mẫu (seed) dùng cho test

Sản phẩm: **Running Shoe 001** (danh mục `FOOTWEAR`, trạng thái `active`).

| SKU | Tồn kho hiện tại (`on_hand`) |
|---|---|
| `SHOE-001-BLK-41` | 5 |
| `SHOE-001-BLK-42` | 24 |
| `SHOE-001-WHT-41` | 7 |
| `SHOE-001-WHT-42` | 3 |

> Số tồn trên **thay đổi** sau mỗi lần test bán/nhập. Muốn đưa về chuẩn `5 / 10 / 7 / 3` chạy:
> `docker compose run --rm dbtools reset-demo-stock --confirm-destructive`
> (Lưu ý: thao tác này **hủy toàn bộ đang giữ chỗ**, chỉ chạy khi không có đơn đang giữ.)

---

## 1. ĐĂNG NHẬP & QUẢN LÝ PHIÊN

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-AUTH-01** | Truy cập `http://localhost:5173/inventory` khi **chưa đăng nhập** | Bị chuyển hướng về `/login?next=/inventory`, không thấy dữ liệu kho |
| **TC-AUTH-02** | Nhập email đúng, **sai** mật khẩu → Đăng nhập | Hiện thông báo lỗi chung kiểu *"Thông tin đăng nhập không hợp lệ"*; **không** lộ email sai ở đâu; request `POST /api/v1/auth/login` trả **401** |
| **TC-AUTH-03** | Bấm chip nhanh `device.admin@example.test` | Ô Email được điền sẵn; **ô mật khẩu vẫn bắt buộc nhập tay** (chip chỉ điền email) |
| **TC-AUTH-04** | Đăng nhập `admin@example.test` / `test-password-123456` | Vào được `/inventory` (trang đã yêu cầu `next`); tab Network thấy cookie HttpOnly `datt_session` được Set-Cookie |
| **TC-AUTH-05** | Nhấn **Hiện mật khẩu** | Chuyển văn bản rõ ↔ che |
| **TC-AUTH-06** | Sau khi đăng nhập, **F5** (tải lại trang) | Vẫn đăng nhập, **không** đá về trang login |
| **TC-AUTH-07** | Mở tab mới → truy cập `http://localhost:5173/orders` | Vào thẳng Đơn hàng, không cần đăng nhập lại |
| **TC-AUTH-08** | Bấm **Đăng xuất** ở góc phải header | Về `/login`; truy cập lại `/orders` bằng tab cũ → bị đá về login (phiên đã thu hồi) |
| **TC-AUTH-09** | Sai đường dẫn `http://localhost:5173/khong-ton-tai` | Hiện trang *Không tìm thấy* có nút *Về Tổng quan* |

---

## 2. TỔNG QUAN (DASHBOARD)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-DASH-01** | Đăng nhập ADMIN → bấm **Tổng quan** | Khu vực *Sức khỏe hệ thống* hiển thị trạng thái **thật** khớp `/api/v1/system` (API/DB lên màu) |
| **TC-DASH-02** | Bấm nút **Kiểm tra lại** (refresh) | Request `GET /api/v1/system` chạy lại, panel cập nhật, không báo lỗi |
| **TC-DASH-03** | Đọc các thẻ KPI, biểu đồ doanh thu, bảng sync gần đây | Có ghi chú ranh giới **"Dữ liệu mẫu"** — đây là dữ liệu fixture, **không** phải dữ liệu thật; không được coi là bug |
| **TC-DASH-04** | Bấm link *Sản phẩm* / *Kho* trong dashboard | Chuyển đúng đến `/products` và `/inventory` |

---

## 3. SẢN PHẨM

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-PROD-01** | Bấm **Sản phẩm** → gõ `Running` vào ô tìm kiếm | Frontend gửi `q=Running` cho Go API; kết quả được tìm trên toàn catalogue, không chỉ 50 dòng đang tải |
| **TC-PROD-02** | Chọn trạng thái/danh mục rồi bấm **Đặt lại bộ lọc** | Query, cursor, selection được reset; danh sách trang đầu trở lại và request cũ không ghi đè kết quả mới |
| **TC-PROD-03** | Bấm chuyển chế độ **Lưới / Bảng** trong dữ liệu API | Nội dung thật đổi giữa bảng desktop và card/grid responsive; không hiển thị toggle nếu view không khả dụng |
| **TC-PROD-04** | Bấm một dòng sản phẩm → mở chi tiết | Chi tiết đọc `GET /api/v1/products/{id}`; metadata, master SKU, variants và bốn totals khớp API; không thay bằng fixture khi 400/404/503 |
| **TC-PROD-05** | Ở tab Variant, bấm **copy SKU** trên `SHOE-001-BLK-42` | SKU được copy vào clipboard |
| **TC-PROD-06** | Bấm **Tra cứu tồn** trên một variant | Mở `/inventory?sku=SHOE-001-BLK-42` và nhảy đúng SKU đó |
| **TC-PROD-07** | Với vai trò **ADMIN**, đổi trạng thái sản phẩm ở *Product Lifecycle* | Chỉ edge backend cho phép được hiển thị; `out_of_stock` bị khóa khi ATS > 0; request ghi dùng idempotency key và refresh lại trạng thái canonical |
| **TC-PROD-08** | Với capability catalog write bật, dùng **Thêm sản phẩm** | Form validate name/SKU/variant; POST tạo product `draft`, `is_active=false`, balance zero; trùng identity trả conflict, không ghi partial |
| **TC-PROD-09** | Mở **Nhập sản phẩm**, dán CSV | Phải chạy dry-run trước; lỗi nêu số dòng; commit bị khóa nếu có lỗi; commit thành công refresh list và retry cùng key không tạo audit trùng |
| **TC-PROD-10** | Mở **Xuất CSV** và chọn toàn bộ/đang lọc/đã chọn | CSV UTF-8 BOM, header public; phạm vi toàn bộ/đang lọc đi hết server pagination, không âm thầm chỉ xuất 50 dòng |
| **TC-PROD-11** | Với STAFF hoặc deployment read-only, mở Products | Không có thao tác ghi khả dụng; UI hiển thị lý do capability/RBAC, không mở route ghi để làm test pass |
| **TC-PROD-12** | Mở `http://localhost:5173/products?demo=empty` | Hiện trạng thái **trống** đúng kiểu (không có dữ liệu) |
| **TC-PROD-13** | Mở `http://localhost:5173/products?demo=error` | Hiện trạng thái **lỗi + nút Thử lại**, không trắng màn hình, không crash |
| **TC-PROD-09** | Mở `http://localhost:5173/products?demo=empty` | Hiện trạng thái **trống** đúng kiểu (không có dữ liệu) |
| **TC-PROD-10** | Mở `http://localhost:5173/products?demo=error` | Hiện trạng thái **lỗi + nút Thử lại**, không trắng màn hình, không crash |

---

## 4. KHO (INVENTORY)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-INV-01** | Bấm **Kho** | Hiện 4 SKU; kiểm tra khớp bảng tồn ở mục 0.4 |
| **TC-INV-02** | Bấm nút lọc nhanh **Sắp hết hàng** / **Hết hàng** | Danh sách lọc đúng theo ngưỡng; **Hết hàng** chỉ hiện SKU tồn = 0 |
| **TC-INV-03** | Gõ `SHOE-001` vào ô tìm kiếm + bấm **Tra** ở bộ lọc SKU | Lọc đúng các SKU bắt đầu bằng SHOE-001 |
| **TC-INV-04** | Bấm **Nhập hàng** ở header trang Kho | Chuyển đúng sang `/receipts` |
| **TC-INV-05** | Mở chi tiết `/inventory/SHOE-001-BLK-42` | 4 chỉ số anchor (**Tồn / Đang giữ / Safety buffer / Có thể bán**) khớp nhau: `available = on_hand − reserved − safety_buffer` |
| **TC-INV-06** | Bấm **Làm mới** ở *Movement timeline* | Timeline nạp lại, không lỗi |
| **TC-INV-07** | **(ADMIN)** Bấm **Điều chỉnh tồn** → chọn *Tăng*, số lượng `2`, lý do `Nhập thêm hàng thử` → xác nhận | Request `POST /api/v1/inventory/adjust` trả **200**; tồn tăng đúng 2; mục *Ledger* ghi lại thay đổi kèm lý do |
| **TC-INV-08** | **(ADMIN)** Thử *Giảm* nhiều hơn tồn hiện có | Bị chặn, hiện thông báo kiểu *"Không thể giảm tồn kho"*, **không** ghi ledger |
| **TC-INV-09** | **(STAFF)** Mở cùng trang chi tiết | **Không thấy** nút *Điều chỉnh tồn* (chỉ ADMIN có) |
| **TC-INV-10** | Ở mục *Hold ledger*, nhập mã đơn đang giữ → bấm **Tra** rồi thử **Giải phóng** | Hold được giải phóng, `reserved` giảm, ATS tăng tương ứng |

---

## 5. NHẬP HÀNG (Nghiệp vụ chính — bắt buộc test đầy đủ)

Dùng SKU `SHOE-001-BLK-41` (tồn 5) để dễ quan sát.

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-RCV-01** | Bấm **Nhập hàng** → bấm **Tạo phiếu nhập mới** | Mở `/receipts/new` với form: tên nhà cung cấp, số tham chiếu, ghi chú, khu *Thêm SKU* |
| **TC-RCV-02** | Chưa nhập gì → quan sát nút **Lưu phiếu nhập (DRAFT)** | Nút **bị vô hiệu** cho đến khi có tên nhà cung cấp **và** ít nhất 1 dòng SKU hợp lệ |
| **TC-RCV-03** | Nhập: Nhà cung cấp = `Nike Global Logistics`, Số tham chiếu = `INV-2026-9988`; chọn SKU `SHOE-001-BLK-41`, số lượng kỳ vọng `8`; bấm **Thêm SKU** thêm dòng thứ 2 (`SHOE-001-WHT-42`, kỳ vọng `3`); bấm **Lưu phiếu nhập (DRAFT)** | Tạo phiếu thành công, chuyển sang chi tiết phiếu; mã phiếu dạng `REC-YYYYMMDD-XXXX`; trạng thái **Bản nháp (DRAFT)** |
| **TC-RCV-04** | **Quan trọng:** kiểm tra tồn kho ngay sau khi tạo phiếu nháp | Tồn **KHÔNG thay đổi** (vẫn 5 và 3). Đây là quy tắc: phiếu nháp không được chạm tồn |
| **TC-RCV-05** | Ở chi tiết phiếu, điền dòng đầu: **Chấp nhận = 4**, **Từ chối = 1**, lý do từ chối = `Hộp bị rách`; bấm **Xác nhận nhận hàng và cập nhật tồn kho** | Request `POST /api/v1/receipts/{id}/receive` trả **200**; hiện thông báo *"Đã xác nhận nhận hàng thành công và cập nhật tồn kho PostgreSQL!"*; phiếu chuyển sang **Nhận một phần** |
| **TC-RCV-06** | Kiểm tra tồn `SHOE-001-BLK-41` ở tab Kho | Tăng **đúng +4** (từ 5 → 9), **không** +5. Hàng từ chối **không** làm tăng tồn |
| **TC-RCV-07** | Ở dòng thứ 2 điền **Từ chối > 0 nhưng để trống lý do** → bấm xác nhận | Bị chặn, hiện thông báo *"Vui lòng ghi rõ lý do từ chối cho SKU …"* |
| **TC-RCV-08** | Hoàn tất nhận nốt số còn lại (chấp nhận hết phần còn thiếu) | Phiếu chuyển sang **Đã hoàn tất (RECEIVED)**; tổng đã nhận = tổng kỳ vọng |
| **TC-RCV-09** | **Kiểm tra idempotency:** ở Network tab, chọn lại request receive trước đó → **Copy as fetch** và gửi lại **cùng Idempotency-Key** | Server trả về đúng kết quả cũ, **tồn kho KHÔNG bị cộng thêm lần nữa** |
| **TC-RCV-10** | Xem mục **Lịch sử sự kiện (audit)** của phiếu | Đủ các batch, mỗi batch ghi: số batch, **email người thực hiện**, ghi chú, và dòng *"Tồn trước → Tồn sau"* cho từng SKU |
| **TC-RCV-11** | Tạo một phiếu nháp khác → bấm **Hủy phiếu** → nhập lý do → xác nhận | Phiếu chuyển sang **Đã hủy**; **tồn kho không đổi** |
| **TC-RCV-12** | Về `/receipts`, lần lượt bấm các tab trạng thái **Tất cả / Bản nháp / Nhận một phần / Đã hoàn tất / Đã hủy** | Mỗi tab chỉ hiện đúng phiếu có trạng thái đó; thanh tìm kiếm lọc theo mã phiếu/nhà cung cấp hoạt động |

---

## 6. ĐƠN HÀNG (ORDERS)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-ORD-01** | Bấm **Đơn hàng** | Hiện danh sách đơn; tab trạng thái khớp ngữ nghĩa API: `placed / confirmed / packed / shipped / delivered / cancelled` |
| **TC-ORD-02** | Tạo một đơn mới bằng POS (mục 7) rồi mở chi tiết đơn đó | Trạng thái đầu là **placed**; các nút vòng đời đúng |
| **TC-ORD-03** | Bấm **Xác nhận đơn** | Trạng thái → `confirmed`; request `PATCH /api/v1/orders/{id}` trả **200** |
| **TC-ORD-04** | Bấm **Đóng gói** → **Gửi hàng** → **Đã giao** | Trạng thái lần lượt `packed` → `shipped` → `delivered`; khi `delivered` **không còn** nút hành động nào (trạng thái kết thúc) |
| **TC-ORD-05** | Tạo đơn thứ hai (đơn `placed`), bấm **Hủy đơn và trả tồn** khi **chưa** nhập lý do | Nút bị khóa cho đến khi gõ lý do |
| **TC-ORD-06** | Nhập lý do `Khách đổi ý` → xác nhận hủy | Đơn chuyển `cancelled`; **tồn kho được cộng lại** đúng số lượng đã trừ lúc bán |
| **TC-ORD-07** | Mở đơn ở trạng thái `confirmed`, kiểm tra | Có nút hủy; hủy được từ `placed/confirmed/packed`, **không** hủy được khi đã `delivered` |
| **TC-ORD-08** | Bấm ô tìm kiếm mã đơn / SKU / khách hàng | Lọc đúng đơn; nút **Xuất CSV** và **Batch fulfill** hiện mờ (chưa có API) |

---

## 7. POS (Bán tại quầy)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-POS-01** | Bấm **POS** | Catalog chỉ hiện SKU **còn hàng bán được**; ô tìm kiếm và lọc danh mục hoạt động |
| **TC-POS-02** | Bấm **+** trên một sản phẩm 2 lần | Giỏ hàng có 2 sản phẩm; tổng tiền tăng đúng |
| **TC-POS-03** | Dùng nút **+/−** đổi số lượng, bấm biểu tượng xóa để xóa một dòng | Tổng tiền cập nhật tức thì |
| **TC-POS-04** | Nhập voucher `WELCOME-INSTORE` → bấm **APPLY** | Hiện nhãn **−150.000₫ · VIP Welcome In-Store**; tổng giảm 150.000₫. Nhập voucher sai → không được áp |
| **TC-POS-05** | Bấm **Xác nhận bán (F9)** | Tạo đơn thành công; hiện nút **Xem trong Đơn hàng** |
| **TC-POS-06** | Kiểm tra tồn kho SKU vừa bán ở trang **Kho** | Tồn **giảm đúng** số lượng đã bán; **reserved** không tăng (bán thẳng, không giữ chỗ) |
| **TC-POS-07** | Bấm **Xóa giỏ** / **Hủy đơn** | Giỏ hàng về rỗng, không tạo đơn nào |
| **TC-POS-08** | Chuyển tab mô phỏng *Xung đột tồn kho đồng thời* → bấm **Tự điều chỉnh số lượng** | Không crash; hiện cảnh báo đúng ngữ cảnh mô phỏng |

---

## 8. KÊNH BÁN (CHANNELS)

Database đã seed 3 kênh: `shop-a` (Simulator A, `simulated`), `shop-b` (Simulator B, `simulated`), `web` (Seller Web Storefront, `sandbox`), kèm 4 dòng mapping.

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-CHN-01** | Bấm **Kênh bán** | Liệt kê đủ **3 kênh thật** (không phải "Dữ liệu mẫu"); mỗi kênh có badge kết nối và môi trường (`simulated` / `sandbox`) |
| **TC-CHN-02** | Gõ `Simulator` vào ô tìm kiếm | Lọc đúng `shop-a` và `shop-b` |
| **TC-CHN-03** | Mở chi tiết `shop-a` | Hiện **sổ mapping**: External ID / SKU kênh / SKU chuẩn; ô tìm kiếm mapping hoạt động |
| **TC-CHN-04** | Bấm **Yêu cầu sync** trên `shop-a` | Request được chấp nhận (kênh `simulated` nhận đẩy). Lặp lại trên kênh `web` → phải thấy dispatcher **từ chối** vì không có credential (đúng hành vi) |
| **TC-CHN-05** | Quan sát các nút **Kết nối kênh / Thêm endpoint / Probe webhooks / Reauthorize** | Hiện mờ (chưa có API) — **không phải bug** |

---

## 9. ĐỒNG BỘ (SYNC)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-SYNC-01** | Bấm **Đồng bộ** | Hiện 4 khu: Overview / Activity / Errors / Reconciliation; **không** hiện badge "Dữ liệu mẫu" |
| **TC-SYNC-02** | Bấm **Refresh capability** | Nạp lại dữ liệu, không lỗi |
| **TC-SYNC-03** | Thực hiện một thao tác tạo sự kiện (nhận hàng hoặc bán POS) rồi quan sát bảng Activity | Sự kiện mới xuất hiện; bấm một dòng để **inspect** chi tiết event |
| **TC-SYNC-04** | Quan sát các nút **Export logs / Global resync / Retry selected / Force push ATS** | Hiện mờ (chưa có API) — **không phải bug** |

---

## 10. BÁO CÁO (REPORTS)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-RPT-01** | Bấm **Báo cáo** | Hiện Overview / Sales / Inventory / Channels |
| **TC-RPT-02** | Chuyển kỳ báo cáo **7 ngày / 30 ngày / 90 ngày** | Dữ liệu nạp lại theo kỳ; request `GET /api/v1/reports/summary?period=…` |
| **TC-RPT-03** | Ở khu Inventory, bấm một dòng SKU | Chuyển đúng sang `/inventory?sku=…` |
| **TC-RPT-04** | Chọn bộ lọc theo **danh mục / kênh** rồi **Reset evidence scope** | Bộ lọc áp dụng và reset hoạt động; số liệu nhất quán với dữ liệu đã ghi |
| **TC-RPT-05** | Quan sát các nút **Export CSV / Export view / Schedule report / Download audit package** | Hiện mờ (chưa có API) — **không phải bug** |

---

## 11. AI

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-AI-01** | Bấm **AI** | Hiện 3 tab: Recommendations / Model registry / Fallback & guardrails |
| **TC-AI-02** | Đọc khu dự báo | Hiện thông báo **chưa có AI provider** (`ai_ready: false`) và dự báo **rỗng** — đây là hành vi đúng, không phải lỗi |
| **TC-AI-03** | Bấm **Review detail** trên một khuyến nghị | Mở `/ai/{id}` với reasoning, điểm số, nguồn mô hình, evidence bundle |
| **TC-AI-04** | Quan sát **Dismiss / Keep current / Apply recommendation** | Hiện mờ (chưa có API) — **không phải bug** |

---

## 12. CÀI ĐẶT (SETTINGS)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-SET-01** | Bấm **Cài đặt** | Hiện 5 khu: Store / Warehouse / Access / Preferences / System |
| **TC-SET-02** | Bấm **Refresh runtime** và **Refresh** ở khu System | Nạp lại `/api/v1/system`, hiện bằng chứng runtime thật |
| **TC-SET-03** | Thay đổi ô trong Store rồi bấm **Save changes** | Hiện mờ / cảnh báo *"Không có persistence endpoint"* — **không phải bug** |
| **TC-SET-04** | Xem khu **Access** | Danh sách thành viên là **fixture** (có ghi chú ranh giới); **Edit role** mờ |

---

## 13. KIỂM THỬ TRẠNG THÁI GIAO DIỆN BUỘC (mock states)

Mỗi trang bán hàng hỗ trợ ép trạng thái bằng query string. Test trên: `/`, `/products`, `/inventory`, `/receipts`, `/orders`, `/pos`, `/channels`, `/sync`, `/reports`, `/ai`, `/settings`.

| Mã | URL mẫu | Kết quả mong đợi |
|---|---|---|
| **TC-UI-01** | `/products?demo=loading` | Hiện skeleton/spinner, **không** nhấp nháy trắng màn hình |
| **TC-UI-02** | `/products?demo=empty` | Hiện trạng thái rỗng kèm lời dẫn, không lỗi |
| **TC-UI-03** | `/products?demo=error` | Hiện trạng thái lỗi + nút **Thử lại**, không crash, Console không có lỗi đỏ |
| **TC-UI-04** | Gỡ tham số `demo` (mặc định) | Trở về dữ liệu bình thường |
| **TC-UI-05** | Tắt mạng (DevTools → Network → Offline) rồi bấm **Kiểm tra lại** trên Dashboard | Hiện trạng thái mất kết nối có kiểm soát, không treo spinner vĩnh viễn |

---

## 14. KIỂM THỬ RESPONSIVE (Điện thoại vs Máy tính)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-RESP-01** | DevTools → chọn thiết bị **iPhone 390×844** → duyệt qua Tổng quan, Sản phẩm, Kho, Nhập hàng, Đơn hàng | **Không có thanh cuộn ngang**; nội dung không bị cắt; nút bấm đủ lớn để chạm |
| **TC-RESP-02** | Ở mobile, kiểm tra thanh điều hướng đáy | Hiện 4 mục đầu (Tổng quan / Sản phẩm / Kho / Nhập hàng) + nút **Thêm** mở popup chứa các mục còn lại |
| **TC-RESP-03** | Bấm **Thêm** → chọn **Báo cáo** | Đúng trang Báo cáo; mục đang chọn được tô sáng |
| **TC-RESP-04** | Về máy tính **1440×900** → kiểm tra sidebar | Hiện đủ 11 mục; không bị tràn chữ, không nhảy dòng lung tung |

---

## 15. KIỂM THỬ AN NINH & PHÂN QUYỀN (Bắt buộc)

| Mã | Bước thao tác | Kết quả mong đợi |
|---|---|---|
| **TC-SEC-01** | Đăng nhập **STAFF** → mở DevTools Console → chạy fetch `POST /api/v1/inventory/adjust` | Trả **403** (server chặn, không chỉ ẩn nút ở UI) |
| **TC-SEC-02** | **STAFF** thử `PATCH /api/v1/products/{id}` qua Console | Trả **403** |
| **TC-SEC-03** | **ADMIN** gửi request ghi (vd. nhận hàng) **không** kèm CSRF token | Trả **403** (chống CSRF hoạt động) |
| **TC-SEC-04** | **ADMIN** gửi request ghi với `Origin` lạ (`https://evil.example`) | Trả **403** `ORIGIN_NOT_ALLOWED` |
| **TC-SEC-05** | Đăng xuất rồi dùng Console gọi `GET /api/v1/receipts` | Trả **401** |
| **TC-SEC-06** | Mở tab đăng nhập, đăng nhập `admin@example.test`, rồi ở tab thứ hai (đã đăng nhập) bấm **Đăng xuất** → quay lại tab thứ nhất thao tác | Bị đá về login (phiên đã thu hồi phía server) |

---

## 16. CHECKLIST NHANH TRƯỚC DEMO (5 phút)

- [ ] `/health/ready` trả `ready`
- [ ] Đăng nhập ADMIN trôi chảy
- [ ] Dashboard hiện sức khỏe hệ thống **thật**
- [ ] Tồn kho khớp số liệu DB
- [ ] Tạo phiếu nhập → nhận hàng → **tồn tăng đúng số lượng chấp nhận**
- [ ] Bán POS → **tồn giảm đúng**
- [ ] Hủy đơn → **tồn được cộng lại**
- [ ] Console F12 **không có lỗi đỏ** ở các trang chính
- [ ] Không có thanh cuộn ngang trên mobile 390px
- [ ] STAFF không thấy *Điều chỉnh tồn*

---

## 16.1. EVIDENCE PRODUCTS

Evidence tự động phải ghi lại command, commit SHA, database test và kết quả; số lượng test không thay thế log/artifact.

| Lát cắt | Command/evidence tối thiểu | Trạng thái local hiện tại |
|---|---|---|
| Frontend Products | `npm test -- --run src/features/products` và `npm run build` trong `apps/seller` | Đã có unit/component evidence; build PASS |
| Backend Products | `APP_ENV=test go test -tags=integration -count=1 -timeout=5m ./internal/modules/products` | PASS trên PostgreSQL test database |
| Go formatting | `gofmt -l .` trong `apps/api` | PASS sau khi format `orderload/service_integration_test.go` |
| Playwright write flows | Admin/Staff credentials, PostgreSQL test DB, report HTML và trace | Chưa có credentials/artifact trong workspace; không đánh dấu E2E PASS |
| CI | GitHub Actions run URL và artifact của commit nghiệm thu | Chưa xác nhận từ local; `gh`/run evidence cần được cung cấp hoặc chạy trên GitHub |

Không dùng volume dữ liệu development hoặc fixture để chứng minh thao tác ghi thật. Các case import/create/lifecycle phải chạy trong test environment được phép và lưu response/audit/refresh evidence.

---

## 17. KHẮC PHỤC SỰ CỐ THƯỜNG GẶP

| Triệu chứng | Nguyên nhân | Cách xử lý |
|---|---|---|
| Login trả **403** | Sai Origin | Dùng `http://localhost:5173` hoặc `http://127.0.0.1:5173`, **không** dùng origin khác |
| Đăng nhập báo sai thông tin | Sai mật khẩu hoặc tài khoản chưa tạo | Xem mục **0.3** để tạo lại tài khoản |
| Trang hiện badge **"Dữ liệu mẫu"** | API lỗi → UI tự rơi về fixture | Xem tab Network, mở `http://localhost:8080/api/v1/system` để xác nhận API sống |
| Container `api` unhealthy | Log lỗi cấu hình DB | `docker compose logs api` |
| Muốn reset tồn kho demo | — | `docker compose run --rm dbtools reset-demo-stock --confirm-destructive` |
| Muốn reset hoàn toàn (xóa sạch dữ liệu) | — | `docker compose down -v` rồi `docker compose up -d`, sau đó chạy lại mục **0** (seed + tạo tài khoản) |
| Trang Kênh bán / Đồng bộ hiện "Dữ liệu mẫu" | Channel/sync chưa được seed | `docker compose run --rm dbtools seed-channels` |

### Ghi chép: lỗi migration trùng số 00016 (đã sửa)

Trước đây repo có **hai file migration cùng số 00016**: `00016_channels_and_listings.sql` và `00016_goods_receiving.sql`. Goose chỉ áp được một file cho phiên bản 16, dẫn tới bảng của Kênh bán và Sync không được tạo và các migration 00017–00019 không chạy.

Đã sửa:

1. Đổi tên `00016_goods_receiving.sql` → **`00020_goods_receiving.sql`** để thứ tự là: 00016 (channels) → 00017 (sync) → 00018 (variant) → 00019 (import) → 00020 (nhập hàng).
2. Trong `00020_goods_receiving.sql`, constraint `inventory_commands_operation_check` được viết lại thành **union** (thêm `variant_update` vốn bị file này bỏ sót), kèm chú giải yêu cầu mọi lần sửa constraint này sau đó phải giữ nguyên union.
3. Bổ sung `product_status`, `variant_update`, `receipt_create`, `receipt_receive`, `receipt_cancel` vào danh sách `operationsTheCodeWrites` của `migration_contract_test.go`, để bài test *incremental upgrade* bắt được đúng lỗi này nếu tái diễn.

Kiểm chứng: `docker compose up -d` áp đủ 20 migration; constraint trong DB chứa đủ 13 operation; bài test `TestEveryOperationTheCodeWritesSurvivesAnIncrementalUpgrade` và toàn bộ test nhập hàng đều đạt.
