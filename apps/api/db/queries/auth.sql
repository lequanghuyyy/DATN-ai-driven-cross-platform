-- name: CreateUser :one
INSERT INTO users (email, password_hash, role)
VALUES ($1, $2, $3)
RETURNING id::text, email, role, is_active, created_at, updated_at;

-- name: GetUserForLogin :one
SELECT id::text, email, password_hash, role, is_active
FROM users
WHERE email = $1;

-- name: CreateAuthSession :one
INSERT INTO auth_sessions (user_id, token_hash, client_type, expires_at)
VALUES (sqlc.arg(user_id)::uuid, sqlc.arg(token_hash), sqlc.arg(client_type), sqlc.arg(expires_at))
RETURNING id::text, created_at, expires_at;

-- name: GetAuthSessionByTokenHash :one
SELECT
    s.id::text AS session_id,
    s.user_id::text AS user_id,
    s.client_type,
    s.created_at,
    s.expires_at,
    s.revoked_at,
    u.email,
    u.role,
    u.is_active
FROM auth_sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1;

-- name: RevokeAuthSession :execrows
UPDATE auth_sessions
SET revoked_at = clock_timestamp()
WHERE token_hash = $1 AND revoked_at IS NULL;

-- name: RevokeAuthSessionByID :execrows
UPDATE auth_sessions
SET revoked_at = clock_timestamp()
WHERE id = sqlc.arg(session_id)::uuid AND revoked_at IS NULL;

-- name: DeleteExpiredAuthSessions :execrows
DELETE FROM auth_sessions
WHERE id IN (
    SELECT id
    FROM auth_sessions
    WHERE expires_at < clock_timestamp() OR revoked_at IS NOT NULL
    ORDER BY expires_at
    LIMIT $1
);
