package onboarding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CheckoutController implements a no-adjustment handoff. The trusted store-side
// controller must hold checkout on every budget listing and attest an independent
// native stock read. It never receives a target quantity or seller credentials.
type CheckoutController struct {
	origin, key string
	client      *http.Client
	allowed     map[string]bool
}

func NewCheckoutController(origin, key string, allowed map[string]bool) (*CheckoutController, error) {
	if origin == "" && key == "" {
		return nil, nil
	}
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || len(strings.TrimSpace(key)) < 32 {
		return nil, errors.New("invalid onboarding checkout controller configuration")
	}
	return &CheckoutController{strings.TrimRight(origin, "/"), key, &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, allowed}, nil
}
func (c *CheckoutController) Enabled(platform string) bool {
	return c != nil && (platform == "shopify" || platform == "woocommerce" || platform == "lazada") && c.allowed[platform]
}
func (c *CheckoutController) CheckTargets(targets []CutoverTarget) error {
	if len(targets) == 0 {
		return ErrSessionInvalid
	}
	for _, t := range targets {
		if !c.Enabled(t.Platform) {
			return &handoffBlocked{"CHECKOUT_CONTROL_UNAVAILABLE"}
		}
		if t.Observed == nil || (t.InWriteScope && (t.Proposed == nil || *t.Observed != *t.Proposed)) {
			return &handoffBlocked{"STOCK_CHANGE_REQUIRED"}
		}
	}
	return nil
}

type checkoutItem struct {
	Listing    string                  `json:"listing_id"`
	Platform   string                  `json:"platform"`
	Channel    string                  `json:"channel_id"`
	Account    string                  `json:"account_key"`
	Generation string                  `json:"generation"`
	Product    string                  `json:"external_product_id"`
	Variant    string                  `json:"external_variant_id"`
	SKU        string                  `json:"external_sku"`
	Binding    HandoffInventoryBinding `json:"binding"`
}
type checkoutRequest struct {
	Execution string         `json:"execution_id"`
	Until     time.Time      `json:"until"`
	Items     []checkoutItem `json:"items"`
	Receipt   string         `json:"receipt_id,omitempty"`
	Listing   string         `json:"listing_id,omitempty"`
	Nonce     string         `json:"nonce"`
}
type checkoutReply struct {
	Nonce       string              `json:"nonce"`
	Execution   string              `json:"execution_id"`
	Control     HandoffControl      `json:"control"`
	Released    bool                `json:"released"`
	Observation *HandoffObservation `json:"observation,omitempty"`
}

func (c *CheckoutController) call(ctx context.Context, s HandoffScope, action, receipt, listing string) (checkoutReply, error) {
	var out checkoutReply
	if e := c.CheckTargets(s.Targets); e != nil {
		return out, e
	}
	body := checkoutRequest{Execution: s.ExecutionID, Until: s.WindowTo, Receipt: receipt, Listing: listing, Nonce: newSessionID()}
	for _, t := range s.Targets {
		b := s.InventoryBindings[t.ListingID]
		if b.Scope == "" || b.Policy == "" || b.RemoteSKU == "" || t.AccountKey == "" || t.Generation == "" {
			return out, ErrOrderIdentity
		}
		body.Items = append(body.Items, checkoutItem{t.ListingID, t.Platform, t.ChannelID, t.AccountKey, t.Generation, t.ProductID, t.VariantID, t.SKU, b})
	}
	req, e := http.NewRequestWithContext(ctx, "POST", c.origin+"/v1/checkout/"+action, bytes.NewReader(handoffJSON(body)))
	if e != nil {
		return out, ErrSessionUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Cache-Control", "no-store")
	if action == "hold" || action == "release" {
		req.Header.Set("Idempotency-Key", s.ExecutionID+"-"+action+"-"+sessionHash(s.WindowTo))
	}
	if e = s.Guard(ctx); e != nil {
		return out, e
	}
	res, e := c.client.Do(req)
	if e != nil {
		return out, ErrSessionUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return out, ErrSessionUnavailable
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 128*1024+1))
	if e != nil || len(raw) > 128*1024 || json.Unmarshal(raw, &out) != nil || out.Nonce != body.Nonce || out.Execution != s.ExecutionID ||
		(receipt != "" && out.Control.ReceiptID != receipt) || out.Released != (action == "release" || action == "released") ||
		(!out.Released && !validHandoffControl(out.Control, s)) {
		return out, ErrOrderIdentity
	}
	if action == "read" {
		var presence struct {
			Observation struct {
				Quantity *int64 `json:"quantity"`
			} `json:"observation"`
		}
		if json.Unmarshal(raw, &presence) != nil || presence.Observation.Quantity == nil {
			return out, ErrOrderIdentity
		}
	}
	return out, nil
}
func (c *CheckoutController) Quiesce(ctx context.Context, s HandoffScope) (HandoffControl, error) {
	r, e := c.call(ctx, s, "hold", "", "")
	if e == nil {
		e = c.VerifyControl(ctx, s, r.Control)
	}
	return r.Control, e
}
func (c *CheckoutController) VerifyControl(ctx context.Context, s HandoffScope, h HandoffControl) error {
	if !validHandoffControl(h, s) {
		return ErrOrderIdentity
	}
	_, e := c.call(ctx, s, "verify", h.ReceiptID, "")
	return e
}
func (c *CheckoutController) Observe(ctx context.Context, s HandoffScope, t CutoverTarget) (HandoffObservation, error) {
	var zero HandoffObservation
	if s.ControlReceipt == "" || t.Observed == nil {
		return zero, ErrOrderIdentity
	}
	r, e := c.call(ctx, s, "read", s.ControlReceipt, t.ListingID)
	if e != nil {
		return zero, e
	}
	if r.Observation == nil || r.Observation.Quantity != *t.Observed {
		return zero, ErrSessionStale
	}
	o := *r.Observation
	o.ObservedAt, e = s.ObservationTime(ctx)
	return o, e
}
func (c *CheckoutController) SetQuantity(context.Context, HandoffScope, CutoverTarget, int64, string) error {
	return &handoffBlocked{"STOCK_CHANGE_REQUIRED"}
}
func (c *CheckoutController) Release(ctx context.Context, s HandoffScope, h HandoffControl) error {
	if !validHandoffControl(h, s) {
		return ErrOrderIdentity
	}
	_, e := c.call(ctx, s, "release", h.ReceiptID, "")
	if e != nil {
		return e
	}
	_, e = c.call(ctx, s, "released", h.ReceiptID, "")
	return e
}
