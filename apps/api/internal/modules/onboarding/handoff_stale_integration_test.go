//go:build integration

package onboarding

import (
	"context"
	"errors"
	"testing"
)

func TestHandoffFreshHardConflictAndSourceChanges(t *testing.T) {
	for _, kind := range []string{"core_hard_conflict", "generation", "native_price"} {
		t.Run(kind, func(t *testing.T) {
			h := newHandoffFixture(t, false, 47)
			ctx := context.Background()
			before := handoffStockSnapshot(t, h.c.f)
			switch kind {
			case "core_hard_conflict":
				mustSessionSQL(t, h.c.f.db.Pool, `UPDATE product_variants SET size='L' WHERE id=$1::uuid`, h.c.variant)
				p := h.c.preview(t, "fresh-core-conflict")
				h.in.PreviewID = p.ID
				h.in.Digest = p.Digest
				_, e := h.s.ConfirmHandoff(ctx, h.c.f.admin, h.c.se.ID, "hard-conflict", h.in)
				var blocked *handoffBlocked
				if !errors.As(e, &blocked) || blocked.Code != "CATALOG_HARD_CONFLICT" {
					t.Fatal(e)
				}
			case "generation":
				mustSessionSQL(t, h.c.f.db.Pool, `UPDATE woocommerce_connections SET site_url='http://replacement.invalid' WHERE channel_id=$1::uuid`, h.c.f.woo)
				if _, e := h.s.ConfirmHandoff(ctx, h.c.f.admin, h.c.se.ID, "old-generation", h.in); !errors.Is(e, ErrSessionStale) {
					t.Fatal(e)
				}
			case "native_price":
				price := "200"
				h.c.n.variant.Price = &price
				h.confirm(t)
				for i := 0; i < 3; i++ {
					if e := h.w.RunOnce(ctx); e != nil {
						t.Fatal(e)
					}
					j := h.read(t)
					if j.Status == "PARTIAL" {
						if j.CoreApplied {
							t.Fatal(j)
						}
						break
					}
				}
				if h.read(t).Status != "PARTIAL" {
					t.Fatal(h.read(t))
				}
			}
			if before != handoffStockSnapshot(t, h.c.f) || len(h.p.writes) != 0 {
				t.Fatal("stale evidence caused a business/native write")
			}
		})
	}
}
