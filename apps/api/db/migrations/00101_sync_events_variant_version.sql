-- +goose Up
-- Allocation discovery asks one question per active variant: "what is the newest outbox
-- version after this variant's Core watermark?" The existing sync_events_variant_recent
-- index is keyed on (variant_id, id DESC), which answers "the most recent events for this
-- variant" but not "events newer than version X": id order is not version order for
-- out-of-order commits, and the watermark is not part of the key, so the reader must fetch
-- every event the variant ever emitted and filter afterwards.
--
-- This index lets the lateral probe start at the watermark instead. It is deliberately not
-- a duplicate of sync_events_variant_recent: that index serves the Sync Center's recent
-- history, this one serves the planner's version range. It also is not a replacement for
-- the dispatcher's partial sync_events_pending index, which is keyed on retry time.
--
-- Measured with ALLOCATION_EXPLAIN=1 on PostgreSQL 17 and 20,000 variants / 242,000 events
-- (91 MB table, 2,000 candidates): the Core-watermark lateral selector fell from 215.3 ms /
-- 538,293 root shared-buffer hits to 103.2 ms / 298,293 root hits. The plan used a backward
-- index scan for the newest version above each watermark. In that fixture the legacy Core
-- scan was still faster (63.6 ms / 199,829 root hits); this index improves the event selector
-- versus its no-index shape, but does not establish that event discovery beats Core scanning.
-- The result also depends on PostgreSQL version, cache state and candidate density.
--
-- The test-only outbox-driven GROUP BY shape measured 183.2 ms / 583,846 root hits without
-- this index and 109.0 ms / 343,885 with it. It is not a complete selector by itself because
-- joining/leaving membership may write no stock event; completeness requires the separate
-- membership branch present in production candidate predicates.
CREATE INDEX sync_events_variant_version ON sync_events(variant_id,version);

-- +goose Down
DROP INDEX sync_events_variant_version;
