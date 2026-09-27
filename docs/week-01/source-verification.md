# Week 01 — Source Verification

## 1. Scope

### Tài liệu đã đọc

| Tài liệu | Trạng thái |
|---|---|
| Báo cáo tiến độ 12/09/2026 | Đã đọc toàn bộ (trích xuất từ .docx) |
| Báo cáo tiến độ 19/09/2026 | Đã đọc toàn bộ (trích xuất từ .docx) |
| Báo cáo tiến độ 26/09/2026 | Đã đọc toàn bộ (trích xuất từ .docx) |
| docs/specs/inventory-schema.md | Đã đọc |
| docs/specs/inventory-lifecycle.md | Đã đọc |
| docs/specs/inventory-concurrency.md | Đã đọc |
| docs/specs/reserve-confirm.md | Đọc một phần |
| docs/seller-app-design.md | Đã đọc |
| docs/task-2-tech-stack.md | Đã đọc |
| docs/audits/2026-09-22-24-hoang.md | Đã đọc |
| docs/audits/2026-09-25-hoang.md | Đã đọc |
| docs/audits/2026-09-26-hoang.md | Đã đọc |
| docs/audits/2026-09-26-verification-results.md | Đã đọc |
| docs/scope/2026-09-22-scope-and-sandbox.md | Đã đọc |
| docs/scope/message-to-supervisor.md | Đã đọc |
| docs/DEPENDENCIES.md | Đã đọc |
| docs/adr/0001-webview-go.md | Chưa đọc (không cần cho TASK 1) |

### Paper đã kiểm tra

| Paper | Trạng thái | Phương pháp |
|---|---|---|
| Jose (2025) — "Event-Driven Architecture in Retail" | **Đã đọc full text PDF chính thức, 12 trang, từ Introduction đến References** | PDF chính thức từ CARI Journals: https://carijournals.org/journals/IJCE/article/download/3014/3388/8294 |
| Mou et al. (2026) — PLOS ONE | **Đã đọc full-text HTML của bài PLOS ONE; đã kiểm tra các section liên quan đến model, assumptions, decisions, constraints và paper-wide absence của SKU/EDA/synchronization** | https://journals.plos.org/plosone/article?id=10.1371/journal.pone.0338918 |

### Các nguồn khác cần kiểm tra riêng

- Paper Harsha et al. (IBM, arXiv:2310.12183) — không kiểm tra.
- Paper VNU-IS (ICECH 2025) — không kiểm tra.
- Paper FreshRetailNet-50K (arXiv:2505.16319) — không kiểm tra.
- Cabane & Farias, "On the impact of event-driven architecture on performance: An exploratory study" — đã kiểm tra bài gốc/available full text và đối chiếu kết quả; attribution của Jose cho các số liệu retail không được nguồn gốc hỗ trợ. URL: https://www.sciencedirect.com/science/article/pii/S0167739X23003977

### Quy tắc provenance

`Evidence provenance` được tách khỏi `Classification`:

- `PRIMARY`: bài gốc trực tiếp trình bày, mô hình hóa hoặc thực nghiệm claim.
- `SECONDARY`: paper đang đọc ghi claim nhưng dẫn lại nguồn khác; chưa được coi là bằng chứng độc lập.
- `GROUP`: claim do nhóm suy luận hoặc tự thiết kế.
- `UNVERIFIED`: chưa kiểm tra được nguồn gốc cần thiết.

Vì vậy, một claim có thể là `SOURCE` ở cấp độ "Jose thực sự viết" nhưng có provenance `SECONDARY` và verification chỉ `PARTIALLY SUPPORTED` hoặc `NOT SUPPORTED` khi truy về nguồn gốc ban đầu.

---

## 2. Verification Table

### 2.1 Các claim liên quan đến Jose (2025) — EDA

