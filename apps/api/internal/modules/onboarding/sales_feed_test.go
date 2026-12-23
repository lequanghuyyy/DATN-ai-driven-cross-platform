package onboarding

import (
	"testing"
	"time"
)

func salesGolden() (SalesQuery, []SalesMapping, []SalesWindow, []SalesRevision) {
	t := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	q := SalesQuery{ShopID: "shop", T: t, AsOf: t.Add(48 * time.Hour)}
	m := SalesMapping{ID: "map-A1", ListingID: "listing", ShopID: "shop", ChannelID: "woo", VariantID: "core", AccountKey: "seller", Environment: "production", Generation: 1, ExternalVariantID: "remote", SKU: "outside", Eligible: true, RecordedAt: t.Add(-time.Hour)}
	ws := []SalesWindow{}
	for i := 0; i < 12; i++ {
		a := t.Add(time.Duration(i) * 2 * time.Hour)
		ws = append(ws, SalesWindow{MappingKey: m.ID, Quota: "available", From: a, To: a.Add(2 * time.Hour), KnownAt: a.Add(2 * time.Hour), OrdersComplete: true, Separated: true})
	}
	created := t.Add(time.Hour)
	no := false
	zero := int64(0)
	r := SalesRevision{RegistryID: "order", ObservationID: "obs1", ChannelID: "woo", AccountKey: "seller", Environment: "production", Generation: 1, Fingerprint: "a", KnownAt: created, Order: OrderEvidence{SalesOrigin: "natural", ExternalOrderID: "huge-external-id", SourceAt: created, CreatedAt: &created, Revision: "1", Test: &no, State: "open", LinesComplete: true, ExpectedLineCount: 1, Lines: []OrderLineEvidence{{ID: "item", VariantID: "remote", SKU: "outside", Quantity: 3, Status: "pending", Cancelled: &zero}}}}
	return q, []SalesMapping{m}, ws, []SalesRevision{r}
}
func TestSalesGoldenQuantityCancellationReturnsAsOf(t *testing.T) {
	q, m, w, r := salesGolden()
	f := buildSalesFeed(q, []string{"woo"}, m, w, r)
	if f.Units == nil || *f.Units != 3 {
		t.Fatal(f)
	}
	next := r[0]
	next.ObservationID = "obs2"
	next.Fingerprint = "b"
	next.KnownAt = q.T.Add(30 * time.Hour)
	next.Order.SourceAt = q.T.Add(25 * time.Hour)
	next.Order.Revision = "2"
	next.Order.Lines = append([]OrderLineEvidence(nil), next.Order.Lines...)
	one := int64(1)
	next.Order.Lines[0].Cancelled = &one
	next.Order.Refunds = []OrderRefundEvidence{{ID: "refund", Amount: nil, ObservedAt: q.T.Add(29 * time.Hour)}}
	r = append(r, next)
	provisional := q
	provisional.AsOf = q.T.Add(24 * time.Hour)
	f = buildSalesFeed(provisional, []string{"woo"}, m, w, r)
	if f.Phase != "provisional" || f.Units == nil || *f.Units != 3 {
		t.Fatal(f)
	}
	f = buildSalesFeed(q, []string{"woo"}, m, w, r)
	if f.Units == nil || *f.Units != 2 || len(f.Lines[0].Refunds) != 1 {
		t.Fatal(f)
	}
	original := f.Digest
	late := next
	late.KnownAt = q.T.Add(49 * time.Hour)
	late.Order.SourceAt = q.T.Add(47 * time.Hour)
	late.Order.Revision = "3"
	late.Fingerprint = "late"
	three := int64(3)
	late.Order.Lines = append([]OrderLineEvidence(nil), next.Order.Lines...)
	late.Order.Lines[0].Cancelled = &three
	r = append(r, late)
	q.AsOf = q.T.Add(80 * time.Hour)
	if f = buildSalesFeed(q, []string{"woo"}, m, w, r); f.Digest != original {
		t.Fatal("late cancellation changed frozen cutoff", f)
	}
	r = append(r, r[0])
	if f = buildSalesFeed(q, []string{"woo"}, m, w, r); f.Units == nil || *f.Units != 2 {
		t.Fatal("replay counted twice", f)
	}
}
func TestSalesGoldenMissingExclusionsMapping(t *testing.T) {
	for _, kind := range []string{"warehouse", "stale_read", "test", "self", "hm", "simulated", "unknown_origin", "unmapped", "cancel_unknown", "unknown_status", "missing_page", "missing_shopify", "late_import", "quota", "gap", "mapping_ABA", "seller_changed", "mapping_backdated"} {
		t.Run(kind, func(t *testing.T) {
			q, m, w, r := salesGolden()
			chs := []string{"woo"}
			expectZero := false
			switch kind {
			case "warehouse":
				r[0].Order.SourceMetadata = map[string]string{"warehouse_code": "other"}
			case "stale_read":
				w[0].KnownAt = w[0].To.Add(3 * time.Hour)
			case "test":
				yes := true
				r[0].Order.Test = &yes
				expectZero = true
			case "self":
				r[0].Order.SalesOrigin = "self_purchase"
				expectZero = true
			case "hm":
				r[0].Order.SalesOrigin = "hm_seed"
				expectZero = true
			case "simulated":
				r[0].Environment = "simulated"
				expectZero = true
			case "unknown_origin":
				r[0].Order.SalesOrigin = ""
			case "unmapped":
				r[0].Order.Lines[0].VariantID = "unknown"
			case "cancel_unknown":
				r[0].Order.Lines[0].Cancelled = nil
			case "unknown_status":
				r[0].Order.Lines[0].Status = "new_upstream"
			case "missing_page":
				r[0].Order.LinesComplete = false
			case "missing_shopify":
				chs = append(chs, "shopify")
			case "late_import":
				r[0].KnownAt = q.T.Add(49 * time.Hour)
				expectZero = true
			case "quota":
				w[3].Quota = "exhausted"
			case "gap":
				w = w[1:]
			case "mapping_ABA":
				b := m[0]
				b.ID = "B"
				b.VariantID = "other"
				b.RecordedAt = q.T.Add(time.Hour)
				a := m[0]
				a.ID = "A2"
				a.RecordedAt = q.T.Add(2 * time.Hour)
				m = append(m, b, a)
			case "seller_changed":
				r[0].AccountKey = "different seller"
			case "mapping_backdated":
				m[0].RecordedAt = q.T.Add(time.Hour)
			}
			f := buildSalesFeed(q, chs, m, w, r)
			if expectZero {
				if f.Units == nil || *f.Units != 0 {
					t.Fatal(f)
				}
			} else if f.Units != nil {
				t.Fatal("missing became zero", f)
			}
		})
	}
}

