// Package config reads and validates environment configuration. It never logs credentials.
package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const DefaultOrderPollInterval = 10 * time.Second

type Config struct {
	Env                string
	AIScenarioPreview  bool
	AIScenarioSKUs     []string
	AIOperationalScope bool
	HTTPAddr           string
	DBHost             string
	DBPort             uint16
	DBName             string
	DBUser             string
	DBPassword         string
	DBSSLMode          string
	DBMaxConns         int32
	DBTimeout          time.Duration
	SweepInterval      time.Duration
	SweepBatch         int32
	// SyncInterval is how often the outbox dispatcher looks for work, and SyncBatch bounds
	// one pass. A zero interval disables the dispatcher, which is a one-shot tool's setting
	// rather than a server's.
	//
	// Like the sweeper, the dispatcher is NOT gated on APP_ENV. It only talks to adapters,
	// and an adapter refuses any channel whose environment is not one it has been built
	// for — so running it everywhere cannot make this deployment write to a marketplace it
	// has no credential for.
	SyncInterval time.Duration
	SyncBatch    int32
	// InventorySyncMode selects Dispatcher delivery. The server also gates automatic Core
	// discovery when this is disabled; explicit allocation plans remain available.
	InventorySyncMode      string
	PollInterval           time.Duration
	OrderPollInterval      time.Duration
	AllocationWeights      map[string]int64
	ReconciliationEnabled  bool
	ReconciliationInterval time.Duration
	ReconciliationBatch    int
	// ReplayRetention and PruneInterval control the replay ledger's retention. They default to
	// ON, unlike every write route: pruning completed idempotency rows deletes no sales
	// history and no live state, and a table that grows without bound eventually stops taking
	// writes, which is the one failure that would take the whole API down with it.
	ReplayRetention time.Duration
	PruneInterval   time.Duration
	PruneBatch      int32
	// WebOrigins and WebViewOrigins are separate because a WebView origin cannot be trusted
	// the way a browser origin can: capacitor://localhost and https://localhost are sent by
	// the native shell, so a cookie scoped to them is a much weaker statement than one scoped
	// to the browser's origin.
	WebOrigins       []string
	WebViewOrigins   []string
	AuthSessionTTL   time.Duration
	OrderLoadEnabled bool
	// Default-off session/staging coordinator. No connector is enabled by this flag.
	OnboardingEnabled    bool
	OnboardingImageHosts []string
	Shopify              ShopifyConfig
	Ebay                 EbayConfig
	WooCommerce          WooCommerceConfig
	Lazada               LazadaConfig
	Tiki                 TikiConfig
	// LLMEncryptionKey encrypts the language-model API key an administrator saves in Settings (32 bytes, base64url in
	// LLM_ENCRYPTION_KEY). Without it the assistant can still be configured for a keyless local model, but a key cannot be stored.
	LLMEncryptionKey []byte
}

// LazadaConfig contains server-only credentials. Never serialize or log it.
type LazadaConfig struct {
	TestDropshippingChannelID                                                            string
	Enabled, WriteEnabled, ProductWriteEnabled, InventoryWriteEnabled, OrderWriteEnabled bool
	AppKey, AppSecret, CallbackURL, Country                                              string
	TokenEncryptionKey                                                                   []byte
}

// ShopifyConfig contains credentials only in process memory. Callers must never serialize or
// log it; status APIs use the integration repository's redacted view instead.
type ShopifyConfig struct {
	Enabled                    bool
	Environment                string
	ShopDomain                 string
	ClientID                   string
	ClientSecret               string
	APIVersion                 string
	RequestedScopes            []string
	WriteEnabled               bool
	InventoryWriteEnabled      bool
	ProductWriteEnabled        bool
	PublicationWriteEnabled    bool
	InventoryActivationEnabled bool
	SandboxAllowWrites         bool
	LocationGID                string
	WebhookPublicURL           string
}

// EbayConfig is Sandbox-only until an explicitly reviewed Production connector is built.
// OAuth tokens are encrypted before persistence and must never be logged or serialized.
type EbayConfig struct {
	Enabled               bool
	AppEnvironment        string
	Environment           string
	ClientID              string
	ClientSecret          string
	RedirectURI           string // eBay-issued RuName, not an arbitrary callback URL
	MarketplaceID         string
	TokenEncryptionKey    []byte
	InventoryWriteEnabled bool
	ProductPublishEnabled bool
	OrderWriteEnabled     bool
}

// WooCommerceConfig contains a single self-hosted development store's credentials in
// process memory only. Never serialize or log this value; API responses use the repository's
// redacted connection view.
type WooCommerceConfig struct {
	Enabled                  bool
	AppEnvironment           string
	BaseURL                  string
	DevelopmentInternalURL   string
	ConsumerKey              string
	ConsumerSecret           string
	WebhookSecret            string
	CallbackURL              string
	DevelopmentHostAllowlist []string
	ProductWriteEnabled      bool
	InventoryWriteEnabled    bool
	OrderWriteEnabled        bool
	OrderImportEnabled       bool
}