| ID | Claim trong báo cáo | Vị trí báo cáo | Nguồn được dẫn | Bằng chứng từ bài gốc | Classification | Verification | Vấn đề | Câu đề xuất sửa |
|---|---|---|---|---|---|---|---|---|
| JV-01 | "EDA giải quyết bài toán inventory synchronization cho omnichannel retail" | 12/09, mục 2.3; 19/09, mục 1.2 | Jose (2025) | Abstract Jose: "EDA offers a transformative solution for real-time inventory synchronization across omnichannel retail environments" — nêu EDA là giải pháp cho real-time inventory synchronization | SOURCE | SUPPORTED | Jose là survey/review paper, không phải experimental paper. Jose thảo luận khái niệm EDA cho inventory synchronization nhưng không tự thực nghiệm | Jose thảo luận EDA như một giải pháp cho inventory synchronization trong omnichannel retail |
| JV-02 | "EDA gồm các thành phần: event streaming platforms, microservices, Event Sourcing, CQRS" | 12/09, mục 2.3 | Jose (2025) | Abstract và phần discussion của Jose: "event streaming platforms", "microservices architecture", "Event Sourcing" và "CQRS" được nêu như nền tảng/pattern kỹ thuật | SOURCE | SUPPORTED | Đây là các pattern Jose thực sự đề cập; không được suy rộng thành stack triển khai của nhóm | Jose đề cập event streaming platforms, microservices, Event Sourcing, và CQRS; chi tiết triển khai của nhóm là proposal |
| JV-03 | "Giảm OOS 21–35%" | 12/09, mục 2.3; 26/09, mục 5.2 | Jose (2025) [7] | Jose, Introduction, p. 14: Jose ghi "reduced out-of-stock situations by 21–35%" và dẫn [2] Nilisetty. Đây là claim được Jose báo cáo lại, không phải kết quả do Jose thực nghiệm | SOURCE | PARTIALLY SUPPORTED | **Provenance: SECONDARY.** Nilisetty original source chưa được kiểm tra, nên không được trình bày là số liệu độc lập đã xác minh | Jose (2025) reports a 21–35% reduction and cites Nilisetty [2]; original-source verification remains incomplete |
| JV-04 | "Giảm carrying cost 15–20%" | 12/09, mục 2.3; 26/09, mục 5.2 | Jose (2025) [7] | Jose, Introduction, p. 14: Jose ghi "decreasing inventory carrying costs by 15–20%" và dẫn [2] Nilisetty | SOURCE | PARTIALLY SUPPORTED | **Provenance: SECONDARY.** Chưa truy được/kiểm tra được Nilisetty original source | Jose (2025) reports a 15–20% reduction and cites Nilisetty [2]; do not present it as independently verified |
| JV-05 | "Latency giảm từ 4.2h → 2.3s" | 12/09, mục 2.3; 26/09, mục 5.2 | Jose (2025) [7] | Jose, Introduction, p. 14: Jose gán các retail case studies và số liệu "average data propagation time from 4.2 hours to 2.3 seconds" cho Cabane and Farias [3], **không phải Nilisetty** | SOURCE | NOT SUPPORTED | **Provenance: SECONDARY; original attribution not supported.** Cabane & Farias nghiên cứu benchmark e-commerce monolith/EDA (CPU, memory, response time, throughput), không phải retail case studies với số liệu 4.2h→2.3s. Kết quả của họ còn cho thấy monolith tốt hơn ở một số chỉ số | Không dùng 4.2h→2.3s như quantitative evidence đã được xác minh. Chỉ ghi: Jose reports this value, but Cabane & Farias [3] does not support the stated attribution |
| JV-06 | "Tỷ lệ khách hàng gặp 'hết hàng' giảm từ 8.6% xuống 0.4%" | 12/09, mục 2.3 | Jose (2025) [7] | Jose, Introduction, p. 14: ngay sau số liệu latency, Jose ghi tỷ lệ gặp thông báo hết hàng sau đặt hàng giảm từ 8.6% xuống 0.4%, trong cùng đoạn gán cho Cabane and Farias [3] | SOURCE | NOT SUPPORTED | **Provenance: SECONDARY; original attribution not supported.** Con số có trong Jose, nhưng không được Cabane & Farias hỗ trợ theo bài gốc đã kiểm tra | Jose reports 8.6%→0.4%, but the cited Cabane & Farias source does not support the attribution; do not use as verified evidence |
| JV-07 | "EDA giảm system load 43.2%" | 12/09 (ngầm), 26/09 (ngầm) | Jose (2025) [7] | Jose, Introduction, p. 14: Jose ghi system load giảm 43.2% trong đoạn gán cho Cabane and Farias [3] | SOURCE | NOT SUPPORTED | **Provenance: SECONDARY; original attribution not supported.** Không phải Nilisetty [2] hay [5]. Cabane & Farias không hỗ trợ số liệu này | Jose reports 43.2%, but the cited original paper does not support it; không dùng làm benchmark đã xác minh |
| JV-08 | "73% retailers achieving successful real-time inventory synchronization employed event streaming + microservices" | Không có trong báo cáo cụ thể, nhưng phù hợp với nội dung 2.3 | Jose (2025) [7] | Jose, Introduction, p. 14: Jose ghi claim 73% và dẫn [5] Saksena | SOURCE | PARTIALLY SUPPORTED | **Provenance: SECONDARY.** Chưa kiểm tra Saksena [5]; không được biến thành kết quả độc lập của Jose | Jose reports 73% and cites Saksena [5]; original-source verification is incomplete |
| JV-09 | "Jose là bài báo về EDA dùng cho inventory synchronization" — đúng | 12/09, 19/09, 26/09 | Jose (2025) | Tất cả metadata, abstract, keywords đều xác nhận | SOURCE | SUPPORTED | — | — |
| JV-10 | "Cabane & Farias [3] là nguồn gốc hỗ trợ các số liệu retail 43.2%, 4.2h→2.3s, 8.6%→0.4%" | 12/09, mục 2.3 (qua Jose [7]) | Cabane & Farias [3] trong Jose | Bài gốc Cabane & Farias nghiên cứu một ứng dụng e-commerce, so sánh monolithic và EDA bằng CPU, memory, response time, throughput. Không thấy retail case studies hoặc chuỗi số liệu Jose nêu; kết quả còn cho thấy monolith có lợi thế ở một số chỉ số | SOURCE | NOT SUPPORTED | Jose có ghi các số liệu, nhưng attribution về Cabane & Farias không được bài gốc hỗ trợ | Không trích Cabane & Farias làm bằng chứng cho các số liệu trên; cần tìm đúng nguồn ban đầu hoặc bỏ số liệu |

### 2.2 Các claim liên quan đến PLOS ONE (Mou et al. 2026)

