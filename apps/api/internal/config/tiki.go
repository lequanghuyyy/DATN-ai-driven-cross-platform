package config

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
)

// TikiConfig is server-only; never serialize this value.
type TikiConfig struct {
	Enabled, OrderImportEnabled, WriteEnabled, ProductWriteEnabled, InventoryWriteEnabled, OrderWriteEnabled bool
	QueueConsumeEnabled                                                                                      bool
	PriceWriteEnabled                                                                                        bool
	ClientID, ClientSecret, ExpectedSellerID                                                                 string
	TokenEncryptionKey                                                                                       []byte
	MediaPublicURL                                                                                           string
}

func parseTikiConfig(get func(string) string) (TikiConfig, error) {
	c := TikiConfig{ClientID: strings.TrimSpace(get("TIKI_CLIENT_ID")), ClientSecret: strings.TrimSpace(get("TIKI_CLIENT_SECRET")), ExpectedSellerID: strings.TrimSpace(get("TIKI_EXPECTED_SELLER_ID"))}
	c.MediaPublicURL = strings.TrimSpace(get("TIKI_MEDIA_PUBLIC_URL"))
	if c.MediaPublicURL == "" {
		c.MediaPublicURL = strings.TrimSpace(get("SHOPIFY_WEBHOOK_PUBLIC_URL"))
	}
	if c.MediaPublicURL != "" && !validPublicHTTPSURL(c.MediaPublicURL) {
		return c, fmt.Errorf("TIKI_MEDIA_PUBLIC_URL must be a public HTTPS URL")
	}
	for _, flag := range []struct {
		name   string
		target *bool
	}{
		{"TIKI_ENABLED", &c.Enabled}, {"TIKI_ORDER_IMPORT_ENABLED", &c.OrderImportEnabled},
		{"TIKI_QUEUE_CONSUME_ENABLED", &c.QueueConsumeEnabled},
		{"TIKI_PRICE_WRITE_ENABLED", &c.PriceWriteEnabled},
		{"TIKI_WRITE_ENABLED", &c.WriteEnabled}, {"TIKI_PRODUCT_WRITE_ENABLED", &c.ProductWriteEnabled},
		{"TIKI_INVENTORY_WRITE_ENABLED", &c.InventoryWriteEnabled}, {"TIKI_ORDER_WRITE_ENABLED", &c.OrderWriteEnabled},
	} {
		v := strings.TrimSpace(get(flag.name))
		if v == "" {
			v = "false"
		}
		parsed, err := parseBool(v)
		if err != nil {
			return c, fmt.Errorf("%s must be true or false", flag.name)
		}
		*flag.target = parsed
	}
	if key := strings.TrimSpace(get("TIKI_TOKEN_ENCRYPTION_KEY")); key != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(key)
		if err != nil || len(decoded) != 32 {
			return c, fmt.Errorf("TIKI_TOKEN_ENCRYPTION_KEY must be a base64url encoded 32-byte key")
		}
		c.TokenEncryptionKey = decoded
	}
	if c.Enabled && (!regexp.MustCompile(`^[1-9][0-9]{0,31}$`).MatchString(c.ExpectedSellerID) ||
		c.ClientID == "" || strings.ContainsAny(c.ClientID, ":\r\n") || c.ClientSecret == "" || len(c.TokenEncryptionKey) != 32) {
		return c, fmt.Errorf("TIKI_ENABLED requires client credentials, a numeric expected seller ID and a 32-byte encryption key; app must use client_secret_basic")
	}
	if c.WriteEnabled && !c.Enabled || c.OrderImportEnabled && !c.Enabled ||
		(c.ProductWriteEnabled || c.InventoryWriteEnabled || c.OrderWriteEnabled || c.PriceWriteEnabled) && !c.WriteEnabled {
		return c, fmt.Errorf("Tiki write flags require TIKI_ENABLED and TIKI_WRITE_ENABLED; order import requires TIKI_ENABLED")
	}
	if c.QueueConsumeEnabled && !c.OrderImportEnabled {
		return c, fmt.Errorf("TIKI_QUEUE_CONSUME_ENABLED requires TIKI_ORDER_IMPORT_ENABLED and explicit per-queue approval")
	}
	if c.WriteEnabled && !c.PriceWriteEnabled && !c.ProductWriteEnabled && !c.InventoryWriteEnabled && !c.OrderWriteEnabled {
		return c, fmt.Errorf("TIKI_WRITE_ENABLED requires a separately enabled write operation")
	}
	if c.OrderWriteEnabled {
		return c, fmt.Errorf("Tiki order writes remain unavailable")
	}
	if c.InventoryWriteEnabled && (!c.OrderImportEnabled || !c.QueueConsumeEnabled) {
		return c, fmt.Errorf("Tiki inventory writes require order import and queue consumption; each queue and warehouse still require approval")
	}
	return c, nil
}
