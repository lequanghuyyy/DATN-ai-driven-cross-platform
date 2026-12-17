# AI03-25 · Bộ bài và protocol nghiên cứu v1.0.1

**Người thật: NOT_RUN.** Không dùng thời gian script, Playwright hoặc dữ liệu
synthetic làm số đo người dùng. Không tuyển/liên hệ người thử trong task này.
Chỉ dùng môi trường nghiên cứu cô lập. Không bật chuyển giao, gọi API ghi sàn,
seed DB vận hành hoặc đưa dữ liệu H&M lên dịch vụ khác.

## Chuẩn bị cho người điều phối

`kit-v1` chỉ chứa nội dung và16 SVG áo tự vẽ **CC0**, không có ảnh/dòng H&M.
A/B có tên, màu và ID khác nhau; mỗi bộ33 listing,4 kênh (Woo9, còn lại8),8 dòng
thiếu SKU. Cùng8 loại việc: exact, alias, khác size dùng ảnh cha chung, khác màu,
thiếu size cần xác minh, chưa có Core cần tạo,2 listing cùng channel cần đối soát,
và fallback khi model không khả dụng. Đây là tương đương theo cấu trúc thiết kế,
**chưa được người thật xác nhận tương đương độ khó/thời gian**.

Phát `packet-A/B.json` hoặc CSV và ảnh tương ứng. Không phát
`facilitator-key.csv`/manifest mô tả case cho người thử. ID opaque, không có nhãn
case trong dữ liệu người thử. Core candidates nằm trong JSON; chỉ dùng các ID đó.
Ảnh cha có thể dùng chung khác size/màu; không suy đáp án từ ảnh.

Chuẩn bị trước hai quy trình: manual = bảng mapping thủ công không gợi ý AI;
AI03 = luồng quét/so sánh/chọn/duyệt đã có ở16/24, model/threshold frozen, high=false.
Đối chiếu số listing/Core IDs và metadata sau nạp fixture trước khi bấm bắt đầu.
**Seed adapter/UI cho bộ bài mới chưa chạy đầu cuối (NOT_RUN)**: JSON này là bài
và hợp đồng dữ liệu, không phải script được phép import trực tiếp vào DB thật.
Cần người vận hành môi trường test nạp fixture reader và Core tương ứng, xác nhận
quy trình manual/AI03 cùng đầu vào, quyền, cache và mạng. Nếu chưa có môi trường
đó, chỉ tập thao tác với worksheet/grade; ghi rõ proxy, không gọi là nghiên cứu UI.

Cho tập trước bằng bộ khác A/B; không chấm luyện tập. Không đổi schema bài hoặc
ngưỡng model giữa người thử. Case fallback chỉ mô phỏng503 bằng transport test
đã chuẩn bị; không tắt dịch vụ thật. Không đưa đáp án hoặc gợi ý từ key vào AI.

## Phân công và thứ tự

`allocation.csv` có16 mã P001–P016 dự kiến, **không phải16 người đã tham gia**.
Bốn cell cân bằng đồng thời bộ bài và điều kiện:

| Cell | Lượt1 | Lượt2 |
|---|---|---|
|1|manual A|AI03 B|
|2|AI03 B|manual A|
|3|manual B|AI03 A|
|4|AI03 A|manual B|

Gán cell theo lịch trước khi xem kết quả; ghi nhóm `team_member`,
`external_volunteer` hoặc `external_seller`, không tên/email. Cùng thiết bị/mạng,
nghỉ5 phút giữa lượt; không trao đáp án lượt1. Nếu chỉ thành viên nhóm, báo đúng
thiên lệch quen hệ thống, không suy rộng cho seller. Không có power claim hoặc
mục tiêu tiết kiệm đã chứng minh;16 chỉ là lịch triển khai cân bằng dự kiến.

## Đồng hồ và ghi nhận

Bắt đầu khi bài đã hiển thị đầy đủ và người thử xác nhận bắt đầu; warm-up/nạp ban
đầu ghi riêng, không ngầm trừ cho một phía. Kết thúc khi facilitator chạy grade
và **tất cả33 dòng đúng**, kể cả quyết định verify/reconcile, chưa kích hoạt tồn.
Giới hạn20 phút/lượt; hết hạn ghi timeout và số lỗi còn lại, không biến thành
hoàn tất. Người bỏ cuộc ghi aborted. Không xóa các lượt khó hoặc timeout.

