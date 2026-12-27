package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// Per-feature method selection.
//
// The supervisor's requirement (report of 26/09) is that the user can choose the model used by each AI feature,
// while the backend calls it, validates its output and applies policy. This file is the choice itself: a
// catalogue of the options each feature really has, and a saved selection per feature.
//
// Three rules keep the screen honest:
//   - the catalogue lives in code. A row in the database that names an option this build does not know is read as
//     the default, never trusted;
//   - an option this deployment cannot run is listed but marked unavailable, and cannot be saved;
//   - saving a setting never changes stock. Stock mode can automate later allocation plans.
const (
	FeatureAllocation  = "allocation"
	FeatureSyncMonitor = "sync_monitor"
	FeatureBuffer      = "buffer"
	// FeatureDailySKUForecast picks the number the 24-hour SKU forecast publishes (AI-01) and AI-02 then splits.
	// The key has no digits because stored feature keys must match ^[a-z_]{1,32}$.
	FeatureDailySKUForecast = "daily_sku_forecast"
	// FeatureStockMode decides, per SKU after a receipt and each morning, between shared stock and split stock (AI-01), and whether
	// that recommendation is only shown or also applied.
	FeatureStockMode = "stock_mode"
	// FeatureDemandForecast is declared in registry.go.
)

// Option keys. They are stored, so they are part of the contract and never renamed.
const (
	ForecastAuto  = "auto"
	ForecastSES   = "ses"
	ForecastNaive = "naive"
	ForecastLSTM  = "lstm"

	AllocationFixed          = "fixed"
	AllocationRecentShare    = "recent_share"
	AllocationRecencyWeights = "recency_weighted"
	// AllocationForecastRisk is the policy EX-ALLOC evaluated (recency-weighted shares plus a delay-sized reserve). The
	// experiment found the reserve costs sales and prevents no overselling, so it is NOT offered to sellers; the code
	// stays so the published results can be reproduced.
	AllocationForecastRisk = "forecast_risk"

	MonitorIsolationForest = "iforest"
	MonitorChannelProfile  = "channel_profile"

	BufferOff     = "off"
	BufferDynamic = "dynamic"

	SKUForecastPoisson = "poisson"
	SKUForecastMean7   = "mean7"
	SKUForecastLGBM    = "lgbm_nb"

	StockModeSuggest = "suggest"
	StockModeRestock = "restock"
	StockModeAuto    = "auto"
	StockModeOff     = "off"
)

var (
	// ErrUnknownFeature / ErrUnknownOption are validation failures: the caller named something that does not exist.
	ErrUnknownFeature = errors.New("unknown AI feature")
	ErrUnknownOption  = errors.New("unknown option for this AI feature")
	// ErrOptionUnavailable means the option exists but this deployment cannot run it (for example the Python
	// service is not configured). It is a conflict with deployment state, not a bad request.
	ErrOptionUnavailable = errors.New("this option is not available in this deployment")
	ErrBadParams         = errors.New("invalid parameters for this AI feature")
)

type optionDef struct {
	key         string
	label       string
	description string
}

type featureDef struct {
	key         string
	label       string
	question    string
	defaultOpt  string
	options     []optionDef
	description string
}

