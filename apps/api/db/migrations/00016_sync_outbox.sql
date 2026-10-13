-- +goose Up
-- The transactional outbox and its delivery queue.
--
-- Every stock change in this system happens inside a PostgreSQL transaction that already holds
-- the balance row lock. Emitting an event from AFTER that transaction commits is the classic
-- way to lose one: the process dies in the gap and the sale is real but nobody was told. The
-- only fix is to write the event in the SAME transaction as the change, which is what
-- sync_events is for.
--
-- One table does both jobs. The row is the durable record that a change happened (the outbox)
-- AND the unit of work a worker claims to push it to a channel (the queue). Splitting them
-- would mean a second write to keep in step; the columns below make delivery state part of
-- the same row instead, so a delivered event and its record can never disagree.

CREATE TABLE sync_events (
    -- bigint identity, not a uuid: the delivery loop pages through this with SKIP LOCKED and
    -- a random primary key makes that scan the whole table instead of its tail.
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id uuid NOT NULL DEFAULT gen_random_uuid(),
    -- NULL for a channel-less change (a manual adjustment with nothing to push to). The event
    -- is still recorded: "the core moved and no channel was told" is exactly the drift this
    -- project has to be able to show, and it is invisible if the row is dropped instead.
    channel_id uuid REFERENCES channels(id) ON DELETE SET NULL,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- Snapshot of the canonical SKU, for the same reason orders.order_items snapshots it:
    -- an audit of "what did we tell the channel" must survive a later catalogue edit.
    sku varchar(64) NOT NULL,
    operation varchar(32) NOT NULL CHECK (operation IN (
        'reserved','sold','released','cancelled','expired','adjusted','restored','listed','delisted')),
    source varchar(24) NOT NULL CHECK (source IN (
        'pos','orders','adjust','reservation','channel','sweeper','admin')),
    -- The four canonical stock numbers before and after. Stored as jsonb rather than columns
    -- because nothing reads them as columns and a fourth number would mean a migration every
    -- time the stock model gains one; the reader asserts the shape on the way out.
    before jsonb NOT NULL CHECK (jsonb_typeof(before) = 'object'),
    after  jsonb NOT NULL CHECK (jsonb_typeof(after)  = 'object'),
    -- inventory_balances.version after the change. The ordering key for "did a newer change
    -- already land at the channel", and it is monotonic per variant by construction.
    version bigint NOT NULL CHECK (version >= 0),
    -- What caused it: an order id, a reservation id, or NULL for a manual adjustment.
    correlation_id uuid,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),

    -- Delivery state. pending is the only state a freshly committed event is in; anything else
    -- was written by a worker after the event row was visible to it.
    state varchar(16) NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending','delivered','failed','dead')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    -- When this event becomes eligible again. The backoff schedule lives here so that a
    -- restart resumes the same timing rather than resetting every failing event to "now".
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- A claim expires. A worker killed mid-delivery must not hold its event forever, and a
    -- lease that outlives the process is indistinguishable from a stuck one.
    lease_until timestamptz,
    last_error text,
    delivered_at timestamptz,
    CONSTRAINT sync_events_event_id_unique UNIQUE (event_id),
    CONSTRAINT sync_events_delivered_is_stamped CHECK ((state = 'delivered') = (delivered_at IS NOT NULL)),
    -- A delivered event must not still be holding a claim, or a worker that finished would
    -- keep it until the lease expired. Nothing else is constrained: a failed event with no
    -- lease is the normal waiting state between attempts, and a pending event WITH one is a
    -- worker mid-flight.
    --
    -- The first version of this was written the other way round — "a failed event must hold a
    -- lease" — which is backwards. Releasing a failed event is exactly what the retry path
    -- does, so the constraint rejected every retry and left the event stuck in 'pending'
    -- forever. No migration or unit test caught it: the table was empty until a real channel
    -- failed, which is the argument for driving fault injection through the running API
    -- rather than only through the dispatcher.
    CONSTRAINT sync_events_delivered_has_no_lease CHECK (state <> 'delivered' OR lease_until IS NULL)
);

CREATE TABLE sync_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    -- NULL for a scheduled full sweep rather than a single event push.
    event_id uuid REFERENCES sync_events(event_id) ON DELETE SET NULL,
    kind varchar(16) NOT NULL CHECK (kind IN ('push_event','full_sync')),
    status varchar(16) NOT NULL CHECK (status IN ('queued','running','succeeded','failed','dead')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until timestamptz,
    last_error text,
    -- Wall time between the core committing the change and the channel acknowledging it. This
    -- is the sync-latency number the 12/09 report promised and no run has ever produced; it
    -- is stored per job so a report can quote a measured distribution rather than an estimate.
    latency_ms bigint CHECK (latency_ms IS NULL OR latency_ms >= 0),
    queued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    finished_at timestamptz,
    -- One job per (channel, event). A retried push must reopen the SAME job rather than
    -- become a second one, or the job count would measure attempts rather than deliveries
    -- and a channel would appear to have been asked twice for one sale.
    CONSTRAINT sync_jobs_channel_event_unique UNIQUE (channel_id, event_id)
);

-- The delivery loop's access path: pending rows whose backoff has elapsed, oldest first.
CREATE INDEX sync_events_pending ON sync_events(next_attempt_at, id) WHERE state IN ('pending','failed');
-- The Sync Center's walk: newest first, keyed on (id) because that is unique and monotonic.
CREATE INDEX sync_events_recent ON sync_events(id DESC);
CREATE INDEX sync_events_channel_recent ON sync_events(channel_id, id DESC);
CREATE INDEX sync_events_correlation ON sync_events(correlation_id) WHERE correlation_id IS NOT NULL;
CREATE INDEX sync_jobs_claim ON sync_jobs(next_attempt_at, queued_at) WHERE status IN ('queued','failed');
CREATE INDEX sync_jobs_channel_queued ON sync_jobs(channel_id, queued_at DESC);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM sync_jobs) THEN
        RAISE EXCEPTION 'Cannot drop the sync queue while jobs exist; delivery history would be lost';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE sync_jobs;
DROP TABLE sync_events;
