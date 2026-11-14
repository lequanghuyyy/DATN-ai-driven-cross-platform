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
-- Measured with ALLOCATION_EXPLAIN=1 on 20,000 variants / 242,000 events (91 MB table,
-- 2,000 candidates): the Core-watermark lateral selector fell from 214.3 ms / 538,293
-- shared buffers to 97.6 ms / 298,293 buffers. Without this index it read all 12 historical
-- events per variant (242,000 heap blocks); with it, one backward index probe per variant
-- plus the few rows above the watermark. The effect grows as the append-only outbox ages,
-- because the gap between "all events" and "events after the watermark" only widens.
--
-- The outbox-driven alternative (group sync_events by variant, then compare to the
-- watermark) took 187.7 ms / 583,846 buffers without this index and 110.6 ms / 343,885 with
-- it, and cannot discover a joining/leaving membership change that writes no event. The
-- lateral shape plus this index is both faster and complete.
CREATE INDEX sync_events_variant_version ON sync_events(variant_id,version);

-- +goose Down
DROP INDEX sync_events_variant_version;
