# GIẢI THÍCH TOÀN BỘ 213 TASK TRONG PLAN — WHAT · WHEN · HOW · WHY
**Dự án:** DATN — AI-Driven Cross-Platform Seller App  
**Nguồn gốc:** [docs/plan/Plan.xlsx](https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/blob/f0ff6ca534de1c050957ed8352003bef775b7f77/docs/plan/Plan.xlsx) tại commit `f0ff6ca534de`, nhánh `main`.  
**Ngày biên soạn:** 20/10/2026.  
**Phạm vi:** 196 việc theo lịch (98 ngày × 2 người) + 17 việc phát sinh = **213 task**.  
**Nguyên tắc:** đây là tài liệu **giải thích kế hoạch**, không phải báo cáo audit chứng minh task đã Done. Trạng thái giữ nguyên đúng ô trong file Excel; một task chỉ thực sự xong sau khi thỏa cột “Xong khi”/“Điều kiện hoàn thành” và có bằng chứng.

## 1. Bức tranh toàn dự án
Seller App dùng React/TypeScript/Vite, đóng gói Android/iOS bằng Capacitor/WebView. Backend Go/chi và PostgreSQL chịu trách nhiệm nghiệp vụ. Product chứa nhiều Variant/SKU; mọi giao dịch POS hoặc marketplace đều phải tuân thủ Inventory Core. Kết nối shop đi qua adapter và sự kiện outbox/worker. AI dự báo nhu cầu, gợi ý Safety Buffer, theo dõi Sync Health; AI **không được tự ý bỏ qua ràng buộc tồn kho**.

Luồng điển hình: **Tạo Product/Variant → nhập hàng vào kho → tạo đơn POS/nhận đơn sàn → reserve/confirm → ghi ledger + outbox → đồng bộ kênh/UI → AI phân tích → thực nghiệm và nghiệm thu**.

### Phân biệt những khái niệm dễ nhầm
- **Thêm sản phẩm ≠ nhập hàng:** tạo Product/Variant/SKU là khai báo mặt hàng; tạo phiếu nhập mới tăng `on_hand` nếu nhập thành công.
- **On-hand ≠ available-to-sell:** `ATS = on_hand − reserved − safety_buffer` khi áp dụng chính sách buffer. Ví dụ 100 − 10 − 10 = 80.
- **Polling ≠ EDA:** polling hỏi kênh theo chu kỳ; EDA dùng sự kiện phát ra sau commit. Cả hai vẫn cần idempotency, mapping và nguồn sự thật Core.
- **Core không âm ≠ không oversell trên kênh:** Core từ chối bán vượt số vật lý nhưng kênh có thể đã nhận đơn trong lúc dữ liệu công bố bị trễ.
- **Quota ≠ buffer:** buffer giữ lại khỏi lượng được chào bán; quota chia ATS còn lại cho các kênh, tổng không vượt ATS trong baseline được lựa chọn.
- **Simulator ≠ marketplace sandbox:** simulator do nhóm tự điều khiển để bơm tải/lỗi; sandbox thật yêu cầu tài khoản, quyền API và minh chứng request/response chính thức.
- **AI model ≠ policy tồn kho:** dự báo hay anomaly score là tín hiệu; Go policy mới quyết định phần nào được áp dụng một cách an toàn.
- **Đã có code ≠ đã nghiệm thu:** phải chạy test/CI/UAT phù hợp, ghi commit, log, ảnh/video hoặc raw result tương ứng.

### Cách đọc từng task
- **What:** sản phẩm/kết quả và ranh giới công việc.
- **When:** ngày dự kiến trong plan **và** tình huống chức năng được dùng. Ngày là lịch, không khẳng định task xong đúng hôm đó.
- **How:** giữ nội dung Cách làm gốc; bổ sung cách kiểm chứng/đầu ra thực tế.
- **Why:** rủi ro mà task giải quyết.
- **Ví dụ:** tình huống minh họa để hiểu công dụng; **không phải** kết quả test đã chạy.
- **Liên quan:** các module hoặc bằng chứng sẽ bị tác động.
- **Xong khi:** trích nguyên ý điều kiện nghiệm thu của file Plan.

## 2. 196 task theo lịch làm việc


## Tuần 1 — Khởi tạo kiến trúc và đặc tả tồn kho

**Mục tiêu giai đoạn:** xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. **Lý do:** Nếu nền tảng, phạm vi và hợp đồng không được chốt, các nhánh frontend, Go API và mobile sẽ phát triển lệch nhau.


### H-01 · Kiểm kê repo và khởi tạo nền Go
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 21/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Kiểm kê repo và khởi tạo nền Go nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đối chiếu 2 báo cáo; ghi đã có/thiếu/chưa test; dựng khung Go + chi, health API và Compose PostgreSQL. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **21/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đối chiếu 2 báo cáo; ghi đã có/thiếu/chưa test; dựng khung Go + chi, health API và Compose PostgreSQL. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Nếu không kiểm kê phần đã có và dựng nền Go/PostgreSQL chạy được, các task sau sẽ xây trên giả định sai về repo và khó tái hiện lỗi. Với riêng task “Kiểm kê repo và khởi tạo nền Go”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Máy mới clone repo, gọi /health trả 200 và PostgreSQL khởi động từ Compose.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có hướng dẫn chạy, test nền và biên bản kiểm kê; chưa đánh dấu nghiệp vụ tồn kho đã hoàn thành.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-01 · Checklist góp ý và sơ đồ stack mới
**Phụ trách:** Huy · **Ngày kế hoạch:** 21/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Checklist góp ý và sơ đồ stack mới nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đọc Comments 18/09, 21/09; ghi yêu cầu/câu hỏi mở; cập nhật sơ đồ đề xuất React/Capacitor + Go, không Buyer App. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **21/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đọc Comments 18/09, 21/09; ghi yêu cầu/câu hỏi mở; cập nhật sơ đồ đề xuất React/Capacitor + Go, không Buyer App. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Checklist góp ý và sơ đồ stack mới”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Từ góp ý thầy ngày 21/09, nhóm vẽ lại sơ đồ React/Capacitor → Go → PostgreSQL, đánh dấu những điều chưa được duyệt.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có bảng truy vết góp ý; thay đổi công nghệ được ghi rõ, không nói thầy đã duyệt stack mới.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-02 · Chốt phạm vi và đăng ký sandbox
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 22/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Chốt phạm vi và đăng ký sandbox nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đề xuất 1 shop, 1 kho, 1 marketplace + POS; hỏi thầy số kênh; đăng ký quyền và ghi hạn xác minh API 04/10. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **22/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đề xuất 1 shop, 1 kho, 1 marketplace + POS; hỏi thầy số kênh; đăng ký quyền và ghi hạn xác minh API 04/10. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Nếu nền tảng, phạm vi và hợp đồng không được chốt, các nhánh frontend, Go API và mobile sẽ phát triển lệch nhau. Với riêng task “Chốt phạm vi và đăng ký sandbox”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhóm muốn dùng một marketplace và POS, nộp hồ sơ xin API nhưng chưa có token nên ghi Bị chặn.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có hồ sơ đăng ký, nền tảng dự kiến và đầu mối xử lý; chưa coi đăng ký là tích hợp thành công.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-02 · Kiểm React/Capacitor và đường build mobile
**Phụ trách:** Huy · **Ngày kế hoạch:** 22/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Kiểm React/Capacitor và đường build mobile nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: App mẫu Web/Android; kiểm macOS/Xcode cho iOS; ghi phiên bản SDK và máy; frontend được đóng gói vào WebView. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **22/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** App mẫu Web/Android; kiểm macOS/Xcode cho iOS; ghi phiên bản SDK và máy; frontend được đóng gói vào WebView. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Kiểm React/Capacitor và đường build mobile”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Màn Web chạy tốt nhưng chưa chứng minh ứng dụng chạy trên iOS; cần lịch máy Mac/Xcode.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có log chạy Android và lịch máy iOS; thiếu môi trường ghi Bị chặn, không coi trình duyệt là iOS.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-03 · Đặc tả vòng đời tồn kho và hợp đồng API
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 23/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Đặc tả rõ bốn trạng thái reserve/confirm/release/expire và cách frontend/backend gọi hợp đồng API nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chốt reserve/confirm/release/expire, mã lỗi và OpenAPI; tách giữ đơn với session lock; ghi thay đổi stack vào quyết định kiến trúc. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **23/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chốt reserve/confirm/release/expire, mã lỗi và OpenAPI; tách giữ đơn với session lock; ghi thay đổi stack vào quyết định kiến trúc. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Đặc tả vòng đời tồn kho và hợp đồng API”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đơn đặt một áo size M, hệ thống giữ một đơn vị rồi xác nhận; hủy trước xác nhận phải nhả giữ.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có ví dụ trước/sau; confirm đơn đã giữ vẫn hợp lệ khi tồn khả dụng bằng 0.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-03 · Phác thảo Seller App và hợp đồng API
**Phụ trách:** Huy · **Ngày kế hoạch:** 23/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Phác thảo Seller App và hợp đồng API nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Màn sản phẩm, kho, đơn, kênh, AI; layout desktop/mobile; thống nhất OpenAPI và cấu trúc lỗi với Go. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **23/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Màn sản phẩm, kho, đơn, kênh, AI; layout desktop/mobile; thống nhất OpenAPI và cấu trúc lỗi với Go. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Nếu nền tảng, phạm vi và hợp đồng không được chốt, các nhánh frontend, Go API và mobile sẽ phát triển lệch nhau. Với riêng task “Phác thảo Seller App và hợp đồng API”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Seller App có tab Sản phẩm, Kho, Đơn hàng, Kênh và AI; mỗi tab thống nhất mã lỗi với backend.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có luồng màn hình và dữ liệu mẫu; không viết lại nghiệp vụ tồn trong frontend.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-04 · Schema, migration SQL và API đọc tồn
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 24/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Schema, migration SQL và API đọc tồn nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Dùng goose + pgx/sqlc; tạo UUID/SKU, ràng buộc; seed 4 SKU; viết API đọc đủ 4 đại lượng tồn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **24/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Dùng goose + pgx/sqlc; tạo UUID/SKU, ràng buộc; seed 4 SKU; viết API đọc đủ 4 đại lượng tồn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Schema, migration SQL và API đọc tồn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** SKU A có on_hand=10, reserved=2; API phải báo available_to_sell theo công thức thống nhất, không trả 10.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Database sạch chạy migration/seed được; từng SKU trả đúng tồn; có test lỗi ràng buộc.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-04 · Kiểm dữ liệu và API mô hình ngoài
**Phụ trách:** Huy · **Ngày kế hoạch:** 24/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Kiểm dữ liệu và API mô hình ngoài nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Mẫu DataCo/H&M, tần suất/thuộc tính; thử API dự báo phù hợp; ghi quyền, quota, chi phí và dữ liệu được phép gửi. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **24/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Mẫu DataCo/H&M, tần suất/thuộc tính; thử API dự báo phù hợp; ghi quyền, quota, chi phí và dữ liệu được phép gửi. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Kiểm dữ liệu và API mô hình ngoài”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Một mẫu dữ liệu có doanh số theo ngày nhưng không có quyền tái phân phối; PoC phải ghi hạn chế này trước khi gửi API ngoài.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có phản hồi API mẫu hoặc ghi rõ blocker; không coi API chat bất kỳ là mô hình dự báo tương đương.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-05 · Cài đặt và kiểm chứng reserve/confirm
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 25/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Cài đặt và kiểm chứng reserve/confirm nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Viết service Go với transaction PostgreSQL; reserve kiểm tồn; confirm chỉ xử lý ACTIVE một lần; không gọi AI/sàn trong transaction. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **25/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Viết service Go với transaction PostgreSQL; reserve kiểm tồn; confirm chỉ xử lý ACTIVE một lần; không gọi AI/sàn trong transaction. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Cài đặt và kiểm chứng reserve/confirm”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Hai lần nhấn xác nhận cùng đơn chỉ trừ tồn một lần; server mất kết nối giữa transaction phải rollback.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Giữ/xác nhận đúng số lượng; lặp confirm không trừ thêm; lỗi giữa chừng được rollback.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-05 · Dựng khung React + TypeScript dùng chung
**Phụ trách:** Huy · **Ngày kế hoạch:** 25/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Dựng khung React + TypeScript dùng chung nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Vite, navigation/theme responsive, client từ OpenAPI; cấu hình môi trường; Vitest cho màn/API client; tiếp tục app mẫu 22/09. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **25/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Vite, navigation/theme responsive, client từ OpenAPI; cấu hình môi trường; Vitest cho màn/API client; tiếp tục app mẫu 22/09. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Dựng khung React + TypeScript dùng chung”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Từ màn Kho trên web có thể bấm đọc SKU thật qua Go API; không điền khóa API trong Vite.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Web build được và gọi API đọc tồn; cap sync dùng đúng bundle; không chứa secret trong frontend.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-06 · Kiểm tranh chấp hai request
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 26/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Kiểm tranh chấp hai request nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Gửi đồng thời 2 request vào SKU còn 1 bằng hai kết nối PostgreSQL; lặp ca test; chèn lỗi để kiểm rollback. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **26/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Gửi đồng thời 2 request vào SKU còn 1 bằng hai kết nối PostgreSQL; lặp ca test; chèn lỗi để kiểm rollback. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Kiểm tranh chấp hai request”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Hai khách cùng mua chiếc áo cuối cùng: chỉ một request reserve thành công, không thể có reserved=2.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Chỉ 1 request giữ thành công, reserved = 1 và tồn khả dụng = 0; lưu log go test.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-06 · Đối chiếu nguồn và demo tuần 1
**Phụ trách:** Huy · **Ngày kế hoạch:** 26/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Đối chiếu nguồn và demo tuần 1 nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đọc bài gốc EDA/PLOS; phân biệt nguồn và phần nhóm đề xuất; quay API Go, web và app mẫu. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **26/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đọc bài gốc EDA/PLOS; phân biệt nguồn và phần nhóm đề xuất; quay API Go, web và app mẫu. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Đối chiếu nguồn và demo tuần 1”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đoạn demo trích Jose về EDA, còn cách nhóm dựng Go/Capacitor phải ghi là quyết định riêng.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có ảnh/log đúng bản chạy; ghi phần mới thiết kế và phần đã kiểm chứng riêng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-07 · Rà mốc tuần 1 và vướng mắc
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 27/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Rà mốc tuần 1 và vướng mắc nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đối chiếu nền Go, API Core bước đầu và hồ sơ sandbox với TONG_QUAN; chỉ review nhẹ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **27/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đối chiếu nền Go, API Core bước đầu và hồ sơ sandbox với TONG_QUAN; chỉ review nhẹ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Nếu nền tảng, phạm vi và hợp đồng không được chốt, các nhánh frontend, Go API và mobile sẽ phát triển lệch nhau. Với riêng task “Rà mốc tuần 1 và vướng mắc”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** CI tuần đầu có lỗi đã sửa và tài khoản marketplace chưa được cấp; biên bản liệt kê rõ blocker và người xử lý.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Ghi rõ phần đạt/chưa đạt, người xử lý và hạn; không chuyển việc thiếu bằng chứng sang Đã xong.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-07 · Báo cáo tuần 1 và rà thời gian
**Phụ trách:** Huy · **Ngày kế hoạch:** 27/09/2026 · **Tuần 1** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Báo cáo tuần 1 và rà thời gian nhằm xây cơ sở kỹ thuật và bằng chứng thiết kế để các module sau dùng chung một hợp đồng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tổng hợp giờ thật/test/ảnh; kiểm khó khăn Go/TypeScript/Capacitor; cập nhật sơ đồ stack mới trong bản báo cáo tiếp theo. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **27/09/2026**. Trong hệ thống, công việc này có ý nghĩa khi bắt đầu dự án, onboarding môi trường mới hoặc chốt phạm vi với giảng viên. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tổng hợp giờ thật/test/ảnh; kiểm khó khăn Go/TypeScript/Capacitor; cập nhật sơ đồ stack mới trong bản báo cáo tiếp theo. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 1 và rà thời gian”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Báo cáo tuần 1 gắn commit, video Web/Android và danh sách chỗ chưa có bằng chứng iOS.
- **LIÊN QUAN:** kiến trúc Go/chi, React/Capacitor, PostgreSQL, OpenAPI, yêu cầu GVHD.
- **XONG KHI — Tiêu chí gốc:** Có danh sách vướng mắc và phân công tuần 2; không tự sửa các báo cáo đã nộp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 2 — Đóng vòng đời và bảo vệ Inventory Core

**Mục tiêu giai đoạn:** hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. **Lý do:** Sai ở Core có thể gây bán vượt tồn thật, ghi sổ lệch và không thể sửa chỉ bằng giao diện.


