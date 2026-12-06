package tiki

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func normalizationScope() NormalizationContext {
	return NormalizationContext{ShopID: "11111111-1111-4111-8111-111111111111",
		ChannelID: "22222222-2222-4222-8222-222222222222", SellerID: "5678",
		Currency: "VND", Source: "polling", ObservedAt: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)}
}

func TestProductObservationExactPresenceAndPrivacy(t *testing.T) {
	var p Product
	if json.Unmarshal(fixture(t, "product-v2.1.json"), &p) != nil ||
		normalizeProduct(&p, "tiki:catalog:v2.1", normalizationScope().ObservedAt) != nil {
		t.Fatal("documented product projection rejected")
	}
	fields := p.Observation.Fields
	for path, want := range map[string]string{"price": "9007199254740993.1250",
		"product_id": "12345678901234567890123456789012", "original_sku": "",
		"inventory.warehouse_stocks.0.warehouse_id":       "9007199254740993",
		"inventory.warehouse_stocks.0.quantity_reserved":  "-37",
		"inventory.warehouse_stocks.0.quantity_available": "0"} {
		if f := fields[path]; f.State != "value" || f.Value == nil || *f.Value != want {
			t.Fatalf("lost exact field %s: %+v", path, f)
		}
	}
	if fields["active"].State != "missing" || p.Active != nil ||
		fields["price"].Verification != "unverified" || fields["currency"].State != "missing" {
		t.Fatal("invented active/currency evidence")
	}
	raw, err := json.Marshal(p)
	if err != nil || strings.Contains(string(raw), "DO-NOT-RETAIN") ||
		!strings.Contains(string(raw), `"price":"9007199254740993.1250"`) ||
		!strings.Contains(string(raw), `"warehouse_id":"9007199254740993"`) {
		t.Fatalf("unsafe browser contract: %v %s", err, raw)
	}
	if p.fields != nil || channels.ValidateRemoteObservation(*p.Observation) != nil {
		t.Fatal("retained raw payload or invalid shared observation")
	}
}

func TestProductPresenceAndMalformedFields(t *testing.T) {
	for _, tc := range []struct {
		raw, state string
		valid      bool
	}{
		{`{}`, "missing", true}, {`{"active":null}`, "null", true}, {`{"active":0}`, "value", true},
		{`{"active":2}`, "value", true}, {`{"active":false}`, "", false},
		{`{"active":"0"}`, "value", true}, {`{"active":"1"}`, "value", true},
		{`{"active":"2"}`, "", false}, {`{"active":"false"}`, "", false},
		{`{"active":""}`, "", false}, {`{"active":"01"}`, "", false},
		{`{"active":0.0}`, "", false},
		{`{"price":1e3}`, "", false}, {`{"price":-1}`, "", false},
		{`{"price":"NaN"}`, "", false}, {`{"inventory":[]}`, "", false},
		{`{"images":[null]}`, "", false},
		{`{"images":[{"url":"javascript:alert(1)"}]}`, "", false},
		{`{"thumbnail":"https://example.invalid/image?token=secret"}`, "", false},
		{`{"inventory":{"warehouse_stocks":[{"warehouse_id":1},{"warehouse_id":1}]}}`, "", false},
		{`{"product_id":1,"id":2}`, "", false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			var p Product
			err := json.Unmarshal([]byte(tc.raw), &p)
			if err == nil {
				err = normalizeProduct(&p, "tiki:catalog:v2.1", normalizationScope().ObservedAt)
			}
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			if tc.valid && p.Observation.Fields["active"].State != tc.state {
				t.Fatal("presence collapsed")
			}
		})
	}
	var p Product
	if json.Unmarshal([]byte(`{"name":"`+strings.Repeat("x", maxProductPayload)+`"}`), &p) == nil {
		t.Fatal("unbounded product accepted")
	}
}

