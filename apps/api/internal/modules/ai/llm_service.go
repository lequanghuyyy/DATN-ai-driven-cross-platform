package ai

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

var (
	// ErrLLMEncryptionUnavailable means the server has no LLM_ENCRYPTION_KEY, so an API key cannot be stored safely.
	ErrLLMEncryptionUnavailable = errors.New("the server has no key to encrypt the language model API key")
	ErrLLMInvalidSettings       = errors.New("invalid language model settings")
)

// LLMService holds the language-model connection and turns a short note into a product or variant draft.
type LLMService struct {
	db         dbgen.DBTX
	key        []byte
	allowLocal bool
	complete   llmCompleter
	now        func() time.Time
}

// NewLLMService builds the service. key is the 32-byte key that encrypts the API key at rest (nil: keys cannot be
// saved). allowLocal permits a model server on this machine or LAN over plain HTTP, for development only.
func NewLLMService(db dbgen.DBTX, key []byte, allowLocal bool) *LLMService {
	return &LLMService{db: db, key: key, allowLocal: allowLocal, complete: newLLMCompleter(allowLocal), now: time.Now}
}

// WithCompleter replaces the network call (tests).
func (s *LLMService) WithCompleter(c llmCompleter) *LLMService { s.complete = c; return s }

// LLMSettings is what a screen may know about the connection. The API key itself is never part of it.
type LLMSettings struct {
	Enabled             bool              `json:"enabled"`
	Provider            string            `json:"provider"`
	BaseURL             string            `json:"base_url"`
	Model               string            `json:"model"`
	KeySet              bool              `json:"key_set"`
	KeyHint             string            `json:"key_hint,omitempty"`
	NeedsKey            bool              `json:"needs_key"`
	Ready               bool              `json:"ready"`
	EncryptionAvailable bool              `json:"encryption_available"`
	UpdatedAt           *time.Time        `json:"updated_at,omitempty"`
	Providers           []LLMProviderInfo `json:"providers"`
}

// LLMProviderInfo describes a choice in the provider list, with the values the form pre-fills.
type LLMProviderInfo struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	DefaultURL   string `json:"default_base_url"`
	ExampleModel string `json:"example_model"`
	Hint         string `json:"hint"`
}

var llmProviders = []LLMProviderInfo{
	{LLMOpenAICompatible, "OpenAI và các dịch vụ tương thích", "https://api.openai.com/v1", "gpt-4o-mini",
		"Dùng cho OpenAI, Gemini (địa chỉ OpenAI-compatible), OpenRouter, Groq, Ollama, LM Studio… Địa chỉ gốc kết thúc bằng /v1."},
	{LLMAnthropic, "Anthropic (Claude)", defaultAnthropicURL, "claude-sonnet-5-5",
		"Dùng API khóa của Anthropic. Địa chỉ mặc định là https://api.anthropic.com."},
}

// LLMSaveInput is an administrator's change. APIKey nil keeps the saved key; a value replaces it; ClearKey removes it.
type LLMSaveInput struct {
	Enabled  bool
	Provider string
	BaseURL  string
	Model    string
	APIKey   *string
	ClearKey bool
}

type llmRow struct {
	enabled    bool
	provider   string
	baseURL    string
	model      string
	ciphertext []byte
	hint       string
	updatedAt  *time.Time
}

func (s *LLMService) load(ctx context.Context) (llmRow, error) {
	row := llmRow{provider: LLMOpenAICompatible}
	var updated time.Time
	err := s.db.QueryRow(ctx, `SELECT enabled, provider, base_url, model, api_key_ciphertext, api_key_hint, updated_at FROM ai_llm_settings WHERE id = 1`).
		Scan(&row.enabled, &row.provider, &row.baseURL, &row.model, &row.ciphertext, &row.hint, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, nil
	}
	if err != nil {
		return row, err
	}
	row.updatedAt = &updated
	return row, nil
}

func needsKey(provider, baseURL string) bool {
	if provider == LLMAnthropic {
		return true
	}
	return !isLocalHost(hostOf(baseURL))
}

func hostOf(raw string) string {
	raw = strings.TrimPrefix(strings.TrimPrefix(raw, "https://"), "http://")
	if i := strings.IndexAny(raw, "/?#"); i >= 0 {
		raw = raw[:i]
	}
	if i := strings.LastIndex(raw, ":"); i >= 0 && !strings.Contains(raw[i:], "]") {
		raw = raw[:i]
	}
	return strings.Trim(raw, "[]")
}