// settingsCatalog is ordered so every deployment renders the same screen.
var settingsCatalog = []featureDef{
	{
		key: FeatureDemandForecast, label: "Dự báo bán hàng (7–30 ngày)", question: "Trong 7 đến 30 ngày tới, mỗi sản phẩm bán được khoảng bao nhiêu?",
		defaultOpt: ForecastAuto,
		options: []optionDef{
			{ForecastAuto, "Tự chọn cách tốt nhất cho shop", "Thường dùng cách làm mượt theo số bán gần đây (SES). Chỉ đổi sang mô hình học máy khi mô hình đó đoán đúng hơn trên chính dữ liệu bán của shop."},
			{ForecastSES, "Làm mượt theo số bán gần đây (SES)", "Dự báo bám theo mức bán của những ngày gần nhất. Ngày càng gần càng được tính nặng hơn."},
			{ForecastNaive, "Lặp lại tuần trước", "Coi như tuần tới bán đúng bằng 7 ngày vừa qua. Cách đơn giản nhất, dùng để so sánh."},
			{ForecastLSTM, "Mạng nơ-ron (LSTM)", "Mô hình học máy đã học trước trên dữ liệu bán lẻ công khai. Trên shop H&M (12 tuần gần nhất) sai số thấp hơn SES một chút (0,505 so với 0,544) nhưng thường đoán thấp hơn thực tế khoảng 10% và mới thử trên một shop, nên chưa đặt làm mặc định. Cần dịch vụ dự báo nạp sẵn mô hình."},
		},
	},
	{
		key: FeatureDailySKUForecast, label: "Dự báo bán trong ngày (24 giờ)", question: "Từ 8 giờ sáng nay đến 8 giờ sáng mai, mỗi sản phẩm bán được bao nhiêu?",
		defaultOpt: SKUForecastLGBM,
		options: []optionDef{
			{SKUForecastLGBM, "LightGBM + NB2", "Dùng 22 đặc trưng từ 7 đến 28 ngày bán để dự báo số lượng và khoảng dao động trong 24 giờ. Khi mô hình không khả dụng, hệ thống dùng trung bình 7 ngày và ghi rõ lý do."},
			{SKUForecastMean7, "Trung bình 7 ngày", "Cộng số bán 7 ngày gần nhất với 0,5 rồi chia 7. Đây là phương pháp dự phòng."},
			{SKUForecastPoisson, "Poisson", "Dự báo theo lịch sử bán và thứ trong tuần. Nếu mô hình không khả dụng, hệ thống dùng trung bình 7 ngày."},
		},
	},
	{
		key: FeatureStockMode, label: "Chế độ tồn kho từng sản phẩm", question: "Khi nào AI được tự chuyển giữa tồn chung và tồn riêng hoặc chia lại hàng theo dự báo?",
		defaultOpt: StockModeSuggest,
		options: []optionDef{
			{StockModeSuggest, "Chỉ gợi ý, tôi tự bấm áp dụng", "Mỗi sáng hệ thống so sánh rủi ro bán vượt khi để chung với nguy cơ mất đơn khi chia riêng. Sản phẩm thiếu dữ liệu giữ nguyên chế độ. Xem lý do ở tab Tồn chung / chia riêng."},
			{StockModeRestock, "Tự áp dụng khi nhập hàng", "Khi nhập kho hoặc điều chỉnh tăng, AI xét lại tồn chung. Nếu cần chia riêng, AI chia lại toàn bộ tồn khả dụng theo dự báo từng kênh. Gợi ý buổi sáng vẫn cần duyệt."},
			{StockModeAuto, "Tự áp dụng khi nhập hàng và mỗi sáng", "Ngoài mỗi lần nhập thêm, hệ thống còn tự áp dụng gợi ý đủ điều kiện từ 8 đến 9 giờ sáng."},
			{StockModeOff, "Tắt", "Không tính lời khuyên. Sản phẩm giữ nguyên chế độ đang có."},
		},
	},
	{
		key: FeatureAllocation, label: "Chia hàng giữa các kênh", question: "Mỗi kênh bán nên giữ bao nhiêu hàng?",
		defaultOpt: AllocationFixed,
		options: []optionDef{
			{AllocationFixed, "Giữ cách chia hiện tại", "Không gợi ý gì mới. Giữ tỉ lệ đang cài đặt, chia đều nếu chưa cài."},
			{AllocationRecentShare, "Theo số bán 28 ngày qua", "Kênh bán nhiều hơn được giữ nhiều hàng hơn. Kênh đang lỗi không được chia hàng."},
			{AllocationRecencyWeights, "Theo số bán gần đây, ưu tiên ngày mới", "Như cách trên, nhưng ngày bán càng gần càng được tính nặng (cứ 7 ngày giảm một nửa). Kênh chập chờn bị giảm phần, kênh đang lỗi không được chia; phản ứng nhanh hơn khi khách chuyển sang kênh khác."},
		},
	},
	{
		key: FeatureSyncMonitor, label: "Theo dõi đồng bộ", question: "Việc gửi số tồn kho lên các kênh có đang trơn tru không?",
		defaultOpt: MonitorIsolationForest,
		options: []optionDef{
			{MonitorIsolationForest, "Phát hiện bất thường (Isolation Forest)", "Mô hình học máy tự tìm những lần gửi tồn khác thường, kết hợp vài quy tắc cố định. Cần dịch vụ AI chạy kèm."},
			{MonitorChannelProfile, "So với mức thường ngày của từng kênh", "So tỉ lệ lỗi và thời gian cập nhật (chậm nhất thường gặp) gần đây với 7 ngày trước của chính kênh đó. Không cần dịch vụ AI chạy kèm."},
		},
	},
	{
		key: FeatureBuffer, label: "Hàng dự phòng", question: "Có nên giữ lại một ít hàng khi cập nhật lên kênh bị chậm không?",
		defaultOpt: BufferOff,
		options: []optionDef{
			{BufferOff, "Tắt", "Không giữ hàng dự phòng. Đây là mặc định vì thử nghiệm EX03 cho thấy khi cập nhật nhanh, giữ hàng dự phòng chỉ làm mất đơn."},
			{BufferDynamic, "Tự tính theo độ chậm của kênh", "Gợi ý số hàng dự phòng theo thời gian cập nhật đo được của kênh chậm nhất. Chỉ có ích khi cập nhật chậm từ 60 phút trở lên và bán quá số hàng có bị phạt nặng."},
		},
	},
}

