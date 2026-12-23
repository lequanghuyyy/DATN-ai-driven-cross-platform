package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type ScenarioHandler struct {
	read     func(context.Context, string, bool) (scenarioSnapshot, error)
	model    scenarioForecaster
	approval *scenarioApproval
}

func NewScenarioHandler(pool *pgxpool.Pool, model *LocalProvider) *ScenarioHandler {
	return &ScenarioHandler{read: func(ctx context.Context, variantID string, delay bool) (scenarioSnapshot, error) {
		return readScenario(ctx, pool, variantID, delay)
	}, model: model}
}

func readFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrValidation) {
		httpjson.WriteError(w, 400, "INVALID_SCENARIO", "Mã biến thể không hợp lệ.")
		return
	}
	if errors.Is(err, errScenarioAccess) {
		httpjson.WriteError(w, 403, "FORBIDDEN", "Tài khoản chưa được phân quyền tại cửa hàng này.")
		return
	}
	httpjson.WriteError(w, 503, "AI_UNAVAILABLE", "Không đọc được trạng thái kho và liên kết.")
}

func (h *ScenarioHandler) Variants(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	snap, err := h.read(ctx, "", false)
	if err != nil {
		readFailure(w, err)
		return
	}
	for i := range snap.Variants {
		snap.Variants[i].ExecutionEnabled = h.approval.allowed(snap.Variants[i])
	}
	_ = httpjson.Encode(w, snap)
}

func (h *ScenarioHandler) Preview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var p scenarioInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	bad := func() {
		httpjson.WriteError(w, 400, "INVALID_SCENARIO", "Kiểm tra ngày liên tiếp, số lượng, mã kênh và tổng tỷ lệ 100%.")
	}
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || p.Variant == "" || p.Version == "" {
		bad()
		return
	}
	for _, day := range p.Days {
		if day.Quantity == nil {
			bad()
			return
		}
	}
	load := func(delay bool) (scenarioSnapshot, *scenarioVariant) {
		s, err := h.read(ctx, p.Variant, delay)
		if err != nil {
			readFailure(w, err)
			return s, nil
		}
		v := s.lookup(p.Variant, p.Version)
		if v == nil {
			httpjson.WriteError(w, 409, "SCENARIO_CHANGED", "Tồn kho hoặc liên kết đã thay đổi. Hãy tải lại dữ liệu.")
		}
		return s, v
	}
	snap, v := load(true)
	if v == nil {
		return
	}
	res, err := runScenario(ctx, p, *v, snap, h.model)
	if errors.Is(err, ErrValidation) {
		bad()
		return
	}
	if err != nil {
		httpjson.WriteError(w, 503, "AI_UNAVAILABLE", "Dịch vụ dự báo chưa trả kết quả hợp lệ.")
		return
	}
	if _, current := load(false); current == nil {
		return
	}
	if h.approval.allowed(*v) && snap.env.selected != StockModeOff && actionable(res) {
		res.ReviewKey = reviewKey(res)
	}
	_ = httpjson.Encode(w, res)
}
