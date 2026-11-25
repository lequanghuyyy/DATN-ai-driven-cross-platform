//go:build integration

package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func newLLMKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	return key
}

func strPtr(s string) *string { return &s }

func TestLLMSettingsStoreTheKeyEncryptedAndNeverReturnIt(t *testing.T) {
	d := fixture(t)
	ctx := context.Background()
	service := NewLLMService(d.Pool, newLLMKey(), false)

	initial, err := service.Settings(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Ready || initial.Enabled || !initial.EncryptionAvailable || len(initial.Providers) != 2 {
		t.Fatalf("a fresh install is not ready: %+v", initial)
	}

	// enabling without a key is refused for a hosted provider
	if _, err := service.Save(ctx, LLMSaveInput{Enabled: true, Provider: LLMOpenAICompatible, BaseURL: "https://api.openai.com/v1", Model: "gpt-x"}, ""); !errors.Is(err, ErrLLMNotConfigured) {
		t.Fatalf("hosted provider without a key: %v", err)
	}
	// a bad address, provider or model is refused
	for _, bad := range []LLMSaveInput{
		{Enabled: true, Provider: "other", BaseURL: "https://x.example", Model: "m", APIKey: strPtr("k")},
		{Enabled: true, Provider: LLMAnthropic, BaseURL: "http://x.example", Model: "m", APIKey: strPtr("k")},
		{Enabled: true, Provider: LLMAnthropic, BaseURL: "", Model: "", APIKey: strPtr("k")},
		{Enabled: false, Provider: LLMAnthropic, BaseURL: "", Model: "has space", APIKey: strPtr("k")},
		{Enabled: false, Provider: LLMAnthropic, BaseURL: "", Model: "m", APIKey: strPtr("two words")},
	} {
		if _, err := service.Save(ctx, bad, ""); err == nil {
			t.Errorf("%+v must be refused", bad)
		}
	}

	const secret = "sk-ant-THE-SECRET-1234"
	saved, err := service.Save(ctx, LLMSaveInput{Enabled: true, Provider: LLMAnthropic, BaseURL: "", Model: "claude-x", APIKey: strPtr(secret)}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Ready || !saved.KeySet || saved.KeyHint != "1234" || saved.BaseURL != "https://api.anthropic.com" {
		t.Fatalf("saved = %+v", saved)
	}
	if staff, _ := service.Settings(ctx, false); staff.KeyHint != "" || !staff.Ready {
		t.Fatalf("staff may learn that it is ready, but not see any part of the key: %+v", staff)
	}
	var stored []byte
	if err := d.Pool.QueryRow(ctx, `SELECT api_key_ciphertext FROM ai_llm_settings WHERE id = 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "SECRET") || len(stored) < 30 {
		t.Fatal("the key must be stored encrypted")
	}

	// changing the model keeps the saved key
	kept, err := service.Save(ctx, LLMSaveInput{Enabled: true, Provider: LLMAnthropic, BaseURL: "", Model: "claude-y"}, "")
	if err != nil || !kept.KeySet || kept.Model != "claude-y" {
		t.Fatalf("an update without a key must keep the key: %+v %v", kept, err)
	}
	cfg, err := service.resolve(ctx)
	if err != nil || cfg.APIKey != secret {
		t.Fatalf("the saved key must decrypt to what was typed: %v", err)
	}
	// clearing it makes the assistant not ready again
	if _, err := service.Save(ctx, LLMSaveInput{Enabled: true, Provider: LLMAnthropic, Model: "claude-y", ClearKey: true}, ""); !errors.Is(err, ErrLLMNotConfigured) {
		t.Fatalf("enabled without a key must be refused: %v", err)
	}
	off, err := service.Save(ctx, LLMSaveInput{Enabled: false, Provider: LLMAnthropic, Model: "claude-y", ClearKey: true}, "")
	if err != nil || off.KeySet || off.Ready {
		t.Fatalf("cleared: %+v %v", off, err)
	}
}

func TestLLMWithoutAnEncryptionKeyCannotStoreAKeyButAllowsALocalModel(t *testing.T) {
	d := fixture(t)
	ctx := context.Background()
	service := NewLLMService(d.Pool, nil, true)
	if _, err := service.Save(ctx, LLMSaveInput{Enabled: true, Provider: LLMOpenAICompatible, BaseURL: "https://api.openai.com/v1", Model: "m", APIKey: strPtr("k")}, ""); !errors.Is(err, ErrLLMEncryptionUnavailable) {
		t.Fatalf("no server key, no stored API key: %v", err)
	}
	local, err := service.Save(ctx, LLMSaveInput{Enabled: true, Provider: LLMOpenAICompatible, BaseURL: "http://localhost:11434/v1", Model: "llama3"}, "")
	if err != nil || !local.Ready || local.NeedsKey {
		t.Fatalf("a model on this machine needs no key: %+v %v", local, err)
	}
}

func TestLLMSuggestionsAreAuditedAndNeverWriteTheCatalogue(t *testing.T) {
	d := fixture(t)
	ctx := context.Background()
	calls := 0
	reply := `{"name":"Áo thun","master_sku":"TEE","category":"Áo","variants":[{"color":"Đen","size":"M","price_minor":99000}]}`
	service := NewLLMService(d.Pool, newLLMKey(), false).WithCompleter(func(_ context.Context, cfg LLMConfig, system, user string) (string, error) {
		calls++
		if cfg.APIKey != "KEY-1234" || cfg.Model != "m1" {
			t.Errorf("the saved connection must reach the client: %+v", cfg)
		}
		return reply, nil
	})

	if _, err := service.SuggestProduct(ctx, ProductRequest{Hint: "áo thun cotton"}, ""); !errors.Is(err, ErrLLMNotConfigured) || calls != 0 {
		t.Fatalf("before setup nothing may be called: %v calls=%d", err, calls)
	}
	if _, err := service.Save(ctx, LLMSaveInput{Enabled: true, Provider: LLMOpenAICompatible, BaseURL: "https://api.openai.com/v1", Model: "m1", APIKey: strPtr("KEY-1234")}, ""); err != nil {
		t.Fatal(err)
	}
	productsBefore := count(t, d, `SELECT count(*) FROM products`)
	variantsBefore := count(t, d, `SELECT count(*) FROM product_variants`)
	balancesBefore := balances(t, d)

	got, err := service.SuggestProduct(ctx, ProductRequest{Hint: "áo thun cotton"}, "")
	if err != nil || got.Name != "Áo thun" || got.MasterSKU != "TEE" || len(got.Variants) != 1 || got.Variants[0].SKU != "TEE-DEN-M" {
		t.Fatalf("suggestion = %+v err %v", got, err)
	}
	if _, err := service.SuggestProduct(ctx, ProductRequest{Hint: "x"}, ""); !errors.Is(err, ErrLLMInput) {
		t.Fatalf("a too-short note is refused before any call: %v", err)
	}
	reply = "xin lỗi"
	if _, err := service.SuggestProduct(ctx, ProductRequest{Hint: "áo thun cotton"}, ""); !errors.Is(err, ErrLLMBadResponse) {
		t.Fatalf("unusable answer: %v", err)
	}
	reply = `{"variants":[{"color":"Xanh","size":"L"}]}`
	more, err := service.SuggestVariants(ctx, VariantRequest{ProductName: "Áo thun", MasterSKU: "TEE"}, "")
	if err != nil || len(more.Variants) != 1 || more.Variants[0].SKU != "TEE-XANH-L" {
		t.Fatalf("variants = %+v err %v", more, err)
	}

	if n := count(t, d, `SELECT count(*) FROM ai_llm_requests WHERE status = 'ok'`); n != 2 {
		t.Errorf("two successful calls must be audited, found %d", n)
	}
	if n := count(t, d, `SELECT count(*) FROM ai_llm_requests WHERE status = 'rejected' AND error_code = 'bad_response'`); n != 1 {
		t.Errorf("the unusable answer must be audited, found %d", n)
	}
	if count(t, d, `SELECT count(*) FROM products`) != productsBefore || count(t, d, `SELECT count(*) FROM product_variants`) != variantsBefore || balances(t, d) != balancesBefore {
		t.Fatal("a suggestion must not create a product or variant or change stock")
	}
}