| ID | Claim trong báo cáo | Vị trí báo cáo | Nguồn được dẫn | Bằng chứng từ bài gốc | Classification | Verification | Vấn đề | Câu đề xuất sửa |
|---|---|---|---|---|---|---|---|---|
| PL-01 | "PLOS ONE giải bài toán pricing and inventory cho omnichannel có livestream" | 12/09, mục 2.3; 19/09, mục 1.3 | Mou et al. (2026) | Abstract: "We consider a joint optimization of ordering, replenishment, order fulfillment, and pricing... LSS can influence demand" | SOURCE | SUPPORTED | — | PLOS ONE giải bài toán tối ưu hóa giá cả và tồn kho đồng thời cho omnichannel có livestream selling |
| PL-02 | "PLOS ONE là single-period model" | 19/09, mục 1.3 (nhóm mô tả); 12/09 không nêu rõ | Mou et al. (2026) | Section 3.1: "a single period, single product, and multi region omnichannel retail network is considered" | SOURCE | SUPPORTED | — | PLOS ONE là mô hình single-period |
| PL-03 | "PLOS ONE là single-product" | 19/09, mục 1.3 | Mou et al. (2026) | Section 3.1: "a single period, **single product**, and multi region" | SOURCE | SUPPORTED | — | PLOS ONE là mô hình single-product |
| PL-04 | "PLOS ONE là multi-region" | 19/09, mục 1.3 | Mou et al. (2026) | Section 3.1: "multi region omnichannel retail network"; "the retailer has several such regions" | SOURCE | SUPPORTED | — | PLOS ONE là mô hình multi-region |
| PL-05 | "PLOS ONE có offline channel, traditional e-channel, và livestream channel" | 12/09, 19/09 | Mou et al. (2026) | Section 3.1: "Customers can purchase products from three types of channels: (i) the offline channel f; (ii) the traditional e-channel o; and (iii) the live streaming channel b" | SOURCE | SUPPORTED | — | PLOS ONE có ba kênh: offline, traditional e-channel, livestream |
| PL-06 | "PLOS ONE giải bài toán pricing, ordering, replenishment, và fulfillment" | 19/09, mục 1.3 | Mou et al. (2026) | Abstract: "joint optimization of ordering, replenishment, order fulfillment, and pricing"; Section 3.1: "joint optimization problem of pricing, ordering, replenishment and order fulfillment" | SOURCE | SUPPORTED | — | PLOS ONE giải tối ưu pricing, ordering, replenishment, và order fulfillment |
| PL-07 | "PLOS ONE có demand uncertainty" | 19/09, mục 1.3 | Mou et al. (2026) | Abstract: "challenging to investigate robust pricing and inventory strategies... with uncertain demand"; Section 1: "demand uncertainty is a distinctive feature" | SOURCE | SUPPORTED | — | PLOS ONE có uncertain demand |
| PL-08 | "PLOS ONE có service level requirement" | 19/09, mục 1.3 | Mou et al. (2026) | Abstract: "service level requirements are formulated as joint chance constraints"; Section 1: "the retailer requires to ensure that certain service levels are satisfied" | SOURCE | SUPPORTED | — | PLOS ONE có service level constraint |
| PL-09 | "PLOS ONE dùng Wasserstein / DRJCCP" | 12/09, 19/09 | Mou et al. (2026) | Abstract: "Wasserstein metric is adopted to design the data-driven ambiguity set... DRJCCP based on WMQD"; Section 4: "data-driven Distributionally Robust Joint Chance-Constrained Programming (DRJCCP) based on Wasserstein metric" | SOURCE | SUPPORTED | — | PLOS ONE dùng DRJCCP dựa trên Wasserstein metric |
| PL-10 | "PLOS ONE dùng WMQD làm risk measure" | 26/09 (ngầm) | Mou et al. (2026) | Abstract: "The Worst-case Mean Quantile-Deviation (WMQD) is employed to measure risks" | SOURCE | SUPPORTED | — | PLOS ONE dùng WMQD |
| PL-11 | "PLOS ONE nói về SKU" | 12/09, 26/09 (ngầm) | Mou et al. (2026) | **Không tìm thấy** bất kỳ đề cập nào đến SKU, Stock Keeping Unit, hay product variant trong abstract/intro/problem description | GROUP PROPOSAL | NOT SUPPORTED | PLOS ONE là paper tối ưu hóa vận hành, không nói về SKU hay hệ thống quản lý tồn kho | PLOS ONE không đề cập đến SKU, Product Variant, hay bất kỳ khái niệm quản lý tồn kho ở cấp độ chi tiết |
| PL-12 | "PLOS ONE nói về inventory synchronization" | 12/09 (ngầm), 26/09 | Mou et al. (2026) | **Không tìm thấy**. Paper nói về inventory *decisions* (ordering, replenishment, fulfillment), không phải *synchronization* giữa các kênh | GROUP PROPOSAL | NOT SUPPORTED | PLOS ONE là paper tối ưu hóa, không đề cập đến synchronization hay kiến trúc hệ thống | PLOS ONE không nói về inventory synchronization |
| PL-13 | "PLOS ONE có EDA (Event-Driven Architecture)" | 12/09, 26/09 | Mou et al. (2026) | **Không tìm thấy** bất kỳ đề cập nào đến EDA, event-driven, microservices trong paper | GROUP PROPOSAL | NOT SUPPORTED | PLOS ONE là paper OR, không liên quan đến kiến trúc phần mềm | PLOS ONE hoàn toàn không đề cập EDA |
| PL-14 | "PLOS ONE có Reservation Lock, race-condition handling, real-time API sync" | 26/09 | Mou et al. (2026) | **Không tìm thấy** — các khái niệm này không tồn tại trong paper | GROUP PROPOSAL | NOT SUPPORTED | Đây là thiết kế hệ thống của nhóm, không liên quan đến PLOS ONE | PLOS ONE không đề cập Reservation Lock, race-condition, hay real-time API sync |
| PL-15 | "PLOS ONE nói về free-riding behavior" | 12/09, 19/09 | Mou et al. (2026) | Abstract: "LSS can influence demand and benefit other channels to take free-riding"; Section 1: "free-riding behavior is common in live streaming channel" | SOURCE | SUPPORTED | — | PLOS ONE có phân tích free-riding effect |
| PL-16 | "PLOS ONE nói về delivery time sensitivity" | 12/09, 19/09 | Mou et al. (2026) | Assumption 2: "Price and delivery time are non-negligible factors that affect customer demand"; Section 1: "delivery time is also viewed as an important factor" | SOURCE | SUPPORTED | — | PLOS ONE có delivery time sensitivity |
| PL-17 | "PLOS ONE có service level requirements as joint chance constraints" | 19/09 | Mou et al. (2026) | Abstract: "service level requirements are formulated as joint chance constraints"; Section 3: "joint chance constraints are adopted to model service level requirement" | SOURCE | SUPPORTED | — | PLOS ONE dùng joint chance constraints cho service level |
| PL-18 | "PLOS ONE có pricing decision" | 12/09, 19/09 | Mou et al. (2026) | Abstract: "joint optimization of ordering, replenishment, order fulfillment, and pricing" | SOURCE | SUPPORTED | — | PLOS ONE có pricing decision |
| PL-19 | "PLOS ONE đề cập đến fulfillment strategy (Ship-from-Store)" | 19/09, 26/09 | Mou et al. (2026) | Section 3.1: "orders can always be delivered often cheaper and faster than from DC... Ship-from-Store (SfS)"; "fulfillment decisions... chooses from which stores or DC to retrieve" | SOURCE | SUPPORTED | — | PLOS ONE có fulfillment decision bao gồm Ship-from-Store |
| PL-20 | "PLOS ONE giải bài toán replenishment" | 19/09 | Mou et al. (2026) | Section 3.1: "the retailer need to decide how much to replenish the store inventory" | SOURCE | SUPPORTED | — | PLOS ONE có replenishment decision |

### 2.3 Các claim về thiết kế hệ thống