func findFeature(key string) (featureDef, bool) {
	for _, feature := range settingsCatalog {
		if feature.key == key {
			return feature, true
		}
	}
	return featureDef{}, false
}

func (f featureDef) has(option string) bool {
	for _, candidate := range f.options {
		if candidate.key == option {
			return true
		}
	}
	return false
}

// OptionView is one choice as the screen shows it.
type OptionView struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Available   bool   `json:"available"`
	Reason      string `json:"reason,omitempty"`
}

// FeatureSetting is one feature, its choices, and which one is saved.
type FeatureSetting struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Question string `json:"question"`
	Default  string `json:"default"`
	Selected string `json:"selected"`
	// Saved is false while the feature still uses its default because nobody chose.
	Saved  bool           `json:"saved"`
	Params map[string]any `json:"params"`
	// Ready is false when the SELECTED option cannot run here; Reason says why. The screen must show it
	// rather than pretend the choice works.
	Ready     bool         `json:"ready"`
	Reason    string       `json:"reason,omitempty"`
	Options   []OptionView `json:"options"`
	UpdatedAt *time.Time   `json:"updated_at,omitempty"`
	UpdatedBy string       `json:"updated_by,omitempty"`
}

// Settings is the whole screen.
type Settings struct {
	Features []FeatureSetting `json:"features"`
}

// SettingEvent is one row of the change history.
type SettingEvent struct {
	ID       int64          `json:"id"`
	Feature  string         `json:"feature"`
	Previous string         `json:"previous"`
	Selected string         `json:"selected"`
	Params   map[string]any `json:"params"`
	By       string         `json:"changed_by,omitempty"`
	ByEmail  string         `json:"changed_by_email,omitempty"`
	At       time.Time      `json:"changed_at"`
}

// BufferParamPenaltyRatio is the one tunable of the dynamic buffer: how many times worse an oversold order is
// than a lost sale. EX03 found the buffer only pays off from about 25.
const BufferParamPenaltyRatio = "penalty_ratio"

const (
	// Keep existing coefficients for legacy sources. The validated LightGBM release has its own fixed k.
	StockModeParamCoefficient = "coefficient"
	// StockModeParamDelay is how long, in seconds, an order placed on one channel takes to reach this system. The
	// measured time to push the new stock to the other channels is added on top of it.
	StockModeParamDelay = "delay_seconds"
)

// methodLister is implemented by a forecast provider that can say which `method` values its service accepts.
type methodLister interface {
	Methods(ctx context.Context) ([]string, error)
}

// capabilities is what the forecast service reported when asked. It is read once per request to the settings, so a
// screen with four options does not ask four times.
type capabilities struct {
	asked   bool
	methods map[string]bool
	err     error
}

