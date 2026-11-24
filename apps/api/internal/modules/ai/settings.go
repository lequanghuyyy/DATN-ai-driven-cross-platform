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
//   - a choice only decides WHICH advisory method is asked. No option here can write stock.
const (
	FeatureAllocation  = "allocation"
	FeatureSyncMonitor = "sync_monitor"
	FeatureBuffer      = "buffer"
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
		key: FeatureDemandForecast, label: "Dự báo bán hàng", question: "Tuần tới mỗi sản phẩm bán được khoảng bao nhiêu?",
		defaultOpt: ForecastAuto,
		options: []optionDef{
			{ForecastAuto, "Tự chọn theo cổng của shop", "Dùng mô hình mà cổng kiểm định của shop đã chọn (mặc định là SES đã chỉnh; mô hình học chỉ thay khi thắng SES trên dữ liệu của chính shop)."},
			{ForecastSES, "SES đã chỉnh", "Làm mượt theo hàm mũ; mức bán tuần tới gần với mức bán gần đây nhất."},
			{ForecastNaive, "Lặp lại tuần trước", "Tuần tới bán đúng bằng tổng 7 ngày vừa qua. Đơn giản nhất, dùng làm mốc so sánh."},
			{ForecastLSTM, "LSTM nhỏ (mạng nơ-ron)", "Mạng nơ-ron nhỏ huấn luyện trước trên dữ liệu bán lẻ công khai. Trên shop H&M thật (12 tuần gần nhất) sai số 0,505 so với 0,544 của SES, nhưng dự báo thấp hơn thực tế khoảng 10% và chỉ kiểm trên một shop, nên không phải mặc định. Cần dịch vụ dự báo nạp trọng số (SHOP_LSTM_PATH, kiểm sha256). Khoảng dự báo lấy từ phần dư của SES."},
		},
	},
	{
		key: FeatureAllocation, label: "Đề xuất chia hàng theo kênh", question: "Mỗi kênh bán nên được giữ bao nhiêu hàng?",
		defaultOpt: AllocationFixed,
		options: []optionDef{
			{AllocationFixed, "Theo cấu hình hiện tại", "Giữ nguyên cách chia đang cấu hình (chia đều nếu chưa cấu hình tỉ lệ). Không có gợi ý mới."},
			{AllocationRecentShare, "Theo tỉ trọng bán gần đây", "Kênh bán nhiều trong 28 ngày qua được giữ nhiều hơn; kênh đang báo lỗi bị loại."},
			{AllocationRecencyWeights, "Theo bán gần đây, ưu tiên ngày mới", "Như trên nhưng ngày bán càng gần càng có trọng số lớn (giảm một nửa sau mỗi 7 ngày), giảm phần kênh đang chập chờn và loại kênh đang lỗi. Phản ứng nhanh hơn khi nhu cầu đổi kênh."},
		},
	},
	{
		key: FeatureSyncMonitor, label: "Giám sát đồng bộ", question: "Việc cập nhật tồn giữa các kênh có đang ổn không?",
		defaultOpt: MonitorIsolationForest,
		options: []optionDef{
			{MonitorIsolationForest, "Isolation Forest + luật", "Mô hình phát hiện bất thường trên nhật ký đồng bộ, kết hợp luật tay. Cần dịch vụ Python."},
			{MonitorChannelProfile, "Độ trễ và tỉ lệ lỗi từng kênh", "So độ trễ p95 và tỉ lệ lỗi gần đây với mức nền 7 ngày của chính kênh đó. Không cần dịch vụ Python."},
		},
	},
	{
		key: FeatureBuffer, label: "Hàng đệm an toàn", question: "Có nên chừa thêm hàng khi đồng bộ chậm không?",
		defaultOpt: BufferOff,
		options: []optionDef{
			{BufferOff, "Tắt", "Không gợi ý hàng đệm. Mặc định vì EX03 cho thấy đồng bộ nhanh thì hàng đệm chỉ làm mất đơn."},
			{BufferDynamic, "Động theo độ trễ đo thật", "Gợi ý hàng đệm theo độ trễ p95 đo thật của kênh chậm nhất. Chỉ có tác dụng khi đồng bộ từ 60 phút trở lên và bán quá tồn bị phạt nặng."},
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
		return capabilities{}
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
	case FeatureSyncMonitor:
		if option == MonitorIsolationForest && s.monitor == nil {
			return false, "no_sync_monitor_configured"
		}
	}
	return true, ""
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
		view := FeatureSetting{Key: feature.key, Label: feature.label, Question: feature.question, Default: feature.defaultOpt,
			Selected: feature.defaultOpt, Params: map[string]any{}, Options: make([]OptionView, 0, len(feature.options))}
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
		// A settings read failure must not take the feature down: the default is the documented safe choice.
		return def.defaultOpt, map[string]any{}
	}
	for _, row := range rows {
		if row.Feature == feature && def.has(row.Selected) {
			return row.Selected, decodeParams(row.Params)
		}
	}
	return def.defaultOpt, map[string]any{}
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
		FeatureKey: feature, Selected: option, Params: encoded, Actor: actorID, DefaultOption: def.defaultOpt,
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
