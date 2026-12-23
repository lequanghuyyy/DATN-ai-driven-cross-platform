-- +goose Up
-- Chế độ tồn của một biến thể trên các kênh online.
--   split  (mặc định, hành vi cũ): mỗi kênh giữ một phần riêng, tổng các phần không vượt ngân sách online.
--   shared (mới): mọi kênh cùng hiển thị toàn bộ ngân sách online. Bán nhanh hơn khi hàng còn nhiều, đổi lại có thể
--                 bán trùng trong lúc số tồn chưa kịp đồng bộ sang kênh khác.
-- Chế độ là một phần của kế hoạch phân bổ (policy_type = 'shared'); cột stock_mode chỉ là bản sao của kế hoạch hoàn
-- tất gần nhất để các truy vấn khác đọc nhanh. Không dòng cũ nào đổi chế độ.
ALTER TABLE allocation_plans DROP CONSTRAINT allocation_plans_policy_type_check;
ALTER TABLE allocation_plans ADD CONSTRAINT allocation_plans_policy_type_check
    CHECK (policy_type IN ('equal', 'weighted', 'shared'));
ALTER TABLE variant_allocation_state ADD COLUMN stock_mode varchar(8) NOT NULL DEFAULT 'split'
    CHECK (stock_mode IN ('split', 'shared'));

-- +goose Down
-- Không tự hạ một biến thể đang ở chế độ chung về chia riêng: số trên kênh lúc đó lớn hơn phần được chia, lùi lại
-- trong im lặng sẽ để hệ thống tin vào một bất biến không còn đúng.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM variant_allocation_state WHERE stock_mode = 'shared') THEN
        RAISE EXCEPTION 'cannot roll back shared stock mode while a variant still uses it; switch those variants to split first';
    END IF;
    -- Một kế hoạch chuyển sang tồn chung còn dang dở có thể đã nâng số trên vài kênh trong khi biến thể vẫn ghi là
    -- chia riêng. Đổi nhãn nó thành equal/weighted sẽ để lại các mục tiêu vượt ngân sách mà mã cũ không hiểu.
    IF EXISTS (SELECT 1 FROM allocation_plans WHERE policy_type = 'shared' AND status IN ('projected', 'applying', 'paused', 'blocked')) THEN
        RAISE EXCEPTION 'cannot roll back shared stock mode while a shared allocation plan is unfinished; let it complete or replace it with a split plan first';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE variant_allocation_state DROP COLUMN stock_mode;
UPDATE allocation_plans SET policy_type = CASE WHEN policy_weights = '{}'::jsonb THEN 'equal' ELSE 'weighted' END
WHERE policy_type = 'shared';
ALTER TABLE allocation_plans DROP CONSTRAINT allocation_plans_policy_type_check;
ALTER TABLE allocation_plans ADD CONSTRAINT allocation_plans_policy_type_check
    CHECK (policy_type IN ('equal', 'weighted'));
