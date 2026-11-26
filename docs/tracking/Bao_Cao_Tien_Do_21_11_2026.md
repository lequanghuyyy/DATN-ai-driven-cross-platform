# BÁO CÁO TIẾN ĐỘ ĐỒ ÁN
# TIẾN ĐỘ NGÀY 21/11/2026

**Đề tài:** Phát triển phần mềm đa nền tảng được dẫn dắt bởi AI để xây dựng các ứng dụng thông minh  
**Hướng triển khai:** Đồng bộ tồn kho đa kênh được dẫn dắt bởi AI ở cấp biến thể SKU  
**Sinh viên thực hiện:** Đào Nguyễn Hoàng – 52300024; Lê Quang Huy – 52300029  
**Giảng viên hướng dẫn:** TS. Lê Văn Vang

**Cơ sở tổng hợp:** Báo cáo ngày 23/10/2026, lịch sử Git và mã nguồn tại commit `7941311` ngày 18/11/2026, cùng tài liệu và kết quả được lưu trong repository. Ngày lập báo cáo là 21/11/2026; commit mới nhất được đối chiếu có ngày 18/11/2026. Báo cáo phân biệt chức năng có trong mã, kết quả thử nghiệm đã lưu và các nội dung chưa được nghiệm thu thực tế.

## 1. Phạm vi triển khai từ sau ngày 23/10 đến 21/11/2026

So với mốc 23/10, nhóm mở rộng Seller App và Inventory Core theo hướng quản lý bán hàng đa kênh: bổ sung kết nối Shopify, WooCommerce, eBay Sandbox và Lazada; phát triển quy trình đăng sản phẩm, phân bổ tồn kho, nhận và xử lý đơn theo kênh; mở rộng nghiệp vụ nhập hàng, POS và theo dõi đồng bộ. Đồng thời, nhóm đưa dịch vụ dự báo nhu cầu vào mã nguồn, thử nghiệm mô hình và xây dựng các thành phần hỗ trợ theo dõi sức khỏe đồng bộ.

Chức năng có trong mã nguồn không mặc nhiên đồng nghĩa đã được bật, có đủ quyền hoặc đã nghiệm thu end-to-end trên sàn thật. Các kết quả thử nghiệm được trình bày theo môi trường và thời điểm đã ghi nhận.

## 2. Tổng hợp thay đổi so với báo cáo ngày 23/10

1. **Marketplace:** Từ chỗ mới dùng simulator và chưa yêu cầu sandbox, mã nguồn đã bổ sung connector Shopify, WooCommerce, eBay Sandbox và Lazada. Có hồ sơ kiểm tra kết nối đọc thực tế đối với Shopify và WooCommerce; quyền ghi, webhook và nghiệm thu toàn luồng vẫn phụ thuộc môi trường.
2. **Sản phẩm và kênh bán:** Bổ sung dữ liệu danh mục, ảnh, giá theo kênh, ghép SKU/listing và quy trình chuẩn bị, đăng hoặc cập nhật sản phẩm lên kênh có hỗ trợ.
3. **Tồn kho và đồng bộ:** Mở rộng phân bổ theo kênh và POS, lập kế hoạch phân bổ lại, đối soát và phục hồi; bổ sung cơ chế kích hoạt phân bổ dựa trên sự kiện outbox và giao diện theo dõi.
4. **Đơn hàng và nhập hàng:** Bổ sung bộ lọc, xuất đơn, ghi nhận thanh toán và xử lý trả hàng; mở rộng chi tiết đơn, giao hàng, chứng từ và vòng đời phiếu nhập.
5. **AI:** Từ trạng thái mới có adapter/registry, mã nguồn đã có dịch vụ dự báo cục bộ, bộ kiểm đầu ra, ghi nhận kết quả, gợi ý buffer và tích hợp màn hình theo dõi sức khỏe đồng bộ. Đã lưu kết quả thử nghiệm dự báo trên M5 và H&M.
6. **Kiểm thử và đa nền tảng:** Có thêm hồ sơ thử nghiệm tích hợp và đo đạc cục bộ; tuy nhiên kết quả cũ không thay thế kiểm thử lại bản hiện tại. Bằng chứng chạy Android/iOS và nghiệm thu end-to-end vẫn chưa đầy đủ.

## 3. Kết quả công việc đã thực hiện

### 3.1. Tích hợp kênh bán và quy trình đăng sản phẩm

**Shopify:** Bổ sung kết nối Development Store, kiểm tra quyền, đọc danh mục, ghép SKU, chuẩn bị sản phẩm và đồng bộ tồn, xử lý webhook và vòng đời đơn. Hồ sơ ngày 27/10 ghi nhận đã đọc được danh tính shop, quyền và danh mục qua API. Các lần kiểm tra sau vẫn cần đối chiếu quyền và trạng thái thực tế trước khi kết luận đã nghiệm thu toàn bộ. Hồ sơ ngày 04/11 ghi nhận việc đăng ký webhook đơn bị chặn do quyền Protected Customer Data.

