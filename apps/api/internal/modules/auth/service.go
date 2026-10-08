package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

const tokenBytes = 32

// Argon2 uses 64 MiB per invocation. Bound concurrent work so unauthenticated
// requests cannot exhaust memory before normal request timeouts can help.
var passwordWork = make(chan struct{}, 4)

type Service struct {
	pool *pgxpool.Pool
	ttl  time.Duration
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool, ttl time.Duration) *Service {
	return &Service{pool: pool, ttl: ttl, now: time.Now}
}

func (s *Service) Login(ctx context.Context, email, password string, client ClientType) (LoginResult, error) {
	if s == nil || s.pool == nil {
		return LoginResult{}, ErrUnavailable
	}
	if client != ClientWeb && client != ClientMobile {
		return LoginResult{}, ErrInvalidInput
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || len(email) > 320 || len(password) > 1024 {
		return LoginResult{}, ErrInvalidCredentials
	}
	row, err := dbgen.New(s.pool).GetUserForLogin(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := verifyPasswordBounded(ctx, dummyPasswordHash, password); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	matches, err := verifyPasswordBounded(ctx, row.PasswordHash, password)
	if err != nil {
		return LoginResult{}, err
	}
	if !matches {
		return LoginResult{}, ErrInvalidCredentials
	}
	if !row.IsActive {
		return LoginResult{}, ErrInvalidCredentials
	}
	role := Role(row.Role)
	if !ValidRole(role) {
		return LoginResult{}, ErrInvalidSession
	}
	raw, hash, err := newToken()
	if err != nil {
		return LoginResult{}, err
	}
	ttl := s.ttl
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	expires := s.now().UTC().Add(ttl)
	created, err := dbgen.New(s.pool).CreateAuthSession(ctx, dbgen.CreateAuthSessionParams{
		UserID:     uuid(row.ID),
		TokenHash:  hash,
		ClientType: string(client),
		ExpiresAt:  pgtype.Timestamptz{Time: expires, Valid: true},
	})
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{
		User:         User{ID: row.ID, Email: row.Email, Role: role},
		SessionID:    created.ID,
		SessionToken: raw,
		CSRFToken:    csrfToken(raw),
		ExpiresAt:    expires.Format(time.RFC3339),
	}, nil
}

func verifyPasswordBounded(ctx context.Context, encoded, password string) (bool, error) {
	select {
	case passwordWork <- struct{}{}:
		defer func() { <-passwordWork }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return verifyPassword(encoded, password), nil
}

func (s *Service) Authenticate(ctx context.Context, raw string) (Principal, error) {
	if s == nil || s.pool == nil {
		return Principal{}, ErrUnavailable
	}
	hash, ok := tokenHash(raw)
	if !ok {
		return Principal{}, ErrInvalidSession
	}
	row, err := dbgen.New(s.pool).GetAuthSessionByTokenHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrInvalidSession
	}
	if err != nil {
		return Principal{}, err
	}
	if row.RevokedAt.Valid {
		return Principal{}, ErrSessionRevoked
	}
	if !row.ExpiresAt.Valid || !s.now().Before(row.ExpiresAt.Time) {
		return Principal{}, ErrSessionExpired
	}
	if !row.IsActive {
		return Principal{}, ErrInactiveUser
	}
	role := Role(row.Role)
	client := ClientType(row.ClientType)
	if !ValidRole(role) || (client != ClientWeb && client != ClientMobile) {
		return Principal{}, ErrInvalidSession
	}
	return Principal{
		User: User{ID: row.UserID, Email: row.Email, Role: role}, SessionID: row.SessionID,
		Client: client, CSRFToken: csrfToken(raw),
	}, nil
}

func (s *Service) Revoke(ctx context.Context, sessionID string) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	_, err := dbgen.New(s.pool).RevokeAuthSessionByID(ctx, uuid(sessionID))
	return err
}

func (s *Service) CreateUser(ctx context.Context, email, password string, role Role) (User, error) {
	if s == nil || s.pool == nil || !ValidRole(role) {
		return User{}, ErrInvalidInput
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || len(email) > 320 {
		return User{}, ErrInvalidInput
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	row, err := dbgen.New(s.pool).CreateUser(ctx, dbgen.CreateUserParams{Email: email, PasswordHash: hash, Role: string(role)})
	if err != nil {
		return User{}, err
	}
	return User{ID: row.ID, Email: row.Email, Role: Role(row.Role)}, nil
}

func newToken() (string, []byte, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, errRandomToken
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256(raw)
	return encoded, hash[:], nil
}

func tokenHash(encoded string) ([]byte, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(raw) != tokenBytes || base64.RawURLEncoding.EncodeToString(raw) != encoded {
		return nil, false
	}
	hash := sha256.Sum256(raw)
	return hash[:], true
}

func csrfToken(sessionToken string) string {
	hash := sha256.Sum256([]byte("datt-csrf-v1\x00" + sessionToken))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func uuid(value string) pgtype.UUID {
	var id pgtype.UUID
	_ = id.Scan(value)
	return id
}
