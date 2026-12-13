# Gán nhãn độc lập cho mẫu viết tay

`fixtures/manual_cards.json` là mẫu do người viết mới, tên/brand giả lập, không lấy từ H&M/WDC hoặc gian hàng. `fixtures/annotation_template.csv` cố ý để trống reviewer/label. **Chưa có hai người kiểm tra và chưa có nhãn human được nghiệm thu.** Các fixture unit test consensus là phiếu giả lập kiểm logic, không là kết quả con người.

1. Người điều phối chọn các cặp viết tay/no-match/missing attribute/hard negative, cấp ID opaque. Giữ provenance/truth/đề xuất AI ở file riêng; không cho người chấm thấy đáp án generator, split hoặc nhãn người còn lại. Bài kiểm độc lập không được sinh lại bằng template augmentation H&M.
2. Hai người có reviewer ID khác nhau nhận hai bản CSV riêng, cùng nội dung cards. Mỗi người tự ghi same/different/uncertain và evidence (size/color/model/pack/GTIN/nguồn thuộc tính), không trao đổi trước khi nộp. Same cần đủ bằng chứng cùng variant; khác size/màu/model/gói đáng tin cậy là different; thiếu evidence hoặc chỉ trùng ảnh/SKU là uncertain.
3. Gom kết quả bằng CLI, giữ bản gốc và hash ngoài Git. Chỉ hai phiếu độc lập đồng thuận same/different mới fit_eligible. Một phiếu, bất đồng hoặc uncertain vẫn uncertain; không có nhãn thì không âm thầm tạo negative. Duplicate vote của cùng reviewer bị từ chối.
4. Ca khó/bất đồng chuyển người phân xử với evidence bổ sung, ghi quyết định/lý do/version; nếu chưa chứng minh được thì giữ uncertain. Báo agreement, số đồng thuận/uncertain, nhóm lỗi và mẫu thiếu; không báo chất lượng human khi chỉ dùng fixture.
5. Khóa bộ test viết tay và protocol trước huấn luyện. Kiểm family/ảnh/nguồn không trùng train; không import consensus vào fit nếu chưa có authority và feature projection phù hợp. Không hiển thị PII/token/ảnh không có quyền.

Tại apps/ai, sau khi hai người thực sự hoàn thành CSV:

```powershell
py -3 -m sku_matching review-labels --reviews C:/private/reviewer-a.csv --reviews C:/private/reviewer-b.csv --out data/sku_matching/manual-consensus
```

Output consensus chỉ chứa IDs, label, fit_eligible, reviewer_count và needs_adjudication. Tool trả `human_review_verified=NOT_VERIFIED_BY_TOOL`: hai ID khác không tự chứng minh hai người độc lập. Bộ mẫu viết tay ở task này còn trống label và không được trộn vào số lượng thực nghiệm đã gán nhãn.