**WooCommerce:** Bổ sung môi trường cửa hàng phát triển, kết nối REST, đọc/ghi danh mục theo điều kiện cấu hình, nhận đơn, xử lý vòng đời đơn và đối soát tồn. Hồ sơ ngày 30/10 ghi nhận đọc REST thành công và các kiểm thử tích hợp cục bộ; ở lần nghiệm thu đó kết nối ghi và các thao tác live vẫn chưa được bật hoặc chưa chạy.

**eBay:** Bổ sung nền tảng tích hợp Sandbox, đọc danh mục và đơn, xử lý tồn và giao hàng trong phạm vi connector có điều kiện. Không suy rộng kết quả Sandbox thành nghiệm thu production.

**Lazada:** Bổ sung OAuth, quản lý kết nối seller, đọc danh mục, ghép SKU, nhận đơn bằng polling và xử lý thông báo push; phát triển luồng cấu hình danh mục, ảnh, giá, kiểm tra điều kiện và tạo/cập nhật sản phẩm bằng job bền vững. Mã hỗ trợ một số bước đóng gói và sẵn sàng giao khi được cấp quyền và bật cấu hình. Việc ghi tồn, quyền ghi sản phẩm/đơn, webhook và kết quả kiểm duyệt phụ thuộc seller, quyền API và xác minh thực tế; tài liệu tích hợp vẫn ghi rõ các điều kiện hoặc phần bị chặn.

Quy trình công bố sản phẩm đa kênh có thêm bước kiểm tra dữ liệu và trạng thái, theo dõi job, đối chiếu danh tính SKU và kết quả đọc lại. Không coi việc đưa job vào hàng đợi là bằng chứng sản phẩm đã được đăng thành công.

### 3.2. Phân bổ tồn kho và vận hành đồng bộ

Inventory Core tiếp tục là nguồn quản lý tồn trung tâm. Mã nguồn bổ sung giao diện và API phân bổ tồn theo sản phẩm/biến thể và kênh, quota POS, xem trước kế hoạch, điều chỉnh và phục hồi các trạng thái đồng bộ. Quy trình có các bước kiểm tra điều kiện, tính nhất quán và đối chiếu theo kênh; phạm vi áp dụng thực tế phụ thuộc adapter và quyền ghi từng sàn.

Phần xử lý phân bổ được mở rộng theo hướng phát hiện thay đổi từ outbox, thay vì chỉ dựa vào quét định kỳ. Các thay đổi tiếp theo trong lịch sử Git tiếp tục điều chỉnh kiến trúc phát hiện và phục hồi; vì vậy cần đối chiếu mã ở phiên bản hiện tại, không mặc nhiên xem mô tả kiến trúc trong hồ sơ thử nghiệm cũ là trạng thái cuối cùng.

Giao diện Sync Center và không gian quản lý kênh được thiết kế lại, bổ sung thông tin trạng thái, lịch sử, tồn và các thao tác liên quan. Đây là tiến triển so với mốc 23/10 khi giao diện vận hành retry còn đang hoàn thiện, nhưng các kịch bản lỗi và phục hồi vẫn cần kiểm thử lại trên bản hiện hành.

### 3.3. Quản lý sản phẩm, nhập hàng, đơn hàng và POS

- **Sản phẩm:** Bổ sung chỉnh sửa giá biến thể có ghi nhận, dữ liệu phục vụ marketplace, ảnh sản phẩm và giá riêng theo kênh; giao diện chi tiết kết hợp cấu hình đăng sản phẩm và phân bổ tồn.
- **Nhập hàng:** Mở rộng phiếu nháp, chỉnh sửa, xem trước, các bước xử lý khi nhận hàng, từ chối, đính kèm và bố cục in; bổ sung thông tin giá nhập khi cần.
- **Đơn hàng:** Bổ sung tìm kiếm, lọc, thống kê, xuất CSV, giao hàng hàng loạt, thanh toán thủ công và trả hàng. Màn hình chi tiết được mở rộng thông tin khách hàng, giao nhận, lịch sử, ghi chú, chứng từ và thao tác theo kênh.
- **POS và tồn kho:** Bổ sung quota tồn cho POS, điều chỉnh trải nghiệm thanh toán và chuyển đổi màn hình; bổ sung xuất tồn, điều chỉnh hàng loạt và xem lịch sử biến động. Các quy tắc chống xử lý lặp và bảo vệ giao dịch tại mốc 23/10 tiếp tục cần được kiểm chứng hồi quy cùng các thay đổi mới.

