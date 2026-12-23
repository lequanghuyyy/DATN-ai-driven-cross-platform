package onboarding

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type OnboardingShop struct {
	ShopID     string   `json:"shop_id"`
	Name       string   `json:"name"`
	CanManage  bool     `json:"can_manage"`
	ChannelIDs []string `json:"channel_ids"`
}
type OnboardingShops struct {
	Shops []OnboardingShop `json:"shops"`
}
type ShopDirectory interface {
	Shops(context.Context, string) (OnboardingShops, error)
}

// Discovery does not authorize a session or choose a tenant. Every later command
// retains authorizeSession's membership, current role and single-shop checks.
func (s *SessionService) Shops(ctx context.Context, actor string) (OnboardingShops, error) {
	out := OnboardingShops{Shops: []OnboardingShop{}}
	if !sessionUUID.MatchString(actor) {
		return out, ErrSessionInvalid
	}
	tx, e := s.begin(ctx)
	if e != nil {
		return out, e
	}
	defer rollbackSession(tx)
	var role string
	e = tx.QueryRow(ctx, `SELECT role FROM users WHERE id=$1::uuid AND is_active AND role IN ('ADMIN','STAFF') FOR SHARE`, actor).Scan(&role)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, ErrSessionForbidden
	}
	if e != nil {
		return out, e
	}
	rows, e := tx.Query(ctx, `SELECT s.id::text,s.name,m.can_manage FROM onboarding_shop_memberships m JOIN shops s ON s.id=m.shop_id WHERE m.user_id=$1::uuid AND m.revoked_at IS NULL ORDER BY s.id FOR SHARE OF s,m`, actor)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var item OnboardingShop
		var manage bool
		if e = rows.Scan(&item.ShopID, &item.Name, &manage); e != nil {
			rows.Close()
			return out, e
		}
		item.CanManage = role == "ADMIN" && manage
		item.ChannelIDs = []string{}
		out.Shops = append(out.Shops, item)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	for i, item := range out.Shops {
		ids := []string{}
		rows, e = tx.Query(ctx, `SELECT id::text FROM channels WHERE shop_id=$1::uuid AND code IN ('shopify','woocommerce','lazada','tiki') AND status='connected' ORDER BY id`, item.ShopID)
		if e != nil {
			return out, e
		}
		for rows.Next() {
			var id string
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return out, e
			}
			ids = append(ids, id)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return out, e
		}
		for _, id := range ids {
			if _, e = captureConnection(ctx, tx, item.ShopID, id); errors.Is(e, ErrConnectionChanged) {
				continue
			} else if e != nil {
				return out, e
			}
			out.Shops[i].ChannelIDs = append(out.Shops[i].ChannelIDs, id)
		}
	}
	return out, tx.Commit(ctx)
}
func (h SessionHandler) Shops(w http.ResponseWriter, r *http.Request) {
	p, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	directory, ok := h.Service.(ShopDirectory)
	if !ok {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	ctx, cancel := h.context(r)
	defer cancel()
	out, e := directory.Shops(ctx, p.ID)
	if e != nil {
		sessionHTTPError(w, e)
		return
	}
	_ = httpjson.Encode(w, out)
}