### H-08 · Release, cancel và expire
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 28/09/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Release, cancel và expire nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Thêm giải phóng giữ hàng, TTL và đối chiếu reserved; chốt confirm tranh chấp với expire trong transaction. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **28/09/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Thêm giải phóng giữ hàng, TTL và đối chiếu reserved; chốt confirm tranh chấp với expire trong transaction. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Release, cancel và expire”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Khách bỏ giỏ và hold hết hạn sau TTL; worker phải nhả tồn, không coi hold là đơn đã thanh toán.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Chỉ một chuyển trạng thái có hiệu lực; hủy/hết hạn lặp không hoàn tồn hai lần.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-08 · Test vòng đời và màn tồn React
**Phụ trách:** Huy · **Ngày kế hoạch:** 28/09/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Test vòng đời và màn tồn React nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm release/expire/confirm; nối API thật; hiển thị on_hand, reserved, safety_buffer và tồn khả dụng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **28/09/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm release/expire/confirm; nối API thật; hiển thị on_hand, reserved, safety_buffer và tồn khả dụng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Test vòng đời và màn tồn React”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Màn tồn hiển thị on_hand, reserved, buffer, available; người dùng nhấn hủy thấy số khả dụng tăng.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** UI phản ánh số liệu server; loading/lỗi/không có hàng không gây thao tác lặp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-09 · Chống request lặp và đơn nhiều SKU
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 29/09/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Chống request lặp và đơn nhiều SKU nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Lưu idempotency key kèm nội dung; giữ các dòng trong một transaction; khóa theo thứ tự ổn định. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **29/09/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Lưu idempotency key kèm nội dung; giữ các dòng trong một transaction; khóa theo thứ tự ổn định. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Chống request lặp và đơn nhiều SKU”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đơn gồm áo đỏ M và xanh L, một SKU thiếu thì toàn bộ reserve thất bại, không giữ nửa đơn.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Cùng khóa/cùng nội dung không giữ lại; khác nội dung bị từ chối; thiếu 1 SKU thì rollback cả đơn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-09 · Bộ test vượt tồn và request lặp
**Phụ trách:** Huy · **Ngày kế hoạch:** 29/09/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Bộ test vượt tồn và request lặp nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Fixture 0/1/nhiều SKU; thử key cùng/khác nội dung; kiểm mã lỗi qua UI và API. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **29/09/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Fixture 0/1/nhiều SKU; thử key cùng/khác nội dung; kiểm mã lỗi qua UI và API. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Bộ test vượt tồn và request lặp”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Bộ test replay cùng idempotency key phải nhận kết quả cũ thay vì tạo hai đơn khác nhau.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Có test tự động cho thiếu hàng và nhấn lặp; không chỉ kiểm bằng mắt.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-10 · Sổ biến động và điều chỉnh kho
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 30/09/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Sổ biến động và điều chỉnh kho nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Ghi nhập/bán/trả/điều chỉnh cùng transaction; yêu cầu lý do; giới hạn buffer theo tồn chưa giữ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **30/09/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Ghi nhập/bán/trả/điều chỉnh cùng transaction; yêu cầu lý do; giới hạn buffer theo tồn chưa giữ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Sổ biến động và điều chỉnh kho”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhân viên điều chỉnh tồn từ 12 lên 10 do hỏng 2 chiếc, hệ thống ghi tác nhân/lý do vào ledger.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Balance khớp nhật ký; không có cập nhật kho ngoài service; có test điều chỉnh không hợp lệ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-10 · Màn SKU và nhật ký thay đổi
**Phụ trách:** Huy · **Ngày kế hoạch:** 30/09/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Màn SKU và nhật ký thay đổi nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: React hiển thị lịch sử; form điều chỉnh có validate; thử dữ liệu rỗng, loading và quyền. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **30/09/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** React hiển thị lịch sử; form điều chỉnh có validate; thử dữ liệu rỗng, loading và quyền. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Màn SKU và nhật ký thay đổi”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Người bán tìm SKU áo xanh size L, xem lịch sử nhập và điều chỉnh từng lần.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Số dư khớp API; điều chỉnh sai bị từ chối và UI hiển thị đúng nguyên nhân.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-11 · Xác thực và phân quyền cho Web/WebView
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 01/10/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Xác thực và phân quyền cho Web/WebView nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Vai trò quản trị/nhân viên; bảo vệ API; chốt phiên web và lưu phiên mobile; cấu hình origin chính xác, chống CSRF khi dùng cookie. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **01/10/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Vai trò quản trị/nhân viên; bảo vệ API; chốt phiên web và lưu phiên mobile; cấu hình origin chính xác, chống CSRF khi dùng cookie. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Xác thực và phân quyền cho Web/WebView”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhân viên kho không có quyền quản trị shop; API sửa mapping phải trả 403.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Truy cập trái quyền bị chặn tại server; logout/hết hạn có test; không lộ secret.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-11 · Đăng nhập trên Web và app WebView
**Phụ trách:** Huy · **Ngày kế hoạch:** 01/10/2026 · **Tuần 2** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Đăng nhập trên Web và app WebView nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Login/logout/hết hạn; chốt lưu phiên riêng phù hợp web/mobile; thử origin thật; không lưu khóa sàn hoặc API model trên máy khách. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **01/10/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Login/logout/hết hạn; chốt lưu phiên riêng phù hợp web/mobile; thử origin thật; không lưu khóa sàn hoặc API model trên máy khách. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Đăng nhập trên Web và app WebView”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đăng nhập trên Android rồi force-close, mở lại app phải giữ phiên hợp lệ và logout thu hồi phiên.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Đăng nhập lại, đóng/mở app và hết hạn có kết quả đúng; UI ẩn quyền không thay kiểm tra server.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-12 · Test đồng thời trên PostgreSQL thật
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 02/10/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Test đồng thời trên PostgreSQL thật nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chạy 2 và 50 request bằng nhiều kết nối; kiểm khóa, rollback, ledger; chạy go test -race cho mã Go. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **02/10/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chạy 2 và 50 request bằng nhiều kết nối; kiểm khóa, rollback, ledger; chạy go test -race cho mã Go. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Test đồng thời trên PostgreSQL thật”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** 100 request tranh mua 5 hàng cuối; DB sau test vẫn không âm và có log thứ tự xử lý.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Không âm/lặp tồn và số đơn được chấp nhận đúng; không coi race detector là thay thế test database.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-12 · CI cho Go, React và bản Android
**Phụ trách:** Huy · **Ngày kế hoạch:** 02/10/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** CI cho Go, React và bản Android nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Go test/vet + DB test; TypeScript/Vitest/build; Playwright luồng web; build Android từ bundle; lock dependency. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **02/10/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Go test/vet + DB test; TypeScript/Vitest/build; Playwright luồng web; build Android từ bundle; lock dependency. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “CI cho Go, React và bản Android”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Pipeline kiểm thử bắt lỗi Go/Vitest trước khi build APK, ngăn bản Android thiếu API contract.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Clone sạch chạy pipeline; chỉ ghi iOS đạt khi có build/run riêng trên macOS.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-13 · Sửa lỗi và chốt API Core
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 03/10/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Sửa lỗi và chốt API Core nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Sửa lỗi từ CI; khóa OpenAPI và mã lỗi; chốt cấu hình pool/timeout; tạo tag ứng viên Core. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **03/10/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Sửa lỗi từ CI; khóa OpenAPI và mã lỗi; chốt cấu hình pool/timeout; tạo tag ứng viên Core. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Sửa lỗi và chốt API Core”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Sửa lỗi transaction trong module tồn, chạy lại regression trước khi khóa hợp đồng Core.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Clone sạch chạy test đạt, sinh sqlc không lệch; frontend gọi đúng hợp đồng API.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-13 · UAT nhỏ cho lõi tồn
**Phụ trách:** Huy · **Ngày kế hoạch:** 03/10/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** UAT nhỏ cho lõi tồn nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Nhập/giữ/bán/hủy bằng UI và công cụ test; so log với PostgreSQL; thử Web và Android. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **03/10/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Nhập/giữ/bán/hủy bằng UI và công cụ test; so log với PostgreSQL; thử Web và Android. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “UAT nhỏ cho lõi tồn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Một người thử thao tác nhập SKU → reserve → confirm → cancel và ghi nơi thao tác gây hiểu nhầm.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Có video kèm số liệu cuối; lỗi thao tác và lỗi server được phân biệt.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-14 · Nghiệm thu Core và xác minh sandbox
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 04/10/2026 · **Tuần 2** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Nghiệm thu Core và xác minh sandbox nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Review test giữ/xác nhận/hủy/hết hạn/lặp/tranh chấp; xác minh đã gọi được API sandbox tối thiểu. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **04/10/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Review test giữ/xác nhận/hủy/hết hạn/lặp/tranh chấp; xác minh đã gọi được API sandbox tối thiểu. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Nghiệm thu Core và xác minh sandbox”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhóm chốt invariant không âm nhưng sandbox chưa cấp quyền nên nghiệm thu Core riêng, quyền API vẫn blocker.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Core có minh chứng; thiếu quyền sàn thì ghi Bị chặn, chốt phương án thay thế hợp lệ, không giả lập thành sandbox thật.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-14 · Báo cáo tuần 2 và checklist Core
**Phụ trách:** Huy · **Ngày kế hoạch:** 04/10/2026 · **Tuần 2** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Báo cáo tuần 2 và checklist Core nhằm hoàn thiện các transaction giữ/bán/nhả tồn, tính nguyên tử và kiểm chứng bất biến. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tổng hợp test, ERD và demo; ghi phản hồi về số kênh/AI; khóa máy và lịch chạy iOS tuần tới. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **04/10/2026**. Trong hệ thống, công việc này có ý nghĩa mỗi khi đơn đến, bị hủy, hết hạn hoặc hai khách tranh mua cùng SKU. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tổng hợp test, ERD và demo; ghi phản hồi về số kênh/AI; khóa máy và lịch chạy iOS tuần tới. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 2 và checklist Core”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Checklist tuần 2 ghi rõ phần dùng dữ liệu thật và phần chỉ mới là dữ liệu mẫu.
- **LIÊN QUAN:** Inventory Core, reservation, orders, ledger, PostgreSQL, POS.
- **XONG KHI — Tiêu chí gốc:** Checklist Core nằm trong repo và được dẫn ở Ghi chú; không còn tham chiếu mã không có định nghĩa.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 3 — Seller App, Product, POS và đơn nội bộ

**Mục tiêu giai đoạn:** biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. **Lý do:** Không có luồng Seller/POS thực sự, hệ thống chỉ là API kỹ thuật và không chứng minh được bài toán người bán.


### H-15 · API Product/Variant hoàn chỉnh
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 05/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** API Product/Variant hoàn chỉnh nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: CRUD, tìm kiếm và phân trang bằng Go/sqlc; giữ UUID khi đổi SKU; không xóa cứng variant đã phát sinh đơn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **05/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** CRUD, tìm kiếm và phân trang bằng Go/sqlc; giữ UUID khi đổi SKU; không xóa cứng variant đã phát sinh đơn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “API Product/Variant hoàn chỉnh”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Áo có biến thể màu đen size M và L với SKU khác nhau, API không nhập nhằng Product và Variant.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Test SKU trùng, thuộc tính size/màu và variant có lịch sử đều đạt.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-15 · Form sản phẩm và biến thể React
**Phụ trách:** Huy · **Ngày kế hoạch:** 05/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Form sản phẩm và biến thể React nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Nối CRUD; size/màu là trường riêng; báo SKU trùng, phân trang; dùng chung cho web và mobile. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **05/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Nối CRUD; size/màu là trường riêng; báo SKU trùng, phân trang; dùng chung cho web và mobile. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Form sản phẩm và biến thể React”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Form tạo sản phẩm cho phép thêm 2 biến thể; bỏ trống SKU trùng phải hiện lỗi do server trả về.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Tạo/sửa variant đúng dữ liệu; không tự suy thuộc tính từ chuỗi SKU.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-16 · Đơn hàng nội bộ và POS
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 06/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Đơn hàng nội bộ và POS nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tạo đơn tại quầy, order_items/reservation; xác nhận thanh toán thủ công; không thêm cổng thanh toán. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **06/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tạo đơn tại quầy, order_items/reservation; xác nhận thanh toán thủ công; không thêm cổng thanh toán. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Đơn hàng nội bộ và POS”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Khách mua tại quầy 2 áo, POS gọi reserve/confirm trên Inventory Core chứ không tự giảm số giao diện.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Một đơn có nhiều SKU đi đúng vòng đời; nhấn/gửi lặp không tạo thêm đơn hoặc trừ thêm kho.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-16 · Màn tạo đơn POS
**Phụ trách:** Huy · **Ngày kế hoạch:** 06/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Màn tạo đơn POS nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chọn SKU/số lượng; gọi API tạo/xác nhận; khóa nút trong lúc gửi và hiển thị lỗi thiếu hàng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **06/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chọn SKU/số lượng; gọi API tạo/xác nhận; khóa nút trong lúc gửi và hiển thị lỗi thiếu hàng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Màn tạo đơn POS”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhân viên chọn áo theo SKU trên POS, bấm thanh toán; màn hiện số tiền, tồn mới và mã đơn.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Mạng chậm/nhấn lặp không có đơn trùng; chỉ báo thành công sau phản hồi server.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-17 · Hủy/trả đơn và báo cáo cơ bản
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 07/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Hủy/trả đơn và báo cáo cơ bản nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tách hủy trước bán với trả sau bán; hoàn tồn theo trạng thái, có audit; lọc đơn và tổng hợp tồn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **07/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tách hủy trước bán với trả sau bán; hoàn tồn theo trạng thái, có audit; lọc đơn và tổng hợp tồn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Hủy/trả đơn và báo cáo cơ bản”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Một đơn đã hoàn tất trả lại một phần: ledger tăng/giảm theo chính sách hoàn hàng, không đảo nhầm cả đơn.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Không hoàn tồn hai lần; tổng hợp khớp dữ liệu mẫu và nhật ký.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-17 · Danh sách đơn và dashboard
**Phụ trách:** Huy · **Ngày kế hoạch:** 07/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Danh sách đơn và dashboard nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bộ lọc/trạng thái/lịch sử đơn; KPI nghiệp vụ tối thiểu; kiểm bảng rộng và bố cục mobile. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **07/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bộ lọc/trạng thái/lịch sử đơn; KPI nghiệp vụ tối thiểu; kiểm bảng rộng và bố cục mobile. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Không có luồng Seller/POS thực sự, hệ thống chỉ là API kỹ thuật và không chứng minh được bài toán người bán. Với riêng task “Danh sách đơn và dashboard”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Trang Đơn hiển thị trạng thái mới sau hủy và dashboard doanh thu cập nhật từ API.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Tổng số liệu khớp API và không hiển thị nhầm đơn đã hủy thành đã bán.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-18 · Import CSV và hợp đồng kết nối kênh
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 08/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Import CSV và hợp đồng kết nối kênh nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Mẫu CSV/dry-run, báo lỗi từng dòng; interface Go cho listing/order/update_stock; chưa gọi sàn trong Core. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **08/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Mẫu CSV/dry-run, báo lỗi từng dòng; interface Go cho listing/order/update_stock; chưa gọi sàn trong Core. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Import CSV và hợp đồng kết nối kênh”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhập 500 biến thể bằng CSV, một dòng SKU trùng phải được báo và không nhập âm thầm phần còn lại.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** File lỗi không ghi dở dang; hợp đồng adapter có input/output và lỗi rõ ràng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-18 · Chạy iOS WebView nối backend
**Phụ trách:** Huy · **Ngày kế hoạch:** 08/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Chạy iOS WebView nối backend nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Build bundle React, cap sync iOS, chạy trên macOS/Xcode; login/xem kho/POS trên simulator hoặc thiết bị đã chốt. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **08/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Build bundle React, cap sync iOS, chạy trên macOS/Xcode; login/xem kho/POS trên simulator hoặc thiết bị đã chốt. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Chạy iOS WebView nối backend”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nếu chưa có Mac, ghi iOS Bị chặn thay vì lấy screenshot Chrome làm chứng cứ iOS.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Có log/video iOS thật; ghi rõ simulator hay thiết bị, không dùng kết quả Playwright thay thế.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-19 · Rà độ an toàn nghiệp vụ Seller
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 09/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Rà độ an toàn nghiệp vụ Seller nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm phiên, quyền theo đối tượng, tiền/số lượng, lỗi import; POS chỉ bán khi online và server xác nhận. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **09/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm phiên, quyền theo đối tượng, tiền/số lượng, lỗi import; POS chỉ bán khi online và server xác nhận. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Không có luồng Seller/POS thực sự, hệ thống chỉ là API kỹ thuật và không chứng minh được bài toán người bán. Với riêng task “Rà độ an toàn nghiệp vụ Seller”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Thử sửa SKU shop B bằng token shop A phải bị từ chối, dù hai shop cùng external ID.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Mất mạng không báo bán thành công; reconnect/gửi lại không tạo giao dịch trùng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-19 · Kiểm responsive và hành vi WebView
**Phụ trách:** Huy · **Ngày kế hoạch:** 09/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Kiểm responsive và hành vi WebView nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Web/Android/iOS: safe area, bàn phím, nút Back, refresh/deep link, mạng yếu và resume app. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **09/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Web/Android/iOS: safe area, bàn phím, nút Back, refresh/deep link, mạng yếu và resume app. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Kiểm responsive và hành vi WebView”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Trên Android có bàn phím che nút Lưu; test kiểm viewport, safe area và hành vi back.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Không bị che nút, mất phiên hoặc nhân đôi thao tác; có danh sách lỗi và bằng chứng theo nền tảng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-20 · Demo Seller + POS trọn luồng
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 10/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Demo Seller + POS trọn luồng nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tạo sản phẩm, nhập kho, bán, hủy/trả; đối chiếu balance/ledger; chạy từ bản cùng commit. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **10/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tạo sản phẩm, nhập kho, bán, hủy/trả; đối chiếu balance/ledger; chạy từ bản cùng commit. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Demo Seller + POS trọn luồng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Demo tạo Product → nhập tồn → bán POS → hủy → kiểm ledger cho cùng một mã SKU.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Có video và log của luồng thành công/lỗi; số liệu cuối khớp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-20 · Chuẩn bị kịch bản bơm dữ liệu
**Phụ trách:** Huy · **Ngày kế hoạch:** 10/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Chuẩn bị kịch bản bơm dữ liệu nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Luồng bình thường/burst; chốt clock, seed, số SKU, schema log và reset; dùng API sản phẩm, không ghi DB tùy tiện. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **10/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Luồng bình thường/burst; chốt clock, seed, số SKU, schema log và reset; dùng API sản phẩm, không ghi DB tùy tiện. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Không có luồng Seller/POS thực sự, hệ thống chỉ là API kỹ thuật và không chứng minh được bài toán người bán. Với riêng task “Chuẩn bị kịch bản bơm dữ liệu”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tạo workload 60 đơn/phút để chuẩn bị bơm vào simulator A/B, lưu seed để chạy lại.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Có tệp cấu hình mẫu và kỳ vọng đầu ra để phát triển simulator.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-21 · Nghiệm thu Seller/POS tuần 3
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 11/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Nghiệm thu Seller/POS tuần 3 nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Review quyền, luồng bán và bằng chứng Web/Android/iOS; rà sandbox đã chốt. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **11/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Review quyền, luồng bán và bằng chứng Web/Android/iOS; rà sandbox đã chốt. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Nghiệm thu Seller/POS tuần 3”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Buổi review yêu cầu video chứng minh POS đi qua Core và ghi iOS chưa thử thật.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Có bảng nền tảng đã chạy thật; lỗi build hoặc thiếu quyền có người/hạn xử lý.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-21 · Báo cáo tuần 3 và minh chứng đa nền tảng
**Phụ trách:** Huy · **Ngày kế hoạch:** 11/10/2026 · **Tuần 3** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Báo cáo tuần 3 và minh chứng đa nền tảng nhằm biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bảng Web/Android/iOS, commit và máy chạy; ghi phần dùng chung và ngoại lệ nền tảng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **11/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bảng Web/Android/iOS, commit và máy chạy; ghi phần dùng chung và ngoại lệ nền tảng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 3 và minh chứng đa nền tảng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Ảnh giao diện Web, Android và iOS chỉ gắn nhãn Đã kiểm khi có bản build thực sự.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Tiêu chí gốc:** Ảnh/video gắn đúng phiên bản; lịch tuần 4 không che các lỗi mobile chưa xử lý.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 4 — Marketplace simulator, polling và workload

**Mục tiêu giai đoạn:** tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. **Lý do:** Không có simulator, runner và baseline có kiểm soát thì mọi tuyên bố giảm oversell hoặc giảm độ trễ đều thiếu đối chứng.


### H-22 · Mô hình shop và ánh xạ listing
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 12/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Mô hình shop và ánh xạ listing nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tách channel/shop/external product/variant; unique theo kết nối shop và ID ngoài; dùng UUID nội bộ, không khớp chỉ bằng tên. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **12/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tách channel/shop/external product/variant; unique theo kết nối shop và ID ngoài; dùng UUID nội bộ, không khớp chỉ bằng tên. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Mô hình shop và ánh xạ listing”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Shop A và B đều có external SKU 001 nhưng map về hai variant khác nhau; không thể match theo tên.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Hai shop có ID ngoài giống nhau không bị lẫn; listing chưa map không được trừ kho.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-22 · Màn kết nối kênh và mapping
**Phụ trách:** Huy · **Ngày kế hoạch:** 12/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Màn kết nối kênh và mapping nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Hiển thị shop/listing; chọn variant nội bộ; cảnh báo chưa map; không đưa token sàn ra UI. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **12/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Hiển thị shop/listing; chọn variant nội bộ; cảnh báo chưa map; không đưa token sàn ra UI. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Màn kết nối kênh và mapping”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Màn Kênh bán có nhãn Chưa ánh xạ ở listing chưa chọn variant nội bộ.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Mapping lưu/đọc đúng shop; hai shop không dùng nhầm listing.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-23 · Dựng simulator hai kênh
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 13/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Dựng simulator hai kênh nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kho hiển thị riêng A/B, đơn và clock; simulator dùng đúng interface Go của adapter thật; tách nhãn môi trường. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **13/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kho hiển thị riêng A/B, đơn và clock; simulator dùng đúng interface Go của adapter thật; tách nhãn môi trường. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Dựng simulator hai kênh”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Simulator A còn 7 chiếc, B còn 5 chiếc; reset xóa trạng thái giả lập và đồng hồ test chạy lại.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Chạy/reset được độc lập; không dùng simulator làm bằng chứng gọi API nền tảng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-23 · Pipeline dữ liệu tái lập
**Phụ trách:** Huy · **Ngày kế hoạch:** 13/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Pipeline dữ liệu tái lập nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Lọc mẫu vừa sức; chuẩn hóa thời gian; ghi nguồn/manifest/hash; tách dữ liệu gốc với thuộc tính giả lập. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **13/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Lọc mẫu vừa sức; chuẩn hóa thời gian; ghi nguồn/manifest/hash; tách dữ liệu gốc với thuộc tính giả lập. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Không có simulator, runner và baseline có kiểm soát thì mọi tuyên bố giảm oversell hoặc giảm độ trễ đều thiếu đối chứng. Với riêng task “Pipeline dữ liệu tái lập”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Dataset bán hàng cùng seed/hash, hai người dựng được cùng chuỗi demand theo ngày.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Chạy lại được mẫu; không trình bày size/thời điểm sinh thêm là dữ liệu thật.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-24 · Chuẩn hóa sự kiện đơn hàng
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 14/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Chuẩn hóa sự kiện đơn hàng nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Map payload sang order nội bộ; lưu shop/order/event ID; chặn hoặc cách ly listing chưa ánh xạ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **14/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Map payload sang order nội bộ; lưu shop/order/event ID; chặn hoặc cách ly listing chưa ánh xạ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Chuẩn hóa sự kiện đơn hàng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Một webhook đơn A đến hai lần phải tạo một order nội bộ; đơn không có mapping được cách ly.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Có test event trùng, đơn nhiều dòng, thiếu mapping và trạng thái hủy.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-24 · Bơm đơn bình thường và burst
**Phụ trách:** Huy · **Ngày kế hoạch:** 14/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Bơm đơn bình thường và burst nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: CLI có seed, tốc độ, thời lượng; ghi input/timestamp; chỉ bơm tải vào simulator nội bộ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **14/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** CLI có seed, tốc độ, thời lượng; ghi input/timestamp; chỉ bơm tải vào simulator nội bộ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Không có simulator, runner và baseline có kiểm soát thì mọi tuyên bố giảm oversell hoặc giảm độ trễ đều thiếu đối chứng. Với riêng task “Bơm đơn bình thường và burst”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Runner bơm 50 đơn đều và đột ngột 300 đơn, lưu raw event timestamp từ simulator.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Cùng seed sinh cùng chuỗi đầu vào; file raw lưu được và không ảnh hưởng shop thật.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-25 · Baseline polling và phân bổ tồn
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 15/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Baseline polling và phân bổ tồn nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Polling có chu kỳ; chốt shared-pool/quota; phân biệt buffer chung với tồn công bố từng kênh. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **15/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Polling có chu kỳ; chốt shared-pool/quota; phân biệt buffer chung với tồn công bố từng kênh. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Lưu ý phương án quota:** từ 100 chiếc, giữ đơn 10, buffer 10 thì ATS 80; ví dụ quota 30+25+15+10=80. Việc cùng cấp 80 cho từng shop không phải phương án chống oversell.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Baseline polling và phân bổ tồn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Kho 100, reserved 10, safety buffer 10 → chỉ 80 có thể công bố; quota A/B/C/D = 30/25/15/10, không đẩy 80 cho mọi kênh.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Có ví dụ phân bổ kiểm được; không mặc định đẩy toàn bộ tồn chung lên mọi kênh là chống oversell.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-25 · Định nghĩa metrics và event log
**Phụ trách:** Huy · **Ngày kế hoạch:** 15/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Định nghĩa metrics và event log nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tách oversell Core/đơn kênh bị hủy; t0/t1, mẫu số, đơn vị; định nghĩa p50/p95, fill rate và hiệu quả buffer. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **15/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tách oversell Core/đơn kênh bị hủy; t0/t1, mẫu số, đơn vị; định nghĩa p50/p95, fill rate và hiệu quả buffer. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Định nghĩa metrics và event log”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Báo cáo ghi rõ 1 đơn kênh bị hủy do hết hàng khác với bất biến Core không âm và đo p95 theo đúng mốc timestamp.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Có ví dụ tính tay đối chiếu script; không dùng một số latency đại diện cho mọi công đoạn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-26 · Giả lập lỗi kênh có kiểm soát
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 16/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Giả lập lỗi kênh có kiểm soát nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Delay, timeout, HTTP 429, event trùng/đảo; khóa promotion chỉ theo capability giả lập; cấu hình từ seed. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **16/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Delay, timeout, HTTP 429, event trùng/đảo; khóa promotion chỉ theo capability giả lập; cấu hình từ seed. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Giả lập lỗi kênh có kiểm soát”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Simulator trả HTTP 429 trong 30 giây, adapter giữ lịch thử lại và không xác nhận giả rằng kênh đã cập nhật.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Mỗi lỗi tái hiện riêng được; có đầu vào và nhật ký trước/sau.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-26 · Màn trạng thái đồng bộ
**Phụ trách:** Huy · **Ngày kế hoạch:** 16/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Màn trạng thái đồng bộ nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Lần sync, lỗi và mapping thiếu; phân biệt đã kết nối, chờ đồng bộ và đã xác nhận tại kênh. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **16/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Lần sync, lỗi và mapping thiếu; phân biệt đã kết nối, chờ đồng bộ và đã xác nhận tại kênh. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Màn trạng thái đồng bộ”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Màn Đồng bộ hiện bản ghi 429/timeout, lần sync cuối và số retry, phân biệt Đã gửi với Đã xác nhận.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** UI không báo mọi kênh đã xong chỉ vì API nội bộ thành công.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-27 · Chạy polling và khung runner thực nghiệm
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 17/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Chạy polling và khung runner thực nghiệm nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bán A, cập nhật B; thử đơn cạnh tranh; đóng script reset/seed/run/export từ bước này. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **17/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bán A, cập nhật B; thử đơn cạnh tranh; đóng script reset/seed/run/export từ bước này. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Đầu ra runner:** tối thiểu có `reset/seed/run/export`, raw event và lệnh tái lập; đo riêng oversell phía kênh và bất biến Core.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Chạy polling và khung runner thực nghiệm”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Bán A trước khi B cập nhật: trong cửa sổ polling, B có thể nhận đơn vượt quota; runner xuất oversell kênh và bất biến Core riêng.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Có kết quả gốc đầu tiên và lệnh chạy lại; phân biệt oversell bên kênh với Core không âm.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-27 · Kiểm tái lập và lưu mẫu log AI
**Phụ trách:** Huy · **Ngày kế hoạch:** 17/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Kiểm tái lập và lưu mẫu log AI nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Hai lượt cùng seed; đối chiếu sự kiện/counts; tách nhiễu thời gian máy; lưu log bình thường/fault để dùng cho monitor. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **17/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Hai lượt cùng seed; đối chiếu sự kiện/counts; tách nhiễu thời gian máy; lưu log bình thường/fault để dùng cho monitor. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Kiểm tái lập và lưu mẫu log AI”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chạy lại seed 123 hai lượt, số đơn và lỗi giống nhau, bỏ qua khác biệt timing máy khi so determinism.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Có fixture tái lập và log có nguồn/nhãn, không lẫn tập đánh giá cuối.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-28 · Nghiệm thu simulator/polling tuần 4
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 18/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Nghiệm thu simulator/polling tuần 4 nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Review mapping, hợp đồng, runner và lỗi giả lập; chỉ review nhẹ trước EDA. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **18/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Review mapping, hợp đồng, runner và lỗi giả lập; chỉ review nhẹ trước EDA. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Nghiệm thu simulator/polling tuần 4”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Review polling cho thấy quota tổng không quá ATS và mô phỏng có script reset/seed/run/export.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Cùng cấu hình tái lập được đầu vào; công thức và đơn vị metrics đã ghi rõ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-28 · Báo cáo tuần 4
**Phụ trách:** Huy · **Ngày kế hoạch:** 18/10/2026 · **Tuần 4** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Báo cáo tuần 4 nhằm tạo môi trường hai kênh và baseline polling tái lập để làm nhóm đối chứng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Sơ đồ adapter, metrics và giới hạn mô phỏng; ghi vị trí runner và dữ liệu mẫu. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **18/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi chưa có sandbox hoặc cần bơm tải/lỗi không được gây ảnh hưởng shop thật. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Sơ đồ adapter, metrics và giới hạn mô phỏng; ghi vị trí runner và dữ liệu mẫu. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 4”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Báo cáo ghi kết quả simulator, không mô tả thành kết quả TikTok Shop/Shopee API.
- **LIÊN QUAN:** channel adapter, simulator A/B, polling, quota, workload runner, metrics.
- **XONG KHI — Tiêu chí gốc:** Người còn lại chạy lại được từ hướng dẫn; tách kết quả simulator với sandbox.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 5 — EDA, outbox, worker và đối soát