### 3.4. Dự báo nhu cầu và hỗ trợ AI

Nhóm bổ sung mã dịch vụ dự báo vào repository, dữ liệu danh mục và lịch sử H&M phục vụ thực nghiệm; xây dựng local provider để API Go gọi dịch vụ, kiểm tra đầu ra, ghi audit và hiển thị kết quả khi được cấu hình. Dự báo là thông tin hỗ trợ quyết định, không tự ghi thay đổi tồn kho.

Trong thử nghiệm EX02-seeds ngày 26/10, mô hình LSTM nhỏ được so sánh với SES trên 6 seed và 30 lần rút panel. Theo hồ sơ kết quả, cả 6 seed có WAPE tốt hơn SES: khoảng 7% trên M5 và 26–29% trên H&M. Đây là kết quả theo giao thức và tập dữ liệu thử nghiệm, không thể suy ra mức cải thiện tương tự cho doanh số thực tế của shop. Hồ sơ model card phân biệt kết quả LSTM thử nghiệm với pipeline v6 trước đó; mô hình phục vụ phụ thuộc cấu hình và cổng chọn mô hình.

Dynamic Safety Buffer đã có phần chính sách và gợi ý, mặc định tắt và không tự áp dụng vào tồn. Sync Health Monitor được nối với API và giao diện để hỗ trợ cảnh báo; mô hình được đánh giá trên log mô phỏng, chưa chứng minh hiệu quả trên dữ liệu kênh thật. Reservation Lock có mã và thực nghiệm mô phỏng, nhưng hồ sơ model card ghi chưa tích hợp vào ứng dụng và không khuyến nghị bật mặc định theo kết quả hiện có.

### 3.5. Kiểm thử và bằng chứng

Hồ sơ Shopify ngày 27/10 ghi nhận các kiểm tra đọc API, kiểm thử cục bộ và một số bước còn bị chặn. Hồ sơ WooCommerce ngày 30/10 ghi nhận kiểm thử Go, tích hợp PostgreSQL, typecheck/build và đọc REST; các thao tác ghi live và Playwright có xác thực chưa được nghiệm thu trong lần đó. Đây là bằng chứng lịch sử theo phiên bản và điều kiện chạy, không phải kết quả kiểm thử lại commit `7941311`.

Hồ sơ allocation-outbox ngày 15/11 lưu kết quả kiểm thử và benchmark scan so với event trong môi trường PostgreSQL cục bộ và simulator. Tài liệu cảnh báo số mẫu ở nhiều kịch bản nhỏ, benchmark gọi Step trực tiếp và không đo đầy đủ chu kỳ runtime; không dùng kết quả để khẳng định event luôn nhanh hơn hoặc suy ra p95 production. Đây cũng không phải phép so sánh đầy đủ polling đơn với EDA trên marketplace thật đã đề xuất ngày 23/10.

Lịch sử Git ngày 17/11 ghi nhận nhiều file kiểm thử đã bị xóa. Do đó cần rà soát lại độ bao phủ và khôi phục hoặc bổ sung kiểm thử cần thiết trước khi dùng kết quả lịch sử để đánh giá độ an toàn của phiên bản hiện tại.

## 4. Trạng thái và giới hạn đến ngày báo cáo

1. **Tích hợp marketplace:** Đã có mã cho bốn connector với phạm vi khác nhau; xác minh thực tế cần thực hiện riêng theo kênh, tài khoản, quyền, cấu hình và từng thao tác đọc/ghi. Không đánh đồng simulator, sandbox, cửa hàng phát triển và production.
2. **Phân bổ tồn và đồng bộ:** Đã có luồng lập kế hoạch, vận hành và bằng chứng thử nghiệm cục bộ. Cần kiểm tra lại hành vi cuối cùng và phục hồi khi timeout, event trùng/đảo thứ tự, mất kết nối hoặc quyền sàn bị từ chối.
3. **AI:** Đã có thử nghiệm và một số tích hợp trong mã; chưa đánh giá chất lượng dự báo trên doanh số thật của shop. Buffer chỉ là gợi ý, Reservation Lock chưa tích hợp theo model card.
4. **Hiệu năng:** Đã có đo đạc ở simulator nhưng chưa đủ cơ sở kết luận độ trễ production hoặc kết luận tổng quát polling so với EDA.
5. **Ứng dụng native:** Hồ sơ Shopify ngày 27/10 ghi frontend build và Android Capacitor sync đạt, nhưng Android build/run bị chặn do thiếu SDK trong môi trường khi đó; iOS cần macOS/Xcode. Chưa có đủ bằng chứng mới để kết luận Android và iOS đã chạy, kiểm tra phiên và nghiệm thu đầy đủ.
6. **Kiểm thử hiện tại:** Báo cáo này dựa trên đối chiếu mã và hồ sơ đã lưu; không có lượt chạy kiểm thử mới được thực hiện khi lập báo cáo.