func (s *Service) probe(ctx context.Context) capabilities {
	lister, ok := s.provider.(methodLister)
	if !ok {
		// The 24-hour SKU forecast may be served by the fallback provider; its model list is asked there.
		local := s.skuLocal()
		if local == nil {
			return capabilities{}
		}
		lister = local
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	names, err := lister.Methods(ctx)
	out := capabilities{asked: true, err: err, methods: make(map[string]bool, len(names))}
	for _, name := range names {
		out.methods[name] = true
	}
	return out
}

// optionAvailability says whether this deployment can run an option. The reasons are codes, not sentences,
// so the client chooses the wording.
func (s *Service) optionAvailability(feature, option string, caps capabilities) (bool, string) {
	switch feature {
	case FeatureDemandForecast:
		if _, ok := s.provider.(HistoryProvider); !ok {
			if option == ForecastAuto {
				// `auto` is meaningful with any configured provider; with none, the feature as a whole is not ready.
				if s.provider == nil {
					return false, "no_ai_provider_configured"
				}
				return true, ""
			}
			return false, "needs_local_forecast_service"
		}
		if option == ForecastLSTM {
			// The network exists only when the service loaded its weights (after the sha256 check), and only the
			// service knows that. A service that cannot be reached, or that did not load them, cannot run it.
			switch {
			case !caps.asked:
				return false, "needs_local_forecast_service"
			case caps.err != nil:
				return false, "forecast_service_unreachable"
			case !caps.methods[ForecastLSTM]:
				return false, "lstm_weights_not_loaded"
			}
		}
	case FeatureDailySKUForecast:
		// Every option is computed by the local forecast service (/forecast/skus); without it nothing is published.
		if s.skuLocal() == nil {
			return false, "needs_local_forecast_service"
		}
		if option == SKUForecastLGBM {
			// Only the running service knows whether the booster was loaded.
			switch {
			case !caps.asked || caps.err != nil:
				return false, "forecast_service_unreachable"
			case !caps.methods[sku24hMethodPrefix+SKUForecastLGBM]:
				return false, "lgbm_model_not_installed"
			}
		}
	case FeatureStockMode:
		if option == StockModeOff {
			return true, ""
		}
		// The rule reads the 24-hour forecast, so it needs what that forecast needs.
		if s.skuLocal() == nil {
			return false, "needs_local_forecast_service"
		}
		if (option == StockModeAuto || option == StockModeRestock) && s.hmDemo {
			return false, "demo_manual_only"
		}
		if (option == StockModeRestock && !s.restockEnabled) || (option == StockModeAuto && s.modeApplier == nil) {
			return false, "no_allocation_engine"
		}
	case FeatureSyncMonitor:
		if option == MonitorIsolationForest && s.monitor == nil {
			return false, "no_sync_monitor_configured"
		}
	}
	return true, ""
}

// Only installations running Core sync can default to restock plans. A saved
// manual-only or off choice still takes precedence over this default.
func (s *Service) featureDefault(f featureDef) string {
	if f.key == FeatureStockMode && s != nil && s.restockEnabled {
		return StockModeRestock
	}
	return f.defaultOpt
}

// Settings returns the catalogue with the saved choices. It reads configuration only.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return Settings{}, ErrInconsistent
	}
	rows, err := s.repo.queries.ListAIFeatureSettings(ctx)
	if err != nil {
		return Settings{}, err
	}
	saved := make(map[string]dbgen.ListAIFeatureSettingsRow, len(rows))
	for _, row := range rows {
		saved[row.Feature] = row
	}
	caps := s.probe(ctx)
	out := Settings{Features: make([]FeatureSetting, 0, len(settingsCatalog))}
	for _, feature := range settingsCatalog {
		defaultOpt := s.featureDefault(feature)
		view := FeatureSetting{Key: feature.key, Label: feature.label, Question: feature.question, Default: defaultOpt,
			Selected: defaultOpt, Params: map[string]any{}, Options: make([]OptionView, 0, len(feature.options))}
		if row, ok := saved[feature.key]; ok && feature.has(row.Selected) {
			view.Selected, view.Saved = row.Selected, true
			view.Params = decodeParams(row.Params)
			if row.UpdatedAt.Valid {
				at := row.UpdatedAt.Time.UTC()
				view.UpdatedAt = &at
			}
			view.UpdatedBy = row.UpdatedBy
		}
		for _, option := range feature.options {
			available, reason := s.optionAvailability(feature.key, option.key, caps)
			view.Options = append(view.Options, OptionView{Key: option.key, Label: option.label, Description: option.description, Available: available, Reason: reason})
			if option.key == view.Selected {
				view.Ready, view.Reason = available, reason
			}
		}
		out.Features = append(out.Features, view)
	}
	return out, nil
}