**Mục tiêu giai đoạn:** chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. **Lý do:** Nếu sự kiện mất sau commit hoặc gửi lặp, các kênh sẽ hiển thị tồn sai dù Core nội bộ vẫn đúng.


### H-29 · Transactional outbox trong PostgreSQL
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 19/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Transactional outbox trong PostgreSQL nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Ghi tồn và sự kiện cùng transaction; tách tiến trình Go worker; kiểm dừng ngay sau commit. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **19/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Ghi tồn và sự kiện cùng transaction; tách tiến trình Go worker; kiểm dừng ngay sau commit. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Transactional outbox trong PostgreSQL”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Bán 1 áo commit DB cùng event outbox; kill worker ngay sau commit, restart vẫn phát sự kiện.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Đơn thành công không mất sự kiện; rollback không để lại sự kiện giả; có test crash/restart.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-29 · Test outbox và chuẩn bị UI sự kiện
**Phụ trách:** Huy · **Ngày kế hoạch:** 19/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Test outbox và chuẩn bị UI sự kiện nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm crash/restart bằng HTTP test Go; event_id/correlation_id; thống nhất dữ liệu thông báo tồn/đơn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **19/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm crash/restart bằng HTTP test Go; event_id/correlation_id; thống nhất dữ liệu thông báo tồn/đơn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Test outbox và chuẩn bị UI sự kiện”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Test ghi event_id ngay khi transaction xong, UI chuẩn bị nhận chuỗi tồn thay đổi.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Có test sự kiện sau commit/rollback và hợp đồng để UI nối.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-30 · Hàng đợi bền vững và xử lý chống lặp
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 20/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Hàng đợi bền vững và xử lý chống lặp nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Go worker nhận việc bằng SKIP LOCKED, lease và retry state; commit nhận việc rồi mới gọi mạng; dedup theo event. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **20/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Go worker nhận việc bằng SKIP LOCKED, lease và retry state; commit nhận việc rồi mới gọi mạng; dedup theo event. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Nếu sự kiện mất sau commit hoặc gửi lặp, các kênh sẽ hiển thị tồn sai dù Core nội bộ vẫn đúng. Với riêng task “Hàng đợi bền vững và xử lý chống lặp”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Worker A đang lấy sự kiện thì chết, worker B nhận lại sau lease; dedup tránh trừ tồn hai lần.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Worker chết được nhận lại việc; xử lý lặp không lặp nghiệp vụ; chưa cần Redis/Kafka.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-30 · Cập nhật React qua SSE
**Phụ trách:** Huy · **Ngày kế hoạch:** 20/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Cập nhật React qua SSE nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Nối luồng sự kiện được xác thực; cập nhật cache; reconnect lấy snapshot; khi app resume đồng bộ lại; đo origin WebView. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **20/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Nối luồng sự kiện được xác thực; cập nhật cache; reconnect lấy snapshot; khi app resume đồng bộ lại; đo origin WebView. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Khôi phục:** reconnect/resume phải fetch snapshot authoritative thay vì chỉ phát lại tất cả event cũ.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Cập nhật React qua SSE”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Màn Kho nhận SSE thay đổi 12→11, mất mạng mở lại lấy snapshot thật thay vì tin event cũ.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Web/Android/iOS không lặp kết nối hoặc hiển thị snapshot cũ; fallback polling chỉ đọc khi cần.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-31 · Version và chống ghi đè cũ
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 21/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Version và chống ghi đè cũ nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Version theo SKU; xử lý tuần tự theo listing; chỉ gộp các cập nhật tồn phù hợp, không làm mất sự kiện đơn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **21/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Version theo SKU; xử lý tuần tự theo listing; chỉ gộp các cập nhật tồn phù hợp, không làm mất sự kiện đơn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Nếu sự kiện mất sau commit hoặc gửi lặp, các kênh sẽ hiển thị tồn sai dù Core nội bộ vẫn đúng. Với riêng task “Version và chống ghi đè cũ”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Event tồn version 8 tới sau version 9, adapter bỏ phiên bản 8 để không nâng tồn cũ.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Event đến sai thứ tự không ghi đè tồn mới; có test và log version.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-31 · Kiểm event trùng và đảo thứ tự
**Phụ trách:** Huy · **Ngày kế hoạch:** 21/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Kiểm event trùng và đảo thứ tự nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Fault injector; so version listing và UI; kiểm khi mất kết nối rồi nhận lại sự kiện. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **21/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Fault injector; so version listing và UI; kiểm khi mất kết nối rồi nhận lại sự kiện. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Kiểm event trùng và đảo thứ tự”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tắt mạng Android 1 phút, có hai event đảo thứ tự; UI khi kết nối lại hiển thị version mới.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** UI lấy lại trạng thái mới nhất; kết quả gắn event_id/commit để đối chiếu.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-32 · Retry, backoff và hàng lỗi
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 22/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Retry, backoff và hàng lỗi nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Giới hạn retry, thêm jitter/dead-letter; timeout từng API; không giữ transaction DB trong lúc chờ sàn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **22/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Giới hạn retry, thêm jitter/dead-letter; timeout từng API; không giữ transaction DB trong lúc chờ sàn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Retry, backoff và hàng lỗi”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** API kênh trả 503 liên tục, worker backoff có jitter rồi đưa dead-letter sau giới hạn.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Lỗi tạm được thử lại có giới hạn; lỗi nghiệp vụ dừng đúng và có đường xử lý.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-32 · Màn lỗi đồng bộ và thử lại
**Phụ trách:** Huy · **Ngày kế hoạch:** 22/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Màn lỗi đồng bộ và thử lại nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Nguyên nhân, số lần retry, hàng lỗi; thao tác thử lại cần quyền và xác nhận; không giấu lỗi vĩnh viễn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **22/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Nguyên nhân, số lần retry, hàng lỗi; thao tác thử lại cần quyền và xác nhận; không giấu lỗi vĩnh viễn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Màn lỗi đồng bộ và thử lại”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhân viên có quyền nhấn Thử lại cho một lỗi đồng bộ, không tạo đơn thứ hai.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Retry không trừ tồn lần nữa và hiển thị đúng kết quả backend.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-33 · Đối soát định kỳ
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 23/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Đối soát định kỳ nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: So snapshot theo contract; phân loại lệch; sửa có version/audit, tránh vòng lặp đồng bộ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **23/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** So snapshot theo contract; phân loại lệch; sửa có version/audit, tránh vòng lặp đồng bộ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Đối soát định kỳ”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Kênh A hiển thị 9 chiếc trong khi Core muốn 7, bộ đối soát phát hiện và sửa với audit.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Sau lỗi mô phỏng, listing và Core trở về trạng thái mong đợi; lưu số liệu trước/sau.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-33 · Đo latency và lưu fixture monitor
**Phụ trách:** Huy · **Ngày kế hoạch:** 23/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Đo latency và lưu fixture monitor nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đo API/DB, Core-event-UI và kênh-kênh riêng; ghi máy/tải; lưu cửa sổ lag/retry/fault có nhãn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **23/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đo API/DB, Core-event-UI và kênh-kênh riêng; ghi máy/tải; lưu cửa sổ lag/retry/fault có nhãn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Đo latency và lưu fixture monitor”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tách 20 ms xử lý Go, 100 ms worker, 1,2 s phản hồi kênh trong đồ thị latency.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Có raw timestamp cho từng đoạn; mục tiêu UI không bị gán thành cam kết tốc độ sàn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-34 · Diễn tập sự cố EDA toàn luồng
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 24/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Diễn tập sự cố EDA toàn luồng nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tắt/bật worker, lặp event, đảo version, timeout; đối chiếu balance/ledger/listing sau đối soát. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **24/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tắt/bật worker, lặp event, đảo version, timeout; đối chiếu balance/ledger/listing sau đối soát. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Diễn tập sự cố EDA toàn luồng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Dừng worker 10 phút rồi bật: backlog được tiêu hóa, tồn và ledger vẫn khớp sau đối soát.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Không mất đơn hoặc trừ lặp; phục hồi được công việc đang dở; có log kiểm chứng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-34 · So polling với EDA và kiểm runner
**Phụ trách:** Huy · **Ngày kế hoạch:** 24/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** So polling với EDA và kiểm runner nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Cùng Core/buffer/seed/tải, chỉ đổi đồng bộ; chạy bằng runner đã dựng; xuất raw và config. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **24/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Cùng Core/buffer/seed/tải, chỉ đổi đồng bộ; chạy bằng runner đã dựng; xuất raw và config. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “So polling với EDA và kiểm runner”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chạy polling và EDA với cùng 1.000 đơn, cùng buffer, cùng seed để đối chiếu công bằng.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Có smoke thực nghiệm lặp lại được; không chỉnh tay số liệu để làm EDA đẹp hơn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-35 · Nghiệm thu EDA và quyền sàn tuần 5
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 25/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Nghiệm thu EDA và quyền sàn tuần 5 nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Review phục hồi lỗi và kiểm lại tài khoản/API đã xác minh từ 04/10; chuẩn bị adapter thật. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **25/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Review phục hồi lỗi và kiểm lại tài khoản/API đã xác minh từ 04/10; chuẩn bị adapter thật. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Kênh ngoài có ID, API scope, quota và thời điểm xác nhận riêng; bỏ kiểm chứng có thể map nhầm shop hoặc tuyên bố tích hợp chưa tồn tại. Với riêng task “Nghiệm thu EDA và quyền sàn tuần 5”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhóm nghiệm thu crash/retry và xác minh token sandbox có quyền cập nhật tồn trước khi tích hợp.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Có checklist quyền, token và API cần dùng; không đợi tới hôm nay mới chọn sàn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-35 · Báo cáo tuần 5
**Phụ trách:** Huy · **Ngày kế hoạch:** 25/10/2026 · **Tuần 5** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Báo cáo tuần 5 nhằm chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Cập nhật sơ đồ outbox + Go worker, SSE, fault drill; ghi lý do chưa cần broker riêng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **25/10/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Cập nhật sơ đồ outbox + Go worker, SSE, fault drill; ghi lý do chưa cần broker riêng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 5”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Sơ đồ kiến trúc giải thích vì sao dùng PostgreSQL outbox + Go worker, chưa cần Kafka.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Tiêu chí gốc:** Tài liệu đúng hệ thống đang chạy và có liên kết bằng chứng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 6 — Kết nối marketplace sandbox thật

**Mục tiêu giai đoạn:** chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. **Lý do:** Simulator không thể chứng minh chữ ký webhook, quota, token, phản hồi lỗi hoặc quyền API thực tế của sàn.


### H-36 · Kết nối adapter Go với sandbox thật
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 26/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Kết nối adapter Go với sandbox thật nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Dùng tài khoản đã xác minh; xác thực/refresh token; ghi nền tảng, môi trường, API version và quyền. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **26/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Dùng tài khoản đã xác minh; xác thực/refresh token; ghi nền tảng, môi trường, API version và quyền. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Kênh ngoài có ID, API scope, quota và thời điểm xác nhận riêng; bỏ kiểm chứng có thể map nhầm shop hoặc tuyên bố tích hợp chưa tồn tại. Với riêng task “Kết nối adapter Go với sandbox thật”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Adapter kết nối Development Shop thật, gọi endpoint hợp lệ và che access token khỏi log.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Có phản hồi API thật; secret chỉ ở server và log đã che dữ liệu nhạy cảm.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-36 · Shop thử và bảng quyền API
**Phụ trách:** Huy · **Ngày kế hoạch:** 26/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Shop thử và bảng quyền API nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tạo 4 SKU sandbox; ghi API đọc/ghi/đơn/webhook được cấp, rate limit và môi trường. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **26/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tạo 4 SKU sandbox; ghi API đọc/ghi/đơn/webhook được cấp, rate limit và môi trường. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Kênh ngoài có ID, API scope, quota và thời điểm xác nhận riêng; bỏ kiểm chứng có thể map nhầm shop hoặc tuyên bố tích hợp chưa tồn tại. Với riêng task “Shop thử và bảng quyền API”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tạo 4 SKU trong shop thử, đánh dấu API read/write order nào thực sự được cấp.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Có danh sách quyền đã kiểm chứng; không ghi endpoint chưa được cấp là đã tích hợp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-37 · Import listing và mapping thật
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 27/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Import listing và mapping thật nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đọc product/variant ID của shop; ánh xạ UUID; kiểm scope shop, không khớp chỉ bằng tên. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **27/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đọc product/variant ID của shop; ánh xạ UUID; kiểm scope shop, không khớp chỉ bằng tên. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Simulator không thể chứng minh chữ ký webhook, quota, token, phản hồi lỗi hoặc quyền API thực tế của sàn. Với riêng task “Import listing và mapping thật”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Listing áo đen size M có ID ngoài, map chính xác đến variant UUID trong Core.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** 4 SKU mẫu được ánh xạ đúng; lỗi/trùng/mất quyền không tạo mapping sai.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-37 · Nối màn kênh với shop sandbox
**Phụ trách:** Huy · **Ngày kế hoạch:** 27/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Nối màn kênh với shop sandbox nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Hiện shop/environment/quyền; import/mapping; che dữ liệu nhạy cảm trong ảnh và log. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **27/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Hiện shop/environment/quyền; import/mapping; che dữ liệu nhạy cảm trong ảnh và log. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Nối màn kênh với shop sandbox”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Giao diện mapping hiển thị tên shop, môi trường sandbox và trạng thái cho phép ghi.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Web và app hiển thị cùng mapping; không lẫn simulator với shop nền tảng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-38 · Cập nhật tồn sang sandbox
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 28/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Cập nhật tồn sang sandbox nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chuẩn hóa physical/reserved/available theo API; worker giới hạn tốc độ, version và kiểm phản hồi. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **28/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chuẩn hóa physical/reserved/available theo API; worker giới hạn tốc độ, version và kiểm phản hồi. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Cập nhật tồn sang sandbox”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Core ATS đổi 7→6, worker gửi tồn tới shop và đợi xác nhận mới hiển thị đã đồng bộ.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Tồn hiển thị bên nền tảng khớp sau xác nhận; không đánh đồng gửi request với đã đồng bộ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-38 · Đối chiếu tồn trước/sau đồng bộ
**Phụ trách:** Huy · **Ngày kế hoạch:** 28/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Đối chiếu tồn trước/sau đồng bộ nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Theo dõi POS tới kênh; chụp UI/shop và request ID; thử sai SKU/cập nhật bị từ chối. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **28/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Theo dõi POS tới kênh; chụp UI/shop và request ID; thử sai SKU/cập nhật bị từ chối. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Đối chiếu tồn trước/sau đồng bộ”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chụp màn POS, Seller App và shop trước/sau bán để kiểm cùng SKU giảm đúng một lần.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Ảnh và log chứng minh số tồn tại từng mốc, kể cả trường hợp thất bại.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-39 · Nhận đơn và vòng đời kênh
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 29/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Nhận đơn và vòng đời kênh nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Webhook hoặc polling chính thức; kiểm chữ ký khi nền tảng hỗ trợ; map đơn/hủy và chống event lặp. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **29/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Webhook hoặc polling chính thức; kiểm chữ ký khi nền tảng hỗ trợ; map đơn/hủy và chống event lặp. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Simulator không thể chứng minh chữ ký webhook, quota, token, phản hồi lỗi hoặc quyền API thực tế của sàn. Với riêng task “Nhận đơn và vòng đời kênh”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đơn sandbox có external order ID, webhook được kiểm chữ ký và xử lý idempotent vào Core.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Đơn sandbox đi qua Inventory Core đúng một lần; có minh chứng tạo/hủy và số dư.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-39 · Test đơn sandbox và nhật ký
**Phụ trách:** Huy · **Ngày kế hoạch:** 29/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Test đơn sandbox và nhật ký nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tạo đơn qua công cụ nền tảng; thử hủy; đối chiếu trạng thái giữa shop, Seller App và Core. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **29/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tạo đơn qua công cụ nền tảng; thử hủy; đối chiếu trạng thái giữa shop, Seller App và Core. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Simulator không thể chứng minh chữ ký webhook, quota, token, phản hồi lỗi hoặc quyền API thực tế của sàn. Với riêng task “Test đơn sandbox và nhật ký”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tạo một đơn thử trên shop, hủy, đối chiếu order ID và ledger trong màn Đơn.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Có order ID, ảnh và tồn cuối; không dùng đơn tự bơm nội bộ thay bằng chứng sandbox.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-40 · Đối soát, token hết hạn và quota
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 30/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Đối soát, token hết hạn và quota nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Thử quyền/token lỗi, API giới hạn, listing khóa; lỗi không tạo được ở sandbox dùng replay nội bộ có nhãn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **30/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Thử quyền/token lỗi, API giới hạn, listing khóa; lỗi không tạo được ở sandbox dùng replay nội bộ có nhãn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Kênh ngoài có ID, API scope, quota và thời điểm xác nhận riêng; bỏ kiểm chứng có thể map nhầm shop hoặc tuyên bố tích hợp chưa tồn tại. Với riêng task “Đối soát, token hết hạn và quota”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Token hết hạn giữa đồng bộ, adapter xin refresh hoặc yêu cầu cấp lại, không âm thầm báo success.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Có phục hồi/đối soát; không ghi nhận lỗi replay là quan sát trên sàn thật.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-40 · Hợp đồng mô hình Go–Python/API ngoài
**Phụ trách:** Huy · **Ngày kế hoạch:** 30/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Hợp đồng mô hình Go–Python/API ngoài nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: feature_id/model_id/version, input/output, horizon/tần suất; tách mô hình tự deploy và provider API. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **30/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** feature_id/model_id/version, input/output, horizon/tần suất; tách mô hình tự deploy và provider API. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Hợp đồng mô hình Go–Python/API ngoài”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Contract dự báo trả horizon=7, 7 giá trị tương ứng; detector trả score khác schema.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Có schema và mẫu hợp lệ/lỗi; mô hình dự báo và detector không dùng nhầm đầu vào.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-41 · Demo sandbox + POS trọn luồng
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 31/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Demo sandbox + POS trọn luồng nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bán ở hai nguồn, hủy và đối soát; liên kết request/order/event ID; giữ tải nhẹ trên nền tảng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **31/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bán ở hai nguồn, hủy và đối soát; liên kết request/order/event ID; giữ tải nhẹ trên nền tảng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Demo sandbox + POS trọn luồng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Bán một đơn POS và một đơn sandbox, kiểm trạng thái của cùng SKU không âm, quay luồng evidence.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Có video, log và ảnh tồn trước/sau của cùng luồng thực tế.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-41 · Đóng gói bằng chứng marketplace
**Phụ trách:** Huy · **Ngày kế hoạch:** 31/10/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Đóng gói bằng chứng marketplace nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Video, listing/order export, log và API version; tổng hợp phản hồi thầy về số kênh. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **31/10/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Video, listing/order export, log và API version; tổng hợp phản hồi thầy về số kênh. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Kênh ngoài có ID, API scope, quota và thời điểm xác nhận riêng; bỏ kiểm chứng có thể map nhầm shop hoặc tuyên bố tích hợp chưa tồn tại. Với riêng task “Đóng gói bằng chứng marketplace”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Gói ảnh có external order ID, thời điểm, API version và link video demo đầy đủ.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Bộ bằng chứng cùng một luồng và truy cập được; điều chưa được xác nhận vẫn ghi mở.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-42 · Nghiệm thu tích hợp kênh tuần 6
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 01/11/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Nghiệm thu tích hợp kênh tuần 6 nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Review adapter và minh chứng; ghi giới hạn quyền/API; xác nhận số kênh theo phản hồi thầy. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **01/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Review adapter và minh chứng; ghi giới hạn quyền/API; xác nhận số kênh theo phản hồi thầy. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Nghiệm thu tích hợp kênh tuần 6”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Ghi phạm vi một shop sandbox đã chứng minh và đánh dấu quyền thiếu là blocker, không nhận hai sàn đã xong.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Luồng sandbox thật và simulator tách nhãn; việc thiếu quyền chưa được tính hoàn tất.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-42 · Báo cáo tuần 6 và chốt danh sách model
**Phụ trách:** Huy · **Ngày kế hoạch:** 01/11/2026 · **Tuần 6** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Báo cáo tuần 6 và chốt danh sách model nhằm chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bảng tính năng → mô hình local/API → contract → quyền sử dụng; ghi lựa chọn hỗ trợ/mở rộng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **01/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bảng tính năng → mô hình local/API → contract → quyền sử dụng; ghi lựa chọn hỗ trợ/mở rộng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Báo cáo tuần 6 và chốt danh sách model”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Bảng chỉ ra chức năng dự báo dùng model nào, monitor dùng model nào, nguồn/tên/version.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Tiêu chí gốc:** Danh sách có tên/version/nguồn và đường dẫn ở Ghi chú; không còn mã QD04 không có nơi tra.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 7 — Dịch vụ và lựa chọn mô hình AI