| ID | Claim trong báo cáo | Vị trí báo cáo | Nguồn được dẫn | Bằng chứng từ bài gốc | Classification | Verification | Vấn đề | Câu đề xuất sửa |
|---|---|---|---|---|---|---|---|---|
| SD-01 | "Product → Product Variant → Canonical SKU" | 19/09, mục 4–5; 26/09 | Không có trong Jose hay PLOS | Đây là thiết kế schema của nhóm, dựa trên hiểu biết thông thường về e-commerce | GROUP PROPOSAL | NOT SUPPORTED | Không paper nào trong 2 paper yêu cầu thiết kế này. Đây là quyết định thiết kế của nhóm dựa trên kinh nghiệm thực tế | Product → Product Variant → Canonical SKU là thiết kế của nhóm, không phải từ Jose hay PLOS ONE |
| SD-02 | "Quản lý tồn kho ở cấp Product Variant/SKU" | 19/09, mục 4; 26/09 | Không có trong Jose hay PLOS | Không paper nào đề cập quản lý tồn kho ở cấp SKU/variant | GROUP PROPOSAL | NOT SUPPORTED | PLOS ONE nói về single-product optimization, không có SKU concept. Jose là survey về EDA, không có schema | Quản lý tồn kho ở cấp Variant/SKU là quyết định thiết kế của nhóm |
| SD-03 | "Inventory Core là kho trung tâm (single source of truth)" | 12/09, mục 4.1; 19/09, mục 1.2 | Jose (2025); Sapo/Haravan docs | Jose nói về consistency và unified view of inventory across channels, không dùng/không trực tiếp đề xuất cụm "single source of truth". Sapo/Haravan chưa được kiểm tra tài liệu gốc | GROUP INTERPRETATION | PARTIALLY SUPPORTED | **Jose: SOURCE cho consistency/unified view; GROUP INTERPRETATION cho centralized source of truth. Industry reference: UNVERIFIED.** Inventory Core là module cụ thể do nhóm thiết kế | Jose supports maintaining consistency and a unified inventory view; nhóm diễn giải thành centralized Inventory Core/single source of truth. Chỉ gọi Sapo/Haravan là industry reference chưa xác minh |
| SD-04 | "on_hand, reserved, safety_buffer, available_to_sell" | 19/09, mục 4–5; 26/09; specs | Không có trong Jose hay PLOS | Đây là thiết kế schema cụ thể của nhóm. specs/inventory-schema.md xác nhận đây là "quyết định triển khai của nhóm" | GROUP PROPOSAL | NOT SUPPORTED | inventory-schema.md ghi rõ: "Các quy tắc... dưới đây là quyết định triển khai của nhóm, không trích thành yêu cầu nguyên văn của thầy" | on_hand/reserved/safety_buffer/available_to_sell là thiết kế của nhóm (inventory-schema.md xác nhận) |
| SD-05 | "available_to_sell = on_hand - reserved - safety_buffer" | 19/09, mục 5–6; specs | inventory-schema.md line 44, 59 | specs/inventory-schema.md: "available_to_sell; Không lưu cột riêng; SELECT tính H-R-B" | GROUP PROPOSAL | NOT SUPPORTED | Đây là công thức do nhóm tự thiết kế | available_to_sell = on_hand − reserved − safety_buffer là công thức nhóm tự thiết kế |
| SD-06 | "Reservation Lock (session-aware soft lock)" | 12/09, mục 4.2 | Jose (2025) cho EDA + báo cáo 19/09 cho inventory concept | Jose không đề cập Reservation Lock cụ thể. Khái niệm "session-aware soft lock" là thiết kế nhóm | GROUP PROPOSAL | NOT SUPPORTED | PLOS ONE không có khái niệm này. Jose là survey chung, không chi tiết đến vậy | Reservation Lock là thiết kế nhóm dựa trên yêu cầu nghiệp vụ livestream, không phải từ paper |
| SD-07 | "Dynamic Safety Buffer" | 12/09, mục 4.2 | PLOS ONE cho DRJCCP/service level + VNU-IS cho LSTM | PLOS ONE có service-level constraints và uncertainty modeling, nhưng không đề cập Dynamic Safety Buffer. VNU-IS LSTM/DataCo chỉ được báo cáo trong tài liệu nhóm; paper gốc chưa kiểm tra | GROUP PROPOSAL | PARTIALLY SUPPORTED | **Provenance: GROUP + VNU-IS UNVERIFIED.** Không được viết "VNU-IS dùng LSTM" như SOURCE đã xác minh | Dynamic Safety Buffer là đề xuất của nhóm; PLOS ONE chỉ cung cấp cơ sở diễn giải về uncertainty/service level; VNU-IS là nguồn được báo cáo nhưng chưa xác minh |
| SD-08 | "Sync Health Monitor" | 12/09, mục 4.2 | Jose (2025); audit docs cho anomaly detection | Jose nêu consistency, latency, reliability, event processing và các thách thức kỹ thuật; không thấy monitor/monitoring theo nghĩa Sync Health Monitor. Isolation Forest/LOF là hướng nhóm ghi trong báo cáo | GROUP PROPOSAL | PARTIALLY SUPPORTED | **SOURCE:** Jose identifies technical concerns. **GROUP INTERPRETATION:** các concern này tạo động lực cho monitoring. **GROUP PROPOSAL:** module Sync Health Monitor và thuật toán cụ thể | Jose supports the concerns; nhóm diễn giải nhu cầu monitoring và tự thiết kế Sync Health Monitor |
| SD-09 | "Channel Adapter" | 12/09, 19/09, 26/09 | task-2-tech-stack.md; Jose cho marketplace integration pattern | task-2-tech-stack.md Section 4.5 mô tả Channel/Marketplace Integration Layer với adapters. Jose thảo luận microservices pattern | GROUP PROPOSAL | NOT SUPPORTED | Đây là kiến trúc nhóm tự thiết kế | Channel Adapter là thiết kế nhóm dựa trên kiến trúc microservices từ Jose |
| SD-10 | "Go backend, React Seller App, Capacitor" | 19/09, 26/09 | task-2-tech-stack.md; ADR 0001 | task-2-tech-stack.md Section 7 Decision Note ghi rõ đây là "đề xuất kỹ thuật mới của nhóm" | GROUP PROPOSAL | NOT SUPPORTED | task-2-tech-stack.md ghi rõ: "Đây là đề xuất kỹ thuật mới của nhóm sau khi tiếp thu góp ý, không phải tuyên bố rằng GVHD đã chính thức duyệt" | Stack Go/React/Capacitor là đề xuất kỹ thuật của nhóm |
| SD-11 | "Khung frontend React + TypeScript + Vite" | 26/09 | task-2-tech-stack.md | task-2-tech-stack.md Section 3: "React, TypeScript, Vite" cho frontend | GROUP PROPOSAL | NOT SUPPORTED | Không paper nào đề cập công nghệ frontend cụ thể | Frontend React/Vite là quyết định kỹ thuật của nhóm |
| SD-12 | "Capacitor cho mobile" | 26/09 | task-2-tech-stack.md | task-2-tech-stack.md Section 3: "Capacitor cho lớp đóng gói Android/iOS WebView" | GROUP PROPOSAL | NOT SUPPORTED | Không paper nào đề cập Capacitor | Capacitor là quyết định nhóm |
| SD-13 | "Reservation/confirm transaction với PostgreSQL" | 19/09, 26/09; specs | Không có trong Jose hay PLOS | specs/inventory-lifecycle.md và reserve-confirm.md ghi rõ đây là "quyết định triển khai của nhóm" | GROUP PROPOSAL | NOT SUPPORTED | Đây là implementation detail do nhóm tự thiết kế | Transaction reserve/confirm với PostgreSQL là thiết kế nhóm |
| SD-14 | "Race-condition test với hai request cùng SKU" | 19/09 bước 5; 26/09; specs/inventory-concurrency.md | Không có trong Jose hay PLOS | inventory-concurrency.md: "Plan ngày 26/09 yêu cầu hai request cùng giữ SKU chỉ còn một sản phẩm" | GROUP PROPOSAL | NOT SUPPORTED | Đây là test requirement do nhóm tự đặt | Test tranh chấp là yêu cầu nhóm tự đặt |
| SD-15 | "EDA làm kiến trúc nền cho hệ thống" | 12/09, 19/09 | Jose (2025) | Jose thảo luận EDA cho inventory synchronization. Báo cáo 19/09 mục 1.2 ghi rõ: "EDA không phải kiến trúc do nhóm phát minh" | GROUP INTERPRETATION | PARTIALLY SUPPORTED | Jose hỗ trợ EDA cho inventory sync nhưng không cài đặt "Inventory Core + Channel Adapter" cụ thể cho hệ thống này | EDA là kiến trúc tham khảo từ Jose; chi tiết triển khai (Inventory Core, Channel Adapter) là thiết kế nhóm |
| SD-16 | "SKU là mã nội bộ, không parse từ mã marketplace" | 19/09, mục 5 | Không có trong paper | Đây là quyết định thiết kế của nhóm | GROUP PROPOSAL | NOT SUPPORTED | Không paper nào đề cập cách đặt SKU | Quy tắc SKU là thiết kế nhóm |
| SD-17 | "Quản lý tồn kho ở cấp variant không phải product" | 19/09 | Không có trong Jose/PLOS; industry docs chưa kiểm tra | Đây là quyết định thiết kế của nhóm; chưa có industry source đã xác minh trong phạm vi này | GROUP PROPOSAL | UNVERIFIED | Không được đặt trong cột SOURCE. Tính hợp lý công nghiệp vẫn cần kiểm tra Shopify/marketplace docs gốc | Quản lý tồn kho ở cấp variant là quyết định nhóm; chỉ bổ sung claim industry sau khi kiểm tra tài liệu gốc |
| SD-18 | "BIMODAL INVENTORY OPTIMIZATION (BIO) của IBM" | 12/09, mục 2.3 | Harsha et al. (arXiv:2310.12183) [9] | Không kiểm tra paper gốc. Báo cáo 12/09 nói "BIO vượt Robust Optimization thuần túy 27%" | GROUP INTERPRETATION | UNVERIFIED | Không truy cập được paper gốc Harsha et al.; không được coi là SOURCE | UNVERIFIED — không thể xác nhận từ nguồn gốc |
| SD-19 | "VNU-IS LSTM paper [10] dùng DataCo Smart Supply Chain" | 12/09, mục 2.3 | VNU-IS (ICECH 2025) [10] | Không kiểm tra paper gốc. Báo cáo 12/09 ghi nhận paper này | GROUP INTERPRETATION | UNVERIFIED | Không truy cập được paper gốc; không được coi là SOURCE | UNVERIFIED — không thể xác nhận từ nguồn gốc |

