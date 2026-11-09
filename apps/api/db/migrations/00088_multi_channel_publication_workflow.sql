-- One seller action can publish a product to several connectors, but each connector still
-- owns its own remote write, verification, and retry. These tables hold only the coordination
-- facts: the parent workflow, one child per selected channel, the selected SKU projections,
-- and an append-only event history. Publication workers and allocation execution remain the
-- only code that talks to a marketplace or changes stock.
-- +goose Up
CREATE TABLE channel_publication_workflows (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_version bigint NOT NULL CHECK (product_version > 0),
    state varchar(24) NOT NULL DEFAULT 'queued'
        CHECK (state IN ('queued','preparing','publishing','allocating','completed','partial_failure','failed','blocked')),
    request_key varchar(128) NOT NULL UNIQUE
        CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    fingerprint char(64) NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    selected_variant_ids jsonb NOT NULL CHECK (jsonb_typeof(selected_variant_ids) = 'array'),
    selection jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(selection) = 'object'),
    preview jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(preview) = 'object'),
    blockers jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(blockers) = 'array'),
    last_error_code varchar(64),
    lease_until timestamptz,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    started_at timestamptz,
    finished_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX channel_publication_workflows_product_history
    ON channel_publication_workflows(product_id, created_at DESC, id DESC);
CREATE INDEX channel_publication_workflows_work
    ON channel_publication_workflows(lease_until, created_at)
    WHERE state IN ('queued','preparing','publishing','allocating');

CREATE TABLE channel_publication_workflow_channels (
    workflow_id uuid NOT NULL REFERENCES channel_publication_workflows(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    channel_code varchar(32) NOT NULL,
    position integer NOT NULL CHECK (position BETWEEN 1 AND 3),
    state varchar(24) NOT NULL DEFAULT 'queued'
        CHECK (state IN ('queued','preparing','prepared','publishing','published','allocating','verified','failed','blocked')),
    configuration jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(configuration) = 'object'),
    draft_request_id uuid REFERENCES channel_publication_requests(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    draft_job_id text,
    publish_request_id uuid REFERENCES channel_publication_requests(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    publish_job_id text,
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    last_error_code varchar(48),
    last_error_message text,
    started_at timestamptz,
    prepared_at timestamptz,
    published_at timestamptz,
    verified_at timestamptz,
    finished_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (workflow_id, channel_id),
    UNIQUE (workflow_id, position)
);

CREATE TABLE channel_publication_workflow_variants (
    workflow_id uuid NOT NULL REFERENCES channel_publication_workflows(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    sku varchar(64) NOT NULL,
    on_hand bigint NOT NULL DEFAULT 0,
    reserved bigint NOT NULL DEFAULT 0,
    safety_buffer bigint NOT NULL DEFAULT 0,
    available_to_sell bigint NOT NULL DEFAULT 0,
    core_version bigint NOT NULL DEFAULT 0,
    allocation_revision bigint NOT NULL DEFAULT 0 CHECK (allocation_revision >= 0),
    policy_weights jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(policy_weights) = 'object'),
    preview_items jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(preview_items) = 'array'),
    allocation_plan_id uuid REFERENCES allocation_plans(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    allocation_generation integer NOT NULL DEFAULT 1 CHECK (allocation_generation > 0),
    allocation_state varchar(24) NOT NULL DEFAULT 'pending'
        CHECK (allocation_state IN ('pending','projected','applying','verified','failed','blocked')),
    last_error_code varchar(48),
    last_error_message text,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (workflow_id, variant_id)
);

CREATE TABLE channel_publication_workflow_events (
    id bigserial PRIMARY KEY,
    workflow_id uuid NOT NULL REFERENCES channel_publication_workflows(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    channel_id uuid REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    event_type varchar(32) NOT NULL,
    message text NOT NULL DEFAULT '',
    evidence jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(evidence) = 'object'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE channel_publication_workflow_retries (
    request_key varchar(128) PRIMARY KEY CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    workflow_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    fingerprint char(64) NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (workflow_id, channel_id)
        REFERENCES channel_publication_workflow_channels(workflow_id, channel_id)
        ON DELETE CASCADE ON UPDATE RESTRICT
);

CREATE INDEX channel_publication_workflow_events_history
    ON channel_publication_workflow_events(workflow_id, created_at, id);

-- An allocation plan can belong to exactly one publication workflow. The orchestrator still
-- owns its execution; this column only lets the workflow re-read the plan it already asked
-- for, so a worker restart cannot ask for a second plan for the same SKU.
ALTER TABLE allocation_plans
    ADD COLUMN publication_workflow_id uuid REFERENCES channel_publication_workflows(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    ADD COLUMN publication_workflow_generation integer NOT NULL DEFAULT 1 CHECK (publication_workflow_generation > 0);

CREATE INDEX allocation_plans_publication_workflow
    ON allocation_plans(publication_workflow_id, variant_id, created_at DESC)
    WHERE publication_workflow_id IS NOT NULL;
CREATE UNIQUE INDEX allocation_plans_publication_workflow_generation
    ON allocation_plans(publication_workflow_id, variant_id, publication_workflow_generation)
    WHERE publication_workflow_id IS NOT NULL;

-- +goose Down
DROP INDEX allocation_plans_publication_workflow_generation;
DROP INDEX allocation_plans_publication_workflow;
ALTER TABLE allocation_plans DROP COLUMN publication_workflow_generation, DROP COLUMN publication_workflow_id;
DROP TABLE channel_publication_workflow_retries;
DROP INDEX channel_publication_workflow_events_history;
DROP TABLE channel_publication_workflow_events;
DROP TABLE channel_publication_workflow_variants;
DROP TABLE channel_publication_workflow_channels;
DROP INDEX channel_publication_workflows_work;
DROP INDEX channel_publication_workflows_product_history;
DROP TABLE channel_publication_workflows;
