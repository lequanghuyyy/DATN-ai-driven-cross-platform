# Trợ lý AI soạn sản phẩm (LLM)

Nút **Gợi ý bằng AI** ở biểu mẫu *Thêm sản phẩm* và *Thêm biến thể*: người bán mô tả sản phẩm bằng vài từ, hệ thống hỏi một mô hình ngôn ngữ (LLM) và điền nháp tên, mô tả, thuộc tính và các biến thể màu/cỡ. Người bán xem, sửa, rồi tự bấm tạo như bình thường.

Đây là phần "tích hợp mô hình có sẵn" theo yêu cầu của thầy: UI cho chọn mô hình, backend kiểm tra kết quả và áp chính sách, AI không tự ghi gì.

## Cài đặt (quản trị viên)

**Cài đặt → Trợ lý AI**:

| Ô | Ý nghĩa |
|---|---|
| Bật Trợ lý AI | Chưa bật thì nút gợi ý chỉ báo "chưa được cài đặt" |
| Nhà cung cấp | `OpenAI và các dịch vụ tương thích` (OpenAI, Gemini endpoint OpenAI, OpenRouter, Groq, Ollama, LM Studio, 9router…) hoặc `Anthropic (Claude)` |
| Địa chỉ API | Bắt buộc `https`. Riêng mô hình chạy trên máy này (`http://localhost:...`) được dùng `http` khi không phải production |
| Model | Tên model của nhà cung cấp, ví dụ `gpt-4o-mini`, `claude-sonnet-5-5`, `ocg/minimax-m3.1-flash` |
| API key | Dán một lần; mã hóa trên máy chủ, không bao giờ hiển thị lại (chỉ thấy 4 ký tự cuối). Mô hình chạy trên máy này không bắt buộc có key |

Nút **Thử kết nối** gửi một yêu cầu một chữ tới mô hình đã lưu.

Máy chủ cần biến môi trường `LLM_ENCRYPTION_KEY` (32 byte base64url) để mã hóa API key. Tạo bằng:

```bash
node -e "console.log(require('crypto').randomBytes(32).toString('base64url'))"
```

Thiếu biến này thì vẫn cấu hình được mô hình chạy trên máy này (không key), nhưng không lưu được API key.

## Dữ liệu nào gửi đi

Chỉ đoạn mô tả người bán gõ, danh mục, master SKU và (khi gợi ý biến thể) tên sản phẩm cùng các màu/cỡ đã có. Không gửi khách hàng, đơn hàng, giá vốn hay tồn kho.

## Backend kiểm tra gì

Câu trả lời của mô hình là văn bản từ mạng, nên trước khi tới biểu mẫu nó được:

- tách JSON khỏi lời dẫn hay khối ``` của mô hình, và loại nếu không đúng dạng;
- bỏ HTML (kể cả nội dung `<script>`/`<style>`), ký tự điều khiển, cắt theo độ dài giới hạn;
- chuẩn hóa SKU, màu, cỡ về mã `A-Z 0-9 . _ -` (bỏ dấu tiếng Việt) giống quy tắc của API tạo sản phẩm;
- bỏ biến thể thiếu màu/cỡ, trùng nhau hoặc trùng biến thể đã có; tối đa 12 biến thể;
- chỉ giữ giá nếu là số dương hợp lý (mô hình không biết giá thật nên prompt bảo "không đoán giá", và giá 0 bị bỏ);
- báo trên màn hình những gì đã bị bỏ hoặc sửa (mục "Lưu ý").

Ghi chú của người bán được đặt trong khung và prompt nói rõ đó là dữ liệu, không phải chỉ thị (chống chèn lệnh).

## An toàn

- Gợi ý chỉ là văn bản. Không có route nào ở đây tạo sản phẩm, biến thể hay đổi tồn kho; test tích hợp kiểm tra số sản phẩm, biến thể và tồn kho không đổi sau khi gợi ý.
- Quản trị viên mới đổi được cấu hình (PUT/test cần quyền admin và CSRF); nhân viên chỉ xem được "sẵn sàng hay chưa" và dùng nút gợi ý.
- Địa chỉ mô hình do quản trị viên nhập nên được chặn SSRF: ngoài development, từ chối `http`, localhost, mạng nội bộ, link-local (metadata đám mây), không theo chuyển hướng, kiểm tra lại địa chỉ IP lúc kết nối, không đi qua proxy.
- Lỗi trả cho người dùng không chứa nội dung phản hồi thô, địa chỉ hay API key của nhà cung cấp.
- Mỗi lần gọi ghi một dòng vào `ai_llm_requests` (loại, người gọi, model, kết quả, độ dài ghi chú, thời gian). Nội dung câu trả lời không được lưu.

## API

| Route | Quyền |
|---|---|
| `GET /api/v1/ai/llm/settings` | nhân viên + admin (key hint chỉ admin) |
| `PUT /api/v1/ai/llm/settings` | admin + CSRF |
| `POST /api/v1/ai/llm/test` | admin + CSRF |
| `POST /api/v1/ai/llm/suggest/product` | nhân viên + admin + CSRF |
| `POST /api/v1/ai/llm/suggest/variants` | nhân viên + admin + CSRF |

Mô hình có thể mất 20–60 giây để viết một sản phẩm, trong khi máy chủ mặc định cắt mọi phản hồi sau 15 giây. Các route này nới hạn ghi cho riêng kết nối của chúng (tối đa 90 giây chờ mô hình); có test chứng minh một câu trả lời chậm vẫn tới nơi.

## Giới hạn đã biết

- Chất lượng tiếng Việt và độ đúng phụ thuộc vào mô hình bạn chọn. Mô hình nhỏ/nhanh đôi khi đọc sai dấu (ví dụ "gió" thành "giữ"); luôn đọc lại nháp trước khi tạo.
- Mô tả trong biểu mẫu tạo sản phẩm là một dòng, nên xuống dòng của AI được nối bằng dấu cách.
- Chưa có gợi ý ảnh; chưa có lịch sử các lần gợi ý trên giao diện (chỉ bảng `ai_llm_requests`).
