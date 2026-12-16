//go:build integration

package onboarding

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestHistoricalNativeIDUniquenessAndAccountScope(t *testing.T) {
	f := newSessionFixture(t)
	firstVariant := ""
	for i := 0; i < 2; i++ {
		product := testfixtures.ID(t, f.db.Pool, `INSERT INTO products(name,status,is_active,currency) VALUES('Authored ambiguous native','active',true,'VND') RETURNING id::text`)
		sku := fmt.Sprintf("HISTORY-AMB-%d", i)
		variant := testfixtures.ID(t, f.db.Pool, `INSERT INTO product_variants(product_id,sku,color,size,price_minor) VALUES($1::uuid,$2,'BLACK','M',100) RETURNING id::text`, product, sku)
		mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer) VALUES($1::uuid,50,0,0)`, variant)
		_, e := f.db.Pool.Exec(context.Background(), `INSERT INTO channel_listings(channel_id,variant_id,external_variant_id,external_sku,listed,allocation_state) VALUES($1::uuid,$2::uuid,'duplicated-native',$3,true,'participating')`, f.woo, variant, sku)
		if i == 0 {
			if e != nil {
				t.Fatal(e)
			}
			firstVariant = variant
		} else {
			var unique *pgconn.PgError
			if !errors.As(e, &unique) || unique.Code != "23505" || unique.ConstraintName != "channel_listings_channel_external_variant_unique" {
				t.Fatal("native duplicate not fenced", e)
			}
			mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_listings(channel_id,variant_id,external_variant_id,external_sku,listed,allocation_state) VALUES($1::uuid,$2::uuid,'duplicated-native',$3,true,'participating')`, f.lazadaA, variant, sku)
		}
	}
	se := f.create(t, f.woo)
	n := &historyNative{f: f}
	wrongParent := false
	n.read = func(s ReadScope, p PageRequest) (OrderReadPage, error) {
		d := historyDelivery(s, "AMBIGUOUS-19")
		for i := range d.Order.Lines {
			d.Order.Lines[i].ProductID = ""
			d.Order.Lines[i].VariantID = "duplicated-native"
			d.Order.Lines[i].ListingID = ""
			d.Order.Lines[i].SKU = ""
			if wrongParent {
				d.Order.Lines[i].ProductID = "wrong-parent"
			}
		}
		if wrongParent {
			d.Order.Revision = "2"
			d.Order.SourceAt = d.Order.SourceAt.Add(1000000000)
		}
		return historyPage(s, p, d), nil
	}
	s := NewHistoricalOrderImportService(f.db.Pool, map[string]NativeReader{"woocommerce": n})
	before := testfixtures.HistoryBusinessSnapshot(t, f.db.Pool)
	j := historyStart(t, f, s, se, se.Scopes[0].ID, "ambiguous")
	r := historyReport(t, f, s, j)
	if j.Status != "COMPLETE" || len(r.Orders) != 1 || len(r.Orders[0].UnresolvedLines) != 0 || r.Orders[0].VerifiedLines["native:1"] != firstVariant || r.Orders[0].VerifiedLines["native:2"] != firstVariant || r.Orders[0].TakeoverEligible {
		t.Fatal("mapping crossed accounts", r)
	}
	wrongParent = true
	j = historyStart(t, f, s, se, se.Scopes[0].ID, "wrong-parent")
	r = historyReport(t, f, s, j)
	if len(r.Orders[0].UnresolvedLines) != 2 || len(r.Orders[0].VerifiedLines) != 0 {
		t.Fatal("wrong native parent fell back to a variant", r)
	}
	if testfixtures.HistoryBusinessSnapshot(t, f.db.Pool) != before {
		t.Fatal("identity ambiguity changed business state")
	}
	_, e := s.HistoryReport(context.Background(), f.staff, se.ID, j.ID, f.shop, "", 100)
	if e != nil {
		t.Fatal("authorized read member blocked", e)
	}
}