**Mục tiêu giai đoạn:** đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. **Lý do:** Nếu không chốt model/version/input/output và baseline công bằng, chọn model sẽ thành thao tác giao diện không có giá trị kiểm chứng.


### H-43 · Danh mục mô hình và chọn theo tính năng
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 02/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Danh mục mô hình và chọn theo tính năng nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Go lưu feature/model/version, loại tự deploy/API và cấu hình; kiểm tương thích input/output. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **02/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Go lưu feature/model/version, loại tự deploy/API và cấu hình; kiểm tương thích input/output. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Danh mục mô hình và chọn theo tính năng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Feature demand_forecast chỉ cho phép naive/ARIMA/LSTM/API có đúng contract, không hiện IF detector.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Mỗi tính năng chỉ hiện mô hình dùng được; cấu hình có kiểm tra quyền và lưu lịch sử.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-43 · Chia dữ liệu và baseline dự báo
**Phụ trách:** Huy · **Ngày kế hoạch:** 02/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Chia dữ liệu và baseline dự báo nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chia theo thời gian; naive/ARIMA; scaler chỉ fit train; chốt horizon và quy tắc zero demand. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **02/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chia theo thời gian; naive/ARIMA; scaler chỉ fit train; chốt horizon và quy tắc zero demand. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Chia dữ liệu và baseline dự báo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chia doanh số tháng 1–8 train, tháng 9 validation, tháng 10 test; không trộn ngẫu nhiên.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Baseline chạy được, split được lưu; tập test cuối chưa dùng để chọn tham số.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-44 · API cấu hình và gọi mô hình
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 03/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** API cấu hình và gọi mô hình nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Lưu lựa chọn, version/tham số; hợp đồng HTTP Go–Python/API ngoài; timeout và kiểm đầu ra. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **03/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Lưu lựa chọn, version/tham số; hợp đồng HTTP Go–Python/API ngoài; timeout và kiểm đầu ra. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “API cấu hình và gọi mô hình”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Cấu hình model A trong DB, lần inference ghi cả model được yêu cầu và model thật được chạy.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Log có model yêu cầu/thực chạy và input version; kết quả sai không được sửa tồn trực tiếp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-44 · Màn React chọn model theo tính năng
**Phụ trách:** Huy · **Ngày kế hoạch:** 03/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** Màn React chọn model theo tính năng nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Dropdown feature/model, loại local/API, version/trạng thái; lưu cấu hình và đọc lại trên web/app. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **03/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Dropdown feature/model, loại local/API, version/trạng thái; lưu cấu hình và đọc lại trên web/app. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Màn React chọn model theo tính năng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đổi model từ local sang provider trong UI, reload vẫn giữ cấu hình và gọi đúng model.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Tải lại còn lựa chọn; lần gọi tiếp dùng đúng model; log backend xác nhận.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-45 · Phục vụ mô hình Python nội bộ
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 04/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Phục vụ mô hình Python nội bộ nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Dịch vụ inference riêng, bắt đầu từ baseline đã có; warm-up/health/model version; tách huấn luyện khỏi Go API. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **04/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Dịch vụ inference riêng, bắt đầu từ baseline đã có; warm-up/health/model version; tách huấn luyện khỏi Go API. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Phục vụ mô hình Python nội bộ”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Go POST dữ liệu tới Python inference service trả dãy dự báo 7 ngày và model_version.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Go gọi được mô hình thật qua contract; không cần đợi LSTM huấn luyện xong để test tích hợp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-45 · Huấn luyện LSTM nhỏ có giới hạn
**Phụ trách:** Huy · **Ngày kế hoạch:** 04/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Huấn luyện LSTM nhỏ có giới hạn nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Một cấu hình nhỏ, early stopping; so validation với baseline; lưu preprocessing/seed/thời gian. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **04/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Một cấu hình nhỏ, early stopping; so validation với baseline; lưu preprocessing/seed/thời gian. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Huấn luyện LSTM nhỏ có giới hạn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** LSTM nhỏ huấn luyện với early stopping; nếu MAE tệ hơn naive thì báo thật.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Có artifact và kết quả thật; không mặc định LSTM tốt hơn mô hình đơn giản.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-46 · Tích hợp API mô hình bên ngoài
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 05/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Bị chặn

- **WHAT — Làm gì?** Tích hợp API mô hình bên ngoài nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Provider đã thử tuần 1; timeout/quota/chi phí; chỉ gửi dữ liệu được phép và giữ khóa ở server. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **05/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Provider đã thử tuần 1; timeout/quota/chi phí; chỉ gửi dữ liệu được phép và giữ khóa ở server. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Phân biệt:** response mock là kiểm thử contract, không chứng minh tích hợp được provider thật.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Tích hợp API mô hình bên ngoài”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Provider API trả dự báo thật, ghi quota/chi phí và version; giả lập response không tính hoàn thành.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Có response thật, log model/version và số lần gọi; mock không được tính là tích hợp thật.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-46 · So mô hình local/API cùng contract
**Phụ trách:** Huy · **Ngày kế hoạch:** 05/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** So mô hình local/API cùng contract nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Cùng horizon/tần suất/input; đo sai số, latency và chi phí; ghi phiên bản và lỗi gọi API. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **05/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Cùng horizon/tần suất/input; đo sai số, latency và chi phí; ghi phiên bản và lỗi gọi API. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “So mô hình local/API cùng contract”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** So naive, LSTM và TimeGPT chỉ khi cùng time window, horizon, input hợp lệ và có quyền dữ liệu.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** So sánh đúng nhiệm vụ; dữ liệu ngoài quyền sử dụng không được gửi tới provider.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-47 · Fallback an toàn và audit AI
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 06/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Đang làm

- **WHAT — Làm gì?** Fallback an toàn và audit AI nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Output sai/timeout dùng policy fallback; log requested/effective model; dùng dự báo còn hiệu lực ngoài đường reserve. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **06/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Output sai/timeout dùng policy fallback; log requested/effective model; dùng dự báo còn hiệu lực ngoài đường reserve. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Fallback an toàn và audit AI”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Provider timeout, hệ thống dùng forecast baseline an toàn; reserve vẫn do Go/PostgreSQL quyết định.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Mô hình lỗi không làm chậm giữ hàng vô hạn hoặc làm sai bất biến tồn kho.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-47 · UI kết quả AI và trạng thái lỗi
**Phụ trách:** Huy · **Ngày kế hoạch:** 06/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Đã xong

- **WHAT — Làm gì?** UI kết quả AI và trạng thái lỗi nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Model thực chạy, lần chạy, dữ liệu cũ, fallback/quota; màn hình mobile không che cảnh báo. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **06/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Model thực chạy, lần chạy, dữ liệu cũ, fallback/quota; màn hình mobile không che cảnh báo. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “UI kết quả AI và trạng thái lỗi”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Màn AI hiển thị Model yêu cầu: API; Model sử dụng: naive fallback, kèm thời gian cập nhật.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Người dùng phân biệt model đã chọn với model dự phòng và biết kết quả có còn hiệu lực.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-48 · Demo đổi model và đặc tả session policy
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 07/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Demo đổi model và đặc tả session policy nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đổi local/API với cùng input; đối chiếu log; viết trước budget/TTL và vòng đời session lock để làm 12/11. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **07/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đổi local/API với cùng input; đối chiếu log; viết trước budget/TTL và vòng đời session lock để làm 12/11. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Không đánh đồng:** ngân sách session/TTL không phải reservation của order, và không được cộng trùng buffer.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Demo đổi model và đặc tả session policy”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Demo đổi model giữ nguyên input; session policy khóa ngân sách riêng với hold đơn.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Đổi model có hiệu lực thật; đặc tả tách giữ phiên với reservation của đơn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-48 · Chuẩn bị sớm baseline tối ưu rút gọn
**Phụ trách:** Huy · **Ngày kế hoạch:** 07/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Chuẩn bị sớm baseline tối ưu rút gọn nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Cài Newsvendor/quantile phù hợp bài toán nhỏ; ghi hàm chi phí/giả định; test dữ liệu tổng hợp và đối chiếu tính tay. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **07/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Cài Newsvendor/quantile phù hợp bài toán nhỏ; ghi hàm chi phí/giả định; test dữ liệu tổng hợp và đối chiếu tính tay. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Chuẩn bị sớm baseline tối ưu rút gọn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tính quantile Newsvendor từ chi phí thiếu hàng/dư hàng trên dữ liệu tổng hợp, so tính tay.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Baseline có bản chạy trước tuần thực nghiệm; không gọi là DRJCCP đầy đủ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-49 · Nghiệm thu tích hợp mô hình tuần 7
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 08/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Nghiệm thu tích hợp mô hình tuần 7 nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Review registry, local/API, fallback, UI và contract; chốt mô hình đủ dùng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **08/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Review registry, local/API, fallback, UI và contract; chốt mô hình đủ dùng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Nghiệm thu tích hợp mô hình tuần 7”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Review model registry, API thật và fallback, phân biệt model chưa huấn luyện xong.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Có demo chọn mô hình theo tính năng; nguồn model, phiên bản và giới hạn được ghi rõ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-49 · Báo cáo tuần 7
**Phụ trách:** Huy · **Ngày kế hoạch:** 08/11/2026 · **Tuần 7** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Báo cáo tuần 7 nhằm đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bảng model/version/feature/provider; trạng thái LSTM, baseline và nguồn dữ liệu; ghi giới hạn tích hợp. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **08/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bảng model/version/feature/provider; trạng thái LSTM, baseline và nguồn dữ liệu; ghi giới hạn tích hợp. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 7”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Báo cáo liệt kê metric, artifact và seed cho baseline/LSTM, không nhận kết quả demo là kết quả khoa học.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Tiêu chí gốc:** Có vị trí artifact và log minh chứng; không đánh dấu model chưa chạy là hoàn thành.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 8 — AI policy, buffer và Sync Health Monitor

**Mục tiêu giai đoạn:** chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. **Lý do:** Dự báo không chính xác, cũ hoặc lỗi không được phép trực tiếp sửa tồn hay làm hỏng reserve của đơn.


### H-50 · Policy Dynamic Safety Buffer
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 09/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Policy Dynamic Safety Buffer nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Forecast + sync delay thành buffer; kiểm giới hạn 0..on_hand-reserved; tách giá trị đề xuất/áp dụng và thời hạn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **09/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Forecast + sync delay thành buffer; kiểm giới hạn 0..on_hand-reserved; tách giá trị đề xuất/áp dụng và thời hạn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Policy Dynamic Safety Buffer”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Forecast thấy nhu cầu tăng từ 10 lên 20/ngày, policy đề xuất buffer 8→15 nhưng vẫn chặn bởi on_hand−reserved.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Có unit test biên, dữ liệu cũ/SKU mới và quy tắc khi dự báo không hợp lệ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-50 · Hiệu chỉnh buffer trên validation
**Phụ trách:** Huy · **Ngày kế hoạch:** 09/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Hiệu chỉnh buffer trên validation nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chọn tham số bằng validation; so fixed buffer; rà đơn vị forecast, độ trễ và tồn vật lý. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **09/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chọn tham số bằng validation; so fixed buffer; rà đơn vị forecast, độ trễ và tồn vật lý. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Hiệu chỉnh buffer trên validation”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chọn hệ số buffer trên validation, chấp nhận trade-off bán được ít hơn để giảm oversell.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Có tham số đóng băng và trade-off; không tune bằng tập test cuối.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-51 · Tích hợp buffer và publish
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 10/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Tích hợp buffer và publish nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tính ngoài transaction, đọc lại tồn và áp dụng có kiểm tra trong transaction; outbox và gộp cập nhật hợp lệ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **10/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tính ngoài transaction, đọc lại tồn và áp dụng có kiểm tra trong transaction; outbox và gộp cập nhật hợp lệ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Tích hợp buffer và publish”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Model đề xuất buffer 12 khi POS đang reserve; Go recheck tồn trong transaction trước khi áp dụng.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Reserve tranh chấp với buffer vẫn đúng tồn; không giữ khóa database lúc gọi mô hình.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-51 · UI buffer và lý do điều chỉnh
**Phụ trách:** Huy · **Ngày kế hoạch:** 10/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** UI buffer và lý do điều chỉnh nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Forecast, buffer đề xuất/áp dụng, model/version; override cần quyền/lý do; hiển thị ATS từ server. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **10/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Forecast, buffer đề xuất/áp dụng, model/version; override cần quyền/lý do; hiển thị ATS từ server. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “UI buffer và lý do điều chỉnh”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** UI cho biết buffer đề xuất 12, thực áp dụng 10 do policy giới hạn; có lý do override.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Không trừ buffer lần nữa trên frontend; lịch sử override và cập nhật UI đúng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-52 · Đặc trưng cho Sync Health Monitor
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 11/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Đặc trưng cho Sync Health Monitor nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tạo cửa sổ lag/retry/discrepancy/queue age từ log đã có; gắn detector/version và schema riêng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **11/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tạo cửa sổ lag/retry/discrepancy/queue age từ log đã có; gắn detector/version và schema riêng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Đặc trưng cho Sync Health Monitor”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Log có lag đồng bộ, số retry, tuổi hàng đợi; chuyển thành features có đơn vị thống nhất.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Đặc trưng đúng tần suất/đơn vị; log lỗi kỹ thuật không bị coi tự động là nhu cầu tăng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-52 · Fit Isolation Forest và baseline monitor
**Phụ trách:** Huy · **Ngày kế hoạch:** 11/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Fit Isolation Forest và baseline monitor nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Log bình thường/fault đã lưu; rule baseline và IF; LOF chỉ mở rộng khi đủ thời gian; lưu schema đặc trưng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **11/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Log bình thường/fault đã lưu; rule baseline và IF; LOF chỉ mở rộng khi đủ thời gian; lưu schema đặc trưng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Fit Isolation Forest và baseline monitor”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** IF thấy chuỗi lag bất thường và so với rule threshold trên nhãn fault đã chuẩn bị.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Có detector thật, nhãn đánh giá và test đầu vào sai; không dùng độ tin cậy chưa được định nghĩa.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-53 · Cảnh báo và session lock giới hạn
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 12/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Cảnh báo và session lock giới hạn nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tích hợp monitor; cài prototype giữ phiên theo đặc tả 07/11, budget/TTL riêng; ghi nguồn tín hiệu burst. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **12/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tích hợp monitor; cài prototype giữ phiên theo đặc tả 07/11, budget/TTL riêng; ghi nguồn tín hiệu burst. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Không đánh đồng:** ngân sách session/TTL không phải reservation của order, và không được cộng trùng buffer.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Cảnh báo và session lock giới hạn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Lag tăng gây cảnh báo, prototype session lock giữ tối đa 3 chiếc trong TTL; hết hạn phải nhả riêng khỏi order reservation.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Hết hạn/nhả phiên đúng; không cộng trùng với reserved hoặc buffer; phạm vi prototype được ghi rõ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-53 · UI monitor và session policy
**Phụ trách:** Huy · **Ngày kế hoạch:** 12/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** UI monitor và session policy nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Hiện cảnh báo, model, score/ngưỡng có giải thích; bật/tắt policy theo quyền; xem budget/TTL. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **12/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Hiện cảnh báo, model, score/ngưỡng có giải thích; bật/tắt policy theo quyền; xem budget/TTL. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Không đánh đồng:** ngân sách session/TTL không phải reservation của order, và không được cộng trùng buffer.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “UI monitor và session policy”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Màn Monitor hiển thị ngưỡng và thời hạn lock; score 0,8 không được tự gọi là xác suất lỗi 80%.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Có trạng thái hoạt động/hết hạn; score không bị trình bày thành xác suất nếu chưa hiệu chuẩn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-54 · Kiểm xung đột các chính sách
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 13/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm xung đột các chính sách nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Reserve + buffer update + giữ/nhả phiên đồng thời trên PostgreSQL; kiểm tổng ngân sách tồn và fallback. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **13/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Reserve + buffer update + giữ/nhả phiên đồng thời trên PostgreSQL; kiểm tổng ngân sách tồn và fallback. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Kiểm xung đột các chính sách”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** POS reserve cùng lúc AI tăng buffer và session lock hết hạn; tổng ngân sách phải không vượt on_hand.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Không âm/lặp giữ hàng; có test thứ tự sự kiện, hết hạn và mất mô hình.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-54 · Smoke ablation và khóa thực nghiệm
**Phụ trách:** Huy · **Ngày kế hoạch:** 13/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Smoke ablation và khóa thực nghiệm nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bật/tắt từng module; sanity check baseline tối ưu đã làm 07/11; chốt seeds/cấu hình/ma trận EX01–EX08. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **13/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bật/tắt từng module; sanity check baseline tối ưu đã làm 07/11; chốt seeds/cấu hình/ma trận EX01–EX08. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Smoke ablation và khóa thực nghiệm”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tắt từng module AI thử kết quả có thay đổi hợp lý trước khi khóa 8 cấu hình EX.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Tắt module có hiệu lực thật; có cấu hình và kiểm đầu ra trước các lượt chạy cuối.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-55 · Demo burst đã tích hợp AI
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 14/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Demo burst đã tích hợp AI nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bơm burst nội bộ bằng runner; theo dõi inference/buffer/lock/worker/UI; sandbox chỉ thử nhẹ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **14/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bơm burst nội bộ bằng runner; theo dõi inference/buffer/lock/worker/UI; sandbox chỉ thử nhẹ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Demo burst đã tích hợp AI”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Runner sinh burst 500 đơn nội bộ, dashboard theo dõi worker backlog, inference latency và quyết định buffer.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Có input/config/log/output cùng phiên chạy; không tuyên bố kết quả simulator là tải thật của sàn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-55 · Model card và hồ sơ AI
**Phụ trách:** Huy · **Ngày kế hoạch:** 14/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Model card và hồ sơ AI nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Lưu model/preprocessing/fallback/ngưỡng/dữ liệu; kiểm scaler fit train; zero demand/SKU mới; ghi prototype. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **14/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Lưu model/preprocessing/fallback/ngưỡng/dữ liệu; kiểm scaler fit train; zero demand/SKU mới; ghi prototype. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Model card và hồ sơ AI”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Model card ghi dữ liệu train/validation/test, preprocessor, seed và các trường hợp dự báo không đáng tin.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Artifact nạp lại được; nguồn, split và giới hạn rõ ràng cho từng mô hình.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-56 · Nghiệm thu AI và khóa cấu hình tuần 8
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 15/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Nghiệm thu AI và khóa cấu hình tuần 8 nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Review bất biến, policy, mô hình và runner; khóa seed/metrics/cấu hình trước đánh giá cuối. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **15/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Review bất biến, policy, mô hình và runner; khóa seed/metrics/cấu hình trước đánh giá cuối. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Nghiệm thu AI và khóa cấu hình tuần 8”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Trước 17/11, khóa metrics/seed/model/config; sau này không được sửa quy tắc theo kết quả test.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Có ma trận thực nghiệm và giới hạn; chưa mở tập test cuối để tinh chỉnh.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-56 · Báo cáo tuần 8
**Phụ trách:** Huy · **Ngày kế hoạch:** 15/11/2026 · **Tuần 8** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Báo cáo tuần 8 nhằm chuyển kết quả AI thành đề xuất buffer/cảnh báo có hàng rào an toàn và khả năng giải thích. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tổng hợp khả năng/giới hạn; ghi thống nhất ngưỡng/metric với thầy và cấu hình đóng băng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **15/11/2026**. Trong hệ thống, công việc này có ý nghĩa khi nhu cầu/delay thay đổi hoặc hệ thống phát hiện đồng bộ bất thường. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tổng hợp khả năng/giới hạn; ghi thống nhất ngưỡng/metric với thầy và cấu hình đóng băng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 8”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Báo cáo tuần 8 nêu rõ những giới hạn mô hình và danh sách điều kiện được phép chạy EX01–EX08.
- **LIÊN QUAN:** forecast, Dynamic Safety Buffer, Isolation Forest, monitor, session policy, Inventory Core.
- **XONG KHI — Tiêu chí gốc:** Có checklist sẵn sàng thực nghiệm; thiếu baseline/runner phải xử lý trước khi chạy cuối.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 9 — EX01–EX08 và bằng chứng thực nghiệm

