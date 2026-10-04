-- +goose Up
-- Make the reservation ledger readable, so the sweeper can be audited.
--
-- Every hold this system creates is observable only through the log line its transition
-- printed and the aggregate numbers on /api/v1/inventory. That is enough to notice that
-- reservations.reserved is stuck and not enough to answer the question an operator then
-- has: WHICH holds. There is no read path for a reservation at all — not one endpoint, not
-- one query — so a sweeper that silently stopped expiring a batch is indistinguishable from
-- a shop with no abandoned baskets.
--
-- /health/ready reports whether the sweeper is running (00007's health monitor). This index
-- is the other half: it makes the sweeper's WORK visible, so a healthy-but-useless sweeper is
-- still catchable.
--
-- (created_at DESC, id DESC) exactly matches the ORDER BY of the new read, which is what
-- turns the walk into an index range scan instead of a sort of every hold ever made.
--
-- The existing reservations_active_expiry index is (expires_at, id) WHERE status = 'ACTIVE'
-- and is deliberately left alone: the sweeper uses it, and it is narrow in a way this one
-- cannot be. "All holds, newest first" includes RELEASED and EXPIRED rows, which is the
-- whole point of an audit read — and would make a partial index on ACTIVE useless for it.
--
-- No data is rewritten. Additive, and safe to run on a live database.
CREATE INDEX reservations_audit ON reservations(created_at DESC, id DESC);

-- +goose Down
DROP INDEX reservations_audit;