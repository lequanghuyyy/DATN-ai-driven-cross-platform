-- +goose Up
-- Review records are staging-only; no trigger writes Core, allocation or outbox.
CREATE TABLE onboarding_reviews (
 session_id uuid PRIMARY KEY REFERENCES onboarding_sessions(id),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0)
);
CREATE TABLE onboarding_match_batches (
 id uuid PRIMARY KEY,
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 session_revision bigint NOT NULL,
 review_revision bigint NOT NULL,
 actor_id uuid NOT NULL REFERENCES users(id),
 input_fingerprint text NOT NULL,
 sources jsonb NOT NULL,
 candidates jsonb NOT NULL,
 groups jsonb NOT NULL,
 safe_status text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE onboarding_candidates (
 id uuid PRIMARY KEY,
 batch_id uuid NOT NULL REFERENCES onboarding_match_batches(id),
 source_id uuid NOT NULL REFERENCES onboarding_variant_snapshots(id),
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 payload jsonb NOT NULL
);
CREATE INDEX onboarding_candidates_page ON onboarding_candidates(session_id,id);
CREATE INDEX onboarding_candidates_source ON onboarding_candidates(session_id,source_id);
CREATE INDEX onboarding_match_session ON onboarding_match_batches(session_id,created_at DESC,id);
CREATE TABLE onboarding_review_decisions (
 id uuid PRIMARY KEY,
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 session_revision bigint NOT NULL,
 created_revision bigint NOT NULL,
 actor_id uuid NOT NULL REFERENCES users(id),
 action text NOT NULL CHECK(action IN ('match','create','skip','split','reselect')),
 payload jsonb NOT NULL,
 evidence jsonb NOT NULL,
 status text NOT NULL DEFAULT 'DRAFT' CHECK(status IN ('DRAFT','APPROVED','SUPERSEDED')),
 approved_by uuid REFERENCES users(id),
 approved_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX onboarding_review_session ON onboarding_review_decisions(session_id,id);
CREATE TABLE onboarding_review_previews (
 id uuid PRIMARY KEY,
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 session_revision bigint NOT NULL,
 review_revision bigint NOT NULL,
 decision_ids jsonb NOT NULL,
 digest text NOT NULL,
 evidence jsonb NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT clock_timestamp()+interval '10 minutes',
 used_at timestamptz
);
CREATE TABLE onboarding_review_commands (
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 command text NOT NULL,
 idempotency_key text NOT NULL,
 fingerprint text NOT NULL,
 result jsonb NOT NULL,
 PRIMARY KEY(session_id,actor_id,command,idempotency_key)
);
CREATE TABLE onboarding_review_audit (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 revision bigint NOT NULL,
 action text NOT NULL,
 decision_ids jsonb NOT NULL,
 evidence jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE onboarding_review_feedback (
 decision_id uuid NOT NULL REFERENCES onboarding_review_decisions(id),
 choice_index integer NOT NULL,
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 label text NOT NULL CHECK(label IN ('positive','unlabeled')),
 evidence jsonb NOT NULL,
 curated_by uuid REFERENCES users(id),
 curated_at timestamptz,
 PRIMARY KEY(decision_id,choice_index),
 CHECK((curated_by IS NULL)=(curated_at IS NULL))
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM onboarding_reviews) OR EXISTS(SELECT 1 FROM onboarding_match_batches) THEN RAISE EXCEPTION 'Review evidence exists; use a forward migration'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE onboarding_review_feedback,onboarding_review_audit,onboarding_review_commands,onboarding_review_previews,onboarding_review_decisions,onboarding_candidates,onboarding_match_batches,onboarding_reviews;
