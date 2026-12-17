package onboarding

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrSessionInvalid     = errors.New("invalid onboarding request")
	ErrSessionForbidden   = errors.New("onboarding permission denied")
	ErrSessionNotFound    = errors.New("onboarding session not found")
	ErrSessionConflict    = errors.New("onboarding conflict")
	ErrSessionActive      = errors.New("onboarding channel has an open session")
	ErrSessionStale       = errors.New("onboarding revision changed")
	ErrSessionExpired     = errors.New("onboarding request expired")
	ErrConnectionChanged  = errors.New("onboarding connection changed")
	ErrSingleShop         = errors.New("onboarding requires exactly one shop")
	ErrNoJob              = errors.New("no onboarding job")
	ErrLeaseLost          = errors.New("onboarding lease lost")
	ErrSessionUnavailable = errors.New("onboarding unavailable")
	ErrSessionBusy        = errors.New("onboarding connection is busy")
)
var ErrOrderWorkflowRequired = errors.New("order workflow requires an explicit order window")
var ErrHistoryProtected = errors.New("session history is protected")

var sessionUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var sessionKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var sessionDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

type CreateSession struct {
	AutoGroup  bool      `json:"auto_group,omitempty"`
	ShopID     string    `json:"shop_id"`
	ChannelIDs []string  `json:"channel_ids"`
	OrdersFrom time.Time `json:"orders_from"`
	OrdersTo   time.Time `json:"orders_to"`
}
type SessionCommand struct {
	ShopID           string `json:"shop_id"`
	ExpectedRevision string `json:"expected_revision"`
}
type SessionScope struct {
	ID             string     `json:"id"`
	ChannelID      string     `json:"channel_id"`
	Platform       string     `json:"platform"`
	Environment    string     `json:"environment"`
	Generation     string     `json:"connection_generation"`
	IdentityHash   string     `json:"identity_hash"`
	Status         string     `json:"status"`
	ProcessedCount string     `json:"processed_count"`
	PageCount      string     `json:"page_count"`
	Attempts       int        `json:"attempt_count"`
	Retries        int        `json:"retry_count"`
	Heartbeat      *time.Time `json:"heartbeat_at"`
	LeaseUntil     *time.Time `json:"lease_until"`
	ErrorCode      *string    `json:"safe_error_code"`
}
type SessionEvent struct {
	ActorID   *string   `json:"actor_id"`
	ScopeID   *string   `json:"scope_id"`
	ID        string    `json:"id"`
	Action    string    `json:"action"`
	Revision  string    `json:"session_revision"`
	ErrorCode *string   `json:"safe_error_code"`
	CreatedAt time.Time `json:"created_at"`
}
type Session struct {
	ScanMode   string         `json:"scan_mode"`
	ID         string         `json:"id"`
	ShopID     string         `json:"shop_id"`
	CreatedBy  string         `json:"created_by"`
	RunActorID string         `json:"run_actor_id"`
	Status     string         `json:"status"`
	Phase      string         `json:"phase"`
	Revision   string         `json:"revision"`
	OrdersFrom time.Time      `json:"orders_from"`
	OrdersTo   time.Time      `json:"orders_to"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
	ExpiresAt  time.Time      `json:"expires_at"`
	ErrorCode  *string        `json:"safe_error_code"`
	Scopes     []SessionScope `json:"scopes"`
	Events     []SessionEvent `json:"events"`
	Repeated   bool           `json:"repeated"`
}
type SessionPage struct {
	Sessions  []Session `json:"sessions"`
	NextAfter string    `json:"next_after,omitempty"`
}
type Sessions interface {
	Create(context.Context, string, string, CreateSession) (Session, error)
	Get(context.Context, string, string, string) (Session, error)
	List(context.Context, string, string, string, int) (SessionPage, error)
	Command(context.Context, string, string, string, string, SessionCommand) (Session, error)
}
type Lease struct {
	ScanMode                                                                                                                   string
	JobID, SessionID, ScopeID, ShopID, ActorID, ChannelID, Platform, Environment, Identity, IdentityHash, Cursor, Token, Owner string
	Generation, Revision                                                                                                       int64
	OrdersFrom, OrdersTo                                                                                                       time.Time
	Attempt, Retries                                                                                                           int
}
type ScanPage struct {
	NextCursor, ContentDigest string
	Count                     int
	More                      bool
	SourceRunID               string
	catalog                   *stagedCatalog
	orderCapture              *OrderCapture
}
type PageReader interface {
	ReadPage(context.Context, Lease) (ScanPage, error)
}

func newSessionID() string {
	var b [16]byte
	_, e := rand.Read(b[:])
	if e != nil {
		panic("random source unavailable")
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
func sessionHash(v any) string {
	b, _ := json.Marshal(v)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
func revisionNumber(s string) (int64, error) {
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || n < 1 || strconv.FormatInt(n, 10) != s {
		return 0, ErrSessionInvalid
	}
	return n, nil
}
func validActorShop(actor, shop string) bool {
	return sessionUUID.MatchString(actor) && sessionUUID.MatchString(shop)
}
func normalizeSessionInput(in CreateSession) (CreateSession, error) {
	in.ShopID = strings.ToLower(in.ShopID)
	in.ChannelIDs = append([]string(nil), in.ChannelIDs...)
	if !sessionUUID.MatchString(in.ShopID) || len(in.ChannelIDs) < 1 || len(in.ChannelIDs) > 8 {
		return in, ErrSessionInvalid
	}
	for i, id := range in.ChannelIDs {
		in.ChannelIDs[i] = strings.ToLower(id)
		if !sessionUUID.MatchString(in.ChannelIDs[i]) {
			return in, ErrSessionInvalid
		}
	}
	sort.Strings(in.ChannelIDs)
	for i := 1; i < len(in.ChannelIDs); i++ {
		if in.ChannelIDs[i] == in.ChannelIDs[i-1] {
			return in, ErrSessionInvalid
		}
	}
	in.OrdersFrom = in.OrdersFrom.UTC()
	in.OrdersTo = in.OrdersTo.UTC()
	if in.OrdersFrom.IsZero() && in.OrdersTo.IsZero() {
		return in, nil
	}
	if in.OrdersFrom.Before(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)) || !in.OrdersTo.After(in.OrdersFrom) || in.OrdersTo.Sub(in.OrdersFrom) > 366*24*time.Hour || in.OrdersTo.After(time.Now().Add(5*time.Minute)) {
		return in, ErrSessionInvalid
	}
	return in, nil
}

func (s Session) MarshalJSON() ([]byte, error) {
	type alias Session
	var from, to *time.Time
	if !s.OrdersFrom.IsZero() {
		from = &s.OrdersFrom
	}
	if !s.OrdersTo.IsZero() {
		to = &s.OrdersTo
	}
	return json.Marshal(struct {
		alias
		From *time.Time `json:"orders_from"`
		To   *time.Time `json:"orders_to"`
	}{alias(s), from, to})
}
