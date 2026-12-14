package woocommerce

import (
	"context"
	"encoding/json"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"net/http"
	"net/url"
	"time"
)

// NewReadTransportClient validates the same origins/allowlists as production.
// Only the network transport is injectable; the signed URL and auth stay intact.
func NewReadTransportClient(cfg config.WooCommerceConfig, transport http.RoundTripper) (*APIClient, error) {
	if transport == nil {
		return nil, ErrInvalidEndpoint
	}
	c, e := NewAPIClient(cfg)
	if e != nil {
		return nil, e
	}
	c.doer = &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c, nil
}

// OnboardingRead exposes only fixed GET routes. No caller can supply a URL,
// method, mutation body or an endpoint outside the verified store.
func (c *APIClient) OnboardingRead(ctx context.Context, op, parent, id string, q url.Values, target any) (http.Header, error) {
	var path []string
	switch op {
	case "site":
		resp, e := c.requestJSONAt(ctx, http.MethodGet, nil, q, nil, target, true)
		if e != nil {
			return nil, e
		}
		return resp.Header.Clone(), nil
	case "system":
		path = []string{"system_status"}
	case "products":
		path = []string{"products"}
	case "product":
		if !onboardingID(id) {
			return nil, &ClientError{Code: "INVALID_ENDPOINT"}
		}
		path = []string{"products", id}
	case "variations":
		if !onboardingID(parent) {
			return nil, &ClientError{Code: "INVALID_ENDPOINT"}
		}
		path = []string{"products", parent, "variations"}
	case "variation":
		if !onboardingID(parent) || !onboardingID(id) {
			return nil, &ClientError{Code: "INVALID_ENDPOINT"}
		}
		path = []string{"products", parent, "variations", id}
	case "orders":
		path = []string{"orders"}
	case "order":
		if !onboardingID(id) {
			return nil, &ClientError{Code: "INVALID_ENDPOINT"}
		}
		path = []string{"orders", id}
	case "refunds":
		if !onboardingID(parent) {
			return nil, &ClientError{Code: "INVALID_ENDPOINT"}
		}
		path = []string{"orders", parent, "refunds"}
	default:
		return nil, &ClientError{Code: "INVALID_ENDPOINT"}
	}
	resp, e := c.getPath(ctx, path, q, target)
	if e != nil {
		return nil, e
	}
	return resp.Header.Clone(), nil
}
func onboardingID(s string) bool {
	if s == "" || len(s) > 32 || s[0] == '0' {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func OnboardingIdentity(parent, variation string) (string, error) {
	if !onboardingID(parent) {
		return "", &ClientError{Code: "INVALID_RESPONSE"}
	}
	if variation == "" || variation == "0" {
		return "wc:p:" + parent, nil
	}
	if !onboardingID(variation) {
		return "", &ClientError{Code: "INVALID_RESPONSE"}
	}
	return "wc:v:" + parent + ":" + variation, nil
}

// The legacy parser supplies GMT interpretation. An explicit nonzero offset in
// a field claiming GMT is rejected rather than silently treated as shop time.
func ParseOnboardingGMT(value string) (time.Time, error) {
	if t, e := time.Parse(time.RFC3339Nano, value); e == nil {
		_, off := t.Zone()
		if off != 0 {
			return time.Time{}, &ClientError{Code: "INVALID_GMT"}
		}
	}
	raw, _ := json.Marshal(value)
	t, e := parseWooGMTTime(raw)
	if e != nil || t.IsZero() {
		return time.Time{}, &ClientError{Code: "INVALID_GMT"}
	}
	return t, nil
}
