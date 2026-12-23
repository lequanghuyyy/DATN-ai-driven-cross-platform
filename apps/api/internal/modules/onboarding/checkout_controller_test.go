package onboarding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestThreeStoreNoStockChange(t *testing.T) {
	ctx := context.Background()
	s := HandoffScope{ExecutionID: "exec", WindowTo: time.Now().Add(time.Minute), InventoryBindings: map[string]HandoffInventoryBinding{}, Guard: func(context.Context) error { return nil }, ObservationTime: func(context.Context) (time.Time, error) { return time.Now(), nil }}
	control := HandoffControl{ReceiptID: "hold", Verified: true, Until: s.WindowTo}
	allowed := map[string]bool{}
	for i, p := range []string{"shopify", "woocommerce", "lazada"} {
		q := int64(i)
		s.Targets = append(s.Targets, CutoverTarget{ListingID: p, Platform: p, Generation: "1", AccountKey: p, SKU: "shoe", InWriteScope: true, Observed: &q, Proposed: &q})
		s.InventoryBindings[p] = HandoffInventoryBinding{Scope: "loc", Policy: "test", RemoteSKU: "shoe"}
		control.ListingIDs = append(control.ListingIDs, p)
		allowed[p] = true
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b checkoutRequest
		if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.Items) != 3 {
			t.Error("scope")
			return
		}
		reply := checkoutReply{Execution: b.Execution, Nonce: b.Nonce, Control: control}
		switch strings.TrimPrefix(r.URL.Path, "/v1/checkout/") {
		case "hold", "verify":
		case "release", "released":
			reply.Released = true
		case "read":
			for _, target := range s.Targets {
				if target.ListingID == b.Listing {
					reply.Observation = &HandoffObservation{Quantity: *target.Observed}
				}
			}
		default:
			t.Error("unexpected stock operation")
		}
		json.NewEncoder(w).Encode(reply)
	}))
	defer server.Close()
	c, e := NewCheckoutController(server.URL, strings.Repeat("a", 32), allowed)
	if e != nil {
		t.Fatal(e)
	}
	c.client.Transport = server.Client().Transport
	h, e := c.Quiesce(ctx, s)
	if e != nil {
		t.Fatal(e)
	}
	s.ControlReceipt = h.ReceiptID
	for _, target := range s.Targets {
		if _, e = c.Observe(ctx, s, target); e != nil {
			t.Fatal(e)
		}
	}
	if e = c.Release(ctx, s, h); e != nil {
		t.Fatal(e)
	}
	if c.SetQuantity(ctx, s, s.Targets[0], 4, "key") == nil {
		t.Fatal("write allowed")
	}
	q := int64(5)
	s.Targets[0].Proposed = &q
	if c.CheckTargets(s.Targets) == nil {
		t.Fatal("changed stock allowed")
	}
}