**Mục tiêu giai đoạn:** đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. **Lý do:** Nếu thay nhiều biến hoặc chọn kết quả đẹp, không thể kết luận EDA/AI thật sự cải thiện hệ thống.


### H-57 · Kiểm lại runner và diễn tập thực nghiệm
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 16/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm lại runner và diễn tập thực nghiệm nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Dùng runner dựng từ 17/10; kiểm reset DB, seed, hash/config, export raw; chạy thử một cấu hình nhỏ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **16/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Dùng runner dựng từ 17/10; kiểm reset DB, seed, hash/config, export raw; chạy thử một cấu hình nhỏ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Kiểm lại runner và diễn tập thực nghiệm”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** reset/seed/run/export tạo lại 1.000 đơn và hash giống nhau trước khi chạy EX01.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Không còn bước sửa kết quả thủ công; reset không đụng sandbox/production.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-57 · Rà baselines trước chạy chính thức
**Phụ trách:** Huy · **Ngày kế hoạch:** 16/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà baselines trước chạy chính thức nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chạy lại naive/ARIMA/LSTM/API và tối ưu đã chuẩn bị; kiểm input/horizon/chi phí, seed, version và output. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **16/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chạy lại naive/ARIMA/LSTM/API và tối ưu đã chuẩn bị; kiểm input/horizon/chi phí, seed, version và output. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Rà baselines trước chạy chính thức”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nạp lại artifact naive/ARIMA/LSTM/API, so khớp horizon, scaler và chi phí mỗi lần gọi.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Các baseline nạp lại được; không bắt đầu viết mới thuật toán vào sát ngày so sánh.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-58 · EX01: Polling so với EDA
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 17/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** EX01: Polling so với EDA nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Cùng Core/buffer/demand, tối thiểu 5 seed đã chốt; chỉ đổi đồng bộ; lưu latency và oversell. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **17/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Cùng Core/buffer/demand, tối thiểu 5 seed đã chốt; chỉ đổi đồng bộ; lưu latency và oversell. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Nguyên tắc công bằng:** khóa seed/tải/buffer/Core rồi chỉ thay cơ chế sync, không cherry-pick run.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “EX01: Polling so với EDA”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** 5 seed tạo 5 lượt Polling và 5 lượt EDA cùng buffer, so p95 delay, fill-rate, oversell kênh.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Có raw/config/hash và thống kê độ phân tán; không chọn riêng lượt có lợi.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-58 · EX02: So sánh mô hình dự báo
**Phụ trách:** Huy · **Ngày kế hoạch:** 17/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** EX02: So sánh mô hình dự báo nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Naive/ARIMA/LSTM/API cùng split/horizon; MAE/RMSE, MAPE có quy tắc zero; ghi chi phí và độ trễ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **17/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Naive/ARIMA/LSTM/API cùng split/horizon; MAE/RMSE, MAPE có quy tắc zero; ghi chi phí và độ trễ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”. **Nguyên tắc dữ liệu:** train/validation/test theo thời gian, cùng horizon và quy tắc zero-demand.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “EX02: So sánh mô hình dự báo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Dùng chung test split để so MAE/RMSE của naive, ARIMA, LSTM và API.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Có dự báo gốc và công thức; không loại mẫu khó riêng cho một mô hình.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-59 · EX03: So sánh chính sách buffer
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 18/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** EX03: So sánh chính sách buffer nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Cố định EDA; so fixed/statistical/LSTM/optimization; cùng tồn, demand, seed và ràng buộc. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **18/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Cố định EDA; so fixed/statistical/LSTM/optimization; cùng tồn, demand, seed và ràng buộc. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “EX03: So sánh chính sách buffer”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Giữ EDA cố định, thay fixed buffer, statistical buffer, LSTM buffer để đo oversell và lost sales.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Có oversell, fill rate và chi phí giữ đệm; không kết luận tốt chỉ vì gần như ngừng bán.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-59 · EX04: Bỏ từng module để đối chiếu
**Phụ trách:** Huy · **Ngày kế hoạch:** 18/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** EX04: Bỏ từng module để đối chiếu nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tắt buffer/session/monitor từng lượt; định nghĩa trước monitor chỉ cảnh báo hay có can thiệp. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **18/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tắt buffer/session/monitor từng lượt; định nghĩa trước monitor chỉ cảnh báo hay có can thiệp. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “EX04: Bỏ từng module để đối chiếu”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tắt monitor nhưng giữ các module khác cố định, đo khác biệt để biết monitor mang lại lợi ích gì.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Mỗi lượt chỉ thay thành phần cần đo; không gán cải thiện tồn kho cho cảnh báo không có tác động.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-60 · EX05: Lỗi mạng và quota
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 19/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** EX05: Lỗi mạng và quota nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bơm timeout/429/trùng/đảo event vào simulator; đo hồi phục, giao dịch mất/lặp và backlog. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **19/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bơm timeout/429/trùng/đảo event vào simulator; đo hồi phục, giao dịch mất/lặp và backlog. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “EX05: Lỗi mạng và quota”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Cho simulator timeout/429 và event lặp, xem backlog tăng rồi hồi phục trong bao lâu.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Có log từng lỗi và trạng thái cuối; không bơm tải gây hại vào API nền tảng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-60 · EX06: SKU mới và nhu cầu bị che
**Phụ trách:** Huy · **Ngày kế hoạch:** 19/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** EX06: SKU mới và nhu cầu bị che nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Zero sales, SKU mới, stockout; tách doanh số quan sát và nhu cầu tiềm ẩn trong simulator. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **19/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Zero sales, SKU mới, stockout; tách doanh số quan sát và nhu cầu tiềm ẩn trong simulator. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “EX06: SKU mới và nhu cầu bị che”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** SKU mới không có lịch sử và có stockout: phân biệt zero observed sales với zero latent demand.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Có kịch bản/input/output; biến giả lập được ghi rõ, không gọi là nhu cầu thật đã đo.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-61 · EX07: Latency UI và backend Go
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 20/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** EX07: Latency UI và backend Go nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đo p50/p95, throughput/lỗi theo tải; tách API/DB/worker/kênh; ghi release build, máy và pool. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **20/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đo p50/p95, throughput/lỗi theo tải; tách API/DB/worker/kênh; ghi release build, máy và pool. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “EX07: Latency UI và backend Go”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Với 100/500/1.000 req/phút đo Go p50/p95 và throughput, không gộp latency marketplace.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Có số liệu tái lập; không suy tốc độ từ tên ngôn ngữ hoặc dùng kết quả chạy race detector làm benchmark.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-61 · EX08: Monitor và chi phí mô hình
**Phụ trách:** Huy · **Ngày kế hoạch:** 20/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** EX08: Monitor và chi phí mô hình nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Rule/IF cùng nhãn fault; precision/recall/cảnh báo sai; inference time và chi phí API thực tế. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **20/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Rule/IF cùng nhãn fault; precision/recall/cảnh báo sai; inference time và chi phí API thực tế. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “EX08: Monitor và chi phí mô hình”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đánh giá IF bằng precision/recall fault, thêm chi phí gọi provider thật và thời gian inference.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Có ma trận nhầm lẫn và mẫu số; log đủ để tính lại chỉ số.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-62 · Rà tái lập thực nghiệm chéo
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 21/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà tái lập thực nghiệm chéo nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chạy lại một thực nghiệm của Huy từ manifest/config; so input/output và tiêu chí. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **21/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chạy lại một thực nghiệm của Huy từ manifest/config; so input/output và tiêu chí. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Rà tái lập thực nghiệm chéo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Hoàng chạy lại EX02 do Huy chuẩn bị chỉ từ manifest, cùng seed và split, đối chiếu file raw.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Có biên bản sai khác hoặc tái lập đạt; số liệu bất lợi vẫn được giữ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-62 · Biểu đồ và phân tích kết quả
**Phụ trách:** Huy · **Ngày kế hoạch:** 21/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Biểu đồ và phân tích kết quả nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tổng hợp theo seed, trung bình/độ phân tán; biểu đồ trade-off; ghi cả phương án không cải thiện. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **21/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tổng hợp theo seed, trung bình/độ phân tán; biểu đồ trade-off; ghi cả phương án không cải thiện. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Biểu đồ và phân tích kết quả”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Vẽ boxplot/biểu đồ độ phân tán theo seed, báo cả trường hợp EDA không tốt hơn polling.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Mỗi hình truy ngược được tới raw/config; không sửa tay kết quả để khớp kỳ vọng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-63 · Nghiệm thu thực nghiệm tuần 9
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 22/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Nghiệm thu thực nghiệm tuần 9 nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm đủ EX01–EX08 trong lịch 17–20/11, raw/config/hash và khả năng chạy lại. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **22/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm đủ EX01–EX08 trong lịch 17–20/11, raw/config/hash và khả năng chạy lại. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Nghiệm thu thực nghiệm tuần 9”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Kiểm đủ 8 experiment đều có raw/config/hash và lời giải thích nguồn mô phỏng/sandbox.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Kết quả đủ nguồn; phần chưa chạy/chưa tin cậy được ghi rõ, không điền số giả.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-63 · Báo cáo tuần 9 và chương thực nghiệm
**Phụ trách:** Huy · **Ngày kế hoạch:** 22/11/2026 · **Tuần 9** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Báo cáo tuần 9 và chương thực nghiệm nhằm đo lường trên cấu hình khóa trước, xuất raw và đánh giá các giả thuyết của đồ án. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Viết bản nháp kết quả, giới hạn ngoại suy, giả lập/sandbox và tài liệu tham khảo. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **22/11/2026**. Trong hệ thống, công việc này có ý nghĩa trong đợt thực nghiệm 16–22/11, sau khi runner, models, seeds và metrics sẵn sàng. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Viết bản nháp kết quả, giới hạn ngoại suy, giả lập/sandbox và tài liệu tham khảo. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Cần phương án đối chứng, biến được kiểm soát và raw data để tách hiệu quả thực khỏi nhiễu seed, tải và thời gian máy. Với riêng task “Báo cáo tuần 9 và chương thực nghiệm”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chương thực nghiệm ghi giả thuyết, setup, kết quả, hạn chế và cách chạy lại.
- **LIÊN QUAN:** EX01–EX08, runner, seed/hash, raw logs, thống kê và báo cáo.
- **XONG KHI — Tiêu chí gốc:** Số trong báo cáo khớp file kết quả; phần chưa đo không được trình bày như đã chứng minh.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 10 — Bảo mật, tối ưu và đóng băng tính năng

**Mục tiêu giai đoạn:** kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. **Lý do:** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua.


### H-64 · Rà bảo mật Go API và secret
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 23/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà bảo mật Go API và secret nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Quyền theo đối tượng/shop, webhook, kích thước request, CORS/CSRF theo cơ chế phiên; quét repo/log/bundle. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **23/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Quyền theo đối tượng/shop, webhook, kích thước request, CORS/CSRF theo cơ chế phiên; quét repo/log/bundle. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Rà bảo mật Go API và secret”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Thử user shop A truy cập đơn shop B, test CSRF và quét secret trong Android bundle.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Có test truy cập trái quyền; khóa sàn/model không xuất hiện trong React bundle hoặc mobile app.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-64 · Rà UX trên Web/Android/iOS
**Phụ trách:** Huy · **Ngày kế hoạch:** 23/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà UX trên Web/Android/iOS nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Label, tiền/ngày, font, safe area, keyboard, Back, mất mạng và app resume; cùng React bundle. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **23/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Label, tiền/ngày, font, safe area, keyboard, Back, mất mạng và app resume; cùng React bundle. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Rà UX trên Web/Android/iOS”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Trên iOS bàn phím che ô nhập, Android Back thoát màn sai; ghi lỗi với version và thiết bị.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Có checklist từng nền tảng; không coi viewport mobile của trình duyệt là test app thật.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-65 · Tối ưu theo đo đạc thực tế
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 24/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Tối ưu theo đo đạc thực tế nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Go pprof, query plan, index, pgx pool, worker concurrency; đo trước/sau trên cùng máy/tải. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **24/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Go pprof, query plan, index, pgx pool, worker concurrency; đo trước/sau trên cùng máy/tải. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua. Với riêng task “Tối ưu theo đo đạc thực tế”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Sau đo query chậm 300 ms, thêm index thích hợp rồi benchmark cùng tải còn 50 ms.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Giữ nguyên kết quả nghiệp vụ và có số đo; không thêm cache/Redis chỉ vì kỳ vọng nhanh hơn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-65 · Tối ưu React theo số đo
**Phụ trách:** Huy · **Ngày kế hoạch:** 24/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Tối ưu React theo số đo nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Profile event-to-render, render lại, bundle và danh sách dài; đo cùng thiết bị/tải trước/sau. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **24/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Profile event-to-render, render lại, bundle và danh sách dài; đo cùng thiết bị/tải trước/sau. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Tối ưu React theo số đo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Profile màn 1.000 SKU, tránh render lại 1.000 hàng khi một ô dữ liệu đổi.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Có cải thiện đo được mà không sai dữ liệu; không tối ưu giao diện bằng cách bỏ cập nhật tồn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-66 · Backup/restore và migration staging
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 25/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Backup/restore và migration staging nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Backup, restore DB sạch; kiểm count/checksum; thử goose migration và phương án khôi phục. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **25/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Backup, restore DB sạch; kiểm count/checksum; thử goose migration và phương án khôi phục. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Backup/restore và migration staging”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Khôi phục DB staging từ backup, chạy migration và so tổng 4 SKU/ledger checksum trước/sau.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Có bản khôi phục chạy được cùng app/model version; dữ liệu thật không bị dùng làm test.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-66 · Hướng dẫn sử dụng Seller App
**Phụ trách:** Huy · **Ngày kế hoạch:** 25/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Hướng dẫn sử dụng Seller App nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Luồng sản phẩm/POS/kênh/AI, cài app và cách đọc lỗi; ảnh thật trên web/mobile. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **25/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Luồng sản phẩm/POS/kênh/AI, cài app và cách đọc lỗi; ảnh thật trên web/mobile. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua. Với riêng task “Hướng dẫn sử dụng Seller App”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Hướng dẫn nhân viên thêm áo, nhập hàng, bán POS, kiểm sync và đọc buffer bằng ảnh chính ứng dụng.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Người khác làm được luồng cơ bản theo hướng dẫn và biết giới hạn online-only.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-67 · Triển khai Go + web + worker sạch
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 26/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Triển khai Go + web + worker sạch nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Image Go, React bundle, PostgreSQL và worker; Python inference riêng khi cần; HTTPS, health/log và seed demo. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **26/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Image Go, React bundle, PostgreSQL và worker; Python inference riêng khi cần; HTTPS, health/log và seed demo. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một thay đổi tồn phải được truyền tới các nơi tiêu thụ đúng phiên bản, lặp lại an toàn và có cơ chế hồi phục khi mạng lỗi. Với riêng task “Triển khai Go + web + worker sạch”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Máy sạch bật Go API, React, worker, PostgreSQL, Python inference với health check và HTTPS.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Deploy từ hướng dẫn trên môi trường sạch; secret không nằm trong image/repo.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-67 · Smoke bản deploy và bundle mobile
**Phụ trách:** Huy · **Ngày kế hoạch:** 26/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Smoke bản deploy và bundle mobile nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Web/Android/iOS gọi cùng Go backend; origin/HTTPS, mất mạng, login lại, đổi model, resume. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **26/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Web/Android/iOS gọi cùng Go backend; origin/HTTPS, mất mạng, login lại, đổi model, resume. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Smoke bản deploy và bundle mobile”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Mở APK đã build, đăng nhập qua HTTPS, mất mạng và resume rồi chọn model được.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Release mobile dùng bundle đóng gói, không phụ thuộc dev server; có bằng chứng ba nền tảng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-68 · Đóng lỗi mức chặn
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 27/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Đóng lỗi mức chặn nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Ưu tiên tồn sai, mất/lặp đơn, crash và lộ dữ liệu; mỗi lỗi có regression test. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **27/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Ưu tiên tồn sai, mất/lặp đơn, crash và lộ dữ liệu; mỗi lỗi có regression test. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua. Với riêng task “Đóng lỗi mức chặn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Lỗi thanh toán làm confirm hai lần được regression test và sửa trước ngày đóng tính năng.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Không còn lỗi chặn luồng demo; lỗi còn lại có mức độ, người xử lý và hạn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-68 · Rà yêu cầu → tính năng → kiểm thử
**Phụ trách:** Huy · **Ngày kế hoạch:** 27/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà yêu cầu → tính năng → kiểm thử nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Dùng checklist tại TONG_QUAN và góp ý thầy; nối commit, màn hình, test, log/video. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **27/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Dùng checklist tại TONG_QUAN và góp ý thầy; nối commit, màn hình, test, log/video. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Rà yêu cầu → tính năng → kiểm thử”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Bảng yêu cầu GVHD → code → test → video chỉ ra yêu cầu nào còn thiếu evidence.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Mỗi yêu cầu có bằng chứng hoặc blocker; bỏ mã YC01–YC14 không còn bảng định nghĩa.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-69 · Ứng viên bản đủ tính năng
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 28/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Ứng viên bản đủ tính năng nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tag/build Go + web + app; smoke sandbox nhẹ; kiểm các thay đổi cuối bằng Core test. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **28/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tag/build Go + web + app; smoke sandbox nhẹ; kiểm các thay đổi cuối bằng Core test. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua. Với riêng task “Ứng viên bản đủ tính năng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tạo release build ứng viên từ một commit và chạy smoke 1 đơn POS + 1 sync nhẹ.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Các thành phần cùng phiên bản; có danh sách lỗi rõ ràng để đóng tính năng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-69 · Demo bản đóng tính năng
**Phụ trách:** Huy · **Ngày kế hoạch:** 28/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Demo bản đóng tính năng nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Quay Seller → POS/sandbox → chọn model → buffer/cảnh báo → đối soát; thử cùng bản mobile. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **28/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Quay Seller → POS/sandbox → chọn model → buffer/cảnh báo → đối soát; thử cùng bản mobile. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Demo bản đóng tính năng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Quay luồng Product → Kho → POS → AI → cảnh báo dùng cùng một bản Web/Android.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Demo từ build có version; không trộn màn mock vào luồng báo là đã hoàn thành.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-70 · Đóng tính năng ngày 29/11
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 29/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Đóng tính năng ngày 29/11 nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chốt tag feature-freeze; từ 30/11 chỉ sửa lỗi, kiểm thử, tối ưu có bằng chứng và tài liệu. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **29/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chốt tag feature-freeze; từ 30/11 chỉ sửa lỗi, kiểm thử, tối ưu có bằng chứng và tài liệu. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua. Với riêng task “Đóng tính năng ngày 29/11”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đóng băng tính năng ngày 29/11, đổi mới từ hôm sau phải qua quy trình bug fix.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Phạm vi đã khóa; yêu cầu mở rộng mới chuyển sang sau đồ án, không ăn hết hai tuần dự phòng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-70 · Báo cáo tuần 10
**Phụ trách:** Huy · **Ngày kế hoạch:** 29/11/2026 · **Tuần 10** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Báo cáo tuần 10 nhằm kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Danh sách lỗi còn lại, lịch UAT và khung báo cáo cuối; xác nhận không thêm tính năng từ 30/11. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **29/11/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Danh sách lỗi còn lại, lịch UAT và khung báo cáo cuối; xác nhận không thêm tính năng từ 30/11. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 10”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Báo cáo tuần 10 liệt kê 3 lỗi chặn, người sửa, hạn và kế hoạch UAT 30/11.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Tiêu chí gốc:** Lỗi chặn có người/hạn; giữ nguyên mốc sản phẩm 13/12 và dự phòng tới hạn nộp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 11 — UAT, phục hồi, tài liệu, release candidate