func TestOrderObservationUsesSharedContractWithoutBusinessInferences(t *testing.T) {
	result, err := NormalizeOrder(fixture(t, "order-v2.json"), normalizationScope())
	if err != nil {
		t.Fatal(err)
	}
	event := result.Event
	if orders.ValidateCanonicalOrderEvent(event) != nil || event.LifecycleTarget != "" ||
		event.EventType != orders.InboundUpdated || event.PaymentStatus != "unknown" ||
		event.AmountPaid != nil || event.AmountDue != nil || len(event.Refunds) != 0 {
		t.Fatal("normalization inferred a business transition or payment")
	}
	if event.EventTimestamp.Format(time.RFC3339) != "2020-08-15T04:10:02Z" ||
		event.Lines[0].ExternalLineID != "9007199254740993" || event.Lines[0].SKU != "" ||
		*event.MarketplaceTotal != "0" || *event.Lines[0].FinalLineTotal != "0" {
		t.Fatal("identity, zero money or UTC+07:00 conversion lost")
	}
	fields := result.Evidence.Fields
	if fields["payment.is_prepaid"].Value == nil || *fields["payment.is_prepaid"].Value != "false" ||
		fields["shipping.tracking_code"].State != "null" ||
		fields["store"].State != "missing" || *fields["invoice.total_seller_fee"].Value != "-69434.34" {
		t.Fatal("source evidence lost")
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "DO-NOT-RETAIN") {
		t.Fatal("PII escaped allowlist")
	}
}

func TestOrderUnknownAndInvalidEvidence(t *testing.T) {
	original := string(fixture(t, "order-v2.json"))
	for _, tc := range []struct {
		old, new string
		valid    bool
	}{
		{`"status": "complete"`, `"status": "FUTURE_STATUS"`, true},
		{`"is_rma": false`, `"is_rma": true`, true},
		{`"created_at": "2020-08-13 22:53:18"`, `"created_at": "2020-08-13T22:53:18Z"`, false},
		{`"quantity": 1`, `"quantity": 0`, false},
		{`"quantity": 1`, `"quantity": 1.5`, false},
		{`"id": 5678`, `"id": 5679`, false},
		{`"row_total": 0`, `"row_total": -1`, false},
		{`"price": 455000`, `"price": 9007199254740993.1250`, true},
		{`"code": "950030154"`, `"code": null`, false},
	} {
		t.Run(tc.new, func(t *testing.T) {
			raw := strings.Replace(original, tc.old, tc.new, 1)
			result, err := NormalizeOrder([]byte(raw), normalizationScope())
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			if tc.valid && (result.Event.LifecycleTarget != "" || result.Event.PaymentStatus != "unknown") {
				t.Fatal("unsafe enum/RMA inference")
			}
		})
	}
	for _, source := range []string{"tiki", "event_queue", ""} {
		scope := normalizationScope()
		scope.Source = source
		if _, err := NormalizeOrder([]byte(original), scope); err == nil {
			t.Fatal("bypassed shared source contract")
		}
	}
	scope := normalizationScope()
	scope.Currency = ""
	if _, err := NormalizeOrder([]byte(original), scope); err == nil {
		t.Fatal("invented currency")
	}
	if _, err := NormalizeOrder([]byte(strings.Repeat(" ", 256<<10+1)), normalizationScope()); err == nil {
		t.Fatal("unbounded order accepted")
	}
}

func TestSellerPresenceAndIdentityRemainFailClosed(t *testing.T) {
	for _, active := range []string{"", `,"active":null`, `,"active":0`, `,"active":2`, `,"active":1`} {
		var seller Seller
		err := json.Unmarshal([]byte(`{"id":5678,"name":"Synthetic"`+active+`}`), &seller)
		if err != nil {
			t.Fatal(err)
		}
		if (seller.validate("5678") == nil) != (active == `,"active":1`) {
			t.Fatal("unsafe seller identity")
		}
	}
}