---

## 3. Paper-specific Conclusions

### 3.1 Jose (2025) — EDA

**Paper thật sự hỗ trợ:**
- Jose là một **survey/comprehensive article** (không phải experimental paper) về Event-Driven Architecture trong retail inventory synchronization.
- Jose thảo luận EDA như một giải pháp cho real-time inventory synchronization across omnichannel retail environments.
- Jose đề cập các thành phần kỹ thuật: event streaming platforms, microservices architecture, Event Sourcing, CQRS.
- Jose thảo luận challenges trong data consistency, system latency, legacy integration.
- Jose nêu business value của EDA: accurate inventory information, optimizing supply chain operations, enabling analytics.
- Jose nói về consistency và một unified view of inventory across channels; paper không trực tiếp đề xuất cụm "single source of truth".
- Jose nêu consistency, latency, reliability và event processing như các concern kỹ thuật; paper không đề xuất một module monitoring cụ thể.

**Paper KHÔNG hỗ trợ:**
- Jose không tự thực hiện thí nghiệm để chứng minh các con số. Jose báo cáo lại 21–35% và 15–20% từ Nilisetty [2], và báo cáo 43.2%, 4.2h→2.3s, 8.6%→0.4% trong đoạn gán cho Cabane & Farias [3].
- Jose không đề cập đến SKU, Product Variant, hay bất kỳ schema database nào.
- Jose không đề cập đến Reservation Lock, safety_buffer, available_to_sell, hay bất kỳ thành phần hệ thống cụ thể nào.
- Jose không đề cập đến Go, React, Capacitor, hay bất kỳ công nghệ cụ thể nào.
- Jose không nói về race condition, transaction, hay PostgreSQL.
- Jose không có khái niệm "Inventory Core" như một module phần mềm.
- Jose không thảo luận về livestream selling hay live streaming.

**Các con số có vấn đề về nguồn:**
- **21–35% OOS reduction** và **15–20% carrying cost reduction**: Jose reports these values and cites Nilisetty [2]. Đây là secondary citation; Nilisetty original source chưa xác minh.
- **4.2h → 2.3s**, **43.2% system load**, **8.6% → 0.4%**: Jose reports these values and attributes them to Cabane & Farias [3], nhưng bài gốc Cabane & Farias không hỗ trợ attribution đó. Không dùng các số này làm quantitative evidence đã verified.
- **73% retailers**: Jose reports value này và dẫn Saksena [5]; original source chưa xác minh.