Ghi start/end UTC có timezone; `wall=end-start`, `active=wall-network_wait`.
Network wait là hợp các khoảng UI bị chặn chờ API/grade, không cộng chồng request
song song và không trừ thời gian suy nghĩ. Lưu ghi chú khoảng chờ cục bộ để kiểm
tra, chỉ nộp tổng giây. Thời gian automation không thay start/end của người thử.
Click = lần kích hoạt chuột/touch có chủ đích, không tính hover; viewed candidate
= lần mở chi tiết một candidate; corrections = thay lựa chọn đã lưu; remaining
errors lấy grader. Cùng quy tắc hai phía, ghi cả lỗi lúc timeout.

Answer CSV có packet,listing_id,action,target_id. Dùng `match` với Core ID được
cung cấp, `verify`/`reconcile` với target rỗng, `create` với khóa nhóm `NEW-A` hoặc
`NEW-B`. Không tạo ID Core tự đoán. Thiếu SKU ngoài hoặc size bắt buộc thì verify, không
tự điền mã và không coi đã đủ điều kiện ghi mapping; duplicate channel cần reconcile. Grader trả các ID dòng sai để facilitator sửa
quy trình, không tự điền đáp án cho người thử. Chỉ facilitator giữ key.

## Chạy từ gốc repo

```powershell
py -X utf8 apps/ai/study25.py prepare --out <thu-muc-moi-trong>
py -X utf8 apps/ai/study25.py grade --key docs/ai/listing-allocation/ai03/study25/kit-v1/facilitator-key.csv --answers <answers.csv> --packet A
py -X utf8 apps/ai/study25.py rq1 --observations <observations.csv> --out <rq1.json>
```

Sao chép header `observations-template.csv`, không ghi vào file mẫu. Mỗi người
một dòng/điều kiện; không tên/email/credential. Hai packet không lặp cho cùng
người. Nếu mất đo thời gian, để trống start/end/wait: báo missing_timing, không
điền0. Count là số nguyên không âm; complete chỉ hợp lệ khi verified=true và0
lỗi. Người chưa thực hiện lượt2 vẫn được giữ qua dòng lượt1; người đã tham gia
nhưng không làm cả hai cần hai dòng aborted để không biến mất khỏi mẫu quan sát.
CSV phân tích chứa người có log, không phải toàn bộ danh sách được mời. Dùng mã
P001… cho người thật, S001… cho synthetic; không ghi quan sát người thật vào Git,
giữ trong thư mục results đã ignore. Không sửa nhãn synthetic thành human.

RQ1 chính: cặp đúng đủ hai điều kiện, active time,
`100*(T_manual-T_AI03)/T_manual`. Báo n người/log, số cặp hợp lệ, missing_condition,
missing_timing, incomplete_pair và zero_manual_denominator. Không impute, không
thay timeout bằng mean; không tính tỷ lệ khi manual=0. Báo thêm median/Q1/Q3/IQR số phút active tiết kiệm của từng cặp. Median,Q1,Q3,IQR cho wall,
wait,active,click/view/correction và lỗi; kết quả theo cặp tách khỏi toàn bộ lượt
đúng. Completion rate = số lượt đúng / số người có log (hai điều kiện cùng mẫu);
có thêm mẫu số attempted để kiểm tra attrition. Không lấy tỉ lệ hai median thay
median tỉ lệ từng cặp. Chưa có kiểm định suy rộng hay kết luận nhân quả.

`synthetic-observations.csv` chỉ minh họa:6 actor giả,4 cặp đủ,1 thiếu điều kiện,
1 mẫu số0. Tách file human/synthetic, script từ chối trộn. File header trống trả
NOT_RUN, n_human=0. Không chép số synthetic sang bảng kết quả người thật.

## RQ2: chỉ đọc dự đoán06 đã khóa