func Load() (Config, error) { return From(os.Getenv) }

// From accepts a lookup function so tests do not mutate process-wide environment.
func From(get func(string) string) (Config, error) {
	value := func(key, fallback string) string {
		if v := get(key); v != "" {
			return v
		}
		return fallback
	}
	for _, removed := range []string{"ALLOCATION_TRIGGER_MODE", "ALLOCATION_RECOVERY_INTERVAL"} {
		if strings.TrimSpace(get(removed)) != "" {
			return Config{}, fmt.Errorf("%s is no longer supported; automatic allocation discovery is event-triggered", removed)
		}
	}
	c := Config{Env: value("APP_ENV", "development"), HTTPAddr: value("HTTP_ADDR", "127.0.0.1:8080"), DBHost: value("DB_HOST", "127.0.0.1"), DBName: value("DB_NAME", "datt"), DBUser: value("DB_USER", "datt"), DBPassword: get("DB_PASSWORD"), DBSSLMode: value("DB_SSLMODE", "disable")}
	if c.Env != "development" && c.Env != "test" && c.Env != "production" {
		return c, fmt.Errorf("APP_ENV must be development, test or production")
	}
	c.AIScenarioPreview = c.Env == "development" && get("AI_SCENARIO_PREVIEW_ENABLED") == "true"
	c.AIOperationalScope = get("AI_OPERATIONAL_SCOPE_ENABLED") == "true"
	if c.AIScenarioPreview && c.AIOperationalScope {
		for _, sku := range strings.Split(get("AI_SCENARIO_EXECUTION_SKUS"), ",") {
			if sku = strings.TrimSpace(sku); sku != "" && sku != "*" {
				c.AIScenarioSKUs = append(c.AIScenarioSKUs, sku)
			}
		}
	}
	if key := strings.TrimSpace(get("LLM_ENCRYPTION_KEY")); key != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(key)
		if err != nil || len(decoded) != 32 {
			return c, fmt.Errorf("LLM_ENCRYPTION_KEY must be a base64url encoded 32-byte key")
		}
		c.LLMEncryptionKey = decoded
	}
	if _, p, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		return c, fmt.Errorf("HTTP_ADDR must be host:port")
	} else if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
		return c, fmt.Errorf("HTTP_ADDR port must be 1..65535")
	}
	if c.DBPassword == "" {
		return c, fmt.Errorf("DB_PASSWORD is required")
	}
	port, err := strconv.ParseUint(value("DB_PORT", "5432"), 10, 16)
	if err != nil || port == 0 {
		return c, fmt.Errorf("DB_PORT must be 1..65535")
	}
	c.DBPort = uint16(port)
	conns, err := strconv.ParseInt(value("DB_MAX_CONNS", "10"), 10, 32)
	if err != nil || conns < 1 || conns > 100 {
		return c, fmt.Errorf("DB_MAX_CONNS must be 1..100")
	}
	c.DBMaxConns = int32(conns)
	c.DBTimeout, err = time.ParseDuration(value("DB_TIMEOUT", "3s"))
	if err != nil || c.DBTimeout <= 0 || c.DBTimeout > 30*time.Second {
		return c, fmt.Errorf("DB_TIMEOUT must be >0 and <=30s")
	}
	// The sweeper runs in EVERY environment, including production: leaked holds are a
	// correctness bug, not a development affordance. A zero value disables it, which is
	// only useful for a one-shot tool that must not move stock.
	c.SweepInterval, err = time.ParseDuration(value("SWEEP_INTERVAL", "30s"))
	if err != nil || c.SweepInterval < 0 || c.SweepInterval > 10*time.Minute {
		return c, fmt.Errorf("SWEEP_INTERVAL must be >=0 and <=10m")
	}
	batch, err := strconv.ParseInt(value("SWEEP_BATCH", "200"), 10, 32)
	if err != nil || batch < 1 || batch > 10000 {
		return c, fmt.Errorf("SWEEP_BATCH must be 1..10000")
	}
	c.SweepBatch = int32(batch)

	c.SyncInterval, err = time.ParseDuration(value("SYNC_INTERVAL", "1s"))
	if err != nil || c.SyncInterval < 0 || c.SyncInterval > 10*time.Minute {
		return c, fmt.Errorf("SYNC_INTERVAL must be >=0 and <=10m")
	}
	syncBatch, err := strconv.ParseInt(value("SYNC_BATCH", "100"), 10, 32)
	if err != nil || syncBatch < 1 || syncBatch > 10000 {
		return c, fmt.Errorf("SYNC_BATCH must be 1..10000")
	}
	c.SyncBatch = int32(syncBatch)
	c.InventorySyncMode = value("INVENTORY_SYNC_MODE", "eda")
	switch c.InventorySyncMode {
	case "eda", "polling", "disabled":
	default:
		return c, fmt.Errorf("INVENTORY_SYNC_MODE must be eda, polling or disabled")
	}
	// Automatic Core allocation discovery uses durable outbox and membership-revision signals.
	c.OrderPollInterval, err = time.ParseDuration(value("ORDER_POLL_INTERVAL", DefaultOrderPollInterval.String()))
	if err != nil || c.OrderPollInterval < time.Second {
		return c, fmt.Errorf("ORDER_POLL_INTERVAL must be at least 1s")
	}
	c.PollInterval, err = time.ParseDuration(value("POLL_INTERVAL", "5s"))
	if err != nil || c.PollInterval < 0 || c.PollInterval > 10*time.Minute {
		return c, fmt.Errorf("POLL_INTERVAL must be >=0 and <=10m")
	}
	if c.InventorySyncMode == "polling" && c.PollInterval == 0 {
		return c, fmt.Errorf("POLL_INTERVAL must be >0 when INVENTORY_SYNC_MODE=polling")
	}
	c.ReconciliationEnabled, err = parseBool(value("RECONCILIATION_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("RECONCILIATION_ENABLED must be true or false")
	}
	c.ReconciliationInterval, err = time.ParseDuration(value("RECONCILIATION_INTERVAL", "1m"))
	if err != nil || c.ReconciliationInterval < 0 || c.ReconciliationInterval > 10*time.Minute {
		return c, fmt.Errorf("RECONCILIATION_INTERVAL must be >=0 and <=10m")
	}
	if c.ReconciliationEnabled && c.ReconciliationInterval == 0 {
		return c, fmt.Errorf("RECONCILIATION_INTERVAL must be >0 when reconciliation is enabled")
	}
	reconciliationBatch, err := strconv.Atoi(value("RECONCILIATION_BATCH_SIZE", "100"))
	if err != nil || reconciliationBatch < 1 || reconciliationBatch > 10000 {
		return c, fmt.Errorf("RECONCILIATION_BATCH_SIZE must be 1..10000")
	}
	c.ReconciliationBatch = reconciliationBatch
	c.AllocationWeights, err = parseAllocationWeights(value("INVENTORY_ALLOCATION_WEIGHTS", ""))
	if err != nil {
		return c, err
	}

	// Retention for the replay ledger, on for the same reason the sweeper is. The floor is
	// the important number here: a REPLAY_RETENTION of a few hours is a configuration that
	// looks reasonable and produces silent double-sells for any client whose network is bad
	// for longer than that, so a value under a day is rejected at startup rather than
	// accepted and believed. Zero disables pruning entirely, which is only useful for a
	// one-shot tool against a database being inspected.
	c.ReplayRetention, err = time.ParseDuration(value("REPLAY_RETENTION", "720h"))
	if err != nil || c.ReplayRetention < 0 || c.ReplayRetention > 365*24*time.Hour {
		return c, fmt.Errorf("REPLAY_RETENTION must be >=0 and <=8760h")
	}
	if c.ReplayRetention > 0 && c.ReplayRetention < 24*time.Hour {
		return c, fmt.Errorf("REPLAY_RETENTION under 24h risks a replayed request executing twice")
	}
	c.PruneInterval, err = time.ParseDuration(value("PRUNE_INTERVAL", "1h"))
	if err != nil || c.PruneInterval < 0 || c.PruneInterval > 24*time.Hour {
		return c, fmt.Errorf("PRUNE_INTERVAL must be >=0 and <=24h")
	}
	pruneBatch, err := strconv.ParseInt(value("PRUNE_BATCH", "500"), 10, 32)
	if err != nil || pruneBatch < 1 || pruneBatch > 10000 {
		return c, fmt.Errorf("PRUNE_BATCH must be 1..10000")
	}
	c.PruneBatch = int32(pruneBatch)
	switch c.DBSSLMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		return c, fmt.Errorf("DB_SSLMODE is invalid")
	}
	if c.Env == "production" && c.DBSSLMode != "verify-full" {
		return c, fmt.Errorf("production requires DB_SSLMODE=verify-full")
	}
	loadEnabled, err := parseBool(value("ORDER_LOAD_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("ORDER_LOAD_ENABLED must be true or false")
	}
	if c.Env == "production" && loadEnabled {
		return c, fmt.Errorf("ORDER_LOAD_ENABLED is forbidden in production")
	}
	c.OrderLoadEnabled = loadEnabled
	c.OnboardingEnabled, err = parseBool(value("ONBOARDING_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("ONBOARDING_ENABLED must be true or false")
	}
	for _, host := range strings.Split(value("ONBOARDING_IMAGE_HOSTS", ""), ",") {
		if trimmed := strings.TrimSpace(host); trimmed != "" {
			c.OnboardingImageHosts = append(c.OnboardingImageHosts, strings.ToLower(trimmed))
		}
	}
	webDefault := "http://localhost:5173,http://127.0.0.1:5173"
	webViewDefault := "capacitor://localhost,https://localhost"
	if c.Env == "production" && (value("WEB_ORIGINS", "") == "" || value("WEBVIEW_ORIGINS", "") == "") {
		return c, fmt.Errorf("production requires explicit WEB_ORIGINS and WEBVIEW_ORIGINS")
	}
	// WebView origins are split out rather than merged into the browser list because the
	// session cookie is scoped differently for each: a capacitor:// origin is the native
	// shell and gets a bearer token instead.
	c.WebOrigins, err = parseOrigins(value("WEB_ORIGINS", webDefault), func(u *url.URL) bool {
		if u.Scheme != "http" && u.Scheme != "https" {
			return false
		}
		if c.Env == "production" {
			host := strings.ToLower(u.Hostname())
			return u.Scheme == "https" && host != "localhost" && host != "127.0.0.1" && host != "::1"
		}
		return true
	})
	if err != nil {
		return c, fmt.Errorf("WEB_ORIGINS must contain exact browser origins; production requires non-local HTTPS")
	}
	// The WebView list is an allowlist of two literal origins, not "any https origin". A
	// native WebView can be pointed at an attacker page that merely claims to be a web
	// origin, so anything beyond the shell's own origins is refused here rather than
	// filtered later in a middleware.
	c.WebViewOrigins, err = parseOrigins(value("WEBVIEW_ORIGINS", webViewDefault), func(u *url.URL) bool {
		return u.String() == "capacitor://localhost" || u.String() == "https://localhost"
	})
	if err != nil {
		return c, fmt.Errorf("WEBVIEW_ORIGINS may contain only capacitor://localhost or https://localhost")
	}
	c.AuthSessionTTL, err = time.ParseDuration(value("AUTH_SESSION_TTL", "24h"))
	if err != nil || c.AuthSessionTTL < 5*time.Minute || c.AuthSessionTTL > 30*24*time.Hour {
		return c, fmt.Errorf("AUTH_SESSION_TTL must be between 5m and 720h")
	}
	c.Shopify, err = parseShopifyConfig(get, c.Env)
	if err != nil {
		return c, err
	}
	c.Ebay, err = parseEbayConfig(get, c.Env)
	if err != nil {
		return c, err
	}
	c.WooCommerce, err = parseWooCommerceConfig(get, c.Env)
	if err != nil {
		return c, err
	}
	c.Lazada, err = parseLazadaConfig(get)
	if err != nil {
		return c, err
	}
	c.Tiki, err = parseTikiConfig(get)
	if err != nil {
		return c, err
	}
	return c, nil
}

func parseLazadaConfig(get func(string) string) (LazadaConfig, error) {
	c := LazadaConfig{TestDropshippingChannelID: strings.TrimSpace(get("LAZADA_TEST_DROPSHIPPING_CHANNEL_ID")), AppKey: strings.TrimSpace(get("LAZADA_APP_KEY")), AppSecret: strings.TrimSpace(get("LAZADA_APP_SECRET")), CallbackURL: strings.TrimSpace(get("LAZADA_CALLBACK_URL")), Country: strings.ToLower(strings.TrimSpace(get("LAZADA_COUNTRY")))}
	if c.Country == "" {
		c.Country = "vn"
	}
	if c.Country != "vn" {
		return c, fmt.Errorf("LAZADA_COUNTRY must be vn")
	}
	for _, flag := range []struct {
		name   string
		target *bool
	}{{"LAZADA_ENABLED", &c.Enabled}, {"LAZADA_WRITE_ENABLED", &c.WriteEnabled}, {"LAZADA_PRODUCT_WRITE_ENABLED", &c.ProductWriteEnabled}, {"LAZADA_INVENTORY_WRITE_ENABLED", &c.InventoryWriteEnabled}, {"LAZADA_ORDER_WRITE_ENABLED", &c.OrderWriteEnabled}} {
		value := strings.TrimSpace(get(flag.name))
		if value == "" {
			value = "false"
		}
		parsed, err := parseBool(value)
		if err != nil {
			return c, fmt.Errorf("%s must be true or false", flag.name)
		}
		*flag.target = parsed
	}
	if c.ProductWriteEnabled && !c.WriteEnabled || c.InventoryWriteEnabled && !c.WriteEnabled || c.OrderWriteEnabled && !c.WriteEnabled || c.WriteEnabled && !c.Enabled {
		return c, fmt.Errorf("Lazada write flags require LAZADA_ENABLED and LAZADA_WRITE_ENABLED")
	}
	key := strings.TrimSpace(get("LAZADA_TOKEN_ENCRYPTION_KEY"))
	if key != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(key)
		if err != nil || len(decoded) != 32 {
			return c, fmt.Errorf("LAZADA_TOKEN_ENCRYPTION_KEY must be a base64url encoded 32-byte key")
		}
		c.TokenEncryptionKey = decoded
	}
	if c.Enabled {
		u, err := url.Parse(c.CallbackURL)
		if c.AppKey == "" || c.AppSecret == "" || len(c.TokenEncryptionKey) != 32 || err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/api/v1/integrations/lazada/oauth/callback" {
			return c, fmt.Errorf("LAZADA_ENABLED requires app credentials, a 32-byte encryption key, and the exact HTTPS callback URL")
		}
	}
	return c, nil
}

