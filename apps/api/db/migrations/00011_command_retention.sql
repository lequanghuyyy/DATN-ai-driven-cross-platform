-- +goose Up
-- Retention for the replay ledger. See the reasoning below; the short version is that
-- inventory_commands is a CACHE with an audit tail, and only the cache half is prunable.
--
-- The risk the plan called R6 is that this table grows without bound while storing the full
-- response body of every write. That is true, and it is the only unbounded growth in the
-- system: reservations, orders and order_items are sales history a human audits, and their
-- size is a function of how much the shop sold, which is the business's decision, not a bug.
--
-- What makes inventory_commands different is that replay is only useful for a bounded time
-- after the write. A client retries a lost acknowledgement within seconds or minutes, not
-- months. After a window, the row is not an audit record anyone reads — it is a cache entry
-- occupying space, and its response body is the largest thing in the row.
--
-- THE WINDOW IS DELIBERATELY LONG (30 days by default). The failure mode of getting this
-- wrong is not "the table is smaller than ideal", it is a double decrement: a client whose
-- first sell succeeded, whose response was lost, and who retries with the same key after the
-- row is gone, gets a FRESH execution rather than a replay. So the window is long enough
-- that no realistic retry falls outside it, and the behaviour past the window is DOCUMENTED
-- rather than silent.
--
-- Only http_status <> 0 rows are prunable. http_status = 0 means the transaction inserted the
-- claim and has not committed a result — those rows only exist inside an open transaction, so
-- they are uncommitted and unreachable from another connection anyway. The predicate is
-- written explicitly rather than assumed, because a prune that deleted them would delete
-- another transaction's in-flight work.
CREATE INDEX IF NOT EXISTS inventory_commands_retention
    ON inventory_commands (created_at)
    WHERE http_status <> 0;

COMMENT ON INDEX inventory_commands_retention IS
    'Prune worklist for completed replay rows. Partial: http_status = 0 is an in-flight claim '
    'and must never be a prune candidate. Bounded by one shop''s write rate, not by sales volume.';

-- +goose Down
-- Dropping the index is the whole reversal. The rows themselves are NOT deleted: the Up adds
-- no table and removes no column, and this Down has to be safe to run against a database the
-- pruner has already been working on. A Down that dropped pruned rows would have no way to
-- tell replay history from a row the current version still needs.
DROP INDEX IF EXISTS inventory_commands_retention;