**Mục tiêu giai đoạn:** đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. **Lý do:** Phần mềm chạy được với tác giả chưa chắc dùng được bởi người khác; UAT và cài lại giúp lộ lỗi thực tế.


### H-71 · UAT với người dùng thử
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 30/11/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** UAT với người dùng thử nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chuẩn bị 8 nhiệm vụ Seller; mời 1–2 người thử khi có thể; ghi lỗi mà không dẫn dắt thao tác. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **30/11/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chuẩn bị 8 nhiệm vụ Seller; mời 1–2 người thử khi có thể; ghi lỗi mà không dẫn dắt thao tác. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “UAT với người dùng thử”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Người dùng thử được giao nhiệm vụ tìm SKU, bán một đơn, xem trạng thái sync mà không có người hướng dẫn.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Có kết quả nhiệm vụ, nền tảng và vấn đề; nếu tự test phải ghi rõ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-71 · Ghi nhận UAT và lỗi trải nghiệm
**Phụ trách:** Huy · **Ngày kế hoạch:** 30/11/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Ghi nhận UAT và lỗi trải nghiệm nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Quan sát thao tác, cách hiểu trạng thái tồn/model/sync; phân loại lỗi theo tác động. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **30/11/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Quan sát thao tác, cách hiểu trạng thái tồn/model/sync; phân loại lỗi theo tác động. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Ghi nhận UAT và lỗi trải nghiệm”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Quan sát nhân viên hiểu nhầm Đã gửi là Đã đồng bộ, ghi lỗi microcopy để sửa.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Có nhiệm vụ, kết quả và ảnh/video được phép lưu; không sửa kết quả thay người thử.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-72 · Sửa lỗi nghiệp vụ từ UAT
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 01/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Sửa lỗi nghiệp vụ từ UAT nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Ưu tiên mất/lặp đơn, tồn sai, quyền sai; mỗi lỗi có test tái hiện rồi regression. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **01/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Ưu tiên mất/lặp đơn, tồn sai, quyền sai; mỗi lỗi có test tái hiện rồi regression. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Sửa lỗi nghiệp vụ từ UAT”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** UAT phát hiện hủy đơn hoàn trả gấp đôi, tạo regression test rồi sửa nghiệp vụ.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Test lỗi cũ thất bại trước sửa và đạt sau sửa; không thêm tính năng mới.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-72 · Sửa UI từ UAT
**Phụ trách:** Huy · **Ngày kế hoạch:** 01/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Sửa UI từ UAT nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Label, thông báo lỗi, tràn nội dung, xác nhận hành động; regression Web/Android/iOS. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **01/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Label, thông báo lỗi, tràn nội dung, xác nhận hành động; regression Web/Android/iOS. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Sửa UI từ UAT”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nút Xác nhận hủy gây nhầm trên mobile; sửa label và test web/Android/iOS.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Sửa đúng lỗi đã ghi; luồng POS và chọn model không bị ảnh hưởng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-73 · Kiểm thử ngâm và phục hồi
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 02/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm thử ngâm và phục hồi nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tải nội bộ vừa sức; theo dõi Go/pool/worker, log và restart; đối chiếu tồn sau chạy. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **02/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tải nội bộ vừa sức; theo dõi Go/pool/worker, log và restart; đối chiếu tồn sau chạy. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Kiểm thử ngâm và phục hồi”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chạy tải nội bộ trong 1 giờ, restart worker giữa chừng rồi đối chiếu ledger và available.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Không mất/lặp giao dịch; có thời lượng, tài nguyên, backlog và số liệu cuối.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-73 · Chốt chương kết quả
**Phụ trách:** Huy · **Ngày kế hoạch:** 02/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Chốt chương kết quả nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đối chiếu mọi con số với raw; giới hạn, cold start, provider version và dữ liệu giả lập. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **02/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đối chiếu mọi con số với raw; giới hạn, cold start, provider version và dữ liệu giả lập. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Chốt chương kết quả”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Mọi số p95 và MAE đưa vào báo cáo phải truy về được CSV raw đóng băng.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Mỗi bảng/hình có nguồn kết quả; không bổ sung con số chưa đo.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-74 · Cài lại từ môi trường sạch
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 03/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Cài lại từ môi trường sạch nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Theo README dựng Go, web bundle, PostgreSQL và Python model; migration/seed; không dùng secret hoặc file ngoài hướng dẫn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **03/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Theo README dựng Go, web bundle, PostgreSQL và Python model; migration/seed; không dùng secret hoặc file ngoài hướng dẫn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Phần mềm chạy được với tác giả chưa chắc dùng được bởi người khác; UAT và cài lại giúp lộ lỗi thực tế. Với riêng task “Cài lại từ môi trường sạch”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Sinh máy trắng, làm theo README từ clone repo đến seed xong API mà không nhờ tác giả.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Người còn lại chạy demo từ clone sạch; có log lệnh và phiên bản dependency.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-74 · Rà tài liệu và trích dẫn
**Phụ trách:** Huy · **Ngày kế hoạch:** 03/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà tài liệu và trích dẫn nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: DOI/tác giả, hình/bảng, Product/Variant/SKU; phân biệt kiến trúc tham khảo với quyết định Go/WebView của nhóm. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **03/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** DOI/tác giả, hình/bảng, Product/Variant/SKU; phân biệt kiến trúc tham khảo với quyết định Go/WebView của nhóm. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Rà tài liệu và trích dẫn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Phân biệt nguồn Jose/PLOS tham khảo với công nghệ Go/Capacitor nhóm tự chọn.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Báo cáo phản ánh stack đã làm và có giải thích thay đổi so với bản 19/09.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-75 · Sandbox smoke và đổi model trước RC
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 04/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Sandbox smoke và đổi model trước RC nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Luồng nhẹ sandbox/POS/local/API; kiểm quota, token và version; không dùng tải lớn ngoài simulator. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **04/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Luồng nhẹ sandbox/POS/local/API; kiểm quota, token và version; không dùng tải lớn ngoài simulator. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** AI có thể sai, chậm hoặc hết quota; hệ thống cần đo đúng chất lượng và ngăn đề xuất của mô hình làm sai trạng thái tồn kho. Với riêng task “Sandbox smoke và đổi model trước RC”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Smoke một order sandbox + một forecast provider còn quyền; không bơm tải lớn vào shop thật.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Có kết quả mới và phương án lỗi; không thay bằng mock rồi ghi đã gọi provider.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-75 · Slide bản 1 và kịch bản demo
**Phụ trách:** Huy · **Ngày kế hoạch:** 04/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Slide bản 1 và kịch bản demo nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Bài toán, kiến trúc, AI, kết quả và giới hạn; demo WebView có phần kiểm chứng đa nền tảng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **04/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Bài toán, kiến trúc, AI, kết quả và giới hạn; demo WebView có phần kiểm chứng đa nền tảng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Slide bản 1 và kịch bản demo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Slide 1 giải thích pain point oversell, slide 2 kiến trúc, slide AI và đồ thị EX01.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Có lối dự phòng gắn nhãn; không dùng video cũ như demo đang chạy trực tiếp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-76 · Diễn tập bảo vệ lần 1
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 05/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Diễn tập bảo vệ lần 1 nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Demo trọn luồng; trả lời race condition, EDA, buffer, mapping và lý do chọn Go/WebView bằng bằng chứng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **05/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Demo trọn luồng; trả lời race condition, EDA, buffer, mapping và lý do chọn Go/WebView bằng bằng chứng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Phần mềm chạy được với tác giả chưa chắc dùng được bởi người khác; UAT và cài lại giúp lộ lỗi thực tế. Với riêng task “Diễn tập bảo vệ lần 1”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Giảng viên hỏi Vì sao hai đơn không mua được hàng cuối cùng; demo test concurrent và giải thích khóa DB.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Có danh sách lỗi demo/câu hỏi khó và người xử lý, không bổ sung tính năng ngoài phạm vi.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-76 · Sửa slide và hướng dẫn demo
**Phụ trách:** Huy · **Ngày kế hoạch:** 05/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Sửa slide và hướng dẫn demo nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Rút gọn mạch trình bày; kiểm link; ảnh phương án dự phòng và bước khôi phục. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **05/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Rút gọn mạch trình bày; kiểm link; ảnh phương án dự phòng và bước khôi phục. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Sửa slide và hướng dẫn demo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Rút ngắn demo từ 15 xuống 10 phút, dự phòng video khi mất mạng.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Người còn lại trình bày được theo hướng dẫn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-77 · Chốt release candidate ngày 06/12
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 06/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Chốt release candidate ngày 06/12 nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tag RC1, checksum, known issues; review QA, build mobile và khả năng cài lại. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **06/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tag RC1, checksum, known issues; review QA, build mobile và khả năng cài lại. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Inventory Core là nguồn sự thật; sai lệch ở SKU, giao dịch hoặc ledger sẽ lan tới POS, kênh và báo cáo. Với riêng task “Chốt release candidate ngày 06/12”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tag RC1 kèm checksum và danh sách known issues để người khác cài đúng bản.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** RC chạy được từ hướng dẫn; chưa đạt nền tảng nào phải ghi rõ.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-77 · Báo cáo tuần 11
**Phụ trách:** Huy · **Ngày kế hoạch:** 06/12/2026 · **Tuần 11** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Báo cáo tuần 11 nhằm đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Gửi nháp báo cáo/slide xin góp ý; tổng hợp RC1, known issues và checklist. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **06/12/2026**. Trong hệ thống, công việc này có ý nghĩa từ 30/11 đến 06/12, sau feature freeze. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Gửi nháp báo cáo/slide xin góp ý; tổng hợp RC1, known issues và checklist. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 11”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nhóm gửi bản báo cáo/slide xin phản hồi kèm đường dẫn bản RC1.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Tiêu chí gốc:** Có bản nháp nhất quán với commit và số liệu đã chốt.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 12 — Regression, phát hành v1.0 và bàn giao

**Mục tiêu giai đoạn:** khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. **Lý do:** Không đóng gói đồng bộ mã, DB, model và bằng chứng, nhóm dễ demo bản khác với bản báo cáo.


### H-78 · Phân loại góp ý bản RC
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 07/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Phân loại góp ý bản RC nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tách yêu cầu bắt buộc, lỗi và mở rộng; chỉ nhận sửa đổi để đáp ứng phạm vi đã chốt. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **07/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tách yêu cầu bắt buộc, lỗi và mở rộng; chỉ nhận sửa đổi để đáp ứng phạm vi đã chốt. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Không đóng gói đồng bộ mã, DB, model và bằng chứng, nhóm dễ demo bản khác với bản báo cáo. Với riêng task “Phân loại góp ý bản RC”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Góp ý thầy yêu cầu làm rõ kết quả; nhóm phân loại thành sửa tài liệu, lỗi phải sửa, ý tưởng sau đồ án.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Có danh sách ưu tiên và ảnh hưởng kiểm thử; không phá mốc sản phẩm 13/12 vì mở rộng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-78 · Hoàn thiện báo cáo theo góp ý
**Phụ trách:** Huy · **Ngày kế hoạch:** 07/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Hoàn thiện báo cáo theo góp ý nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Sửa diễn đạt/phạm vi/kết quả; truy vết bằng chứng; ghi câu hỏi chưa được trả lời. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **07/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Sửa diễn đạt/phạm vi/kết quả; truy vết bằng chứng; ghi câu hỏi chưa được trả lời. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Hoàn thiện báo cáo theo góp ý”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Thay khẳng định mô hình tối ưu thành số đo theo dataset/seed có nguồn.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Không bịa số liệu hoặc viết yêu cầu mới thành yêu cầu đã được thầy duyệt.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-79 · Sửa RC và kiểm lại Inventory Core
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 08/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Sửa RC và kiểm lại Inventory Core nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chạy test seed/đọc tồn, reserve/confirm, hủy/hết hạn, vượt tồn, lặp key, nhiều SKU, tranh chấp, ledger, quyền và buffer. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **08/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chạy test seed/đọc tồn, reserve/confirm, hủy/hết hạn, vượt tồn, lặp key, nhiều SKU, tranh chấp, ledger, quyền và buffer. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Sửa RC và kiểm lại Inventory Core”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Sau sửa auth, chạy toàn bộ reserve, cancel, expire và invariant concurrency trên DB thật.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** PostgreSQL integration test đạt; không còn tham chiếu TC01–TC13 không có nơi tra.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-79 · Smoke UI trên ba nền tảng
**Phụ trách:** Huy · **Ngày kế hoạch:** 08/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Smoke UI trên ba nền tảng nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Fix lỗi còn lại; build React và cap sync/build Android/iOS; version trên màn thông tin. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **08/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Fix lỗi còn lại; build React và cap sync/build Android/iOS; version trên màn thông tin. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Smoke UI trên ba nền tảng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Android và iOS hiển thị đúng build version, không còn lỗi layout hoặc kết nối API.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Có ảnh/log đúng bản build; nút Back, keyboard, phiên và resume đạt.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-80 · Regression toàn hệ thống
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 09/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Regression toàn hệ thống nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Core/EDA/sandbox/AI/recovery theo checklist; bản Go, web và model cùng commit/manifest; giữ raw log. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **09/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Core/EDA/sandbox/AI/recovery theo checklist; bản Go, web và model cùng commit/manifest; giữ raw log. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Regression toàn hệ thống”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chạy regression end-to-end trên release candidate qua Product, POS, Sync, AI và recovery.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Mọi yêu cầu bắt buộc có kết quả đạt hoặc blocker được xử lý trước nghiệm thu.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-80 · Kiểm truy vết yêu cầu cuối
**Phụ trách:** Huy · **Ngày kế hoạch:** 09/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm truy vết yêu cầu cuối nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đối chiếu checklist TONG_QUAN, góp ý thầy, test, screenshot, model và bảng số liệu. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **09/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đối chiếu checklist TONG_QUAN, góp ý thầy, test, screenshot, model và bảng số liệu. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Kiểm truy vết yêu cầu cuối”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Mỗi tiêu chí trong báo cáo có test, video hoặc giải thích lý do chưa chứng minh.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Mỗi yêu cầu bắt buộc có bằng chứng; không còn mã tham chiếu không giải thích.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-81 · Build v1.0 và gói chạy demo
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 10/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Build v1.0 và gói chạy demo nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Go image/binary, React bundle, Android APK và gói iOS theo môi trường đã chốt; version DB/model/API, checksum. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **10/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Go image/binary, React bundle, Android APK và gói iOS theo môi trường đã chốt; version DB/model/API, checksum. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một tính năng chỉ có backend hoặc bản web chưa đủ cho Seller App đa nền tảng; thông tin và lỗi phải được thể hiện nhất quán cho người dùng. Với riêng task “Build v1.0 và gói chạy demo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đóng gói backend image, web dist, APK và manifest version, checksum nhất quán.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Có build và bằng chứng chạy; không coi IPA chưa ký hoặc thư mục ios là bản cài đã kiểm chứng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-81 · Quay video và hoàn thiện slide
**Phụ trách:** Huy · **Ngày kế hoạch:** 10/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Quay video và hoàn thiện slide nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Quay từ build v1.0; kiểm font/hình/bảng; thể hiện web và app WebView, sandbox khác simulator. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **10/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Quay từ build v1.0; kiểm font/hình/bảng; thể hiện web và app WebView, sandbox khác simulator. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Quay video và hoàn thiện slide”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Video demo quay bằng v1.0, không dùng clip bản cũ khác giao diện.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Video không lộ secret, khớp phiên bản và phản ánh luồng thật.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-82 · Diễn tập lần 2 trên máy demo
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 11/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Diễn tập lần 2 trên máy demo nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Khởi động từ tắt hẳn; demo live và phục hồi khi mất mạng; đổi vai trình bày. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **11/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Khởi động từ tắt hẳn; demo live và phục hồi khi mất mạng; đổi vai trình bày. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Diễn tập lần 2 trên máy demo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Khởi động máy demo từ trạng thái tắt, mở dịch vụ và thử tình huống mất Internet để đổi sang video dự phòng.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Có kịch bản dự phòng gắn nhãn rõ; biết bước nào cần mạng/sandbox/provider.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-82 · Kiểm hồ sơ bàn giao
**Phụ trách:** Huy · **Ngày kế hoạch:** 11/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm hồ sơ bàn giao nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: README, báo cáo, slide, raw manifest, model, test logs, giấy phép; lọc secret/dữ liệu cá nhân. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **11/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** README, báo cáo, slide, raw manifest, model, test logs, giấy phép; lọc secret/dữ liệu cá nhân. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Kiểm hồ sơ bàn giao”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Bộ hồ sơ có README, dataset permit, model artifact, test logs mà không lộ token.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** File bắt buộc đủ và mở được; nguồn và quyền sử dụng dữ liệu được ghi.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-83 · Sửa cuối và đóng băng v1.0
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 12/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Sửa cuối và đóng băng v1.0 nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chỉ sửa lỗi chặn; rerun test liên quan; cập nhật tag/checksum nếu có thay đổi. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **12/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chỉ sửa lỗi chặn; rerun test liên quan; cập nhật tag/checksum nếu có thay đổi. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Không đóng gói đồng bộ mã, DB, model và bằng chứng, nhóm dễ demo bản khác với bản báo cáo. Với riêng task “Sửa cuối và đóng băng v1.0”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Hotfix lỗi nghiêm trọng thì đổi checksum/tag theo đúng commit và rerun test.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Bản chạy, video và tài liệu dùng đúng phiên bản; không có lỗi tồn hoặc mất đơn còn mở.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-83 · Review chéo tài liệu và tệp bàn giao
**Phụ trách:** Huy · **Ngày kế hoạch:** 12/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Review chéo tài liệu và tệp bàn giao nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đối chiếu tên/version/checksum, link, hình/video; mở trên máy khác. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **12/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đối chiếu tên/version/checksum, link, hình/video; mở trên máy khác. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Review chéo tài liệu và tệp bàn giao”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Người thứ hai giải nén ZIP nộp, phát hiện link video chết trước hạn.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Hai thành viên cùng xác nhận bản cuối thống nhất.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-84 · Hoàn tất sản phẩm ngày 13/12
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 13/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Hoàn tất sản phẩm ngày 13/12 nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Nghiệm thu v1.0 theo TONG_QUAN; lưu tag, checksum, biên bản; chuyển sang hai tuần dự phòng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **13/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Nghiệm thu v1.0 theo TONG_QUAN; lưu tag, checksum, biên bản; chuyển sang hai tuần dự phòng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Không đóng gói đồng bộ mã, DB, model và bằng chứng, nhóm dễ demo bản khác với bản báo cáo. Với riêng task “Hoàn tất sản phẩm ngày 13/12”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Ngày 13/12 ký biên bản v1.0 đủ điều kiện, không thêm tính năng lớn.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Sản phẩm cài lại/demo được; hồ sơ kết quả đã có; không còn triển khai tính năng mới.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-84 · Sao lưu hồ sơ v1.0 ngày 13/12
**Phụ trách:** Huy · **Ngày kế hoạch:** 13/12/2026 · **Tuần 12** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Sao lưu hồ sơ v1.0 ngày 13/12 nhằm khóa chất lượng bản bàn giao, build v1.0 và đối chiếu tài liệu với đúng commit. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Lưu hai vị trí độc lập; manifest tệp; chỉ giữ việc kiểm tra/tài liệu/sự cố trong hai tuần đệm. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **13/12/2026**. Trong hệ thống, công việc này có ý nghĩa trong giai đoạn 07–13/12 trước khi sản phẩm phải hoàn tất. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Lưu hai vị trí độc lập; manifest tệp; chỉ giữ việc kiểm tra/tài liệu/sự cố trong hai tuần đệm. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Sao lưu hồ sơ v1.0 ngày 13/12”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Sao lưu hai nơi độc lập toàn bộ báo cáo/build/artifact để chịu được mất máy.
- **LIÊN QUAN:** release manifest, regression, checksum, v1.0, báo cáo, video.
- **XONG KHI — Tiêu chí gốc:** Có bản sao dùng được và không còn tính năng mới đang chờ triển khai.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 13 — Quỹ dự phòng, kiểm tra bàn giao