**Claim nào cần hạ mức diễn đạt:**
- OLD: "Một nghiên cứu năm 2025 cho thấy các triển khai EDA giảm 21–35% tình trạng hết hàng và 15–20% chi phí mang hàng, đồng thời giảm latency từ 4.2h xuống 2.3s [7]."
- NEW: "Jose (2025) khảo sát EDA cho inventory synchronization trong omnichannel retail [7]. Jose báo cáo lại 21–35% OOS và 15–20% carrying cost từ Nilisetty [2]. Jose cũng ghi 43.2%, 4.2h→2.3s và 8.6%→0.4% nhưng attribution cho Cabane & Farias [3] không được bài gốc hỗ trợ; các số này không được dùng như bằng chứng định lượng đã xác minh."

### 3.2 Mou et al. (2026) — PLOS ONE

**Mô hình paper thực sự là gì:**
- Đây là một paper **operations research / optimization** về omnichannel retail với livestream selling.
- Paper giải bài toán **joint optimization** của pricing, ordering, replenishment, và order fulfillment.
- Sử dụng mô hình **DRJCCP** (Distributionally Robust Joint Chance-Constrained Programming) với Wasserstein metric.
- Dùng **WMQD** (Worst-case Mean Quantile-Deviation) làm risk measure.
- Mô hình **single-period, single-product, multi-region**.
- Xem xét **ba kênh**: offline, traditional e-channel, livestream.

**Single-period / single-product / multi-region:**
- ✅ **Confirmed**: "a single period, single product, and multi region omnichannel retail network" (Section 3.1).

**Paper nói gì về livestream:**
- LSS (Live Streaming Selling) là một kênh bán hàng bổ sung trong mô hình omnichannel.
- LSS ảnh hưởng demand và tạo free-riding effect cho các kênh khác.
- LSS có delivery time dài hơn traditional e-channel.
- LSS có technical service fee (commission 5–50%).
- LSS effort level là exogenous parameter.

**Paper nói gì về inventory decisions:**
- Ordering quantity từ manufacturer.
- Replenishment quantity từ DC đến stores.
- Order fulfillment: chọn fulfill từ DC hoặc store (Ship-from-Store).
- Service level constraints qua joint chance constraints.

**Paper KHÔNG nói gì:**
- ❌ SKU, Stock Keeping Unit, Product Variant
- ❌ Inventory synchronization giữa các kênh
- ❌ EDA (Event-Driven Architecture)
- ❌ Reservation Lock, race-condition handling
- ❌ Real-time API sync
- ❌ Channel Adapter, Inventory Core như module phần mềm
- ❌ on_hand, reserved, safety_buffer, available_to_sell
- ❌ Go, React, Capacitor, PostgreSQL
- ❌ Bất kỳ chi tiết implementation nào
- ❌ Bàn về oversell rate hay stockout metrics cụ thể
- ❌ Batch vs real-time inventory updates

---

## 4. Source vs Group Design

| Nội dung | SOURCE | GROUP INTERPRETATION | GROUP PROPOSAL | Ghi chú |
|---|---|---|---|---|
| **EDA** cho inventory synchronization | Jose (2025) thảo luận EDA làm giải pháp cho real-time inventory sync trong omnichannel retail [7] | Nhóm suy luận EDA có thể áp dụng cho bài toán của mình | Kiến trúc EDA cụ thể (Inventory Core + Channel Adapter + message queue) do nhóm thiết kế | Jose là survey paper; chi tiết triển khai là của nhóm |
| **Inventory Core** (kho trung tâm) | Jose [7] hỗ trợ consistency và unified view of inventory across channels | Nhóm diễn giải các yêu cầu đó thành centralized source of truth | Inventory Core module, schema, API cụ thể do nhóm thiết kế | Sapo/Haravan là industry reference **UNVERIFIED**, không đặt vào SOURCE trước khi đọc tài liệu gốc |
| **Product → Product Variant → Canonical SKU** | — | — | **GROUP PROPOSAL** | Không paper nào yêu cầu thiết kế này. Đây là quyết định nhóm dựa trên thực tiễn e-commerce |
| **Quản lý tồn kho ở variant/SKU level** | — | Có thể hợp lý từ thực tiễn e-commerce | **GROUP PROPOSAL** | PLOS ONE là single-product optimization, không có SKU concept |
| **on_hand / reserved / safety_buffer / available_to_sell** | — | — | **GROUP PROPOSAL** | inventory-schema.md ghi rõ: "quyết định triển khai của nhóm" |
| **available_to_sell = on_hand - reserved - safety_buffer** | — | — | **GROUP PROPOSAL** | Đây là công thức nhóm tự thiết kế |
| **Channel Adapter** | task-2-tech-stack.md mô tả pattern adapter layer | — | **GROUP PROPOSAL** | task-2-tech-stack.md ghi rõ đây là đề xuất nhóm |
| **Go backend** | — | — | **GROUP PROPOSAL** | task-2-tech-stack.md Decision Note ghi rõ |
| **React Seller App + Capacitor** | — | — | **GROUP PROPOSAL** | task-2-tech-stack.md Decision Note ghi rõ; thay thế Flutter/FastAPI cũ |
| **Reservation Lock** | — | — | **GROUP PROPOSAL** | PLOS ONE không có khái niệm này; Jose không đề cập |
| **Dynamic Safety Buffer** | PLOS ONE có service-level constraints và demand uncertainty [8] | Nhóm diễn giải uncertainty/service level thành nhu cầu buffer; VNU-IS LSTM chỉ là claim được báo cáo, **chưa verify paper gốc** | **GROUP PROPOSAL** | PLOS ONE không nói "dynamic safety buffer"; không dùng VNU-IS như SOURCE đã xác minh |
| **Sync Health Monitor** | Jose [7] xác định consistency, latency, reliability và event-processing là concern kỹ thuật | Nhóm diễn giải các concern này tạo động lực cho monitoring | **GROUP PROPOSAL** | Jose không đề xuất module hoặc thuật toán Sync Health Monitor |
| **Cross-channel SKU Matcher** | — | — | **GROUP PROPOSAL** | task-2-tech-stack.md Section 4.7 liệt kê là hướng AI có thể nghiên cứu |
| **4 AI modules** (Reservation Lock, Dynamic Safety Buffer, Sync Health Monitor, SKU Matcher) | — | — | **GROUP PROPOSAL** | task-2-tech-stack.md Section 4.7 liệt kê các hướng AI; không paper nào đề xuất 4 module cụ thể này |
| **Single-period, single-product, multi-region** | Mou et al. (2026) [8] | — | — | SOURCE: confirmed từ Section 3.1 |
| **Pricing, ordering, replenishment, fulfillment** | Mou et al. (2026) [8] | — | — | SOURCE: confirmed từ abstract và Section 3.1 |
| **Wasserstein / DRJCCP** | Mou et al. (2026) [8] | — | — | SOURCE: confirmed từ abstract và Section 4 |
| **Service level as joint chance constraints** | Mou et al. (2026) [8] | — | — | SOURCE: confirmed |
| **LIVESTREAM selling channel** | Mou et al. (2026) [8] | — | — | SOURCE: confirmed; paper có 3 channels bao gồm livestream |
| **Free-riding effect from LSS** | Mou et al. (2026) [8] | — | — | SOURCE: confirmed |
| **Delivery time sensitivity** | Mou et al. (2026) [8] | — | — | SOURCE: confirmed (Assumption 2) |
| **EDA components (event streaming, microservices, Event Sourcing, CQRS)** | Jose (2025) [7] | — | — | SOURCE: confirmed từ abstract |
| **21–35% OOS / 15–20% carrying cost** | Jose [7] trích dẫn [2] | — | — | **SECONDARY CITATION** — không phải Jose's own finding |
| **4.2h → 2.3s latency** | Jose [7] ghi và gán cho Cabane & Farias [3] | — | — | **SECONDARY; NOT SUPPORTED BY ORIGINAL CITED SOURCE** — Jose reports the value, but Cabane & Farias does not support the attribution |
| **8.6% → 0.4%** | Jose [7] ghi trong Introduction, p. 14, nhưng gán cho Cabane & Farias [3] | — | — | **SECONDARY; NOT SUPPORTED BY ORIGINAL CITED SOURCE**. Jose reports the number; original attribution is not supported |
| **BIO 27% improvement** | Harsha et al. [9] (không kiểm tra) | — | — | **UNVERIFIED** — paper gốc không truy cập |
| **VNU-IS LSTM + DataCo** | Được báo cáo trong báo cáo nhóm [10] | — | — | **UNVERIFIED** — original paper chưa được kiểm tra; không được coi là SOURCE |

