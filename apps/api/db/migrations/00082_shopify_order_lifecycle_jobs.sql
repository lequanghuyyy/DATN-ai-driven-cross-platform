-- +goose Up
ALTER TABLE shopify_order_progress_jobs
    ADD COLUMN target_status varchar(16) NOT NULL DEFAULT 'confirmed'
        CHECK (target_status IN ('confirmed','packed','shipped','delivered'));

INSERT INTO shopify_order_progress_jobs(order_id,shopify_order_id,target_status)
SELECT o.id,o.external_id,o.status FROM orders o
JOIN channels c ON c.id=o.channel_id AND c.code='shopify' AND c.environment='sandbox'
WHERE o.status IN ('confirmed','packed','shipped','delivered')
  AND o.external_id ~ '^gid://shopify/Order/[1-9][0-9]*$'
ON CONFLICT (order_id) DO UPDATE SET
    target_status=EXCLUDED.target_status,state='pending',attempt_count=0,
    next_attempt_at=clock_timestamp(),lease_until=NULL,safe_error_code=NULL,
    verified_at=NULL,updated_at=clock_timestamp()
WHERE shopify_order_progress_jobs.target_status<>EXCLUDED.target_status;

-- +goose Down
ALTER TABLE shopify_order_progress_jobs DROP COLUMN target_status;
