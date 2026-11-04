-- Order-level operational notes and private evidence attachments.
-- +goose Up

CREATE TABLE IF NOT EXISTS order_internal_notes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    body text NOT NULL CHECK (length(btrim(body)) BETWEEN 1 AND 2000),
    is_attention boolean NOT NULL DEFAULT false,
    created_by_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    created_by_email text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS order_internal_notes_order ON order_internal_notes(order_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS order_attachments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    file_name varchar(255) NOT NULL,
    mime_type varchar(64) NOT NULL CHECK (mime_type IN ('application/pdf', 'image/jpeg', 'image/png')),
    byte_size integer NOT NULL CHECK (byte_size BETWEEN 1 AND 10485760),
    sha256 char(64) NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    file_data bytea NOT NULL CHECK (octet_length(file_data) BETWEEN 1 AND 10485760),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    uploaded_by_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    uploaded_by_email text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    deleted_at timestamptz,
    deleted_by_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    deleted_by_email text NOT NULL DEFAULT '',
    CHECK ((deleted_at IS NULL AND deleted_by_user_id IS NULL) OR (deleted_at IS NOT NULL AND deleted_by_user_id IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS order_attachments_order ON order_attachments(order_id, created_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS order_attachment_events (
    id bigserial PRIMARY KEY,
    attachment_id uuid NOT NULL REFERENCES order_attachments(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    action text NOT NULL CHECK (action IN ('uploaded', 'removed')),
    file_name varchar(255) NOT NULL,
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    actor_email text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS order_attachment_events_order ON order_attachment_events(order_id, created_at DESC, id DESC);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reject_order_internal_note_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'order internal notes are append-only';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS order_internal_notes_immutable ON order_internal_notes;
CREATE TRIGGER order_internal_notes_immutable
    BEFORE UPDATE OR DELETE ON order_internal_notes
    FOR EACH ROW EXECUTE FUNCTION reject_order_internal_note_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reject_order_attachment_event_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'order attachment events are append-only';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS order_attachment_events_immutable ON order_attachment_events;
CREATE TRIGGER order_attachment_events_immutable
    BEFORE UPDATE OR DELETE ON order_attachment_events
    FOR EACH ROW EXECUTE FUNCTION reject_order_attachment_event_mutation();

-- +goose Down
DROP TRIGGER IF EXISTS order_attachment_events_immutable ON order_attachment_events;
DROP FUNCTION IF EXISTS reject_order_attachment_event_mutation();
DROP TRIGGER IF EXISTS order_internal_notes_immutable ON order_internal_notes;
DROP FUNCTION IF EXISTS reject_order_internal_note_mutation();
DROP INDEX IF EXISTS order_attachment_events_order;
DROP TABLE IF EXISTS order_attachment_events;
DROP INDEX IF EXISTS order_attachments_order;
DROP TABLE IF EXISTS order_attachments;
DROP INDEX IF EXISTS order_internal_notes_order;
DROP TABLE IF EXISTS order_internal_notes;