### 4.1 Evidence provenance cho các claim dễ nhầm

| Claim/ID | Classification | Evidence provenance | Cách đọc đúng |
|---|---|---|---|
| JV-03, JV-04 | SOURCE | SECONDARY | Jose thực sự ghi các con số và dẫn Nilisetty [2]; điều đó không chứng minh nguồn gốc ban đầu đã đúng hoặc đã được kiểm tra |
| JV-05, JV-06, JV-07 | SOURCE | SECONDARY, attribution not supported | Jose thực sự ghi các con số, nhưng Cabane & Farias [3] không hỗ trợ attribution đó; không dùng làm quantitative evidence đã verify |
| JV-08 | SOURCE | SECONDARY | Jose ghi 73% và dẫn Saksena [5]; Saksena original source chưa kiểm tra |
| SD-03 | GROUP INTERPRETATION | PRIMARY for Jose's consistency/unified-view observation; GROUP for single-source-of-truth design; INDUSTRY UNVERIFIED | Không viết Jose đề xuất cụm "single source of truth" |
| SD-07 | GROUP PROPOSAL | PRIMARY for PLOS uncertainty/service-level; VNU-IS UNVERIFIED | VNU-IS chỉ là claim được báo cáo trong tài liệu nhóm cho đến khi đọc paper gốc |
| SD-08 | GROUP PROPOSAL | PRIMARY for Jose's technical concerns; GROUP for monitoring inference and implementation | Jose không đề xuất Sync Health Monitor |
| SD-17 | GROUP PROPOSAL | GROUP; industry source UNVERIFIED | Variant-level inventory là quyết định của nhóm, chưa phải SOURCE công nghiệp trong file này |

---

## 5. Claims that must be corrected

### 5.1 Claim về số liệu Jose

**OLD:** "Một nghiên cứu năm 2025 cho thấy các triển khai EDA giảm 21–35% tình trạng hết hàng và 15–20% chi phí mang hàng, đồng thời giảm latency từ 4.2h xuống 2.3s; tỷ lệ khách hàng gặp 'hết hàng' giảm từ 8.6% xuống 0.4% [7]."

**NEW:** "Jose (2025) khảo sát EDA cho real-time inventory synchronization trong omnichannel retail [7]. Jose báo cáo lại 21–35% OOS và 15–20% carrying cost từ Nilisetty [2]. Jose cũng ghi 43.2%, 4.2h→2.3s và 8.6%→0.4% nhưng attribution cho Cabane & Farias [3] không được bài gốc hỗ trợ; các số này không được dùng như bằng chứng định lượng đã xác minh."

**REASON:** Phải phân biệt Jose thực sự ghi claim với việc nguồn gốc ban đầu có hỗ trợ claim. Nilisetty [2] chưa được kiểm tra; Cabane & Farias [3] không hỗ trợ các attribution định lượng mà Jose nêu.

### 5.2 Claim gán PLOS ONE cho các khái niệm không có trong paper

**OLD:** "PLOS ONE [8] nghiên cứu quản lý tồn kho omnichannel với livestream, bao gồm quản lý SKU, inventory synchronization, và service level."

**NEW:** "PLOS ONE [8] nghiên cứu tối ưu hóa pricing, ordering, replenishment, và order fulfillment cho omnichannel retail có livestream selling, với service level constraints dưới dạng joint chance constraints dựa trên Wasserstein DRJCCP. Paper này không đề cập đến SKU, inventory synchronization, hay bất kỳ khía cạnh kiến trúc hệ thống nào."

**REASON:** PLOS ONE là paper optimization/OR, không nói về SKU, synchronization, hay implementation. Gán các khái niệm này cho PLOS ONE là sai.

### 5.3 Claim gán thiết kế nhóm cho paper

**OLD:** "PLOS ONE [8] và Jose [7] hỗ trợ thiết kế Product → Product Variant → Canonical SKU, quản lý tồn kho ở cấp variant/SKU, với Inventory Core, on_hand, reserved, safety_buffer, available_to_sell."

**NEW:** "Thiết kế Product → Product Variant → Canonical SKU, quản lý tồn kho ở cấp variant/SKU, với các đại lượng on_hand, reserved, safety_buffer, available_to_sell là quyết định thiết kế của nhóm [inventory-schema.md]. Không paper Jose [7] hay PLOS ONE [8] đề cập đến các khái niệm này."

