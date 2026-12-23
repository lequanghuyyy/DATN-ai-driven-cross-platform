package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type RelatedOrderInput struct {
	ShopID     string    `json:"shop_id"`
	SnapshotID string    `json:"snapshot_id"`
	From       time.Time `json:"orders_from"`
	To         time.Time `json:"orders_to"`
	After      string    `json:"after,omitempty"`
}
type RelatedOrderPage struct {
	CheckID    string          `json:"check_id"`
	ID         string          `json:"id"`
	SnapshotID string          `json:"snapshot_id"`
	ChannelID  string          `json:"channel_id"`
	ProductID  string          `json:"external_product_id"`
	VariantID  string          `json:"external_variant_id"`
	From       time.Time       `json:"orders_from"`
	To         time.Time       `json:"orders_to"`
	Page       int             `json:"page"`
	Complete   bool            `json:"complete"`
	Status     string          `json:"status"`
	ErrorCode  string          `json:"safe_error_code,omitempty"`
	NextAfter  string          `json:"next_after,omitempty"`
	Items      []OrderEvidence `json:"items"`
}
type RelatedOrderChecker interface {
	CheckRelatedOrders(context.Context, string, string, string, RelatedOrderInput) (RelatedOrderPage, error)
}

// Each command is a durable leased preview page. It cannot insert observations,
// captures, orders, history checkpoints, inventory or takeover authority.
func (s *CatalogService) CheckRelatedOrders(ctx context.Context, actor, session, key string, in RelatedOrderInput) (RelatedOrderPage, error) {
	var out RelatedOrderPage
	if !sessionKey.MatchString(key) || !sessionUUID.MatchString(in.SnapshotID) || in.After != "" && !sessionUUID.MatchString(in.After) {
		return out, ErrSessionInvalid
	}
	if _, e := normalizeSessionInput(CreateSession{ShopID: in.ShopID, ChannelIDs: []string{in.SnapshotID}, OrdersFrom: in.From, OrdersTo: in.To}); e != nil || in.From.IsZero() || in.To.IsZero() {
		return out, ErrSessionInvalid
	}
	in.From = in.From.UTC().Truncate(time.Microsecond)
	in.To = in.To.UTC().Truncate(time.Microsecond)
	tx, epoch, e := s.tx(ctx, actor, session, in.ShopID, true)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	n, e := loadReviewNode(ctx, tx, session, in.ShopID, epoch.session, ReviewTarget{Kind: "snapshot", ID: in.SnapshotID})
	if e != nil {
		return out, e
	}
	if n.EntityKind != "listing" {
		return out, ErrSessionInvalid
	}
	c, e := captureConnection(ctx, tx, in.ShopID, n.ChannelID)
	if e != nil {
		return out, e
	}
	account, e := stableOrderKey(ctx, tx, c)
	if e != nil {
		return out, e
	}
	scope := ReadScope{ShopID: in.ShopID, SessionID: session, ScopeID: n.ScopeID, ChannelID: n.ChannelID, Platform: n.Platform, Environment: c.Environment, Generation: c.Generation, IdentityHash: c.Hash, SessionRevision: epoch.session, AccountKey: account, From: in.From, To: in.To}
	fingerprint := sessionHash([]any{in, n.Fingerprint, scope})
	var id, previous string
	var raw []byte
	var live bool
	e = tx.QueryRow(ctx, `SELECT id::text,fingerprint,result,lease_until>clock_timestamp() FROM onboarding_order_checks WHERE session_id=$1::uuid AND actor_id=$2::uuid AND idempotency_key=$3 FOR UPDATE`, session, actor, key).Scan(&id, &previous, &raw, &live)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return out, e
	}
	if e == nil {
		if previous != fingerprint {
			return out, ErrSessionConflict
		}
		if raw != nil {
			if json.Unmarshal(raw, &out) != nil {
				return out, ErrSessionUnavailable
			}
			return out, tx.Commit(ctx)
		}
		if live {
			return out, ErrSessionBusy
		}
	}
	cursor := ""
	pageNumber := 1
	root := ""
	if in.After != "" {
		var prior RelatedOrderInput
		var priorPage RelatedOrderPage
		var req, result []byte
		e = tx.QueryRow(ctx, `SELECT request,result,next_cursor FROM onboarding_order_checks WHERE id=$1::uuid AND session_id=$2::uuid AND actor_id=$3::uuid`, in.After, session, actor).Scan(&req, &result, &cursor)
		if errors.Is(e, pgx.ErrNoRows) {
			return out, ErrSessionNotFound
		}
		if e != nil {
			return out, e
		}
		if json.Unmarshal(req, &prior) != nil || json.Unmarshal(result, &priorPage) != nil {
			return out, ErrSessionConflict
		}
		if prior.ShopID != in.ShopID || prior.SnapshotID != in.SnapshotID || !prior.From.Equal(in.From) || !prior.To.Equal(in.To) || priorPage.NextAfter != in.After || cursor == "" || priorPage.Status != "PARTIAL" {
			return out, ErrSessionConflict
		}
		pageNumber = priorPage.Page + 1
		root = priorPage.CheckID
	}
	if pageNumber > 2000 {
		return out, ErrSessionInvalid
	}
	token := newSessionID()
	if id == "" {
		id = newSessionID()
	}
	if root == "" {
		root = id
	}
	scope.OrderCheckID = id
	scope.OrderCheckToken = token
	req, _ := json.Marshal(in)
	sc, _ := json.Marshal(scope)
	_, e = tx.Exec(ctx, `INSERT INTO onboarding_order_checks(id,session_id,actor_id,snapshot_id,idempotency_key,fingerprint,request,scope,lease_token,lease_until,root_id)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9::uuid,clock_timestamp()+interval '45 seconds',$10::uuid)
 ON CONFLICT(session_id,actor_id,idempotency_key) DO UPDATE SET lease_token=excluded.lease_token,lease_until=excluded.lease_until,scope=excluded.scope`, id, session, actor, in.SnapshotID, key, fingerprint, req, sc, token, root)
	if e != nil {
		return out, e
	}
	if e = tx.Commit(ctx); e != nil {
		return out, e
	}
	out = RelatedOrderPage{CheckID: root, ID: id, SnapshotID: in.SnapshotID, ChannelID: n.ChannelID, ProductID: n.ProductID, VariantID: n.VariantID, From: in.From, To: in.To, Page: pageNumber, Status: "PARTIAL", Items: []OrderEvidence{}}
	reader := s.readers[n.Platform]
	var page OrderReadPage
	if reader == nil {
		e = &ReadFailure{Code: "ADAPTER_NOT_READY"}
	} else {
		readCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		page, e = reader.ReadOrders(readCtx, scope, PageRequest{Cursor: cursor, Limit: 100})
		cancel()
	}
	if e == nil {
		if !page.PaginationVerified || page.InputCursor != cursor || !page.CoveredFrom.Equal(in.From) || !page.CoveredTo.Equal(in.To) || len(page.Orders) > 100 || page.More && (page.NextCursor == "" || page.NextCursor == cursor) {
			e = &ReadFailure{Code: "ORDERS_COVERAGE_INCOMPLETE"}
		}
	}
	if e == nil {
		out.Items, e = relatedOrderItems(scope, n.ProductID, n.VariantID, page.Orders)
	}
	next := ""
	if e != nil {
		out.Status = "BLOCKED"
		out.ErrorCode = sourceFailure(e).Code
		out.Items = []OrderEvidence{}
	} else if page.More {
		out.NextAfter = id
		next = page.NextCursor
	} else {
		out.Complete = true
		out.Status = "COMPLETE"
	}
	// Revalidate actor, epoch, source identity and snapshot fingerprint after IO.
	tx2, epoch2, e2 := s.tx(ctx, actor, session, in.ShopID, true)
	if e2 != nil {
		return RelatedOrderPage{}, e2
	}
	defer rollbackSession(tx2)
	current, e2 := loadReviewNode(ctx, tx2, session, in.ShopID, epoch2.session, ReviewTarget{Kind: "snapshot", ID: in.SnapshotID})
	if e2 != nil {
		return RelatedOrderPage{}, e2
	}
	if epoch2.session != epoch.session || current.Fingerprint != n.Fingerprint {
		return RelatedOrderPage{}, ErrSessionStale
	}
	if next != "" {
		var repeated bool
		e2 = tx2.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onboarding_order_checks WHERE root_id=$1::uuid AND next_cursor=$2 AND id<>$3::uuid)`, root, next, id).Scan(&repeated)
		if e2 != nil {
			return RelatedOrderPage{}, e2
		}
		if repeated {
			out.Status = "BLOCKED"
			out.ErrorCode = "ORDERS_CURSOR_REPEATED"
			out.NextAfter = ""
			next = ""
		}
	}
	raw, _ = json.Marshal(out)
	tag, e2 := tx2.Exec(ctx, `UPDATE onboarding_order_checks SET result=$3,next_cursor=$4,lease_until=clock_timestamp() WHERE id=$1::uuid AND lease_token=$2::uuid AND result IS NULL AND lease_until>clock_timestamp()`, id, token, raw, next)
	if e2 != nil {
		return RelatedOrderPage{}, e2
	}
	if tag.RowsAffected() != 1 {
		return RelatedOrderPage{}, ErrLeaseLost
	}
	return out, tx2.Commit(ctx)
}

func relatedOrderItems(scope ReadScope, product, variant string, deliveries []OrderDelivery) ([]OrderEvidence, error) {
	items := []OrderEvidence{}
	for _, d := range deliveries {
		if !sameReadScope(scope, d) || !d.Order.LinesComplete || len(d.Order.Lines) != d.Order.ExpectedLineCount {
			return nil, &ReadFailure{Code: "ORDERS_IDENTITY_INCOMPLETE"}
		}
		if d.Order.CreatedAt == nil {
			return nil, &ReadFailure{Code: "ORDER_CREATED_TIME_MISSING"}
		}
		if d.Order.CreatedAt.Before(scope.From) || !d.Order.CreatedAt.Before(scope.To) {
			continue
		}
		lines := []OrderLineEvidence{}
		for _, line := range d.Order.Lines {
			// SKU is display data only. Missing native identity never becomes a match.
			if line.ProductID == "" || line.VariantID == "" {
				return nil, &ReadFailure{Code: "ORDER_LINE_IDENTITY_MISSING"}
			}
			if line.ProductID == product && line.VariantID == variant {
				lines = append(lines, line)
			}
		}
		if len(lines) > 0 {
			o := d.Order
			o.Lines = lines
			o.ExpectedLineCount = len(lines)
			items = append(items, o)
		}
	}
	return items, nil
}

func (h CatalogHandler) RelatedOrders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || p.Role != auth.RoleAdmin {
		sessionHTTPError(w, ErrSessionForbidden)
		return
	}
	service, ok := h.Service.(RelatedOrderChecker)
	if !ok {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	var in RelatedOrderInput
	if !httpjson.Object(w, r, &in, map[string]bool{"shop_id": true, "snapshot_id": true, "orders_from": true, "orders_to": true, "after": true}, func(s int, c, m string) { httpjson.WriteError(w, s, c, m) }) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	out, e := service.CheckRelatedOrders(ctx, p.ID, chi.URLParam(r, "sessionID"), r.Header.Get("Idempotency-Key"), in)
	if e != nil {
		catalogHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