**Mục tiêu giai đoạn:** giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. **Lý do:** Token hết hạn, file bị mất quyền truy cập hay backup không restore được có thể phá hỏng buổi demo cuối.


### H-85 · Rà sự cố sau nghiệm thu
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 14/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà sự cố sau nghiệm thu nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm log v1.0/góp ý mới; chỉ lỗi nghiêm trọng về tồn, dữ liệu, bảo mật hoặc crash mới dùng quỹ sửa. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **14/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm log v1.0/góp ý mới; chỉ lỗi nghiêm trọng về tồn, dữ liệu, bảo mật hoặc crash mới dùng quỹ sửa. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Rà sự cố sau nghiệm thu”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Sau nghiệm thu gặp lỗi kho âm phải triage ngay; yêu cầu cải tiến màu sắc có thể để sau nộp.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Có kết luận không lỗi chặn hoặc bản hotfix kèm test; không tự tạo thêm việc mở rộng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-85 · Đọc phản hồi báo cáo
**Phụ trách:** Huy · **Ngày kế hoạch:** 14/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Đọc phản hồi báo cáo nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tổng hợp phản hồi mới; chỉ sửa điểm bắt buộc hoặc diễn đạt sai. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **14/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tổng hợp phản hồi mới; chỉ sửa điểm bắt buộc hoặc diễn đạt sai. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Đọc phản hồi báo cáo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Phản hồi cần sửa chú thích hình, không cần train lại mô hình.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Có danh sách đã xử lý/còn mở; không đổi kết quả thực nghiệm để chiều kỳ vọng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-86 · Rà token/quota và smoke nhẹ
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 15/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà token/quota và smoke nhẹ nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm sandbox/provider còn truy cập; một giao dịch thử nhẹ rồi reset dữ liệu demo. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **15/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm sandbox/provider còn truy cập; một giao dịch thử nhẹ rồi reset dữ liệu demo. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Kênh ngoài có ID, API scope, quota và thời điểm xác nhận riêng; bỏ kiểm chứng có thể map nhầm shop hoặc tuyên bố tích hợp chưa tồn tại. Với riêng task “Rà token/quota và smoke nhẹ”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Kiểm quota provider và token sandbox còn hạn, chạy một tác vụ nhẹ trước buổi bảo vệ.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Tài khoản demo sử dụng được và không lộ khóa trong log/slide.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-86 · Rà mở tệp và đường link
**Phụ trách:** Huy · **Ngày kế hoạch:** 15/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà mở tệp và đường link nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Mở báo cáo/slide/video từ thư mục bàn giao; thử quyền bằng người dùng thứ hai. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **15/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Mở báo cáo/slide/video từ thư mục bàn giao; thử quyền bằng người dùng thứ hai. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Token hết hạn, file bị mất quyền truy cập hay backup không restore được có thể phá hỏng buổi demo cuối. Với riêng task “Rà mở tệp và đường link”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Thử mở link video từ tài khoản người khác, không dựa vào quyền owner.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Link không phụ thuộc phiên đăng nhập tác giả; file được mở đúng định dạng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-87 · Regression sau hotfix nếu có
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 16/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Regression sau hotfix nếu có nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Có sửa thì chạy lại test liên quan và smoke; không sửa thì chỉ kiểm baseline. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **16/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Có sửa thì chạy lại test liên quan và smoke; không sửa thì chỉ kiểm baseline. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Regression sau hotfix nếu có”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nếu hotfix SQL thì test lại transaction và smoke; không hotfix thì không thay code.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Ghi commit và kết quả thực tế, không đổi tag hoặc số liệu nếu không có thay đổi.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-87 · Chuẩn hóa hình và bảng
**Phụ trách:** Huy · **Ngày kế hoạch:** 16/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Chuẩn hóa hình và bảng nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Số thứ tự, chú thích, nguồn; đối chiếu raw đã khóa; không chạy lại chỉ để đổi kết luận. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **16/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Số thứ tự, chú thích, nguồn; đối chiếu raw đã khóa; không chạy lại chỉ để đổi kết luận. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Token hết hạn, file bị mất quyền truy cập hay backup không restore được có thể phá hỏng buổi demo cuối. Với riêng task “Chuẩn hóa hình và bảng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Chuẩn hóa trích dẫn biểu đồ cùng raw đã khóa, không chọn seed mới để đẹp hơn.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Hình/bảng và phần giải thích nhất quán.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-88 · Rà manifest bàn giao
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 17/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Rà manifest bàn giao nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Checksum build/model/DB seed; quét secret; đối chiếu version với báo cáo/video. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **17/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Checksum build/model/DB seed; quét secret; đối chiếu version với báo cáo/video. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Rà manifest bàn giao”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** So checksum APK, Go build, model artifact và mã SHA với video demo.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Danh sách tệp đầy đủ, mở được; không có credential hoặc dữ liệu nhạy cảm không cần thiết.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-88 · Diễn tập hỏi đáp ngắn
**Phụ trách:** Huy · **Ngày kế hoạch:** 17/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Diễn tập hỏi đáp ngắn nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đóng góp, giả lập/sandbox, baseline, API, iOS và giới hạn hiệu năng Go/WebView. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **17/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đóng góp, giả lập/sandbox, baseline, API, iOS và giới hạn hiệu năng Go/WebView. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Token hết hạn, file bị mất quyền truy cập hay backup không restore được có thể phá hỏng buổi demo cuối. Với riêng task “Diễn tập hỏi đáp ngắn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tập trả lời câu hỏi Nếu sàn không cấp API thì mô phỏng và sandbox khác nhau ở đâu.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Câu trả lời có bằng chứng, không nói stack nhanh nhất khi chưa benchmark.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-89 · Restore backup kiểm tra
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 18/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Restore backup kiểm tra nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Khôi phục bản demo từ backup; smoke kho/model; giữ nguyên bản v1.0 gốc. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **18/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Khôi phục bản demo từ backup; smoke kho/model; giữ nguyên bản v1.0 gốc. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Restore backup kiểm tra”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Khôi phục database demo từ backup thử trên bản sao, không phá môi trường trình diễn chính.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Có log restore và số dư đối chiếu; không ghi đè môi trường đang dùng ngoài ý muốn.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-89 · Chốt báo cáo cuối
**Phụ trách:** Huy · **Ngày kế hoạch:** 18/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Chốt báo cáo cuối nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Sửa phản hồi đã nhận; MSSV/tên/ngày/phụ lục/trích dẫn; xuất bản nộp. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **18/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Sửa phản hồi đã nhận; MSSV/tên/ngày/phụ lục/trích dẫn; xuất bản nộp. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Chốt báo cáo cuối”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Xuất báo cáo PDF cuối, kiểm MSSV, số hình/bảng và tài liệu tham khảo.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Tệp mở được, thông tin đúng và không thiếu phần theo quy định.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-90 · Kiểm máy và mạng demo
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 19/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm máy và mạng demo nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Build, cáp, máy Android/iOS đã chốt, tài khoản và video dự phòng; kiểm đường gọi backend. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **19/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Build, cáp, máy Android/iOS đã chốt, tài khoản và video dự phòng; kiểm đường gọi backend. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Kiểm máy và mạng demo”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Kiểm HDMI, cáp USB, Android, Mac nếu có, mạng và video offline trước bảo vệ.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Khởi động trọn luồng được trên máy trình bày; biết cách xử lý mất mạng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-90 · Đóng gói hồ sơ nộp
**Phụ trách:** Huy · **Ngày kế hoạch:** 19/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Đóng gói hồ sơ nộp nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Cấu trúc thư mục và tên file theo quy định; mở ZIP; kiểm đủ build và minh chứng mobile. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **19/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Cấu trúc thư mục và tên file theo quy định; mở ZIP; kiểm đủ build và minh chứng mobile. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Đóng gói hồ sơ nộp”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** ZIP nộp chứa đúng báo cáo, slide, bản build, artifact và hướng dẫn đọc.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Giải nén được trên máy khác; không có file tạm/secret.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-91 · Sẵn sàng nộp ngày 20/12
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 20/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Sẵn sàng nộp ngày 20/12 nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm package/version/QA/hồ sơ; lưu bản nộp chỉ đọc và một bản sao độc lập. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **20/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm package/version/QA/hồ sơ; lưu bản nộp chỉ đọc và một bản sao độc lập. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Sẵn sàng nộp ngày 20/12”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Ngày 20/12 kiểm bản nộp sẵn, giữ snapshot chỉ đọc trước hạn 27/12.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Tệp đúng quy định, đường link đủ quyền; phần chưa xác nhận được ghi riêng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-91 · Báo cáo tuần 13 và kiểm cổng nộp
**Phụ trách:** Huy · **Ngày kế hoạch:** 20/12/2026 · **Tuần 13** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Báo cáo tuần 13 và kiểm cổng nộp nhằm giữ trạng thái sản phẩm ổn định và bảo đảm bộ hồ sơ có thể khôi phục/đọc trên máy khác. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Cổng nộp, dung lượng, định dạng, quyền và giờ đóng chính thức; ghi hạn kiểm tra. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **20/12/2026**. Trong hệ thống, công việc này có ý nghĩa sau khi hoàn tất sản phẩm, trong quỹ dự phòng trước hạn nộp. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Cổng nộp, dung lượng, định dạng, quyền và giờ đóng chính thức; ghi hạn kiểm tra. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Báo cáo tuần 13 và kiểm cổng nộp”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Kiểm cổng nhận định dạng PDF/ZIP, giới hạn dung lượng và hạn nộp chính thức.
- **LIÊN QUAN:** backup, token, quota, demo devices, hồ sơ nộp, phản hồi GVHD.
- **XONG KHI — Tiêu chí gốc:** Có hướng dẫn nộp được xác minh; không đợi 27/12 mới thử truy cập.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## Tuần 14 — Khóa hồ sơ và xác nhận nộp

**Mục tiêu giai đoạn:** đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. **Lý do:** Hoàn thành code không có nghĩa đã nộp thành công; lỗi tên, checksum, upload hoặc quyền file có thể khiến không có bài hợp lệ.


### H-92 · Kiểm bản nộp không thay đổi
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 21/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm bản nộp không thay đổi nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: So checksum báo cáo/video/build; chỉ sửa lỗi nghiêm trọng có test. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **21/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** So checksum báo cáo/video/build; chỉ sửa lỗi nghiêm trọng có test. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Kiểm bản nộp không thay đổi”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Hash của report-v1.0.pdf không thay sau đóng băng; có sửa phải ghi lý do và test.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Bản nộp vẫn nhất quán; thay đổi nào cũng có changelog.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-92 · Kiểm thông tin nộp bài
**Phụ trách:** Huy · **Ngày kế hoạch:** 21/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm thông tin nộp bài nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Nhóm, MSSV, đề tài, format và tài khoản cổng nộp. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **21/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Nhóm, MSSV, đề tài, format và tài khoản cổng nộp. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Kiểm thông tin nộp bài”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Thông tin hai sinh viên, mã số, đề tài trên portal khớp báo cáo.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Thông tin khớp hồ sơ, đăng nhập được.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-93 · Kiểm tệp tải về từ nơi bàn giao
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 22/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm tệp tải về từ nơi bàn giao nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tải lại, giải nén và mở mẫu; so hash; kiểm đường dẫn và quyền truy cập. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **22/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tải lại, giải nén và mở mẫu; so hash; kiểm đường dẫn và quyền truy cập. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Kiểm tệp tải về từ nơi bàn giao”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tải lại ZIP từ nơi chia sẻ, giải nén trên máy khác và đối chiếu SHA256.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Người khác tải và mở được, không chỉ máy tác giả.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-93 · Diễn tập trình bày ngắn
**Phụ trách:** Huy · **Ngày kế hoạch:** 22/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Diễn tập trình bày ngắn nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chạy slide/demo một lần; không sửa code chỉ để thêm hiệu ứng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **22/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chạy slide/demo một lần; không sửa code chỉ để thêm hiệu ứng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Hoàn thành code không có nghĩa đã nộp thành công; lỗi tên, checksum, upload hoặc quyền file có thể khiến không có bài hợp lệ. Với riêng task “Diễn tập trình bày ngắn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Diễn tập nói 5 phút về kiến trúc, AI, so sánh Polling/EDA mà không sửa code.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Thời lượng phù hợp và bước chuyển giữa demo/slide rõ ràng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-94 · Khóa bản bàn giao trước nộp
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 23/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Khóa bản bàn giao trước nộp nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Chỉ đổi tag final nếu có hotfix; lưu changelog; sao lưu cấu hình demo an toàn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **23/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Chỉ đổi tag final nếu có hotfix; lưu changelog; sao lưu cấu hình demo an toàn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Khóa bản bàn giao trước nộp”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Tag final và manifest được khóa, ghi changelog nếu buộc phải hotfix.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Manifest và bản nộp khớp; không nhúng secret thật vào file cấu hình.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-94 · Checklist nộp lần cuối
**Phụ trách:** Huy · **Ngày kế hoạch:** 23/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Checklist nộp lần cuối nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Tệp bắt buộc, link/quyền, dung lượng và nội dung mô tả. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **23/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Tệp bắt buộc, link/quyền, dung lượng và nội dung mô tả. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Checklist nộp lần cuối”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Trước khi nộp, người thứ hai kiểm đủ file và quyền truy cập trên link.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Có checklist hai người cùng rà; bản upload đã khóa.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-95 · Nộp sớm 24/12 — mục tiêu 17h
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 24/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Nộp sớm 24/12 — mục tiêu 17h nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Nộp khi cổng đã mở, đúng hướng dẫn; lưu mã xác nhận; kiểm lại tệp sau nộp. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **24/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Nộp khi cổng đã mở, đúng hướng dẫn; lưu mã xác nhận; kiểm lại tệp sau nộp. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Nộp sớm 24/12 — mục tiêu 17h”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Ngày 24/12 lúc 16:30 nộp đúng cổng, lưu mã xác nhận trước mục tiêu 17h.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Có biên nhận/trạng thái thành công; nếu cổng chưa mở thì ghi blocker và lịch kiểm lại.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-95 · Xác minh nộp độc lập
**Phụ trách:** Huy · **Ngày kế hoạch:** 24/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Xác minh nộp độc lập nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Đối chiếu version/tệp/biên nhận; chụp trạng thái và lưu ngoài máy nộp. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **24/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Đối chiếu version/tệp/biên nhận; chụp trạng thái và lưu ngoài máy nộp. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Xác minh nộp độc lập”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Người còn lại tải tệp đã nộp và so checksum với bản local, lưu ảnh xác nhận.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Mở lại được tệp đã nộp và có xác nhận thành công.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-96 · Xử lý sự cố nộp nếu có
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 25/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Xử lý sự cố nộp nếu có nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm biên nhận, link và phản hồi; có lỗi thì sửa/nộp lại theo quy định. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **25/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm biên nhận, link và phản hồi; có lỗi thì sửa/nộp lại theo quy định. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Xử lý sự cố nộp nếu có”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Nếu portal trả upload failed thì dùng hồ sơ đã chuẩn bị và nộp lại theo hướng dẫn, giữ log lỗi.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Trạng thái nộp được xác minh; không suy đã nộp chỉ vì tải file lên xong.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-96 · Lưu biên nhận và bản nộp
**Phụ trách:** Huy · **Ngày kế hoạch:** 25/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Lưu biên nhận và bản nộp nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Sao lưu biên nhận/manifest/ZIP/slide; kiểm hai người đều truy cập. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **25/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Sao lưu biên nhận/manifest/ZIP/slide; kiểm hai người đều truy cập. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Một kết luận đồ án cần bằng chứng độc lập truy ra được commit, test và dữ liệu; nếu thiếu, khó nghiệm thu hoặc tái lập. Với riêng task “Lưu biên nhận và bản nộp”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Hai thành viên lưu riêng biên nhận nộp, report PDF và manifest.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Bản sao độc lập tồn tại và tải được.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-97 · Kiểm trước hạn một ngày
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 26/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Kiểm trước hạn một ngày nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Xác nhận nộp và bản final; chưa thành công thì xử lý ngay, không đợi ngày cuối. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **26/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Xác nhận nộp và bản final; chưa thành công thì xử lý ngay, không đợi ngày cuối. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Các trường hợp lỗi/khôi phục phải được thử trước khi bàn giao để tránh lộ dữ liệu, mất đơn hoặc vỡ bản phát hành. Với riêng task “Kiểm trước hạn một ngày”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Ngày 26/12 thấy trạng thái Submitted và có biên nhận; nếu không phải xử lý trước hạn.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Có xác nhận độc lập và đủ tệp bắt buộc.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-97 · Đối chiếu lần cuối trước hạn
**Phụ trách:** Huy · **Ngày kế hoạch:** 26/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Đối chiếu lần cuối trước hạn nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Nhóm, MSSV, biên nhận và thông tin liên hệ hỗ trợ cổng. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **26/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Nhóm, MSSV, biên nhận và thông tin liên hệ hỗ trợ cổng. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Hoàn thành code không có nghĩa đã nộp thành công; lỗi tên, checksum, upload hoặc quyền file có thể khiến không có bài hợp lệ. Với riêng task “Đối chiếu lần cuối trước hạn”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Đối chiếu tên nhóm, MSSV và hotline hỗ trợ nộp để xử lý nếu portal lỗi.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Không có lỗi thông tin hoặc thiếu tệp chưa xử lý.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### H-98 · Xác nhận hoàn tất ngày 27/12
**Phụ trách:** Hoàng · **Ngày kế hoạch:** 27/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Xác nhận hoàn tất ngày 27/12 nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Kiểm trạng thái nộp trong ngày trước giờ đóng cổng chính thức; chốt biên nhận và kho lưu trữ. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **27/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Kiểm trạng thái nộp trong ngày trước giờ đóng cổng chính thức; chốt biên nhận và kho lưu trữ. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Hoàn thành code không có nghĩa đã nộp thành công; lỗi tên, checksum, upload hoặc quyền file có thể khiến không có bài hợp lệ. Với riêng task “Xác nhận hoàn tất ngày 27/12”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Trước giờ đóng cổng ngày 27/12, xác nhận trạng thái nộp và lưu bằng chứng cuối.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Bài đã được nhận, mở đúng bản cuối và cả hai thành viên có bằng chứng.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


### U-98 · Đóng kế hoạch và lưu bằng chứng
**Phụ trách:** Huy · **Ngày kế hoạch:** 27/12/2026 · **Tuần 14** · **Trạng thái trong Plan:** Chưa làm

- **WHAT — Làm gì?** Đóng kế hoạch và lưu bằng chứng nhằm đảm bảo tệp cuối được nộp đúng phiên bản, đúng hạn và có bằng chứng nhận bài. Trọng tâm là tạo ra kết quả kiểm được từ các bước: Lưu Plan trạng thái cuối, biên nhận và bản bàn giao; ghi bài học ngắn. Không nhầm bản mô tả/khuôn UI với chức năng backend đã chạy.
- **WHEN — Khi nào?** Lịch giao việc: **27/12/2026**. Trong hệ thống, công việc này có ý nghĩa trước mục tiêu nộp sớm 24/12 và hạn cuối ghi trong plan 27/12. Nếu phụ thuộc quyền API, thiết bị hay bằng chứng chưa có, phải ghi blocker thay vì giả định đã đạt.
- **HOW — Làm thế nào?** **Theo plan:** Lưu Plan trạng thái cuối, biên nhận và bản bàn giao; ghi bài học ngắn. **Cách tự kiểm:** dựng một ca đầu vào tương ứng ví dụ dưới đây, chạy bằng môi trường và phiên bản được ghi nhận, rồi đối chiếu từng đầu ra với điều kiện “Xong khi”.
- **WHY — Tại sao cần?** Hoàn thành code không có nghĩa đã nộp thành công; lỗi tên, checksum, upload hoặc quyền file có thể khiến không có bài hợp lệ. Với riêng task “Đóng kế hoạch và lưu bằng chứng”, nếu bỏ qua bước kiểm chứng thì những phần phụ thuộc có thể cho kết quả trông đúng trên UI nhưng sai khi đổi tải, đổi thiết bị hay gặp lỗi thực tế.
- **VÍ DỤ THỰC TẾ:** Cập nhật trạng thái cuối trong Plan, tổng hợp bài học và đường dẫn file bàn giao.
- **LIÊN QUAN:** submission portal, checksum, manifest, biên nhận, báo cáo và bản build.
- **XONG KHI — Tiêu chí gốc:** Hai người có thể truy cập hồ sơ đầy đủ sau hạn nộp.
- **Bằng chứng nên giữ:** commit/phiên bản, testcase + log/ảnh/video hoặc raw CSV/manifest tương ứng; đối chiếu chính xác mục tiêu của task, không suy trạng thái từ việc file đã tồn tại.


## 3. 17 task phát sinh ngoài lịch — TASK_PHAT_SINH