**REASON:** inventory-schema.md xác nhận rõ ràng: "Các quy tắc... dưới đây là quyết định triển khai của nhóm, không trích thành yêu cầu nguyên văn của thầy."

### 5.4 Claim về EDA là kiến trúc được Jose "chứng minh"

**OLD:** "Jose [7] chứng minh EDA là kiến trúc phù hợp cho hệ thống quản lý tồn kho omnichannel của chúng tôi."

**NEW:** "Jose [7] thảo luận EDA như một giải pháp đầy hứa hẹn cho real-time inventory synchronization trong omnichannel retail. Nhóm áp dụng mô hình EDA tham khảo từ Jose để thiết kế kiến trúc hệ thống, với các thành phần cụ thể (Inventory Core, Channel Adapter) do nhóm tự thiết kế."

**REASON:** Jose là survey paper, không phải experimental paper chứng minh EDA hoạt động trong bất kỳ hệ thống cụ thể nào.

### 5.5 Claim về stack công nghệ

**OLD:** "Theo paper PLOS ONE [8], hệ thống sử dụng Go backend, React frontend, và Capacitor cho mobile."

**NEW:** "Stack Go/React/Capacitor là đề xuất kỹ thuật của nhóm [task-2-tech-stack.md], thay thế stack Flutter/FastAPI cũ. Không paper Jose [7] hay PLOS ONE [8] đề xuất stack công nghệ cụ thể nào."

**REASON:** task-2-tech-stack.md ghi rõ đây là "đề xuất kỹ thuật mới của nhóm sau khi tiếp thu góp ý."

### 5.6 Claim về VNU-IS

**OLD:** "VNU-IS [10] dùng LSTM trên DataCo Smart Supply Chain, vì vậy Dynamic Safety Buffer dựa trên LSTM đã có SOURCE."

**NEW:** "Tài liệu nhóm báo cáo rằng VNU-IS [10] dùng LSTM và DataCo Smart Supply Chain; paper gốc chưa được kiểm tra. Dynamic Safety Buffer là GROUP PROPOSAL."

**REASON:** Không thể đồng thời coi VNU-IS là SOURCE và ghi UNVERIFIED. Cho đến khi đọc paper gốc, claim này chỉ là reported in group document.

### 5.7 Claim về Sapo/Haravan

**OLD:** "Sapo/Haravan là SOURCE chứng minh centralized inventory/single source of truth."

**NEW:** "Sapo/Haravan là industry references được báo cáo nhóm dẫn đến; tài liệu gốc chưa được kiểm tra nên hiện là INDUSTRY REFERENCE — UNVERIFIED."

**REASON:** Không đưa tài liệu chưa đọc vào cột SOURCE.

### 5.8 Claim về Jose và single source of truth/monitoring

**OLD:** "Jose hỗ trợ single source of truth và Sync Health Monitor."

**NEW:** "Jose thảo luận consistency, latency, reliability và unified view of inventory across channels. Nhóm diễn giải các concern này thành nhu cầu monitoring và tự đề xuất centralized Inventory Core/Sync Health Monitor."

**REASON:** Jose không trực tiếp dùng cụm single source of truth hoặc đề xuất module Sync Health Monitor.

---

## 6. Unverified Items

| ID | Mục | Lý do |
|---|---|---|
| UNV-01 | Harsha et al. (IBM, arXiv:2310.12183) — "BIO vượt RO 27%" | Không truy cập được paper gốc. Báo cáo 12/09 trích dẫn con số này. |
| UNV-02 | VNU-IS (ICECH 2025) — LSTM + DataCo Smart Supply Chain | Không truy cập được paper gốc. Báo cáo 12/09 trích dẫn paper này cho baseline LSTM. |
| UNV-03 | FreshRetailNet-50K (arXiv:2505.16319) | Không kiểm tra. Báo cáo 12/09 liệt kê dataset này. |
| UNV-04 | Sapo/Haravan documentation claims | Báo cáo 12/09 trích dẫn Sapo và BigSeller cho claims về omnichannel inventory management trong thực tế. Chưa đọc source gốc; chỉ có thể ghi industry reference — UNVERIFIED. |
| UNV-05 | Shopify docs về inventory management | Báo cáo 12/09 đề cập Shopify rate limit và inventory sync challenges. Không kiểm tra source gốc. |
| UNV-06 | Paper Kaya et al. [13] — Fraudulent inventory counts | Không kiểm tra. Được báo cáo 12/09 trích dẫn cho Sync Health Monitor. |
| UNV-07 | Paper Sahin et al. [12] — Product deduplication | Không kiểm tra. Được báo cáo 12/09 trích dẫn cho SKU matching. |
| UNV-08 | ADR 0001 (webview-go.md) | Không đọc, nhưng task-2-tech-stack.md đã tóm tắt nội dung. |

---

## Summary of Key Findings

1. **Jose (2025)** là survey paper, không phải experimental paper. Jose thực sự ghi 21–35%, 15–20%, 43.2%, 4.2h→2.3s và 8.6%→0.4%; 21–35% và 15–20% là secondary citations từ Nilisetty [2], còn các số 43.2%, 4.2h→2.3s và 8.6%→0.4% được Jose gán cho Cabane & Farias [3] nhưng không được bài gốc hỗ trợ. Không dùng các số này như bằng chứng định lượng đã xác minh.

2. **PLOS ONE (Mou et al. 2026)** là paper operations research về tối ưu hóa pricing/inventory cho omnichannel có livestream. Paper xác nhận single-period, single-product, multi-region, 3 channels, DRJCCP/Wasserstein. Paper KHÔNG đề cập SKU, EDA, inventory synchronization, hay bất kỳ khía cạnh kiến trúc hệ thống nào.

3. **Thiết kế hệ thống** (Product→Variant→SKU, Inventory Core, Channel Adapter, Go/React/Capacitor, Reservation Lock, Dynamic Safety Buffer, Sync Health Monitor) là **GROUP PROPOSAL**, không phải từ paper nào.

4. **Các claim cần sửa ngay**: Tất cả claims gán số liệu cho Jose, gán SKU/EDA/architecture cho PLOS ONE, và gán thiết kế nhóm cho paper đều cần hạ mức hoặc sửa lại.

5. **UNVERIFIED**: Harsha, VNU-IS, FreshRetailNet, Kaya, Sahin, Shopify và tài liệu Sapo/Haravan chưa được kiểm tra nguồn gốc. Không được dùng các mục này như SOURCE đã xác minh.
