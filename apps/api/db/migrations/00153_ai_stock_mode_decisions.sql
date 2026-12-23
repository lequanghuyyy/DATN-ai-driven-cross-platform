-- +goose Up
-- AI-01: mỗi sáng, với từng SKU bán trên từ hai kênh, khuyên nên để "tồn chung" (kênh nào cũng hiện đủ số hàng online)
-- hay "chia riêng" (mỗi kênh giữ một phần). Bảng này là nhật ký của lời khuyên đó.
--
-- Một dòng cho mỗi (biến thể, kỳ 08:00). Số liệu đầu vào được lưu lại trong `detail` đúng như lúc tính, để sau này
-- đọc lại được vì sao hôm đó khuyên như vậy. Lời khuyên không tự đổi tồn: chỉ khi người bán bấm áp dụng (hoặc quản trị
-- viên bật chế độ tự áp dụng) thì một kế hoạch phân bổ mới được tạo, và `plan_id` trỏ tới kế hoạch đó.
CREATE TABLE ai_sku_mode_decisions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
    period_start timestamptz NOT NULL,
    forecast_id uuid REFERENCES ai_sku_forecasts(id) ON DELETE SET NULL,
    strategy varchar(32) NOT NULL,
    mode_at_decision varchar(8) NOT NULL CHECK (mode_at_decision IN ('shared', 'split')),
    recommended_mode varchar(8) NOT NULL CHECK (recommended_mode IN ('shared', 'split')),
    reason varchar(48) NOT NULL,
    detail jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(detail) = 'object'),
    -- 'suggested': mới là lời khuyên. 'submitted': đã tạo kế hoạch phân bổ; kế hoạch chạy tới đâu đọc ở allocation_plans.
    status varchar(16) NOT NULL DEFAULT 'suggested' CHECK (status IN ('suggested', 'submitted')),
    applied_by varchar(8) CHECK (applied_by IN ('seller', 'auto')),
    applied_user uuid REFERENCES users(id) ON DELETE SET NULL,
    applied_at timestamptz,
    plan_id uuid REFERENCES allocation_plans(id) ON DELETE SET NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error varchar(64),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT ai_sku_mode_decisions_submitted_shape CHECK ((status = 'submitted') = (applied_at IS NOT NULL AND applied_by IS NOT NULL)),
    UNIQUE (variant_id, period_start)
);
CREATE INDEX ai_sku_mode_decisions_period ON ai_sku_mode_decisions(period_start DESC, variant_id);

-- Dự báo 24 giờ có thêm phương pháp LightGBM + nhị thức âm (mô hình của nghiên cứu AI-01).
ALTER TABLE ai_sku_forecasts DROP CONSTRAINT ai_sku_forecasts_method_check;
ALTER TABLE ai_sku_forecasts ADD CONSTRAINT ai_sku_forecasts_method_check CHECK (method IN ('mean7', 'poisson', 'lgbm_nb'));

-- +goose Down
-- Dự báo đã công bố bằng LightGBM không còn hợp lệ với ràng buộc cũ: ghi lại là 'poisson' sẽ là nói sai, nên dừng.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_sku_forecasts WHERE method = 'lgbm_nb') THEN
        RAISE EXCEPTION 'ai_sku_forecasts still holds lgbm_nb forecasts; remove or archive them before rolling back';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE ai_sku_forecasts DROP CONSTRAINT ai_sku_forecasts_method_check;
ALTER TABLE ai_sku_forecasts ADD CONSTRAINT ai_sku_forecasts_method_check CHECK (method IN ('mean7', 'poisson'));
DROP TABLE ai_sku_mode_decisions;