Sheet này là phần đối chiếu mã nguồn ghi mốc **17/10/2026**, tách khỏi 196 task lịch. Không cộng lặp những task đã có nội dung tương tự trong lịch; các dòng PS là mục kiểm soát triển khai/kiểm thử bổ sung.


### PS-01 · Schema receipt/receiving, stock mutation và replay
**Nhóm:** Nhập hàng · **Phụ trách:** Hoàng · **Trạng thái ghi trong PS:** Đang làm · **Nguồn đối chiếu:** `apps/api/db/migrations/00020_goods_receiving.sql`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Schema receipt/receiving, stock mutation và replay**. Mục tiêu thực tế là biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Nhập hàng và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **Migration 00020, Go services/handlers, integration tests đã commit; CI HEAD chưa qua format.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Sửa gofmt, chạy toàn CI xanh, UAT luồng nhập/nhập một phần**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Không có luồng Seller/POS thực sự, hệ thống chỉ là API kỹ thuật và không chứng minh được bài toán người bán. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Kho nhập 20 áo nhưng nhận thực tế 12 chiếc; chỉ cộng 12 vào tồn và replay cùng receipt không cộng thêm.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Điều kiện còn lại theo Plan:** Sửa gofmt, chạy toàn CI xanh, UAT luồng nhập/nhập một phần


### PS-02 · Màn danh sách, tạo, chi tiết phiếu nhập
**Nhóm:** Nhập hàng · **Phụ trách:** Huy · **Trạng thái ghi trong PS:** Đang làm · **Nguồn đối chiếu:** `apps/seller/src/features/receipts/ReceiptsPage.tsx`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Màn danh sách, tạo, chi tiết phiếu nhập**. Mục tiêu thực tế là biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Nhập hàng và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **React pages và Vitest đã có; chưa có CI xanh tại SHA 17/10.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Typecheck/Vitest/Playwright/đối chiếu Go API, kiểm thiết bị nhỏ**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Không có luồng Seller/POS thực sự, hệ thống chỉ là API kỹ thuật và không chứng minh được bài toán người bán. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Nhân viên mở danh sách Phiếu nhập, tạo phiếu 20 áo, xem chi tiết còn 8 chiếc chưa nhận.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Điều kiện còn lại theo Plan:** Typecheck/Vitest/Playwright/đối chiếu Go API, kiểm thiết bị nhỏ


### PS-03 · UAT nhập hàng trên PostgreSQL/Compose thật
**Nhóm:** Nhập hàng · **Phụ trách:** Hoàng + Huy · **Trạng thái ghi trong PS:** Chưa làm · **Nguồn đối chiếu:** `scripts/uat-receiving.ps1`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **UAT nhập hàng trên PostgreSQL/Compose thật**. Mục tiêu thực tế là biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Nhập hàng và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **Có scripts/uat-receiving.ps1 nhưng chưa có bằng chứng pass end-to-end trên HEAD.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Chạy UAT, đối chiếu tồn/sổ điều chỉnh và idempotency**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Không có luồng Seller/POS thực sự, hệ thống chỉ là API kỹ thuật và không chứng minh được bài toán người bán. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Chạy một luồng nhập một phần trên PostgreSQL thật, kiểm on_hand và ledger trước/sau cùng idempotency key.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Điều kiện còn lại theo Plan:** Chạy UAT, đối chiếu tồn/sổ điều chỉnh và idempotency


### PS-04 · Khôi phục pipeline HEAD 17/10
**Nhóm:** CI / chất lượng · **Phụ trách:** Hoàng · **Trạng thái ghi trong PS:** Đang làm · **Nguồn đối chiếu:** `https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/actions/runs/39048211958`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Khôi phục pipeline HEAD 17/10**. Mục tiêu thực tế là kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần CI / chất lượng và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **Actions run 39048211958 FAIL ở bước gofmt, chưa chạy các gate sau.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **gofmt: migration_contract_test.go, receiving/handler.go, receiving/service.go, transport/router.go; push và chạy lại CI**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Commit mới bị lỗi gofmt; sửa định dạng và chạy toàn pipeline trên chính HEAD trước khi tính Done.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Điều kiện còn lại theo Plan:** gofmt: migration_contract_test.go, receiving/handler.go, receiving/service.go, transport/router.go; push và chạy lại CI


### PS-05 · Session 401/503, RBAC, CSRF, Web/WebView auth
**Nhóm:** Bảo mật · **Phụ trách:** Hoàng + Huy · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/pull/7`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Session 401/503, RBAC, CSRF, Web/WebView auth**. Mục tiêu thực tế là kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Bảo mật và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **PR #6/#7 merged, test auth lifecycle và CI cũ xanh.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **UAT Android/iOS trên thiết bị thật nằm ở PS-06/PS-14**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Session WebView hết hạn phải trả 401 và yêu cầu đăng nhập hợp lý; dịch vụ 503 không được xóa phiên hợp lệ.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Điều kiện còn lại theo Plan:** UAT Android/iOS trên thiết bị thật nằm ở PS-06/PS-14


### PS-06 · Android SDK CLI build/ADB và kiểm trên điện thoại USB
**Nhóm:** Mobile · **Phụ trách:** Huy · **Trạng thái ghi trong PS:** Đang làm · **Nguồn đối chiếu:** `https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/pull/8`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Android SDK CLI build/ADB và kiểm trên điện thoại USB**. Mục tiêu thực tế là kiểm tra rủi ro thực tế, tối ưu dựa số đo và cố định phạm vi tính năng; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Mobile và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: sau khi các luồng chính đã chạy được, trước bản đóng tính năng 29/11.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **PR #8 merged, scripts/android-device.mjs và tài liệu có; chưa có evidence APK/ADB device runtime.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Có JDK21/SDK36 + HTTPS API; build, install, đăng nhập, restart/logout**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Thiếu bảo mật, restore và kiểm tra hiệu năng sẽ khiến demo hoặc dữ liệu thật gặp sự cố dù test chức năng nhỏ đã qua. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Kết nối điện thoại Android USB, dùng ADB cài APK, đăng nhập rồi force-close/resume để ghi log.
- **LIÊN QUAN:** security, performance, staging, UX, deployment, traceability.
- **XONG KHI — Điều kiện còn lại theo Plan:** Có JDK21/SDK36 + HTTPS API; build, install, đăng nhập, restart/logout


### PS-07 · Điều chỉnh tồn có lý do + nhật ký canonical
**Nhóm:** Tồn kho · **Phụ trách:** Hoàng + Huy · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `apps/api/internal/modules/inventory/adjust.go`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Điều chỉnh tồn có lý do + nhật ký canonical**. Mục tiêu thực tế là chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Tồn kho và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **Go inventory module, migrations và giao diện Inventory Detail, integration/smoke.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Chỉ coi là hoàn tất cấp tính năng; UAT phát hành trong giai đoạn nghiệm thu**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Nếu sự kiện mất sau commit hoặc gửi lặp, các kênh sẽ hiển thị tồn sai dù Core nội bộ vẫn đúng. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Kho đang có 50 chiếc, 2 chiếc hư; điều chỉnh -2 phải có lý do, người thao tác và ledger.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Điều kiện còn lại theo Plan:** Chỉ coi là hoàn tất cấp tính năng; UAT phát hành trong giai đoạn nghiệm thu


### PS-08 · Import CSV với dry-run, all-or-nothing
**Nhóm:** Danh mục · **Phụ trách:** Hoàng · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `scripts/smoke-import.mjs`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Import CSV với dry-run, all-or-nothing**. Mục tiêu thực tế là chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Danh mục và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **products/import.go, migration 00019, smoke-import và docs đối chiếu 13/10.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Tích hợp marketplace listing thật là scope khác**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Nếu sự kiện mất sau commit hoặc gửi lặp, các kênh sẽ hiển thị tồn sai dù Core nội bộ vẫn đúng. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** CSV 100 SKU có một SKU trùng; chế độ dry-run báo lỗi và khi nhập thật không bỏ qua dòng xấu để nhập 99 dòng.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Điều kiện còn lại theo Plan:** Tích hợp marketplace listing thật là scope khác


### PS-09 · Chỉnh variant SKU/màu/kích cỡ có audit
**Nhóm:** Danh mục · **Phụ trách:** Hoàng + Huy · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `scripts/smoke-variants.mjs`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Chỉnh variant SKU/màu/kích cỡ có audit**. Mục tiêu thực tế là chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Danh mục và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **products/variant.go, audit và scripts/smoke-variants.mjs.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Không thay tồn kho bằng cập nhật danh mục**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Nếu sự kiện mất sau commit hoặc gửi lặp, các kênh sẽ hiển thị tồn sai dù Core nội bộ vẫn đúng. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Đổi size/thuộc tính của variant phải cập nhật audit, không làm lẫn external mapping của shop.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Điều kiện còn lại theo Plan:** Không thay tồn kho bằng cập nhật danh mục


### PS-10 · Outbox, dispatcher, SSE, retry, dead-letter và simulator
**Nhóm:** Đồng bộ · **Phụ trách:** Hoàng + Huy · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `scripts/smoke-sync.mjs`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Outbox, dispatcher, SSE, retry, dead-letter và simulator**. Mục tiêu thực tế là chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Đồng bộ và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **Migration 00017; syncing dispatcher; smoke-sync có fault/reconciliation.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Chỉ môi trường giả lập; marketplace adapter thật vẫn BLOCKED**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Nếu sự kiện mất sau commit hoặc gửi lặp, các kênh sẽ hiển thị tồn sai dù Core nội bộ vẫn đúng. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Go commit đơn và sự kiện; dispatcher retry 503 trong simulator, SSE báo trạng thái và dead-letter lưu nguyên nhân.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Điều kiện còn lại theo Plan:** Chỉ môi trường giả lập; marketplace adapter thật vẫn BLOCKED


### PS-11 · API summary 7d/30d/90d và dashboard nối dữ liệu
**Nhóm:** Báo cáo · **Phụ trách:** Hoàng + Huy · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `apps/api/internal/modules/reports/reports_integration_test.go`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **API summary 7d/30d/90d và dashboard nối dữ liệu**. Mục tiêu thực tế là chuyển cập nhật tồn sang luồng sự kiện bền vững, có xử lý trùng/lỗi/đảo thứ tự; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Báo cáo và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: sau khi Core commit một thay đổi và cần lan truyền đến kênh hoặc giao diện.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **reports module, /api/v1/reports/summary, timezone regressions.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Cần bộ đo performance/báo cáo khoa học ở giai đoạn thực nghiệm**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Nếu sự kiện mất sau commit hoặc gửi lặp, các kênh sẽ hiển thị tồn sai dù Core nội bộ vẫn đúng. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Dashboard 7 ngày tính tổng đơn/doanh thu trên API thật, không dùng số mock hoặc cộng đa tiền tệ tùy tiện.
- **LIÊN QUAN:** transactional outbox, Go worker, SSE, retry, version, reconciliation.
- **XONG KHI — Điều kiện còn lại theo Plan:** Cần bộ đo performance/báo cáo khoa học ở giai đoạn thực nghiệm


### PS-12 · Provider adapter + danh sách model theo feature
**Nhóm:** AI · **Phụ trách:** Hoàng + Huy · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `apps/api/internal/modules/ai/registry.go`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Provider adapter + danh sách model theo feature**. Mục tiêu thực tế là đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần AI và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **AI Go adapter/registry, test stub; chưa có provider thật.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **KHÔNG đánh đồng với dự báo real hoặc mô hình tự host**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Nếu không chốt model/version/input/output và baseline công bằng, chọn model sẽ thành thao tác giao diện không có giá trị kiểm chứng. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Mỗi tính năng AI liệt kê model tương thích với feature/input/horizon, người bán chỉ chọn được model hợp lệ.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Điều kiện còn lại theo Plan:** KHÔNG đánh đồng với dự báo real hoặc mô hình tự host


### PS-13 · PoC nhà cung cấp dự báo thật
**Nhóm:** AI · **Phụ trách:** Huy · **Trạng thái ghi trong PS:** Bị chặn · **Nguồn đối chiếu:** `docs/ai/external-forecasting/05-api-poc-result.md`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **PoC nhà cung cấp dự báo thật**. Mục tiêu thực tế là đưa các mô hình dự báo và detector vào một hợp đồng gọi thống nhất có khả năng chọn, đo và fallback; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần AI và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: khi dữ liệu đã chuẩn bị, có quyền sử dụng và hệ thống cần kết quả suy luận.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **Không có request provider/response thật, ghi blocker đúng docs/ai/external-forecasting/05.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Quyền API, quota/data policy, thực hiện request synthetic rồi đo**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Nếu không chốt model/version/input/output và baseline công bằng, chọn model sẽ thành thao tác giao diện không có giá trị kiểm chứng. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Provider forecasting trả response thực, ghi quota và chi phí; chưa có token thì giữ Bị chặn.
- **LIÊN QUAN:** Go AI gateway, Python inference, external forecasting API, model registry, React AI.
- **XONG KHI — Điều kiện còn lại theo Plan:** Quyền API, quota/data policy, thực hiện request synthetic rồi đo


### PS-14 · Development Shop, cấp quyền API và authorize shop
**Nhóm:** Marketplace · **Phụ trách:** Hoàng · **Trạng thái ghi trong PS:** Bị chặn · **Nguồn đối chiếu:** `https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/issues/2`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Development Shop, cấp quyền API và authorize shop**. Mục tiêu thực tế là chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Marketplace và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **Issue #2 mở; chưa có bằng chứng API marketplace thật.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Thư phản hồi GVHD, xác minh Partner Center, shop/app và một GET đọc thật**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Simulator không thể chứng minh chữ ký webhook, quota, token, phản hồi lỗi hoặc quyền API thực tế của sàn. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Chưa có Development Shop được phê duyệt, không thể nói API sàn đã tích hợp thật dù simulator chạy tốt.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Điều kiện còn lại theo Plan:** Thư phản hồi GVHD, xác minh Partner Center, shop/app và một GET đọc thật


### PS-15 · iOS WebView runtime / Simulator kiểm auth
**Nhóm:** Mobile · **Phụ trách:** Huy · **Trạng thái ghi trong PS:** Bị chặn · **Nguồn đối chiếu:** `docs/mobile/auth-lifecycle-verification.md`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **iOS WebView runtime / Simulator kiểm auth**. Mục tiêu thực tế là chứng minh kết nối tới API marketplace được cấp quyền thực sự, tách khỏi mô phỏng; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Mobile và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: khi đã có shop thử, token và quyền API phù hợp do nền tảng cấp.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **Chưa có macOS/Xcode, PR auth chỉ xác minh viewport + HTTP contract.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Build iOS bằng máy Mac, test force-close/relaunch/offline/expiry**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Simulator không thể chứng minh chữ ký webhook, quota, token, phản hồi lỗi hoặc quyền API thực tế của sàn. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Ứng dụng iOS phải chạy trong WebView trên Simulator/macOS, thử login/logout/resume trực tiếp chứ không thay bằng Chrome responsive.
- **LIÊN QUAN:** sandbox/Development Shop, adapter, mapping, POS, order lifecycle, API token.
- **XONG KHI — Điều kiện còn lại theo Plan:** Build iOS bằng máy Mac, test force-close/relaunch/offline/expiry


### PS-16 · POS giao dịch thật và server-backed inventory
**Nhóm:** Frontend · **Phụ trách:** Huy · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `apps/seller/src/features/pos/POSPage.tsx`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **POS giao dịch thật và server-backed inventory**. Mục tiêu thực tế là biến lõi nghiệp vụ thành chức năng người bán thao tác được và kiểm chứng trên giao diện; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Frontend và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: khi nhân viên tạo hàng, bán tại quầy, hủy/hoàn đơn hoặc theo dõi tồn.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **POS POST /orders có idempotency và guard không bán ở fixture.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Thanh toán/printer/POS offline nằm ngoài phạm vi hiện có**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Không có luồng Seller/POS thực sự, hệ thống chỉ là API kỹ thuật và không chứng minh được bài toán người bán. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** POS đặt 1 SKU còn 2 chiếc, sau confirm Go trả tồn 1 và trang Kho cập nhật từ server.
- **LIÊN QUAN:** Product/Variant/SKU, POS, Orders, Warehouse, React, Go API.
- **XONG KHI — Điều kiện còn lại theo Plan:** Thanh toán/printer/POS offline nằm ngoài phạm vi hiện có


### PS-17 · Browser Playwright, Go/Postgres integration và contracts
**Nhóm:** Kiểm thử · **Phụ trách:** Hoàng + Huy · **Trạng thái ghi trong PS:** Đã xong · **Nguồn đối chiếu:** `https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/actions/runs/38591117020`.

- **WHAT — Làm gì?** Bổ sung hoặc kiểm chứng **Browser Playwright, Go/Postgres integration và contracts**. Mục tiêu thực tế là đưa bản đóng tính năng qua UAT, sửa lỗi đã tái hiện và chuẩn bị RC; kết quả không chỉ là một file được commit mà phải khớp xử lý nghiệp vụ liên quan.
- **WHEN — Khi nào?** Đây là task phát sinh được ghi trong snapshot **17/10/2026**; ưu tiên xử lý trước khi nghiệm thu phần Kiểm thử và trước các mốc tích hợp/đóng tính năng phụ thuộc. Trong vận hành: từ 30/11 đến 06/12, sau feature freeze.
- **HOW — Làm thế nào?** Bắt đầu từ bằng chứng đã ghi: **CI ngày 14/10 xanh trên SHA 73441870; HEAD 17/10 thất bại và chưa kiểm lại.**. Kiểm hợp đồng dữ liệu/luồng xử lý tương ứng, chạy test ở môi trường thật phù hợp, sau đó hoàn tất các bước còn lại: **Bắt buộc chạy lại toàn bộ trên HEAD mới sau khi sửa PS-04**. Không nâng trạng thái khi chưa có kết quả chạy được tái kiểm tra.
- **WHY — Tại sao cần?** Phần mềm chạy được với tác giả chưa chắc dùng được bởi người khác; UAT và cài lại giúp lộ lỗi thực tế. Task phát sinh này khép lại khoảng cách giữa phần đã viết trong code và bằng chứng hoàn thiện sản phẩm.
- **VÍ DỤ THỰC TẾ:** Playwright tạo sản phẩm, POS bán, trang kho thay đổi; Go integration đồng thời chứng minh balance và ledger trên PostgreSQL.
- **LIÊN QUAN:** UAT, Go integration, Web/Android/iOS, README, RC1, demo.
- **XONG KHI — Điều kiện còn lại theo Plan:** Bắt buộc chạy lại toàn bộ trên HEAD mới sau khi sửa PS-04


## 4. Thứ tự phụ thuộc cần nhớ
1. **Nền Go/DB → Inventory Core đúng → Product/POS chạy API → mapping kênh.** Đừng xem trang sản phẩm đẹp là hoàn thành tồn kho.
2. **Simulator + polling/quota + runner/metrics → outbox/EDA → EX01 công bằng.** Polling baseline phải đo được cả channel oversell và Core invariant, có reset/seed/run/export.
3. **Dữ liệu chuẩn/split → baseline dự báo → local/API inference → AI Safety Buffer/Monitor → EX02–EX08.** AI chỉ được áp dụng sau kiểm tra giới hạn từ Go.
4. **Quyền sandbox thật → API adapter → listing/order sync → bằng chứng người thật/sàn thật.** Nếu thiếu quyền, giữ blocker rõ và sử dụng simulator chỉ cho thí nghiệm nội bộ.
5. **Test/CI/UAT → feature freeze → RC → v1.0 → hồ sơ nộp.** Không cập nhật Đã xong nếu không có minh chứng đúng commit.

## 5. Lịch mốc quan trọng
| Mốc | Ý nghĩa |
|---|---|
| 04/10/2026 | Mốc Core và xác minh quyền sandbox trong plan |
| 17/10/2026 | Runner polling và snapshot 17 task phát sinh |
| 20/10/2026 | Go queue/idempotency và SSE React theo lịch |
| 17–20/11/2026 | EX01–EX08: thử nghiệm định lượng |
| 29/11/2026 | Đóng băng tính năng |
| 06/12/2026 | Release Candidate |
| 13/12/2026 | Hoàn tất sản phẩm v1.0, bắt đầu buffer thời gian |
| 24/12/2026, mục tiêu 17h | Nộp sớm theo kế hoạch |
| 27/12/2026 | Hạn chót theo Plan.xlsx (cần đối chiếu cổng nộp thực tế) |

## 6. Cách dùng tài liệu để kiểm tra tiến độ
Khi xem một task, hãy hỏi: **(1) Chức năng đó dùng để làm gì và liên quan màn nào? (2) Người dùng/kênh/worker kích hoạt khi nào? (3) Tôi chạy command và test nào để thấy hiệu ứng thật? (4) Nếu thất bại, hệ quả kinh doanh là gì?** Sau đó kiểm đầu ra đúng với “Xong khi” và đặt link minh chứng vào Plan.xlsx. Chỉ đổi ô trạng thái sau khi test trên đúng commit và môi trường.

**Giới hạn tài liệu:** Đây là diễn giải chi tiết từ chính các task và điều kiện gốc trong Plan.xlsx. Ví dụ và ghi chú triển khai là phần giải thích do người biên soạn bổ sung, không được hiểu là mã nguồn, API provider hay thiết bị thực tế đã được kiểm thử mới vào 20/10.