func parseWooCommerceConfig(get func(string) string, appEnv string) (WooCommerceConfig, error) {
	value := func(key, fallback string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return fallback
	}
	c := WooCommerceConfig{AppEnvironment: appEnv}
	var err error
	if c.Enabled, err = parseBool(value("WOOCOMMERCE_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("WOOCOMMERCE_ENABLED must be true or false")
	}
	if c.ProductWriteEnabled, err = parseBool(value("WOOCOMMERCE_PRODUCT_WRITE_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("WOOCOMMERCE_PRODUCT_WRITE_ENABLED must be true or false")
	}
	if c.InventoryWriteEnabled, err = parseBool(value("WOOCOMMERCE_INVENTORY_WRITE_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("WOOCOMMERCE_INVENTORY_WRITE_ENABLED must be true or false")
	}
	if c.OrderWriteEnabled, err = parseBool(value("WOOCOMMERCE_ORDER_WRITE_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("WOOCOMMERCE_ORDER_WRITE_ENABLED must be true or false")
	}
	if c.OrderImportEnabled, err = parseBool(value("WOOCOMMERCE_ORDER_IMPORT_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("WOOCOMMERCE_ORDER_IMPORT_ENABLED must be true or false")
	}
	if c.OrderWriteEnabled {
		if !c.Enabled {
			return c, fmt.Errorf("WOOCOMMERCE_ORDER_WRITE_ENABLED requires WOOCOMMERCE_ENABLED=true")
		}
		if appEnv == "production" {
			return c, fmt.Errorf("WooCommerce order lifecycle writes are limited to the development store")
		}
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(get("WOOCOMMERCE_BASE_URL")), "/")
	c.DevelopmentInternalURL = strings.TrimRight(strings.TrimSpace(get("WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL")), "/")
	c.ConsumerKey = strings.TrimSpace(get("WOOCOMMERCE_CONSUMER_KEY"))
	c.ConsumerSecret = strings.TrimSpace(get("WOOCOMMERCE_CONSUMER_SECRET"))
	c.WebhookSecret = strings.TrimSpace(get("WOOCOMMERCE_WEBHOOK_SECRET"))
	c.CallbackURL = strings.TrimSpace(get("WOOCOMMERCE_CALLBACK_URL"))
	allowlist := value("WOOCOMMERCE_DEVELOPMENT_HOST_ALLOWLIST", "wordpress")
	for _, host := range strings.Split(allowlist, ",") {
		host = strings.ToLower(strings.TrimSpace(host))
		if host == "" || strings.ContainsAny(host, "/:@?#") {
			return c, fmt.Errorf("WOOCOMMERCE_DEVELOPMENT_HOST_ALLOWLIST must contain hostnames only")
		}
		c.DevelopmentHostAllowlist = append(c.DevelopmentHostAllowlist, host)
	}
	if c.Enabled {
		if appEnv == "production" {
			return c, fmt.Errorf("the WooCommerce development-store connector is disabled in APP_ENV=production")
		}
		if c.BaseURL == "" || c.ConsumerKey == "" || c.ConsumerSecret == "" || c.WebhookSecret == "" || c.CallbackURL == "" {
			return c, fmt.Errorf("WOOCOMMERCE_ENABLED requires WOOCOMMERCE_BASE_URL, WOOCOMMERCE_CONSUMER_KEY, WOOCOMMERCE_CONSUMER_SECRET, WOOCOMMERCE_WEBHOOK_SECRET, and WOOCOMMERCE_CALLBACK_URL")
		}
		u, parseErr := url.Parse(c.BaseURL)
		if parseErr != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https") {
			return c, fmt.Errorf("WOOCOMMERCE_BASE_URL must be an HTTP(S) store origin without credentials, path, query, or fragment")
		}
		if u.Scheme == "http" && appEnv == "production" {
			return c, fmt.Errorf("HTTP WooCommerce URLs are not allowed in production")
		}
		if c.DevelopmentInternalURL != "" {
			internal, internalErr := url.Parse(c.DevelopmentInternalURL)
			if appEnv == "production" || u.Scheme != "http" || internalErr != nil || internal == nil || internal.Scheme != "http" || internal.Hostname() == "" || internal.User != nil || internal.RawQuery != "" || internal.Fragment != "" || (internal.Path != "" && internal.Path != "/") || !containsString(c.DevelopmentHostAllowlist, strings.ToLower(internal.Hostname())) {
				return c, fmt.Errorf("WOOCOMMERCE_DEVELOPMENT_INTERNAL_URL must be an allowlisted HTTP origin in non-production when the public store URL is HTTP")
			}
		} else if u.Scheme == "http" && !containsString(c.DevelopmentHostAllowlist, strings.ToLower(u.Hostname())) {
			return c, fmt.Errorf("HTTP WooCommerce URLs are allowed only for an explicitly allowlisted development host or with an allowlisted development internal URL")
		}
		callback, callbackErr := url.Parse(c.CallbackURL)
		internalCallback := callbackErr == nil && callback != nil && appEnv != "production" && callback.Scheme == "http" && strings.EqualFold(callback.Hostname(), "api") && callback.Port() == "8080" && callback.EscapedPath() == "/api/v1/webhooks/woocommerce" && callback.User == nil && callback.RawQuery == "" && callback.Fragment == ""
		if !internalCallback && !validWooCallbackURL(c.CallbackURL) {
			return c, fmt.Errorf("WOOCOMMERCE_CALLBACK_URL must be HTTPS, or the internal http://api callback in non-production")
		}
	}
	if c.ProductWriteEnabled {
		if !c.Enabled {
			return c, fmt.Errorf("WOOCOMMERCE_PRODUCT_WRITE_ENABLED requires WOOCOMMERCE_ENABLED=true")
		}
		if appEnv == "production" {
			return c, fmt.Errorf("WooCommerce product writes are limited to the verified development store")
		}
	}
	if c.InventoryWriteEnabled && !c.Enabled {
		return c, fmt.Errorf("WOOCOMMERCE_INVENTORY_WRITE_ENABLED requires WOOCOMMERCE_ENABLED=true")
	}
	if c.OrderImportEnabled && !c.Enabled {
		return c, fmt.Errorf("WOOCOMMERCE_ORDER_IMPORT_ENABLED requires WOOCOMMERCE_ENABLED=true")
	}
	return c, nil
}

func validWooCallbackURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !validPublicHTTPSURL(raw) {
		return false
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified()) {
		return false
	}
	return true
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func parseEbayConfig(get func(string) string, appEnv string) (EbayConfig, error) {
	value := func(key, fallback string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return fallback
	}
	var c EbayConfig
	c.AppEnvironment = appEnv
	c.Environment = strings.ToLower(value("EBAY_ENVIRONMENT", "sandbox"))
	if c.Environment != "sandbox" {
		return c, fmt.Errorf("EBAY_ENVIRONMENT must be sandbox; Production is not supported by this connector")
	}
	var err error
	if c.Enabled, err = parseBool(value("EBAY_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("EBAY_ENABLED must be true or false")
	}
	if c.InventoryWriteEnabled, err = parseBool(value("EBAY_INVENTORY_WRITE_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("EBAY_INVENTORY_WRITE_ENABLED must be true or false")
	}
	if c.ProductPublishEnabled, err = parseBool(value("EBAY_PRODUCT_PUBLISH_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("EBAY_PRODUCT_PUBLISH_ENABLED must be true or false")
	}
	if c.OrderWriteEnabled, err = parseBool(value("EBAY_ORDER_WRITE_ENABLED", "false")); err != nil {
		return c, fmt.Errorf("EBAY_ORDER_WRITE_ENABLED must be true or false")
	}
	if c.ProductPublishEnabled && !c.Enabled {
		return c, fmt.Errorf("EBAY_PRODUCT_PUBLISH_ENABLED requires EBAY_ENABLED=true")
	}
	if c.OrderWriteEnabled && !c.Enabled {
		return c, fmt.Errorf("EBAY_ORDER_WRITE_ENABLED requires EBAY_ENABLED=true")
	}
	c.ClientID = strings.TrimSpace(get("EBAY_CLIENT_ID"))
	c.ClientSecret = strings.TrimSpace(get("EBAY_CLIENT_SECRET"))
	c.RedirectURI = strings.TrimSpace(get("EBAY_REDIRECT_URI"))
	c.MarketplaceID = strings.ToUpper(value("EBAY_MARKETPLACE_ID", "EBAY_US"))
	if !regexp.MustCompile(`^EBAY_[A-Z0-9_]{2,24}$`).MatchString(c.MarketplaceID) {
		return c, fmt.Errorf("EBAY_MARKETPLACE_ID must be an eBay marketplace identifier such as EBAY_US")
	}
	key := strings.TrimSpace(get("EBAY_TOKEN_ENCRYPTION_KEY"))
	if key != "" {
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(key)
		if decodeErr != nil || len(decoded) != 32 {
			return c, fmt.Errorf("EBAY_TOKEN_ENCRYPTION_KEY must be a base64url encoded 32-byte key")
		}
		c.TokenEncryptionKey = decoded
	}
	if c.Enabled {
		if appEnv == "production" {
			return c, fmt.Errorf("the eBay Sandbox connector is disabled in APP_ENV=production")
		}
		if c.ClientID == "" || c.ClientSecret == "" || c.RedirectURI == "" || len(c.TokenEncryptionKey) != 32 {
			return c, fmt.Errorf("EBAY_ENABLED requires EBAY_CLIENT_ID, EBAY_CLIENT_SECRET, an eBay-issued EBAY_REDIRECT_URI RuName, and EBAY_TOKEN_ENCRYPTION_KEY")
		}
	}
	// Sandbox write capabilities are opt-in and remain guarded by the adapter as well as by
	// environment, seller verification, and OAuth scope checks. Never allow a misconfigured
	// production process to enable the Sandbox writer.
	if appEnv == "production" && (c.InventoryWriteEnabled || c.ProductPublishEnabled || c.OrderWriteEnabled) {
		return c, fmt.Errorf("eBay Sandbox write flags cannot be enabled in APP_ENV=production")
	}
	return c, nil
}

func parseShopifyConfig(get func(string) string, appEnv string) (ShopifyConfig, error) {
	value := func(key, fallback string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return fallback
	}
	var c ShopifyConfig
	var err error
	c.Environment = appEnv
	c.Enabled, err = parseBool(value("SHOPIFY_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("SHOPIFY_ENABLED must be true or false")
	}
	c.WriteEnabled, err = parseBool(value("SHOPIFY_WRITE_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("SHOPIFY_WRITE_ENABLED must be true or false")
	}
	c.InventoryWriteEnabled, err = parseBool(value("SHOPIFY_INVENTORY_WRITE_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("SHOPIFY_INVENTORY_WRITE_ENABLED must be true or false")
	}
	c.ProductWriteEnabled, err = parseBool(value("SHOPIFY_PRODUCT_WRITE_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("SHOPIFY_PRODUCT_WRITE_ENABLED must be true or false")
	}
	c.PublicationWriteEnabled, err = parseBool(value("SHOPIFY_PUBLICATION_WRITE_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("SHOPIFY_PUBLICATION_WRITE_ENABLED must be true or false")
	}
	c.InventoryActivationEnabled, err = parseBool(value("SHOPIFY_INVENTORY_ACTIVATION_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("SHOPIFY_INVENTORY_ACTIVATION_ENABLED must be true or false")
	}
	c.ShopDomain = strings.ToLower(value("SHOPIFY_SHOP_DOMAIN", ""))
	c.ClientID = strings.TrimSpace(get("SHOPIFY_CLIENT_ID"))
	c.ClientSecret = strings.TrimSpace(get("SHOPIFY_CLIENT_SECRET"))
	c.APIVersion = value("SHOPIFY_API_VERSION", "2026-10")
	c.RequestedScopes = parseScopeList(value("SHOPIFY_REQUESTED_SCOPES", ""))
	c.SandboxAllowWrites, err = parseBool(value("SHOPIFY_SANDBOX_ALLOW_WRITES", "false"))
	if err != nil {
		return c, fmt.Errorf("SHOPIFY_SANDBOX_ALLOW_WRITES must be true or false")
	}
	c.LocationGID = value("SHOPIFY_LOCATION_GID", "")
	c.WebhookPublicURL = value("SHOPIFY_WEBHOOK_PUBLIC_URL", "")

	if c.ShopDomain != "" && !validShopifyDomain(c.ShopDomain) {
		return c, fmt.Errorf("SHOPIFY_SHOP_DOMAIN must be a shop subdomain ending in .myshopify.com")
	}
	if !shopifyAPIVersion.MatchString(c.APIVersion) {
		return c, fmt.Errorf("SHOPIFY_API_VERSION must be a supported quarterly version such as 2026-10")
	}
	if c.LocationGID != "" && !shopifyLocationGID.MatchString(c.LocationGID) {
		return c, fmt.Errorf("SHOPIFY_LOCATION_GID must be a Shopify Location GID")
	}
	if c.WebhookPublicURL != "" && !validPublicHTTPSURL(c.WebhookPublicURL) {
		return c, fmt.Errorf("SHOPIFY_WEBHOOK_PUBLIC_URL must be a public HTTPS URL without credentials, query, or fragment")
	}
	if c.WriteEnabled && !c.Enabled {
		return c, fmt.Errorf("SHOPIFY_WRITE_ENABLED requires SHOPIFY_ENABLED=true")
	}
	if c.InventoryWriteEnabled && !c.Enabled {
		return c, fmt.Errorf("SHOPIFY_INVENTORY_WRITE_ENABLED requires SHOPIFY_ENABLED=true")
	}
	if c.ProductWriteEnabled && !c.Enabled {
		return c, fmt.Errorf("SHOPIFY_PRODUCT_WRITE_ENABLED requires SHOPIFY_ENABLED=true")
	}
	if c.PublicationWriteEnabled && (!c.Enabled || !c.ProductWriteEnabled) {
		return c, fmt.Errorf("SHOPIFY_PUBLICATION_WRITE_ENABLED requires Shopify and product writes to be enabled")
	}
	if c.InventoryActivationEnabled && (!c.Enabled || !c.ProductWriteEnabled) {
		return c, fmt.Errorf("SHOPIFY_INVENTORY_ACTIVATION_ENABLED requires Shopify and product writes to be enabled")
	}
	if c.InventoryActivationEnabled && !c.CanWriteInventory() {
		return c, fmt.Errorf("SHOPIFY_INVENTORY_ACTIVATION_ENABLED requires SHOPIFY_INVENTORY_WRITE_ENABLED or SHOPIFY_WRITE_ENABLED")
	}
	if c.SandboxAllowWrites && (!c.Enabled || (appEnv != "development" && appEnv != "test")) {
		return c, fmt.Errorf("SHOPIFY_SANDBOX_ALLOW_WRITES requires Shopify enabled in a non-production environment")
	}
	if c.CanWriteInventory() && c.LocationGID == "" {
		return c, fmt.Errorf("SHOPIFY_LOCATION_GID is required when Shopify writes are enabled")
	}
	if c.Enabled {
		if appEnv == "production" {
			return c, fmt.Errorf("the Shopify Dev Store connector is disabled in APP_ENV=production")
		}
		if c.ShopDomain == "" || c.ClientID == "" || c.ClientSecret == "" {
			return c, fmt.Errorf("SHOPIFY_ENABLED requires SHOPIFY_SHOP_DOMAIN, SHOPIFY_CLIENT_ID, and SHOPIFY_CLIENT_SECRET")
		}
	}
	return c, nil
}

// The original write switch also enables fulfillment. Inventory-only shops
// must not start the order progress worker or gain fulfillment permissions.
func (c ShopifyConfig) CanWriteInventory() bool {
	return c.WriteEnabled || c.InventoryWriteEnabled
}

func parseScopeList(raw string) []string {
	seen := make(map[string]struct{})
	scopes := make([]string, 0)
	for _, item := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}) {
		scope := strings.TrimSpace(item)
		if scope == "" {
			continue
		}
		if _, exists := seen[scope]; exists {
			continue
		}
		seen[scope] = struct{}{}
		scopes = append(scopes, scope)
	}
	sort.Strings(scopes)
	return scopes
}

var (
	shopifyAPIVersion  = regexp.MustCompile(`^20[0-9]{2}-(01|04|07|10)$`)
	shopifyLocationGID = regexp.MustCompile(`^gid://shopify/Location/[1-9][0-9]*$`)
)

func validShopifyDomain(domain string) bool {
	if len(domain) > 253 || !strings.HasSuffix(domain, ".myshopify.com") {
		return false
	}
	subdomain := strings.TrimSuffix(domain, ".myshopify.com")
	if subdomain == "" || len(subdomain) > 63 || subdomain[0] == '-' || subdomain[len(subdomain)-1] == '-' {
		return false
	}
	for _, r := range subdomain {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return true
}

func validPublicHTTPSURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return false
	}
	return true
}

func parseBool(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes":
		return true, nil
	case "0", "false", "no":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean")
	}
}

func parseAllocationWeights(raw string) (map[string]int64, error) {
	weights := make(map[string]int64)
	var total int64
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		channel, value, ok := strings.Cut(entry, "=")
		channel = strings.TrimSpace(channel)
		weight, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if !ok || err != nil || channel == "" || weight <= 0 || weight > 1_000_000-total {
			return nil, fmt.Errorf("INVENTORY_ALLOCATION_WEIGHTS must be channel=positive_weight pairs totaling at most 1000000")
		}
		if _, duplicate := weights[channel]; duplicate {
			return nil, fmt.Errorf("INVENTORY_ALLOCATION_WEIGHTS contains duplicate channel %q", channel)
		}
		for i, r := range channel {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (i > 0 && (r == '_' || r == '-'))) {
				return nil, fmt.Errorf("INVENTORY_ALLOCATION_WEIGHTS contains invalid channel %q", channel)
			}
		}
		if len(channel) > 32 {
			return nil, fmt.Errorf("INVENTORY_ALLOCATION_WEIGHTS contains invalid channel %q", channel)
		}
		weights[channel] = weight
		total += weight
	}
	return weights, nil
}

// parseOrigins accepts exact origins only. A wildcard, a path or a credential in an origin
// silently widens who may hold a session cookie, so each is a parse error rather than a value
// the caller is trusted to notice later.
func parseOrigins(raw string, ok func(*url.URL) bool) ([]string, error) {
	out := make([]string, 0)
	for _, origin := range strings.Split(raw, ",") {
		origin = strings.TrimSpace(origin)
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || !ok(u) {
			return nil, fmt.Errorf("origins must be exact (no wildcard, path, credentials or query): %q", origin)
		}
		out = append(out, origin)
	}
	return out, nil
}

// DatabaseURL escapes reserved password characters. Never write this URL to logs.
func (c Config) DatabaseURL() string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(c.DBUser, c.DBPassword), Host: net.JoinHostPort(c.DBHost, strconv.Itoa(int(c.DBPort))), Path: "/" + c.DBName}
	q := u.Query()
	q.Set("sslmode", c.DBSSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}