func (s *LLMService) describe(row llmRow, admin bool) LLMSettings {
	keySet := len(row.ciphertext) > 0
	nk := needsKey(row.provider, row.baseURL)
	settings := LLMSettings{
		Enabled: row.enabled, Provider: row.provider, BaseURL: row.baseURL, Model: row.model,
		KeySet: keySet, NeedsKey: nk, EncryptionAvailable: len(s.key) == 32, UpdatedAt: row.updatedAt, Providers: llmProviders,
		Ready: row.enabled && row.model != "" && row.baseURL != "" && (keySet || !nk),
	}
	if admin && keySet {
		settings.KeyHint = row.hint
	}
	return settings
}

// Settings returns the saved connection. Only an administrator sees the last characters of the key.
func (s *LLMService) Settings(ctx context.Context, admin bool) (LLMSettings, error) {
	row, err := s.load(ctx)
	if err != nil {
		return LLMSettings{}, err
	}
	return s.describe(row, admin), nil
}

// Save validates and stores a change.
func (s *LLMService) Save(ctx context.Context, in LLMSaveInput, userID string) (LLMSettings, error) {
	row, err := s.load(ctx)
	if err != nil {
		return LLMSettings{}, err
	}
	if in.Provider != LLMOpenAICompatible && in.Provider != LLMAnthropic {
		return LLMSettings{}, ErrLLMInvalidSettings
	}
	baseURL := strings.TrimSpace(in.BaseURL)
	if baseURL == "" {
		for _, p := range llmProviders {
			if p.Key == in.Provider {
				baseURL = p.DefaultURL
			}
		}
	}
	baseURL, err = ValidateLLMBaseURL(baseURL, s.allowLocal)
	if err != nil {
		return LLMSettings{}, err
	}
	model := strings.TrimSpace(in.Model)
	if utf8.RuneCountInString(model) > 120 || strings.IndexFunc(model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return LLMSettings{}, ErrLLMInvalidSettings
	}
	if in.Enabled && model == "" {
		return LLMSettings{}, ErrLLMInvalidSettings
	}
	row.enabled, row.provider, row.baseURL, row.model = in.Enabled, in.Provider, baseURL, model
	switch {
	case in.ClearKey:
		row.ciphertext, row.hint = nil, ""
	case in.APIKey != nil:
		key := strings.TrimSpace(*in.APIKey)
		if key == "" || len(key) > 512 || strings.IndexFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return LLMSettings{}, ErrLLMInvalidSettings
		}
		if len(s.key) != 32 {
			return LLMSettings{}, ErrLLMEncryptionUnavailable
		}
		sealed, sealErr := sealLLMKey(s.key, key)
		if sealErr != nil {
			return LLMSettings{}, sealErr
		}
		hint := key
		if len(hint) > 4 {
			hint = hint[len(hint)-4:]
		}
		row.ciphertext, row.hint = sealed, hint
	}
	if in.Enabled && needsKey(row.provider, row.baseURL) && len(row.ciphertext) == 0 {
		return LLMSettings{}, ErrLLMNotConfigured
	}
	var user any
	if userID != "" {
		user = userID
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO ai_llm_settings (id, enabled, provider, base_url, model, api_key_ciphertext, api_key_hint, updated_by, updated_at)
		VALUES (1, $1, $2, $3, $4, $5, $6, $7::uuid, clock_timestamp())
		ON CONFLICT (id) DO UPDATE SET enabled = EXCLUDED.enabled, provider = EXCLUDED.provider, base_url = EXCLUDED.base_url,
			model = EXCLUDED.model, api_key_ciphertext = EXCLUDED.api_key_ciphertext, api_key_hint = EXCLUDED.api_key_hint,
			updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`,
		row.enabled, row.provider, row.baseURL, row.model, row.ciphertext, row.hint, user)
	if err != nil {
		return LLMSettings{}, err
	}
	return s.Settings(ctx, true)
}

// resolve returns the clear connection settings, or ErrLLMNotConfigured.
func (s *LLMService) resolve(ctx context.Context) (LLMConfig, error) {
	row, err := s.load(ctx)
	if err != nil {
		return LLMConfig{}, err
	}
	if !s.describe(row, false).Ready {
		return LLMConfig{}, ErrLLMNotConfigured
	}
	cfg := LLMConfig{Provider: row.provider, BaseURL: row.baseURL, Model: row.model}
	if len(row.ciphertext) > 0 {
		if cfg.APIKey, err = openLLMKey(s.key, row.ciphertext); err != nil {
			return LLMConfig{}, ErrLLMNotConfigured
		}
	}
	return cfg, nil
}

// TestResult is the answer to "does the connection work".
type TestResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Model     string `json:"model"`
	Reply     string `json:"reply"`
}

// Test sends a tiny request to the saved connection.
func (s *LLMService) Test(ctx context.Context, userID string) (TestResult, error) {
	cfg, err := s.resolve(ctx)
	if err != nil {
		return TestResult{}, err
	}
	started := s.now()
	text, err := s.complete(ctx, cfg, "You are a connection check. Reply with the single word OK.", "Reply with the single word OK.")
	s.audit(ctx, "test", userID, cfg, started, 30, err)
	if err != nil {
		return TestResult{}, err
	}
	return TestResult{OK: true, LatencyMS: s.now().Sub(started).Milliseconds(), Model: cfg.Model, Reply: truncateRunes(cleanLine(text, 80), 80)}, nil
}

// SuggestProduct drafts a product from a short note.
func (s *LLMService) SuggestProduct(ctx context.Context, request ProductRequest, userID string) (ProductSuggestion, error) {
	system, user, err := ProductPrompts(request)
	if err != nil {
		return ProductSuggestion{}, err
	}
	cfg, err := s.resolve(ctx)
	if err != nil {
		return ProductSuggestion{}, err
	}
	started := s.now()
	text, err := s.complete(ctx, cfg, system, user)
	if err == nil {
		var suggestion ProductSuggestion
		if suggestion, err = ParseProductSuggestion(text, request.MasterSKU); err == nil {
			if suggestion.Category == "" {
				suggestion.Category = cleanLine(request.Category, 100)
			}
			s.audit(ctx, "product", userID, cfg, started, utf8.RuneCountInString(request.Hint), nil)
			return suggestion, nil
		}
	}
	s.audit(ctx, "product", userID, cfg, started, utf8.RuneCountInString(request.Hint), err)
	return ProductSuggestion{}, err
}

// SuggestVariants proposes more variants for a product.
func (s *LLMService) SuggestVariants(ctx context.Context, request VariantRequest, userID string) (VariantSuggestions, error) {
	system, user, err := VariantPrompts(request)
	if err != nil {
		return VariantSuggestions{}, err
	}
	cfg, err := s.resolve(ctx)
	if err != nil {
		return VariantSuggestions{}, err
	}
	started := s.now()
	text, err := s.complete(ctx, cfg, system, user)
	if err == nil {
		var suggestions VariantSuggestions
		if suggestions, err = ParseVariantSuggestions(text, request.MasterSKU, request.Existing); err == nil {
			s.audit(ctx, "variants", userID, cfg, started, utf8.RuneCountInString(request.Hint)+utf8.RuneCountInString(request.ProductName), nil)
			return suggestions, nil
		}
	}
	s.audit(ctx, "variants", userID, cfg, started, utf8.RuneCountInString(request.Hint)+utf8.RuneCountInString(request.ProductName), err)
	return VariantSuggestions{}, err
}

// audit records one call. A failure to write the audit row must not hide the model's answer, so it is ignored.
func (s *LLMService) audit(ctx context.Context, kind, userID string, cfg LLMConfig, started time.Time, inputChars int, callErr error) {
	status, code := "ok", ""
	switch {
	case callErr == nil:
	case errors.Is(callErr, ErrLLMBadResponse):
		status, code = "rejected", "bad_response"
	case errors.Is(callErr, ErrLLMAuth):
		status, code = "failed", "auth"
	case errors.Is(callErr, ErrLLMRateLimited):
		status, code = "failed", "rate_limited"
	case errors.Is(callErr, context.DeadlineExceeded):
		status, code = "failed", "timeout"
	default:
		status, code = "failed", "unreachable"
	}
	var user any
	if userID != "" {
		user = userID
	}
	_, _ = s.db.Exec(context.WithoutCancel(ctx), `INSERT INTO ai_llm_requests (kind, requested_by, provider, model, status, error_code, input_chars, latency_ms)
		VALUES ($1, $2::uuid, $3, $4, $5, $6, $7, $8)`, kind, user, cfg.Provider, cfg.Model, status, code, inputChars, s.now().Sub(started).Milliseconds())
}
