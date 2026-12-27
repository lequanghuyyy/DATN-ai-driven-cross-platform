package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

var scenarioCodes = []string{"shopify", "woocommerce", "lazada", "tiki"}

type scenarioLink struct {
	ID          string `json:"channel_id"`
	Listing     string `json:"listing_id"`
	Code        string `json:"code"`
	Environment string `json:"environment"`
	Quota       int64  `json:"quota"`
}

type scenarioVariant struct {
	ProductID        string `json:"product_id,omitempty"`
	verified         bool
	Restorable       bool           `json:"restorable,omitempty"`
	ExecutionEnabled bool           `json:"execution_enabled,omitempty"`
	ProductName      string         `json:"product_name"`
	Color            string         `json:"color"`
	Size             string         `json:"size"`
	Virtual          bool           `json:"virtual"`
	ID               string         `json:"variant_id"`
	SKU              string         `json:"sku"`
	Mode             string         `json:"mode"`
	Budget           int64          `json:"budget"`
	Held             int64          `json:"held"`
	POS              int64          `json:"pos"`
	Version          string         `json:"snapshot_version"`
	Blocked          string         `json:"blocked,omitempty"`
	Channels         []scenarioLink `json:"channels"`
}

type scenarioSnapshot struct {
	At       time.Time         `json:"read_at"`
	Variants []scenarioVariant `json:"items"`
	env      stockModeEnv
}

func (s scenarioSnapshot) lookup(id, version string) *scenarioVariant {
	for i, v := range s.Variants {
		if v.ID == id && v.Blocked == "" && version != "" && v.Version == version {
			return &s.Variants[i]
		}
	}
	return nil
}

func checkedVariant(stock dbgen.ScenarioStocksRow, rows []dbgen.ScenarioLinksRow) scenarioVariant {
	v := scenarioVariant{ID: stock.VariantID, ProductID: stock.ProductID, SKU: stock.SKU, ProductName: stock.ProductName, Color: stock.Color, Size: stock.Size,
		Mode: stock.StockMode, Budget: stock.Budget, Held: stock.HeldOnline, POS: stock.PosRemaining, Channels: []scenarioLink{}}
	v.Restorable = stock.Restorable
	v.verified = stock.Published && len(rows) > 0 && stock.VerifiedLinks == int64(len(rows))
	v.Virtual = len(rows) == 0 && !stock.Published && stock.VerifiedLinks == 0
	if stock.StalledPlan != "" {
		v.Blocked = "Phân bổ tồn đang tạm dừng. Mở Đồng bộ tồn kho để đối soát số lượng trên các kênh trước khi chạy thử."
		for _, r := range rows {
			if !r.Ready && r.Code == "tiki" {
				v.Blocked = "Phân bổ tồn đang tạm dừng và Tiki chưa xác minh xong tồn. Kiểm tra đơn hàng và đối soát tồn Tiki trước khi chạy thử."
				break
			}
		}
		return v
	}
	if stock.Transitioning {
		v.Blocked = "Đang thay đổi phân bổ hoặc tồn quầy. Hãy chờ hoàn tất trước khi chạy thử."
		return v
	}
	// A lost or invalid binding must never turn a linked preview into a fictitious one.
	if stock.VerifiedLinks > int64(len(rows)) || (stock.Published && len(rows) == 0) {
		v.Blocked = "Thiếu liên kết đã xác minh. Hãy kiểm tra lại các kênh."
		return v
	}
	byCode := map[string]scenarioLink{}
	var sum int64
	for _, r := range rows {
		if !r.Ready || r.Environment == "simulated" || r.VariantID != v.ID || !slices.Contains(scenarioCodes, r.Code) ||
			r.ChannelID == "" || r.ListingID == "" || byCode[r.Code].ID != "" || r.Quota < 0 || r.Quota > v.Budget {
			v.Blocked = "Liên kết hoặc tồn trên kênh " + r.Code + " chưa đồng bộ. Kiểm tra lại trước khi chạy thử."
			return v
		}
		byCode[r.Code] = scenarioLink{ID: r.ChannelID, Listing: r.ListingID, Code: r.Code, Environment: r.Environment, Quota: r.Quota}
		sum += r.Quota
	}
	if v.Mode == StockModeSplit && sum > v.Budget {
		v.Blocked = "Hạn mức vượt tồn online."
		return v
	}
	for _, code := range scenarioCodes {
		if v.Virtual {
			// Distinct, non-UUID keys cannot be used by inventory APIs.
			v.Channels = append(v.Channels, scenarioLink{ID: "virtual:" + code, Listing: "virtual:" + v.ID + ":" + code, Code: code, Environment: "simulated"})
		} else if l, ok := byCode[code]; ok {
			v.Channels = append(v.Channels, l)
		}
	}
	data, _ := json.Marshal([]any{stock, rows, v.Channels})
	v.Version = fmt.Sprintf("%x", sha256.Sum256(data))
	return v
}

var errScenarioAccess = errors.New("scenario access denied")

// Only short, read-only transactions. No transaction spans the forecasting request.
func readScenario(ctx context.Context, pool *pgxpool.Pool, variantID string, withDelay bool) (scenarioSnapshot, error) {
	snap := scenarioSnapshot{At: time.Now().UTC(), Variants: []scenarioVariant{}}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return snap, err
	}
	defer tx.Rollback(ctx)
	return loadScenario(ctx, tx, variantID, withDelay)
}

func loadScenario(ctx context.Context, tx pgx.Tx, variantID string, withDelay bool) (scenarioSnapshot, error) {
	snap := scenarioSnapshot{At: time.Now().UTC(), Variants: []scenarioVariant{}}
	queries := dbgen.New(tx)
	principal, ok := auth.PrincipalFromContext(ctx)
	var actor pgtype.UUID
	if !ok || actor.Scan(principal.User.ID) != nil {
		return snap, errScenarioAccess
	}
	allowed, err := queries.ScenarioShopAccess(ctx, actor)
	if err != nil {
		return snap, err
	}
	if !allowed {
		return snap, errScenarioAccess
	}
	var id pgtype.UUID
	if variantID != "" && id.Scan(variantID) != nil {
		return snap, ErrValidation
	}
	stocks, err := queries.ScenarioStocks(ctx, id)
	if err != nil {
		return snap, err
	}
	rows, err := queries.ScenarioLinks(ctx, id)
	if err != nil {
		return snap, err
	}
	links := map[string][]dbgen.ScenarioLinksRow{}
	for _, row := range rows {
		links[row.VariantID] = append(links[row.VariantID], row)
	}
	for _, stock := range stocks {
		snap.Variants = append(snap.Variants, checkedVariant(stock, links[stock.VariantID]))
	}
	if withDelay {
		// Read settings in the same snapshot. Preview may still run with stock changes off.
		reader := &Service{repo: NewRepository(tx)}
		selected, params := reader.selection(ctx, FeatureStockMode)
		snap.env = stockModeEnv{selected: selected, coefficient: paramNumber(params, StockModeParamCoefficient, stockModeLegacyCoefficient), orderDelay: paramNumber(params, StockModeParamDelay, stockModeDefaultDelaySecs)}
		snap.env.profiles, err = reader.ChannelProfiles(ctx, stockModeProfileDays*24*time.Hour, snap.At)
		if err != nil {
			return snap, err
		}
	}
	return snap, nil
}