func TestSalesR1EmptyOrderAndTrueZero(t *testing.T) {
	q, m, w, r := salesGolden()
	for _, bad := range []OrderEvidence{{LinesComplete: false, ExpectedLineCount: 1}, {LinesComplete: true, ExpectedLineCount: 1}, {LinesComplete: true, ExpectedLineCount: 0}} {
		n := r[0]
		n.Order.Lines = bad.Lines
		n.Order.LinesComplete = bad.LinesComplete
		n.Order.ExpectedLineCount = bad.ExpectedLineCount
		n.Order.SourceAt = n.Order.SourceAt.Add(time.Hour)
		n.Order.Revision = "2"
		n.Fingerprint = "empty"
		feed := buildSalesFeed(q, []string{"woo"}, m, w, append(r, n))
		if feed.State != "missing" || feed.Units != nil {
			t.Fatal("empty latest became zero", feed)
		}
	}
	feed := buildSalesFeed(q, []string{"woo"}, m, w, nil)
	if feed.State != "complete" || feed.Units == nil || *feed.Units != 0 {
		t.Fatal("true zero lost", feed)
	}
}
func TestSalesR2MappingTiePermutation(t *testing.T) {
	q, m, w, r := salesGolden()
	a := m[0]
	a.ID = "11111111-1111-4111-8111-111111111111"
	b := a
	b.ID = "22222222-2222-4222-8222-222222222222"
	for i := range w {
		w[i].MappingKey = b.ID
	}
	var digest string
	for _, pool := range [][]SalesMapping{{a, b}, {b, a}} {
		f := buildSalesFeed(q, []string{"woo"}, pool, w, r)
		if f.Units == nil || *f.Units != 3 || len(f.PinnedMappings) != 1 || f.PinnedMappings[0].ID != b.ID {
			t.Fatal(f)
		}
		if digest != "" && digest != f.Digest {
			t.Fatal("input order changed output")
		}
		digest = f.Digest
	}
}

func TestSalesUnknownOriginKeepsLegacyFingerprint(t *testing.T) {
	_, _, _, rs := salesGolden()
	o := rs[0].Order
	o.Currency = "VND"
	o.SalesOrigin = ""
	d := OrderDelivery{ShopID: "11111111-1111-4111-8111-111111111111", ChannelID: "22222222-2222-4222-8222-222222222222", Environment: "production", AccountKey: "seller", Generation: 1, Source: "polling", DeliveryKey: "key", Order: o}
	a, e := normalizeOrder(d)
	if e != nil {
		t.Fatal(e)
	}
	d.Order.SalesOrigin = "unknown"
	b, e := normalizeOrder(d)
	if e != nil || sessionHash(a.Order) != sessionHash(b.Order) {
		t.Fatal("unknown broke replay", e)
	}
}
