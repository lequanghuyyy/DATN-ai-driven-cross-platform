-- +goose Up
CREATE TABLE onboarding_grouping_runs (
 session_id uuid PRIMARY KEY REFERENCES onboarding_sessions(id),
 actor_id uuid NOT NULL,
 revision bigint NOT NULL,
 state text NOT NULL DEFAULT 'waiting' CHECK(state IN ('waiting','running','ready','partial','cancelled','failed')),
 token uuid,
 lease_until timestamptz,
 progress integer NOT NULL DEFAULT 0,
 total integer NOT NULL DEFAULT 0,
 checkpoint jsonb NOT NULL DEFAULT '{}',
 result jsonb
);
-- +goose Down
DROP TABLE onboarding_grouping_runs;
