# AI-03 và sản phẩm tạo mới từ OctoFlow

Áp dụng migration 157 trước khi khởi động API. Phạm vi gồm Shopify, WooCommerce, Lazada và Tiki. Không thay đổi cờ ghi, quyền tài khoản, quy tắc đồng bộ tồn, dữ liệu cũ hay luồng eBay.

## Khi nào được tạo mới?

1. Chủ shop kiểm tra dữ liệu sản phẩm và điều kiện kênh. Với kênh do AI-03 quản lý, hệ thống kiểm tra quyền hiện có trước. Nếu chưa có quyền, chỉ xét tạo mới khi đúng tài khoản, toàn bộ SKU đang hoạt động, chưa có liên kết, chưa có quyền riêng cho SKU, chưa bị chặn chuyển đổi và không trùng SKU trong ảnh chụp danh mục của phạm vi đang quản lý.
2. Khi người dùng xác nhận, hệ thống gắn yêu cầu tạo với kênh, tài khoản, thế hệ kết nối và phiên bản sản phẩm. Bước này không cấp quyền đăng bán, cập nhật giá hay tồn. Các cờ ghi và điều kiện riêng của kênh vẫn áp dụng.
3. Worker kiểm tra trực tiếp trước khi tạo. Shopify tra SKU biến thể và mã Core, WooCommerce kiểm tra slug, thùng rác và SKU, Lazada tra danh sách Seller SKU, Tiki kiểm tra original SKU. Nếu phát hiện trùng, hãy kiểm tra liên kết AI-03. Nếu phản hồi thiếu hoặc chưa xác định được kết quả gửi, hãy đối soát trên kênh trước khi thử lại. Kiểm tra theo SKU không phát hiện chắc chắn một sản phẩm có tên và mã hoàn toàn khác.
4. Sau khi đọc lại đầy đủ, worker lưu các ID kênh và bằng chứng xác minh trong cùng giao dịch. SKU phải khớp chính xác, ngoài phân bổ, chưa mở bán và chưa có mục tiêu tồn. Thay đổi ID, tài khoản, thế hệ kết nối hoặc quyền chặn rõ ràng làm mất hiệu lực bằng chứng tự động.
5. Shopify và WooCommerce tạo bản nháp. Lazada dùng quy trình tạo với lượng ban đầu bằng 0, sau đó theo dõi kiểm duyệt. Tiki theo dõi yêu cầu và xác minh hàng chưa bật bán. Khi đăng bán được xác nhận và đủ điều kiện, cơ chế phân bổ hiện có quyết định tồn chung cho SKU lần đầu chưa có chính sách.

## Kiểm tra và hoàn tác

- Chạy kiểm thử trên PostgreSQL riêng với APP_ENV=test. Trong apps/api, chạy `go test -tags integration -p 1 ./internal/modules/onboarding -run TestNativeDraft` và `go test -tags integration ./internal/modules/publicationworkflows -run TestInitialWorkflowSharedStock`.
- Với một SKU bị READ_ONLY hoặc BLOCKED, không gửi yêu cầu tạo. Nếu chỉ một SKU trùng trên kênh, không tạo sản phẩm cha. Nếu thiếu một ID khi đọc lại, không cấp quyền một phần. Đối chiếu onboarding_native_draft_jobs, onboarding_native_listings và channel_listings. Không tự thêm bản ghi cấp quyền.
- Sao lưu trước khi nâng cấp. Migration từ chối hạ phiên bản khi đã có liên kết xác minh theo luồng mới. Dùng migration sửa tiếp hoặc khôi phục bản sao vào DB tách biệt để đối soát. Khôi phục DB không hoàn tác dữ liệu đã gửi ra sàn.
