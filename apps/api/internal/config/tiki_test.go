package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestTikiConfigDefaultDisabledAndServerOnly(t *testing.T) {
	c, err := parseTikiConfig(func(string) string { return "" })
	if err != nil || c.Enabled || c.WriteEnabled || c.OrderImportEnabled || c.QueueConsumeEnabled {
		t.Fatalf("defaults not closed: %v", err)
	}
}
func TestTikiConfigValidation(t *testing.T) {
	base := map[string]string{"TIKI_ENABLED": "true", "TIKI_CLIENT_ID": "123", "TIKI_CLIENT_SECRET": "server-secret", "TIKI_EXPECTED_SELLER_ID": "5678", "TIKI_TOKEN_ENCRYPTION_KEY": base64.RawURLEncoding.EncodeToString(make([]byte, 32))}
	if _, err := parseTikiConfig(func(k string) string { return base[k] }); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct{ key, value string }{
		{"TIKI_TOKEN_ENCRYPTION_KEY", "bad"}, {"TIKI_EXPECTED_SELLER_ID", "S5678"}, {"TIKI_CLIENT_ID", "bad:id"}, {"TIKI_CLIENT_SECRET", ""},
		{"TIKI_ENABLED", "invalid"}, {"TIKI_QUEUE_CONSUME_ENABLED", "true"}, {"TIKI_WRITE_ENABLED", "true"}, {"TIKI_INVENTORY_WRITE_ENABLED", "true"},
	} {
		t.Run(entry.key, func(t *testing.T) {
			get := func(k string) string {
				if k == entry.key {
					return entry.value
				}
				return base[k]
			}
			if _, err := parseTikiConfig(get); err == nil {
				t.Fatal("unsafe config accepted")
			} else if strings.Contains(err.Error(), "server-secret") {
				t.Fatal("secret leaked")
			}
		})
	}
}

func TestTikiOrderImportIsIndependentAndQueueConsumptionIsExplicit(t *testing.T) {
	values := map[string]string{"TIKI_ENABLED": "true", "TIKI_CLIENT_ID": "fixture", "TIKI_CLIENT_SECRET": "server-secret",
		"TIKI_EXPECTED_SELLER_ID": "5678", "TIKI_TOKEN_ENCRYPTION_KEY": base64.RawURLEncoding.EncodeToString(make([]byte, 32)),
		"TIKI_ORDER_IMPORT_ENABLED": "true"}
	cfg, err := parseTikiConfig(func(k string) string { return values[k] })
	if err != nil || !cfg.OrderImportEnabled || cfg.QueueConsumeEnabled || cfg.WriteEnabled {
		t.Fatalf("incorrect intake gates: %v", err)
	}
	values["TIKI_QUEUE_CONSUME_ENABLED"] = "true"
	if _, err = parseTikiConfig(func(k string) string { return values[k] }); err != nil {
		t.Fatal(err)
	}
}

func TestTikiPriceWriteRequiresSeparateOptIn(t *testing.T) {
	values := map[string]string{"TIKI_ENABLED": "true", "TIKI_CLIENT_ID": "fixture", "TIKI_CLIENT_SECRET": "fixture",
		"TIKI_EXPECTED_SELLER_ID": "5678", "TIKI_TOKEN_ENCRYPTION_KEY": base64.RawURLEncoding.EncodeToString(make([]byte, 32)), "TIKI_PRICE_WRITE_ENABLED": "true"}
	if _, err := parseTikiConfig(func(k string) string { return values[k] }); err == nil {
		t.Fatal("price write bypassed global gate")
	}
	values["TIKI_WRITE_ENABLED"] = "true"
	if cfg, err := parseTikiConfig(func(k string) string { return values[k] }); err != nil || !cfg.PriceWriteEnabled {
		t.Fatalf("price-only opt-in refused: %v", err)
	}
	for _, flag := range []string{"TIKI_INVENTORY_WRITE_ENABLED", "TIKI_ORDER_WRITE_ENABLED"} {
		values[flag] = "true"
		if _, err := parseTikiConfig(func(k string) string { return values[k] }); err == nil {
			t.Fatal("unimplemented write enabled")
		}
		delete(values, flag)
	}
}

func TestTikiImplementedWritesRequireIndependentGates(t *testing.T) {
	values := map[string]string{"TIKI_ENABLED": "true", "TIKI_WRITE_ENABLED": "true", "TIKI_PRODUCT_WRITE_ENABLED": "true", "TIKI_CLIENT_ID": "fixture", "TIKI_CLIENT_SECRET": "fixture", "TIKI_EXPECTED_SELLER_ID": "5678", "TIKI_TOKEN_ENCRYPTION_KEY": base64.RawURLEncoding.EncodeToString(make([]byte, 32))}
	if _, err := parseTikiConfig(func(k string) string { return values[k] }); err != nil {
		t.Fatal(err)
	}
	values["TIKI_INVENTORY_WRITE_ENABLED"] = "true"
	if _, err := parseTikiConfig(func(k string) string { return values[k] }); err == nil {
		t.Fatal("inventory without intake accepted")
	}
	values["TIKI_ORDER_IMPORT_ENABLED"] = "true"
	values["TIKI_QUEUE_CONSUME_ENABLED"] = "true"
	if _, err := parseTikiConfig(func(k string) string { return values[k] }); err != nil {
		t.Fatal(err)
	}
}
