-- +goose Up
-- AI-01 / AI-02 (24 giờ): dự báo tổng SKU theo kỳ 08:00 giờ Việt Nam và các đề xuất chuyển quota.
--
-- Một dòng dự báo cho mỗi (biến thể, kỳ). Dự báo đã công bố không bị ghi đè: chạy lại cùng khóa trả về dòng cũ.
-- `actual_provisional` được cập nhật khi kỳ còn đang khép lại; `actual_units` chỉ ghi MỘT LẦN, tại T+48h, và không
-- bao giờ đổi sau đó (đơn sửa/hủy đến muộn không thay điểm đã công bố).
CREATE TABLE ai_sku_forecasts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
    period_start timestamptz NOT NULL,
    period_end timestamptz NOT NULL CHECK (period_end = period_start + interval '24 hours'),
    strategy varchar(32) NOT NULL,
    status varchar(24) NOT NULL CHECK (status IN ('ok', 'insufficient_history')),
    method varchar(16) CHECK (method IN ('mean7', 'poisson')),
    expected double precision CHECK (expected IS NULL OR expected >= 0),
    p10 double precision,
    p50 double precision,
    p90 double precision,
    periods_usable integer NOT NULL CHECK (periods_usable >= 0),
    low_confidence boolean NOT NULL DEFAULT false,
    -- Tập kênh và listing đã dùng để dựng lịch sử. Đổi tập này sau khi chốt làm dự báo không còn khớp phạm vi.
    listing_ids text[] NOT NULL,
    channel_codes text[] NOT NULL,
    shadow jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(shadow) = 'object'),
    catch_up boolean NOT NULL DEFAULT false,
    actual_provisional bigint CHECK (actual_provisional IS NULL OR actual_provisional >= 0),
    actual_units bigint CHECK (actual_units IS NULL OR actual_units >= 0),
    labeled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT ai_sku_forecasts_ok_has_values CHECK (status <> 'ok' OR (method IS NOT NULL AND expected IS NOT NULL)),
    CONSTRAINT ai_sku_forecasts_label_once CHECK ((actual_units IS NULL) = (labeled_at IS NULL)),
    UNIQUE (variant_id, period_start)
);
CREATE INDEX ai_sku_forecasts_period ON ai_sku_forecasts(period_start DESC, variant_id);
CREATE INDEX ai_sku_forecasts_unlabeled ON ai_sku_forecasts(period_end) WHERE labeled_at IS NULL;

-- Trạng thái vòng đời của một đề xuất chuyển. `completed`/`executing` không lưu ở đây: đọc từ allocation_plans.
CREATE TABLE ai_sku_transfer_decisions (
    proposal_id uuid PRIMARY KEY REFERENCES ai_allocation_proposals(id) ON DELETE CASCADE,
    forecast_id uuid REFERENCES ai_sku_forecasts(id) ON DELETE SET NULL,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
    period_start timestamptz NOT NULL,
    action varchar(16) NOT NULL CHECK (action IN ('transfer', 'keep_current', 'blocked')),
    reason varchar(48),
    source_listing_id uuid,
    dest_listing_id uuid,
    units bigint NOT NULL DEFAULT 0 CHECK (units >= 0),
    reference_only boolean NOT NULL DEFAULT false,
    status varchar(16) NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed', 'previewed', 'rejected')),
    plan_id uuid REFERENCES allocation_plans(id) ON DELETE SET NULL,
    rejected_by uuid REFERENCES users(id) ON DELETE SET NULL,
    rejected_at timestamptz,
    reject_reason text CHECK (reject_reason IS NULL OR length(reject_reason) <= 500),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT ai_sku_transfer_decisions_transfer_shape CHECK (
        (action = 'transfer') = (source_listing_id IS NOT NULL AND dest_listing_id IS NOT NULL AND units > 0)),
    CONSTRAINT ai_sku_transfer_decisions_rejection_shape CHECK (
        (status = 'rejected') = (rejected_at IS NOT NULL))
);
CREATE INDEX ai_sku_transfer_decisions_variant ON ai_sku_transfer_decisions(variant_id, period_start DESC, created_at DESC);
-- Tối đa một đề xuất chuyển đang giữ quyền xử lý cho mỗi biến thể và kỳ.
CREATE UNIQUE INDEX ai_sku_transfer_decisions_one_active
    ON ai_sku_transfer_decisions(variant_id, period_start)
    WHERE action = 'transfer' AND status = 'previewed';

-- +goose Down
DROP TABLE ai_sku_transfer_decisions;
DROP TABLE ai_sku_forecasts;
