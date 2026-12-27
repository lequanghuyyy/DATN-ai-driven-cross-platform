package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type replayRequest struct {
	ID                string `json:"id"`
	Enabled           *bool  `json:"enabled"`
	ConfirmProduction bool   `json:"confirm_production"`
}

var errReplayConfirmation = errors.New("production channel confirmation required")

func (h Handler) SimulatedRestock(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := h.context(r)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	s := h.Service
	user, ok := auth.PrincipalFromContext(ctx)
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	deny := func() {
		fail(http.StatusForbidden, "FORBIDDEN", "Chỉ quản trị viên có quyền quản lý cửa hàng mới được bật giả lập phân bổ.")
	}
	if !ok || user.Role != auth.RoleAdmin {
		deny()
		return
	}
	var allowed bool
	var err error
	if s != nil && s.replayEnabled && s.restockEnabled {
		allowed, err = replayManager(ctx, s.repo.db, user.ID)
		if err != nil {
			h.skuFail(w, err)
			return
		}
	}
	if !allowed {
		if r.Method == http.MethodPut {
			deny()
			return
		}
		_ = httpjson.Encode(w, map[string]any{"items": []replayOption{}})
		return
	}
	if r.Method == http.MethodPut {
		var input replayRequest
		if !httpjson.Object(w, r, &input, map[string]bool{"id": true, "enabled": true, "confirm_production": true}, fail) {
			return
		}
		if !uuidPattern.MatchString(input.ID) || input.Enabled == nil {
			h.skuFail(w, ErrValidation)
			return
		}
		err = s.setReplay(ctx, user.ID, input)
		switch {
		case errors.Is(err, ErrSKUStale):
			fail(http.StatusConflict, "SIMULATION_STALE", "Dự báo đã hết hạn hoặc cấu hình kênh đã thay đổi. Hãy chạy lại giả lập.")
			return
		case errors.Is(err, errReplayConfirmation):
			fail(http.StatusConflict, "SIMULATION_CONFIRM", "Cần xác nhận cập nhật tồn trên các kênh thật.")
			return
		case err != nil:
			h.skuFail(w, err)
			return
		}
	}
	items, err := s.enabledReplays(ctx)
	if err != nil {
		h.skuFail(w, err)
		return
	}
	_ = httpjson.Encode(w, map[string]any{"items": items})
}

func (s *Service) enabledReplays(ctx context.Context) ([]replayOption, error) {
	rows, err := s.repo.db.Query(ctx, `SELECT id::text,variant_id::text,snapshot,expires_at
        FROM ai_restock_simulations WHERE enabled_after_version IS NOT NULL AND expires_at>$1
        ORDER BY snapshot->>'SKU'`, s.now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []replayOption{}
	for rows.Next() {
		var id, variant string
		var expires time.Time
		var data []byte
		var r replaySnapshot
		if err := rows.Scan(&id, &variant, &data, &expires); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		items = append(items, r.option(variant, id, expires))
	}
	return items, rows.Err()
}

// The client chooses a server-generated preview, never a forecast, weight or
// stock value. Lock the balance so activation excludes pre-existing receipts.
func (s *Service) setReplay(ctx context.Context, actor string, input replayRequest) error {
	db, ok := s.repo.db.(interface {
		Begin(context.Context) (pgx.Tx, error)
	})
	if !ok {
		return ErrInconsistent
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if !*input.Enabled {
			_, err := tx.Exec(ctx, `DELETE FROM ai_restock_simulations WHERE id=$1::uuid AND enabled_after_version IS NOT NULL`, input.ID)
			return err
		}
		selected, _ := s.restockSnapshot(tx).selection(ctx, FeatureStockMode)
		if selected != StockModeRestock && selected != StockModeAuto {
			return ErrSKUStale
		}
		var variant string
		var version int64
		var data []byte
		var expires time.Time
		err := tx.QueryRow(ctx, `SELECT r.variant_id::text,b.version,r.snapshot,r.expires_at
            FROM ai_restock_simulations r JOIN inventory_balances b ON b.variant_id=r.variant_id
            JOIN product_variants v ON v.id=r.variant_id AND v.sku=r.snapshot->>'SKU'
            WHERE r.id=$1::uuid AND r.actor_id=$2::uuid AND r.enabled_after_version IS NULL
            AND r.expires_at>$3 FOR UPDATE OF b,r`, input.ID, actor, s.now()).Scan(&variant, &version, &data, &expires)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSKUStale
		}
		if err != nil {
			return err
		}
		var r replaySnapshot
		if err = json.Unmarshal(data, &r); err != nil {
			return err
		}
		links, err := replayLinks(ctx, tx, []string{variant}, true)
		if err != nil {
			return err
		}
		if s.replayBlock(r) != "" || !slices.Equal(r.Links, links[variant]) {
			return ErrSKUStale
		}
		if r.option(variant, input.ID, expires).Production && !input.ConfirmProduction {
			return errReplayConfirmation
		}
		if _, err = tx.Exec(ctx, `DELETE FROM ai_restock_simulations WHERE variant_id=$1::uuid AND enabled_after_version IS NOT NULL`, variant); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE ai_restock_simulations SET enabled_after_version=$2 WHERE id=$1::uuid`, input.ID, version)
		return err
	})
}
