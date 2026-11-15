package config

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestDefaultsAndPasswordEscaping(t *testing.T) {
	password := "local:p@ss/word?"
	c, err := From(func(k string) string {
		if k == "DB_PASSWORD" {
			return password
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(c.DatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := u.User.Password()
	if got != password || c.DBMaxConns != 10 || c.DBPort != 5432 || c.Ebay.Enabled || c.Ebay.Environment != "sandbox" || c.Ebay.InventoryWriteEnabled || c.Ebay.ProductPublishEnabled || c.Ebay.OrderWriteEnabled || c.WooCommerce.Enabled || c.WooCommerce.ProductWriteEnabled || c.WooCommerce.InventoryWriteEnabled || c.WooCommerce.OrderWriteEnabled {
		t.Fatalf("incorrect config or password escaping")
	}
}

func TestWooCommerceDevelopmentConfigRequiresServerSecretsAndSafeHTTPHost(t *testing.T) {
	values := map[string]string{
		"DB_PASSWORD":                            "local-password",
		"WOOCOMMERCE_ENABLED":                    "true",
		"WOOCOMMERCE_BASE_URL":                   "http://wordpress",
		"WOOCOMMERCE_CONSUMER_KEY":               "ck_private_test",
		"WOOCOMMERCE_CONSUMER_SECRET":            "cs_private_test",
		"WOOCOMMERCE_WEBHOOK_SECRET":             "webhook_private_test",
		"WOOCOMMERCE_CALLBACK_URL":               "http://api:8080/api/v1/webhooks/woocommerce",
		"WOOCOMMERCE_DEVELOPMENT_HOST_ALLOWLIST": "wordpress",
	}
	load := func(overrides map[string]string) (Config, error) {
		copy := make(map[string]string, len(values)+len(overrides))
		for key, value := range values {
			copy[key] = value
		}
		for key, value := range overrides {
			copy[key] = value
		}
		return From(func(key string) string { return copy[key] })
	}
	configured, err := load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !configured.WooCommerce.Enabled || configured.WooCommerce.BaseURL != "http://wordpress" || configured.WooCommerce.ProductWriteEnabled || configured.WooCommerce.InventoryWriteEnabled || configured.WooCommerce.OrderWriteEnabled {
		t.Fatalf("unexpected WooCommerce config: %+v", configured.WooCommerce)
	}
	productWrites, err := load(map[string]string{"WOOCOMMERCE_PRODUCT_WRITE_ENABLED": "true"})
	if err != nil || !productWrites.WooCommerce.ProductWriteEnabled {
		t.Fatalf("verified development WooCommerce product writes were not enabled: config=%+v err=%v", productWrites.WooCommerce, err)
	}
	orderWrites, err := load(map[string]string{"WOOCOMMERCE_ORDER_WRITE_ENABLED": "true"})
	if err != nil || !orderWrites.WooCommerce.OrderWriteEnabled {
		t.Fatalf("development WooCommerce order lifecycle writes were not enabled: config=%+v err=%v", orderWrites.WooCommerce, err)
	}
	for _, key := range []string{"WOOCOMMERCE_BASE_URL", "WOOCOMMERCE_CONSUMER_KEY", "WOOCOMMERCE_CONSUMER_SECRET", "WOOCOMMERCE_WEBHOOK_SECRET", "WOOCOMMERCE_CALLBACK_URL"} {
		if _, err := load(map[string]string{key: ""}); err == nil {
			t.Errorf("missing %s was accepted", key)
		}
	}
	for _, overrides := range []map[string]string{
		{"WOOCOMMERCE_BASE_URL": "http://attacker.invalid"},
		{"WOOCOMMERCE_BASE_URL": "http://wordpress/private"},
		{"WOOCOMMERCE_BASE_URL": "http://user:password@wordpress"},
		{"WOOCOMMERCE_BASE_URL": "http://wordpress?target=metadata"},
		{"WOOCOMMERCE_CALLBACK_URL": "http://attacker.invalid/callback"},
		{"WOOCOMMERCE_ORDER_WRITE_ENABLED": "true", "WOOCOMMERCE_ENABLED": "false"},
		{"WOOCOMMERCE_ORDER_WRITE_ENABLED": "true", "APP_ENV": "production"},
		{"APP_ENV": "production"},
		{"WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL": "http://attacker.invalid"},
		{"WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL": "https://wordpress"},
		{"WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL": "http://wordpress/path"},
		{"WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL": "http://wordpress", "APP_ENV": "production"},
	} {
		if _, err := load(overrides); err == nil {
			t.Errorf("unsafe WooCommerce config %v was accepted", overrides)
		}
	}
	if _, err := From(func(key string) string {
		if key == "DB_PASSWORD" {
			return "local-password"
		}
		if key == "WOOCOMMERCE_PRODUCT_WRITE_ENABLED" {
			return "true"
		}
		return ""
	}); err == nil {
		t.Fatal("WooCommerce product writes were accepted while the connector was disabled")
	}
	production := map[string]string{}
	for key, value := range values {
		production[key] = value
	}
	production["APP_ENV"] = "production"
	production["WOOCOMMERCE_BASE_URL"] = "https://store.example.com"
	production["WOOCOMMERCE_CALLBACK_URL"] = "https://api.example.com/api/v1/webhooks/woocommerce"
	production["WOOCOMMERCE_PRODUCT_WRITE_ENABLED"] = "true"
	if _, err := From(func(key string) string { return production[key] }); err == nil {
		t.Fatal("WooCommerce product writes were accepted in production")
	}
	canonical, err := load(map[string]string{
		"WOOCOMMERCE_BASE_URL":                 "http://localhost:8090",
		"WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL": "http://wordpress",
	})
	if err != nil || canonical.WooCommerce.BaseURL != "http://localhost:8090" || canonical.WooCommerce.DevelopmentInternalURL != "http://wordpress" {
		t.Fatalf("canonical browser URL with allowlisted Docker target rejected: config=%+v err=%v", canonical.WooCommerce, err)
	}
	if _, err := load(map[string]string{"WOOCOMMERCE_CONSUMER_SECRET": ""}); err == nil || strings.Contains(err.Error(), "cs_private_test") || strings.Contains(err.Error(), "webhook_private_test") {
		t.Fatalf("missing-secret error leaked configured secrets: %v", err)
	}
}

func TestEbaySandboxConfigRequiresCredentialsRunameAndEncryptionKey(t *testing.T) {
	valid := map[string]string{
		"DB_PASSWORD":               "local-password",
		"EBAY_ENABLED":              "true",
		"EBAY_ENVIRONMENT":          "sandbox",
		"EBAY_CLIENT_ID":            "sandbox-client",
		"EBAY_CLIENT_SECRET":        "sandbox-secret",
		"EBAY_REDIRECT_URI":         "Issued-RuName-Value",
		"EBAY_MARKETPLACE_ID":       "EBAY_US",
		"EBAY_TOKEN_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}
	configFrom := func(values map[string]string) (Config, error) {
		return From(func(key string) string { return values[key] })
	}
	c, err := configFrom(valid)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Ebay.Enabled || c.Ebay.Environment != "sandbox" || c.Ebay.MarketplaceID != "EBAY_US" || len(c.Ebay.TokenEncryptionKey) != 32 {
		t.Fatalf("unexpected eBay configuration: enabled=%v environment=%q marketplace=%q key_length=%d", c.Ebay.Enabled, c.Ebay.Environment, c.Ebay.MarketplaceID, len(c.Ebay.TokenEncryptionKey))
	}
	for _, key := range []string{"EBAY_CLIENT_ID", "EBAY_CLIENT_SECRET", "EBAY_REDIRECT_URI", "EBAY_TOKEN_ENCRYPTION_KEY"} {
		values := map[string]string{}
		for k, value := range valid {
			values[k] = value
		}
		values[key] = ""
		if _, err := configFrom(values); err == nil {
			t.Errorf("missing %s was accepted", key)
		}
	}
	invalid := []map[string]string{
		{"APP_ENV": "production"},
		{"EBAY_ENVIRONMENT": "production"},
		{"APP_ENV": "production", "EBAY_INVENTORY_WRITE_ENABLED": "true"},
		{"APP_ENV": "production", "EBAY_PRODUCT_PUBLISH_ENABLED": "true"},
		{"APP_ENV": "production", "EBAY_ORDER_WRITE_ENABLED": "true"},
		{"EBAY_TOKEN_ENCRYPTION_KEY": "not-a-key"},
		{"EBAY_MARKETPLACE_ID": "https://api.ebay.com"},
	}
	for _, overrides := range invalid {
		values := map[string]string{}
		for k, value := range valid {
			values[k] = value
		}
		for k, value := range overrides {
			values[k] = value
		}
		if _, err := configFrom(values); err == nil {
			t.Errorf("invalid eBay configuration %v was accepted", overrides)
		}
	}
	writeEnabled := map[string]string{}
	for key, value := range valid {
		writeEnabled[key] = value
	}
	writeEnabled["EBAY_INVENTORY_WRITE_ENABLED"] = "true"
	writeConfig, err := configFrom(writeEnabled)
	if err != nil || !writeConfig.Ebay.InventoryWriteEnabled || writeConfig.Ebay.ProductPublishEnabled || writeConfig.Ebay.OrderWriteEnabled {
		t.Fatalf("Sandbox inventory writes should be opt-in and independent: config=%+v err=%v", writeConfig.Ebay, err)
	}
	productWrites := map[string]string{}
	for k, value := range valid {
		productWrites[k] = value
	}
	productWrites["EBAY_PRODUCT_PUBLISH_ENABLED"] = "true"
	productConfig, err := configFrom(productWrites)
	if err != nil || !productConfig.Ebay.ProductPublishEnabled {
		t.Fatalf("Sandbox product publishing should be opt-in when the connector is configured: config=%+v err=%v", productConfig.Ebay, err)
	}
	orderWrites := map[string]string{}
	for key, value := range valid {
		orderWrites[key] = value
	}
	orderWrites["EBAY_ORDER_WRITE_ENABLED"] = "true"
	orderConfig, err := configFrom(orderWrites)
	if err != nil || !orderConfig.Ebay.OrderWriteEnabled || orderConfig.Ebay.InventoryWriteEnabled || orderConfig.Ebay.ProductPublishEnabled {
		t.Fatalf("Sandbox shipment writes should be independently opt-in: config=%+v err=%v", orderConfig.Ebay, err)
	}
	disabledOrderWrites := map[string]string{}
	for key, value := range valid {
		disabledOrderWrites[key] = value
	}
	disabledOrderWrites["EBAY_ENABLED"] = "false"
	disabledOrderWrites["EBAY_ORDER_WRITE_ENABLED"] = "true"
	if _, err := configFrom(disabledOrderWrites); err == nil {
		t.Fatal("shipment writes must require the eBay connector to be enabled")
	}
	productWrites["EBAY_ENABLED"] = "false"
	if _, err := configFrom(productWrites); err == nil {
		t.Fatal("product publishing must require the eBay connector to be enabled")
	}
}
func TestRejectInvalidConfig(t *testing.T) {
	cases := []struct{ name, key, value string }{
		{"missing password", "DB_PASSWORD", ""}, {"bad port", "DB_PORT", "65536"}, {"zero port", "DB_PORT", "0"},
		{"bad pool", "DB_MAX_CONNS", "-1"}, {"too large pool", "DB_MAX_CONNS", "101"},
		{"bad timeout", "DB_TIMEOUT", "0s"}, {"bad address", "HTTP_ADDR", "oops"},
		{"bad http port", "HTTP_ADDR", "127.0.0.1:0"}, {"bad ssl", "DB_SSLMODE", "trust"},
		{"wildcard origin", "WEB_ORIGINS", "*"}, {"origin path", "WEB_ORIGINS", "https://example.com/path"},
		{"origin credentials", "WEB_ORIGINS", "https://user:pass@example.com"},
		{"null origin", "WEB_ORIGINS", "null"}, {"bad webview origin", "WEBVIEW_ORIGINS", "https://mobile.example"},
		{"production tls", "APP_ENV", "production"}, {"unknown env", "APP_ENV", "staging-typo"},
		{"unparseable retention", "REPLAY_RETENTION", "thirty days"}, {"negative retention", "REPLAY_RETENTION", "-1h"},
		{"retention over a year", "REPLAY_RETENTION", "8761h"}, {"retention under a day", "REPLAY_RETENTION", "6h"},
		{"retention just under a day", "REPLAY_RETENTION", "23h59m"},
		{"unparseable prune interval", "PRUNE_INTERVAL", "hourly"}, {"negative prune interval", "PRUNE_INTERVAL", "-1h"},
		{"prune interval over a day", "PRUNE_INTERVAL", "25h"}, {"zero prune batch", "PRUNE_BATCH", "0"},
		{"negative prune batch", "PRUNE_BATCH", "-1"}, {"prune batch over cap", "PRUNE_BATCH", "10001"},
		{"short auth ttl", "AUTH_SESSION_TTL", "4m"}, {"long auth ttl", "AUTH_SESSION_TTL", "721h"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := From(func(k string) string {
				if k == tc.key {
					return tc.value
				}
				if k == "DB_PASSWORD" {
					return "sensitive-example"
				}
				return ""
			})
			if err == nil {
				t.Fatal("expected rejection")
			}
			if strings.Contains(err.Error(), "sensitive-example") {
				t.Fatal("credential leaked")
			}
		})
	}
}

// TestRetentionDefaultsAreLong pins the shipped defaults, because the safety argument for
// pruning at all rests on them: 30 days is what makes a client retry land inside the replay
// window, and pruning is on by default in EVERY environment.
func TestRetentionDefaultsAreLong(t *testing.T) {
	c, err := From(func(k string) string {
		if k == "DB_PASSWORD" {
			return "sensitive-example"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.ReplayRetention != 30*24*time.Hour {
		t.Fatalf("retention default is %v, want 720h", c.ReplayRetention)
	}
	if c.PruneInterval != time.Hour {
		t.Fatalf("prune interval default is %v, want 1h", c.PruneInterval)
	}
	if c.PruneBatch != 500 {
		t.Fatalf("prune batch default is %d, want 500", c.PruneBatch)
	}
}

// TestRetentionAcceptsTheFloorItselfAndZero checks the two boundary values the rejection
// table cannot express. 24h is the shortest window that is safe, so it must be accepted
// rather than caught by a < instead of a <= — an off-by-one there would refuse the safest
// configuration an operator can choose. 0 disables pruning and must stay legal: a one-shot
// tool pointed at a database being inspected has to be able to say "do not touch this".
func TestRetentionAcceptsTheFloorItselfAndZero(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        time.Duration
	}{
		{"exactly the floor", "24h", 24 * time.Hour},
		{"disabled", "0", 0},
		{"one year", "8760h", 365 * 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := From(func(k string) string {
				switch k {
				case "DB_PASSWORD":
					return "sensitive-example"
				case "REPLAY_RETENTION":
					return tc.value
				}
				return ""
			})
			if err != nil {
				t.Fatalf("%s must be accepted: %v", tc.value, err)
			}
			if c.ReplayRetention != tc.want {
				t.Fatalf("retention is %v, want %v", c.ReplayRetention, tc.want)
			}
		})
	}
}

// TestShortRetentionIsRejectedByTheFloorAndNotByParsing pins WHY a short window is refused.
// A regression that made "6h" fail in ParseDuration rather than in the floor check would
// still pass the rejection table above, and would silently restore the ability to configure
// the one setting that produces silent double-sells.
func TestShortRetentionIsRejectedByTheFloorAndNotByParsing(t *testing.T) {
	_, err := From(func(k string) string {
		switch k {
		case "DB_PASSWORD":
			return "sensitive-example"
		case "REPLAY_RETENTION":
			return "6h"
		}
		return ""
	})
	if err == nil {
		t.Fatal("a six-hour replay window must not start")
	}
	if !strings.Contains(err.Error(), "24h") {
		t.Fatalf("the refusal does not name the floor, so an operator cannot fix it: %v", err)
	}
}

func TestInventorySyncModeAndAllocationConfig(t *testing.T) {
	c, err := From(func(k string) string {
		switch k {
		case "DB_PASSWORD":
			return "sensitive-example"
		case "INVENTORY_SYNC_MODE":
			return "polling"
		case "POLL_INTERVAL":
			return "5s"
		case "INVENTORY_ALLOCATION_WEIGHTS":
			return "shopee=35,tiktok=25,pos-web=20"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.InventorySyncMode != "polling" || c.PollInterval != 5*time.Second ||
		c.AllocationWeights["shopee"] != 35 || c.AllocationWeights["tiktok"] != 25 || c.AllocationWeights["pos-web"] != 20 {
		t.Fatalf("unexpected polling config: %+v", c)
	}
}

func TestReconciliationConfigIsIndependentAndValidated(t *testing.T) {
	c, err := From(func(k string) string {
		switch k {
		case "DB_PASSWORD":
			return "sensitive-example"
		case "INVENTORY_SYNC_MODE":
			return "disabled"
		case "RECONCILIATION_ENABLED":
			return "true"
		case "RECONCILIATION_INTERVAL":
			return "45s"
		case "RECONCILIATION_BATCH_SIZE":
			return "12"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.InventorySyncMode != "disabled" || !c.ReconciliationEnabled || c.ReconciliationInterval != 45*time.Second || c.ReconciliationBatch != 12 {
		t.Fatalf("reconciliation was not configured independently: %+v", c)
	}
	for _, tc := range []struct{ key, value string }{{"RECONCILIATION_ENABLED", "sometimes"}, {"RECONCILIATION_INTERVAL", "0s"}, {"RECONCILIATION_BATCH_SIZE", "0"}} {
		_, err := From(func(k string) string {
			if k == "DB_PASSWORD" {
				return "sensitive-example"
			}
			if k == tc.key {
				return tc.value
			}
			if k == "RECONCILIATION_ENABLED" {
				return "true"
			}
			return ""
		})
		if err == nil {
			t.Fatalf("accepted %s=%q", tc.key, tc.value)
		}
	}
}

func TestInvalidInventorySyncConfigIsRejected(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{key: "INVENTORY_SYNC_MODE", value: "both"},
		{key: "POLL_INTERVAL", value: "-1s"},
		{key: "INVENTORY_ALLOCATION_WEIGHTS", value: "shopee=0"},
		{key: "INVENTORY_ALLOCATION_WEIGHTS", value: "Shopee=35"},
		{key: "INVENTORY_ALLOCATION_WEIGHTS", value: "shopee=1,shopee=2"},
	} {
		_, err := From(func(k string) string {
			if k == "DB_PASSWORD" {
				return "sensitive-example"
			}
			if k == tc.key {
				return tc.value
			}
			return ""
		})
		if err == nil {
			t.Fatalf("accepted %s=%q", tc.key, tc.value)
		}
	}
	_, err := From(func(k string) string {
		switch k {
		case "DB_PASSWORD":
			return "sensitive-example"
		case "INVENTORY_SYNC_MODE":
			return "polling"
		case "POLL_INTERVAL":
			return "0"
		}
		return ""
	})
	if err == nil {
		t.Fatal("polling mode accepted a disabled interval")
	}
}

func TestShopifyConfigIsOptInAndValidated(t *testing.T) {
	base := map[string]string{"DB_PASSWORD": "db-secret"}
	read := func(overrides map[string]string) func(string) string {
		return func(k string) string {
			if value, ok := overrides[k]; ok {
				return value
			}
			return base[k]
		}
	}
	defaults, err := From(read(nil))
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Shopify.Enabled || defaults.Shopify.WriteEnabled || defaults.Shopify.ProductWriteEnabled ||
		defaults.Shopify.PublicationWriteEnabled || defaults.Shopify.InventoryActivationEnabled || defaults.Shopify.APIVersion != "2026-10" {
		t.Fatalf("unexpected Shopify defaults: %+v", defaults.Shopify)
	}
	valid, err := From(read(map[string]string{
		"SHOPIFY_ENABLED": "true", "SHOPIFY_SHOP_DOMAIN": "octoflow-dev.myshopify.com",
		"SHOPIFY_CLIENT_ID": "app-id", "SHOPIFY_CLIENT_SECRET": "app-secret",
		"SHOPIFY_WRITE_ENABLED": "true", "SHOPIFY_PRODUCT_WRITE_ENABLED": "true", "SHOPIFY_LOCATION_GID": "gid://shopify/Location/123",
		"SHOPIFY_PUBLICATION_WRITE_ENABLED": "true", "SHOPIFY_INVENTORY_ACTIVATION_ENABLED": "true",
		"SHOPIFY_WEBHOOK_PUBLIC_URL": "https://example-tunnel.trycloudflare.com/api/v1/webhooks/shopify",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !valid.Shopify.Enabled || !valid.Shopify.WriteEnabled || !valid.Shopify.ProductWriteEnabled ||
		!valid.Shopify.PublicationWriteEnabled || !valid.Shopify.InventoryActivationEnabled || valid.Shopify.ShopDomain != "octoflow-dev.myshopify.com" {
		t.Fatalf("Shopify configuration was not loaded: %+v", valid.Shopify)
	}

	for _, tc := range []struct {
		name string
		env  map[string]string
	}{
		{"missing credentials", map[string]string{"SHOPIFY_ENABLED": "true", "SHOPIFY_SHOP_DOMAIN": "octoflow-dev.myshopify.com"}},
		{"invalid domain", map[string]string{"SHOPIFY_SHOP_DOMAIN": "https://octoflow-dev.myshopify.com/path"}},
		{"non-shop domain", map[string]string{"SHOPIFY_SHOP_DOMAIN": "shop.example.com"}},
		{"invalid api version", map[string]string{"SHOPIFY_API_VERSION": "latest"}},
		{"write needs connector", map[string]string{"SHOPIFY_WRITE_ENABLED": "true"}},
		{"product write needs connector", map[string]string{"SHOPIFY_PRODUCT_WRITE_ENABLED": "true"}},
		{"publication write needs product write", map[string]string{"SHOPIFY_ENABLED": "true", "SHOPIFY_SHOP_DOMAIN": "octoflow-dev.myshopify.com", "SHOPIFY_CLIENT_ID": "id", "SHOPIFY_CLIENT_SECRET": "secret", "SHOPIFY_PUBLICATION_WRITE_ENABLED": "true"}},
		{"inventory activation needs stock writes", map[string]string{"SHOPIFY_ENABLED": "true", "SHOPIFY_SHOP_DOMAIN": "octoflow-dev.myshopify.com", "SHOPIFY_CLIENT_ID": "id", "SHOPIFY_CLIENT_SECRET": "secret", "SHOPIFY_PRODUCT_WRITE_ENABLED": "true", "SHOPIFY_INVENTORY_ACTIVATION_ENABLED": "true"}},
		{"write needs location", map[string]string{"SHOPIFY_ENABLED": "true", "SHOPIFY_SHOP_DOMAIN": "octoflow-dev.myshopify.com", "SHOPIFY_CLIENT_ID": "id", "SHOPIFY_CLIENT_SECRET": "secret", "SHOPIFY_WRITE_ENABLED": "true"}},
		{"insecure webhook", map[string]string{"SHOPIFY_WEBHOOK_PUBLIC_URL": "http://example.com/hooks"}},
		{"private webhook", map[string]string{"SHOPIFY_WEBHOOK_PUBLIC_URL": "https://localhost/hooks"}},
		{"production dev store", map[string]string{"APP_ENV": "production", "DB_SSLMODE": "verify-full", "WEB_ORIGINS": "https://seller.example.com", "WEBVIEW_ORIGINS": "capacitor://localhost", "SHOPIFY_ENABLED": "true", "SHOPIFY_SHOP_DOMAIN": "octoflow-dev.myshopify.com", "SHOPIFY_CLIENT_ID": "id", "SHOPIFY_CLIENT_SECRET": "secret"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := From(read(tc.env))
			if err == nil {
				t.Fatal("invalid Shopify configuration was accepted")
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "app-id") {
				t.Fatal("Shopify credentials leaked in configuration error")
			}
		})
	}
}

func TestShopifyRequestedScopesAreCanonicalAndSandboxWriteIsEnvironmentGated(t *testing.T) {
	read := func(overrides map[string]string) func(string) string {
		return func(key string) string {
			if value, ok := overrides[key]; ok {
				return value
			}
			if key == "DB_PASSWORD" {
				return "db-secret-fixture"
			}
			return ""
		}
	}
	cfg, err := From(read(map[string]string{
		"APP_ENV": "test", "SHOPIFY_ENABLED": "true", "SHOPIFY_SHOP_DOMAIN": "octoflow-dev.myshopify.com",
		"SHOPIFY_CLIENT_ID": "client-fixture", "SHOPIFY_CLIENT_SECRET": "secret-fixture",
		"SHOPIFY_REQUESTED_SCOPES":     " read_products,write_inventory read_products, read_orders ",
		"SHOPIFY_SANDBOX_ALLOW_WRITES": "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"read_orders", "read_products", "write_inventory"}
	if len(cfg.Shopify.RequestedScopes) != len(want) || !cfg.Shopify.SandboxAllowWrites {
		t.Fatalf("unexpected Shopify config: %+v", cfg.Shopify)
	}
	for i := range want {
		if cfg.Shopify.RequestedScopes[i] != want[i] {
			t.Fatalf("requested scope %d = %q, want %q", i, cfg.Shopify.RequestedScopes[i], want[i])
		}
	}
	_, err = From(read(map[string]string{
		"APP_ENV": "production", "SHOPIFY_ENABLED": "true", "SHOPIFY_SHOP_DOMAIN": "octoflow-dev.myshopify.com",
		"SHOPIFY_CLIENT_ID": "client-fixture", "SHOPIFY_CLIENT_SECRET": "secret-fixture", "SHOPIFY_SANDBOX_ALLOW_WRITES": "true",
	}))
	if err == nil {
		t.Fatal("sandbox writes were enabled in production")
	}
	if strings.Contains(err.Error(), "secret-fixture") || strings.Contains(err.Error(), "client-fixture") {
		t.Fatal("configuration error leaked Shopify credentials")
	}
}

func TestAllocationTriggerModeConfig(t *testing.T) {
	read := func(mode string) func(string) string {
		return func(key string) string {
			switch key {
			case "DB_PASSWORD":
				return "db-secret-fixture"
			case "ALLOCATION_TRIGGER_MODE":
				return mode
			}
			return ""
		}
	}
	for _, tc := range []struct {
		mode    string
		want    string
		wantErr string
	}{
		{mode: "", want: "scan"},
		{mode: "scan", want: "scan"},
		{mode: "shadow", want: "shadow"},
		{mode: "event", want: "event"},
		{mode: "bogus", wantErr: "scan, shadow or event"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			cfg, err := From(read(tc.mode))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("mode %q error = %v, want %q", tc.mode, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.AllocationTriggerMode != tc.want {
				t.Fatalf("mode %q = %q, want %q", tc.mode, cfg.AllocationTriggerMode, tc.want)
			}
		})
	}
}

func TestAllocationTriggerModeDoesNotChangeInventorySyncMode(t *testing.T) {
	cfg, err := From(func(key string) string {
		switch key {
		case "DB_PASSWORD":
			return "db-secret-fixture"
		case "INVENTORY_SYNC_MODE":
			return "disabled"
		case "ALLOCATION_TRIGGER_MODE":
			return "shadow"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InventorySyncMode != "disabled" || cfg.AllocationTriggerMode != "shadow" {
		t.Fatalf("unexpected modes: inventory=%q allocation=%q", cfg.InventorySyncMode, cfg.AllocationTriggerMode)
	}
}

func TestAllocationRecoveryIntervalConfig(t *testing.T) {
	// Recovery is the event-mode safety net. A zero value disables it explicitly; the default
	// is deliberately short enough to catch a missed event within one operator-visible window.
	for _, tc := range []struct {
		name    string
		value   string
		want    time.Duration
		wantErr string
	}{
		{name: "default", value: "", want: 30 * time.Second},
		{name: "disabled", value: "0", want: 0},
		{name: "custom", value: "45s", want: 45 * time.Second},
		{name: "maximum", value: "1h", want: time.Hour},
		{name: "negative", value: "-1s", wantErr: "ALLOCATION_RECOVERY_INTERVAL"},
		{name: "too large", value: "2h", wantErr: "ALLOCATION_RECOVERY_INTERVAL"},
		{name: "invalid", value: "often", wantErr: "ALLOCATION_RECOVERY_INTERVAL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := From(func(key string) string {
				switch key {
				case "DB_PASSWORD":
					return "db-secret-fixture"
				case "ALLOCATION_RECOVERY_INTERVAL":
					return tc.value
				}
				return ""
			})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("value %q error = %v, want %q", tc.value, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("value %q was rejected: %v", tc.value, err)
			}
			if cfg.AllocationRecoveryInterval != tc.want {
				t.Fatalf("AllocationRecoveryInterval = %v, want %v", cfg.AllocationRecoveryInterval, tc.want)
			}
		})
	}
}

func TestAllocationTriggerModeCompatibilityMatrix(t *testing.T) {
	// The matrix is deliberately explicit. eda with SYNC_INTERVAL=0 keeps the dispatcher off
	// but the outbox writer and allocation executor alive, so all trigger modes remain valid
	// one-shot/tool settings. polling is a delivery mode, not a plan source, so it composes
	// with every trigger mode. disabled removes automatic core planning and therefore cannot
	// host event discovery; scan/shadow stay valid and simply produce no automatic work.
	for _, tc := range []struct {
		syncMode string
		interval string
		trigger  string
		wantErr  string
	}{
		{syncMode: "eda", interval: "1s", trigger: "scan"},
		{syncMode: "eda", interval: "1s", trigger: "shadow"},
		{syncMode: "eda", interval: "1s", trigger: "event"},
		{syncMode: "eda", interval: "0", trigger: "scan"},
		{syncMode: "eda", interval: "0", trigger: "shadow"},
		{syncMode: "eda", interval: "0", trigger: "event"},
		{syncMode: "polling", interval: "", trigger: "scan"},
		{syncMode: "polling", interval: "", trigger: "shadow"},
		{syncMode: "polling", interval: "", trigger: "event"},
		{syncMode: "disabled", interval: "", trigger: "scan"},
		{syncMode: "disabled", interval: "", trigger: "shadow"},
		{syncMode: "disabled", interval: "", trigger: "event", wantErr: "requires INVENTORY_SYNC_MODE"},
	} {
		name := tc.syncMode + "/" + tc.trigger
		if tc.interval != "" {
			name += "/interval=" + tc.interval
		}
		t.Run(name, func(t *testing.T) {
			cfg, err := From(func(key string) string {
				switch key {
				case "DB_PASSWORD":
					return "db-secret-fixture"
				case "INVENTORY_SYNC_MODE":
					return tc.syncMode
				case "SYNC_INTERVAL":
					return tc.interval
				case "ALLOCATION_TRIGGER_MODE":
					return tc.trigger
				}
				return ""
			})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("combination %s error = %v, want %q", name, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("combination %s was rejected: %v", name, err)
			}
			if cfg.InventorySyncMode != tc.syncMode || cfg.AllocationTriggerMode != tc.trigger {
				t.Fatalf("combination %s parsed as inventory=%q allocation=%q", name, cfg.InventorySyncMode, cfg.AllocationTriggerMode)
			}
		})
	}
}
