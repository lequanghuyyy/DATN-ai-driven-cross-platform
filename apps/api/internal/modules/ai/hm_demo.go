package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/inventory"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
)

// Only the verified, network-isolated runtime wires this handler. The sales curve
// replaces the selected SKU's model input for one period, never its sales ledger.
type HMDemoHandler struct {
	Service *Service
	Pool    *pgxpool.Pool
	Adjust  *inventory.AdjustService
}

type DemoSKU struct {
	VariantID string `json:"variant_id"`
	Article   string `json:"article_id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Stock     int64  `json:"stock"`
	Version   int64  `json:"version"`
	Channels  int    `json:"channels"`
	HasImage  bool   `json:"has_image"`
	Batch     string `json:"batch"`
}
type HMDemoInput struct {
	VariantID     string `json:"variant_id"`
	PreviousBatch string `json:"previous_batch"`
	Version       int64  `json:"version"`
	Period        string `json:"period"`
	From          string `json:"from"`
	Stock         int    `json:"stock"`
	Channels      int    `json:"channels"`
	ShareA        int    `json:"share_a"`
	Daily         int    `json:"daily"`
	Flash         int    `json:"flash"`
	Delay         int    `json:"delay"`
}
type HMDemoResult struct {
	Batch     string `json:"batch"`
	VariantID string `json:"variant_id"`
	Date      string `json:"date"`
	Source    string `json:"source"`
	Method    string `json:"method"`
	Pending   bool   `json:"pending"`
}

func (h HMDemoHandler) Catalog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := h.Pool.Query(ctx, `SELECT h.variant_id::text,h.article_id,h.sku,p.name,b.on_hand,b.version,
       (SELECT count(*) FROM channel_listings l WHERE l.variant_id=h.variant_id),
       EXISTS(SELECT FROM product_media m WHERE m.product_id=h.product_id AND (m.variant_id=h.variant_id OR m.color_code=v.color)),
       COALESCE(d.id::text,'')
       FROM hm_catalog_items h JOIN inventory_balances b USING(variant_id) JOIN products p ON p.id=h.product_id
       JOIN product_variants v ON v.id=h.variant_id LEFT JOIN hm_demo_batches d ON d.variant_id=h.variant_id AND d.active
       WHERE EXISTS(SELECT FROM hm_demo_scope WHERE ready AND current_database()='hm_demo')
       AND p.is_active AND v.is_active ORDER BY 7 DESC,h.sku`)
	var items []DemoSKU
	if err == nil {
		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[DemoSKU])
	}
	if err != nil || len(items) == 0 {
		httpjson.WriteError(w, 503, "AI_UNAVAILABLE", "Demo unavailable")
		return
	}
	cutoff := skuCutoff(h.Service.now())
	w.Header().Set("Cache-Control", "no-store")
	_ = httpjson.Encode(w, map[string]any{"items": items, "period": cutoff.Format(time.DateOnly), "earliest": cutoff.AddDate(0, 0, -28).Format(time.DateOnly), "latest": cutoff.AddDate(0, 0, -1).Format(time.DateOnly)})
}

func (h HMDemoHandler) Run(w http.ResponseWriter, r *http.Request) {
	input := HMDemoInput{Stock: -1, Version: -1, Channels: -1, ShareA: -1, Daily: -1, Delay: -1}
	fail := func(status int, code, message string) { httpjson.WriteError(w, status, code, message) }
	if !httpjson.Object(w, r, &input, map[string]bool{"variant_id": true, "version": true, "previous_batch": true, "period": true, "from": true, "stock": true, "channels": true, "share_a": true, "daily": true, "flash": true, "delay": true}, fail) {
		return
	}
	// Missing numeric fields must not be interpreted as permission to clear stock.
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	result, err := h.run(ctx, input)
	switch {
	case errors.Is(err, ErrValidation):
		fail(400, "VALIDATION_ERROR", "Invalid demo scenario")
	case errors.Is(err, ErrStockModeOff):
		fail(409, "STOCK_MODE_OFF", "Stock advice disabled")
	case errors.Is(err, ErrSKUStale):
		fail(409, "HM_DEMO_CONFLICT", "Changed or already approved")
	case err != nil:
		fail(503, "AI_UNAVAILABLE", "Scenario rolled back")
	default:
		_ = httpjson.Encode(w, result)
	}
}

func (p HMDemoInput) days(cutoff time.Time) int {
	from, err := time.Parse(time.DateOnly, p.From)
	if err != nil || p.Period != cutoff.In(vnZone).Format(time.DateOnly) {
		return 0
	}
	end, _ := time.Parse(time.DateOnly, p.Period)
	days := int(end.Sub(from) / (24 * time.Hour))
	if days < 1 || days > skuLookback || p.Stock < 0 || p.Stock > 10000 || p.Channels < 0 || p.Channels > 2 ||
		p.ShareA < 0 || p.ShareA > 100 || p.Daily < 0 || p.Daily > 1000 || p.Flash < 1 || p.Flash > 20 || p.Delay < 0 || p.Delay > 86400 ||
		p.Version < 0 || !uuidPattern.MatchString(p.VariantID) {
		return 0
	}
	return days
}

func (h HMDemoHandler) run(ctx context.Context, p HMDemoInput) (out HMDemoResult, err error) {
	cutoff := skuCutoff(h.Service.now())
	if !h.Service.hmDemo || h.Adjust == nil || p.days(cutoff) == 0 {
		return out, ErrValidation
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(context.Background())
	var sku string
	var stock, version int64
	var count int
	var old string
	err = tx.QueryRow(ctx, `SELECT h.sku,b.on_hand,b.version,
         (SELECT count(*) FROM channel_listings l WHERE l.variant_id=h.variant_id),
         COALESCE((SELECT id::text FROM hm_demo_batches WHERE variant_id=h.variant_id AND active),'')
         FROM hm_catalog_items h JOIN inventory_balances b USING(variant_id)
         JOIN product_variants v ON v.id=h.variant_id AND v.is_active JOIN products pr ON pr.id=v.product_id AND pr.is_active
         WHERE h.variant_id=$1::uuid AND b.reserved=0 AND b.safety_buffer=0 AND v.sku=h.sku
           AND EXISTS(SELECT FROM hm_demo_scope WHERE ready AND current_database()='hm_demo')
           AND NOT EXISTS(SELECT FROM channels WHERE environment<>'simulated' OR code NOT IN ('hm-demo-a','hm-demo-b'))
           AND NOT EXISTS(SELECT FROM ai_sku_mode_decisions WHERE variant_id=h.variant_id AND period_start=$2 AND (plan_id IS NOT NULL OR status <> 'suggested'))
           AND NOT EXISTS(SELECT FROM ai_sku_transfer_decisions WHERE variant_id=h.variant_id AND period_start=$2)
           AND NOT EXISTS(SELECT FROM allocation_plans WHERE variant_id=h.variant_id AND status='applying')
         FOR UPDATE OF h,b`, p.VariantID, cutoff).Scan(&sku, &stock, &version, &count, &old)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrSKUStale
	}
	if err != nil {
		return out, err
	}
	if old != p.PreviousBatch || version != p.Version || count != 0 && p.Channels != count {
		return out, ErrSKUStale
	}
	if _, err = tx.Exec(ctx, `UPDATE hm_demo_batches SET active=false WHERE active AND variant_id=$1::uuid`, p.VariantID); err != nil {
		return out, err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return out, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO hm_demo_batches(variant_id,settings)
      VALUES($1::uuid,$2::jsonb || jsonb_build_object('source','SIMULATED',
         'previous_forecast',(SELECT to_jsonb(f) FROM ai_sku_forecasts f WHERE f.variant_id=$1::uuid AND f.period_start=$3),
         'previous_advice',(SELECT to_jsonb(d) FROM ai_sku_mode_decisions d WHERE d.variant_id=$1::uuid AND d.period_start=$3)))
      RETURNING id::text`, p.VariantID, raw, cutoff).Scan(&out.Batch)
	if err != nil {
		return out, err
	}
	if stock != int64(p.Stock) {
		_, err = h.Adjust.AdjustTx(ctx, tx, "hm-demo-"+out.Batch, inventory.AdjustRequest{SKU: sku, Delta: int32(int64(p.Stock) - stock), Reason: "HM demo " + out.Batch, ExpectedVersion: version})
		if err != nil {
			return out, fmt.Errorf("demo inventory: %w", err)
		}
	}
	if count == 0 && p.Channels > 0 {
		if err = seed.OpenHMListings(ctx, tx, p.VariantID, p.Channels); err != nil {
			return out, err
		}
	}
	// Never destroy an approved decision or an evaluated forecast.
	if _, err = tx.Exec(ctx, `DELETE FROM ai_sku_mode_decisions WHERE variant_id=$1::uuid AND period_start=$2 AND plan_id IS NULL AND status='suggested'`, p.VariantID, cutoff); err != nil {
		return out, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM ai_sku_forecasts f WHERE f.variant_id=$1::uuid AND f.period_start=$2 AND f.labeled_at IS NULL AND NOT EXISTS
        (SELECT FROM ai_sku_mode_decisions d WHERE d.forecast_id=f.id)`, p.VariantID, cutoff); err != nil {
		return out, err
	}
	svc := *h.Service
	svc.repo = NewRepository(tx)
	env := svc.loadStockModeEnv(ctx, svc.now())
	if env.selected == StockModeOff {
		return out, ErrStockModeOff
	}
	env.catchUp = true
	in, err := svc.gatherSKUInputs(ctx, p.VariantID, cutoff)
	if err != nil {
		return out, err
	}
	row, err := svc.ensureSKUForecast(ctx, in, true)
	if err != nil {
		return out, err
	}
	created, err := svc.ensureStockModeAdvice(ctx, in, row, env, false)
	if err != nil {
		return out, err
	}
	if !created || !skuCutoff(svc.now()).Equal(cutoff) {
		return out, ErrSKUStale
	}
	out.Date, out.VariantID, out.Source, out.Method, out.Pending = p.Period, p.VariantID, "SIMULATED", row.Method, in.notInSync
	return out, tx.Commit(ctx)
}

// Assign each generated unit once. Carry fractional shares across days so a
// 60/40 split still works at one unit per day. The flash affects the last day.
func (p HMDemoInput) series(in *skuInputs) {
	in.n = p.days(in.cutoff)
	in.total = make([]float64, in.n)
	delay := float64(p.Delay)
	in.demoDelay = &delay
	for _, code := range in.channelCodes {
		in.perChannel[code] = make([]float64, in.n)
	}
	carry := 0
	for i := range in.total {
		units := p.Daily
		if i == in.n-1 {
			units *= p.Flash
		}
		in.total[i] = float64(units)
		if units > 0 {
			in.hasOrders = true
		}
		if len(in.channelCodes) == 1 {
			in.perChannel[in.channelCodes[0]][i] = float64(units)
		}
		if len(in.channelCodes) == 2 {
			carry += units * p.ShareA
			a := carry / 100
			carry %= 100
			in.perChannel[in.channelCodes[0]][i] = float64(a)
			in.perChannel[in.channelCodes[1]][i] = float64(units - a)
		}
	}
}

func (s *Service) demoSeries(ctx context.Context, in *skuInputs) (bool, error) {
	var settings []byte
	err := s.repo.db.QueryRow(ctx, `SELECT settings,id::text FROM hm_demo_batches WHERE variant_id=$1::uuid AND settings->>'period'=$2
        ORDER BY created_at DESC,id DESC LIMIT 1`, in.variant, in.cutoff.In(vnZone).Format(time.DateOnly)).Scan(&settings, &in.demoBatch)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var p HMDemoInput
	if err = json.Unmarshal(settings, &p); err != nil {
		return false, err
	}
	if p.days(in.cutoff) == 0 {
		return false, ErrValidation
	}
	p.series(in)
	in.counter.sells = false // the demo's figures replace the recorded sales, counter included
	return true, nil
}