// selection is the option a feature uses right now, with its params. An unknown saved option is the default.
func (s *Service) selection(ctx context.Context, feature string) (string, map[string]any) {
	def, ok := findFeature(feature)
	if !ok {
		return "", map[string]any{}
	}
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return def.defaultOpt, map[string]any{}
	}
	rows, err := s.repo.queries.ListAIFeatureSettings(ctx)
	if err != nil {
		// An unreadable opt-out must never allow stock changes.
		if feature == FeatureStockMode {
			return StockModeOff, map[string]any{}
		}
		return def.defaultOpt, map[string]any{}
	}
	for _, row := range rows {
		if row.Feature == feature && def.has(row.Selected) {
			if s.hmDemo && feature == FeatureStockMode && (row.Selected == StockModeAuto || row.Selected == StockModeRestock) {
				return StockModeSuggest, decodeParams(row.Params)
			}
			return row.Selected, decodeParams(row.Params)
		}
	}
	return s.featureDefault(def), map[string]any{}
}

func decodeParams(raw []byte) map[string]any {
	out := map[string]any{}
	if len(raw) == 0 {
		return out
	}
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// validateParams accepts only the parameters a feature defines, with sane bounds.
func validateParams(feature, option string, params map[string]any) (map[string]any, error) {
	clean := map[string]any{}
	for key, value := range params {
		if feature == FeatureBuffer && option == BufferDynamic && key == BufferParamPenaltyRatio {
			number, ok := value.(float64)
			if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number < 1 || number > 1000 {
				return nil, fmt.Errorf("%w: %s must be a number from 1 to 1000", ErrBadParams, key)
			}
			clean[key] = number
			continue
		}
		if feature == FeatureStockMode && option != StockModeOff && (key == StockModeParamCoefficient || key == StockModeParamDelay) {
			number, ok := value.(float64)
			low, high := 1.0, 1000.0
			if key == StockModeParamDelay {
				low, high = 0, 86400
			}
			if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number < low || number > high {
				return nil, fmt.Errorf("%w: %s must be a number from %g to %g", ErrBadParams, key, low, high)
			}
			clean[key] = number
			continue
		}
		return nil, fmt.Errorf("%w: %q is not a parameter of %s/%s", ErrBadParams, key, feature, option)
	}
	return clean, nil
}

// SetSelection saves one feature's choice and appends the history row. actor is the administrator's user id.
func (s *Service) SetSelection(ctx context.Context, feature, option string, params map[string]any, actor string) (FeatureSetting, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return FeatureSetting{}, ErrInconsistent
	}
	feature, option = strings.TrimSpace(feature), strings.TrimSpace(option)
	def, ok := findFeature(feature)
	if !ok {
		return FeatureSetting{}, ErrUnknownFeature
	}
	if !def.has(option) {
		return FeatureSetting{}, ErrUnknownOption
	}
	if available, _ := s.optionAvailability(feature, option, s.probe(ctx)); !available {
		return FeatureSetting{}, ErrOptionUnavailable
	}
	clean, err := validateParams(feature, option, params)
	if err != nil {
		return FeatureSetting{}, err
	}
	encoded, _ := json.Marshal(clean)
	var actorID pgtype.UUID
	if uuidPattern.MatchString(actor) {
		_ = actorID.Scan(actor)
	}
	if _, err := s.repo.queries.UpsertAIFeatureSetting(ctx, dbgen.UpsertAIFeatureSettingParams{
		FeatureKey: feature, Selected: option, Params: encoded, Actor: actorID, DefaultOption: s.featureDefault(def),
	}); err != nil {
		return FeatureSetting{}, err
	}
	all, err := s.Settings(ctx)
	if err != nil {
		return FeatureSetting{}, err
	}
	for _, view := range all.Features {
		if view.Key == feature {
			return view, nil
		}
	}
	return FeatureSetting{}, ErrInconsistent
}

// SettingHistory lists changes, newest first. feature "" means all features.
func (s *Service) SettingHistory(ctx context.Context, feature string, limit int) ([]SettingEvent, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return nil, ErrInconsistent
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var filter pgtype.Text
	if feature != "" {
		if _, ok := findFeature(feature); !ok {
			return nil, ErrUnknownFeature
		}
		filter = pgtype.Text{String: feature, Valid: true}
	}
	rows, err := s.repo.queries.ListAIFeatureEvents(ctx, dbgen.ListAIFeatureEventsParams{FeatureFilter: filter, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]SettingEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, SettingEvent{ID: row.ID, Feature: row.Feature, Previous: row.Previous, Selected: row.Selected,
			Params: decodeParams(row.Params), By: row.ChangedBy, ByEmail: row.ChangedByEmail, At: row.ChangedAt.Time.UTC()})
	}
	return out, nil
}