```powershell
py -X utf8 apps/ai/study25_rq2.py --dataset apps/ai/data/sku_matching/ai03-02-v0.1.2-a --predictions apps/ai/results/ai03-06/test-a/predictions.jsonl --report apps/ai/results/ai03-06/test-a/evaluation-report.json --protocol docs/ai/listing-allocation/ai03/progress/AI03-06-protocol.json --trusted-results docs/ai/listing-allocation/ai03/progress/AI03-06-results.json --out apps/ai/results/<ten-moi>.json
```

Cần Python có dependencies loader dataset hiện có (Pillow); không tải ảnh/model,
không infer/train mới. Hash prediction, protocol, báo cáo nghiệm thu và logical
hash/byte dataset phải khớp. Chỉ xuất aggregate; raw H&M vẫn ở data/results bị
ignore. Query và target phải đúng test/cohort/channel và cùng population M2b/M3b.
Full pool ID hash không được lưu ở06: common-pool chỉ kế thừa evaluator06 đã
nghiệm thu, **chưa có kiểm tra độc lập toàn union**, không gọi top20 là toàn pool.

Primary ΔF1 và CI lấy lại06 tại ngưỡng0.5, không đổi. Secondary mô tả sau06:
cùng ngân sách `floor(0.5*n_known)` query, giảm K chung nếu phía nào thiếu rank;
score dùng để xếp thứ tự review, không tìm ngưỡng tốt trên test. Báo precision,
coverage thực, unresolved, lỗi size/màu và missing-image, riêng mỗi mode/cohort.
Hai phía có thể chọn query khác; đây là so sánh precision theo ngân sách, không
phải precision trên cùng một subset. CI1000 bootstrap seed20261215 theo family
nối qua byte/pixel ảnh trùng, cả hai đầu query/target, cùng draws hai mô hình;
selection cố định trước resample. Nhóm ít mẫu/K0 trả null, không giảCI0.
Tốc độ lấy từ benchmark CPU warm06, không coi thời gian script25 là inference.
Chưa có góc chụp thật độc lập hoặc bằng chứng ảnh cải thiện trên seller thực.


## Sửa v1.0.1 · R1/R2

RQ1 xuất ba population tách biệt: `metrics_all_attempts` gồm complete, timeout,
aborted; `metrics_correct_attempts` chỉ lượt verified đúng; `metrics_paired_complete`
chỉ cặp đúng đủ thời gian và mẫu số hợp lệ. `attempt_outcomes` báo số từng status
cho mỗi điều kiện. Mỗi metric có n riêng: timing thiếu vẫn giữ count thao tác/lỗi,
không điền0. Failed attempts không được đưa vào tỷ lệ/phút tiết kiệm theo cặp.
Mẫu `synthetic-failures-v1.0.1.csv` minh họa timeout7/2 lỗi và aborted9 lỗi thiếu
thời gian; không phải dữ liệu người thật. Template kết quả có đủ ba population.

RQ2 giữ point estimates và số đo frozen06. Cả4 cấu hình hard chỉ có1 component
nên CI phải null, valid_bootstrap_samples=0; không coi [0,0] là chắc chắn.8 cấu
hình đủ component vẫn dùng cùng seed/draw và đã kiểm kết quả bằng bản trước.
Primary pair F1/CI dùng lại06 không bị đổi bởi sửa secondary precision CI này.

Bộ bài `kit-v1` vẫn là input authored v1.0.0, hash/đáp án giữ nguyên. Generator và
analytics hiện1.0.1; bản source/report cũ giữ trong archive/v1.0.0 (code đuôi.txt
để không bị test discovery chạy nhầm). Không coi version mới là người thật đã đo.

Dưới2 component: JSON `paired_family_image_component_95=[null,null]`,
`ci_status=NOT_ESTABLISHED`, `ci_reason=INSUFFICIENT_COMPONENTS`; CSV xuất literal
`null` cho hai cận, không dùng0 hoặc ô trống gây hiểu nhầm. Có từ2 component
nhưng không draw resolved nào: `NO_RESOLVED_BOOTSTRAP_SAMPLES`. Point estimate
được giữ riêng, không bị đổi thành null chỉ vì CI thiếu bằng chứng.