## 5. Công việc dự kiến tiếp theo

1. Rà soát và bổ sung lại các bài kiểm thử quan trọng đã bị xóa; chạy typecheck, build, kiểm thử API, cơ sở dữ liệu và frontend theo commit bàn giao; lưu phiên bản, lệnh, môi trường và kết quả.
2. Lập ma trận nghiệm thu riêng cho Shopify, WooCommerce, eBay Sandbox và Lazada: kết nối, quyền, mapping SKU, đăng sản phẩm, tồn, đơn, webhook/polling, retry và đối soát. Chỉ thực hiện thao tác ghi trên môi trường được phép và ghi lại kết quả read-back.
3. Hoàn thiện kịch bản kiểm thử đồng bộ và phục hồi: event trùng hoặc đảo thứ tự, worker dừng, timeout, mất acknowledgement, phân bổ lại quota, khôi phục POS và xử lý kênh bị chặn.
4. Thiết kế và chạy so sánh polling với xử lý theo sự kiện trên cùng workload, seed, tồn đầu và điều kiện lỗi; lưu dấu thời gian từng chặng, số mẫu, cấu hình, lỗi và phân vị trước khi rút kết luận.
5. Tiếp tục backtest dự báo trên dữ liệu được phép sử dụng, đối chiếu với baseline và doanh số thực tế khi có; đánh giá sai số, độ lệch và tính phù hợp theo SKU. Xác nhận mô hình được cấu hình thực tế trước khi báo cáo kết quả ứng dụng.
6. Build, chạy và kiểm tra ứng dụng trên Android; chuẩn bị môi trường macOS/Xcode cho iOS. Lưu log, phiên bản thiết bị và kết quả đăng nhập, khôi phục phiên, đăng xuất và các luồng nghiệp vụ chính.

## 6. Nội dung xin ý kiến giảng viên

1. Với phạm vi đồ án, việc minh họa bằng Shopify Development Store, WooCommerce phát triển và eBay Sandbox, kết hợp Lazada theo quyền được cấp, đã phù hợp chưa; cần bắt buộc nghiệm thu thao tác nào trên kênh thực tế?
2. Đối với so sánh polling và xử lý theo sự kiện, đề nghị thống nhất chỉ số, số lần chạy tối thiểu, điều kiện lỗi và ngưỡng đánh giá; phân biệt độ trễ nội bộ với thời gian xác minh trên kênh.
3. Đối với AI, kết quả dự báo trên M5/H&M kết hợp baseline đã đủ cho phần thực nghiệm hay cần dữ liệu bán thực tế và backtest bổ sung? Phạm vi sản phẩm nên dừng ở dự báo và gợi ý hay cần người dùng xác nhận thêm buffer?
4. Với ứng dụng đa nền tảng, đề nghị xác nhận mức bằng chứng tối thiểu cần có cho Android và iOS nếu môi trường kiểm thử iOS chưa sẵn sàng.

## 7. Tổng kết

Sau mốc 23/10, dự án đã chuyển từ nền tảng Inventory Core, POS và simulator sang kiến trúc có nhiều connector, quy trình quản lý sản phẩm và đơn đa kênh, phân bổ tồn theo kênh, cùng dịch vụ dự báo và các công cụ hỗ trợ AI. Đã có kết quả thử nghiệm và hồ sơ kỹ thuật theo từng môi trường, song chưa đủ cơ sở khẳng định toàn bộ tích hợp marketplace, hiệu năng production hoặc ứng dụng native đã được nghiệm thu. Giai đoạn tiếp theo tập trung kiểm thử lại phiên bản hiện tại, xác minh quyền và luồng thực tế, đo đạc theo giao thức thống nhất và hoàn thiện bằng chứng đa nền tảng.

## 8. Tài liệu đối chiếu

- Báo cáo gốc: `docs/tracking/Bao_Cao_Tien_Do_23_10_2026.docx`; lịch sử Git đến commit `7941311` ngày 18/11/2026.
- Tích hợp kênh: `docs/integrations/shopify-acceptance.md`; `docs/integrations/woocommerce-acceptance.md`; `docs/integrations/ebay-sandbox-integration.md`; `docs/integrations/lazada-integration.md`; `evidence/woocommerce/acceptance-results.md`.
- AI: `docs/ai/MODEL_CARDS.md`; `docs/ai/forecast/RESULTS_EX02_seeds.md`.
- Phân bổ và hiệu năng: `docs/architecture/allocation-outbox-migration.md`; `evidence/allocation-outbox-phase04/README.md`; `evidence/allocation-outbox-optimization/README.md`.
