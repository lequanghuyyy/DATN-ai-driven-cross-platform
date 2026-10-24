//go:build integration

package orders

import (
	"context"
	"testing"
	"time"
)

func TestOrderListFiltersCountsAndPaginatesAcrossWholeScope(t *testing.T) {
	_, s := fixture(t)
	first, err := s.Create(context.Background(), "list-filter-a", cart("LISTSEARCH-A", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(context.Background(), first.ID, "list-filter-a-confirm", TransitionRequest{Status: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	second, err := s.Create(context.Background(), "list-filter-b", cart("LISTSEARCH-B", Line{SKU: sku42, Quantity: 1}))
	if err != nil {
		t.Fatal(err)
	}

	page, err := s.List(context.Background(), ListParams{Query: "listsearch", Limit: 1, Channel: "pos", Fulfillment: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Orders) != 1 || page.TotalCount != 2 || page.NextCursor == "" {
		t.Fatalf("search/filter/page metadata does not cover the full scope: %+v", page)
	}
	if page.StatusCounts["placed"] != 1 || page.StatusCounts["confirmed"] != 1 {
		t.Fatalf("status counts do not represent the full filtered scope: %+v", page.StatusCounts)
	}
	if page.Orders[0].ID != second.ID {
		t.Fatalf("first page returned %s, want newest matching order %s", page.Orders[0].ID, second.ID)
	}

	secondPage, err := s.List(context.Background(), ListParams{Query: "listsearch", Limit: 1, Channel: "pos", Fulfillment: "pending", Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(secondPage.Orders) != 1 || secondPage.Orders[0].ID != first.ID {
		t.Fatalf("filtered keyset page skipped or duplicated an order: %+v", secondPage)
	}
	if secondPage.NextCursor != "" {
		lastPage, err := s.List(context.Background(), ListParams{Query: "listsearch", Limit: 1, Channel: "pos", Fulfillment: "pending", Cursor: secondPage.NextCursor})
		if err != nil {
			t.Fatal(err)
		}
		if len(lastPage.Orders) != 0 || lastPage.NextCursor != "" {
			t.Fatalf("cursor after final full page returned unexpected rows: %+v", lastPage)
		}
	}

	confirmed, err := s.List(context.Background(), ListParams{Query: "listsearch", Status: "confirmed", Channel: "pos"})
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.TotalCount != 1 || confirmed.StatusCounts["placed"] != 1 || confirmed.StatusCounts["confirmed"] != 1 {
		t.Fatalf("selected status count and distribution are inconsistent: %+v", confirmed)
	}

	future := time.Now().UTC().Add(24 * time.Hour)
	dateFiltered, err := s.List(context.Background(), ListParams{Query: "listsearch", PlacedFrom: &future})
	if err != nil {
		t.Fatal(err)
	}
	if dateFiltered.TotalCount != 0 || len(dateFiltered.Orders) != 0 {
		t.Fatalf("date filter was not applied before pagination: %+v", dateFiltered)
	}
}

func TestOrderListFindsMatchesBeyondFirstPage(t *testing.T) {
	d, s := fixture(t)
	_, err := d.Pool.Exec(context.Background(), `
INSERT INTO orders(reference, channel_code, status, payment_status, fulfillment_status, currency,
                   item_count, total_minor, placed_at, updated_at)
SELECT 'FILLER-' || n, 'pos', 'placed', 'pending', 'pending', 'VND', 0, 0,
       clock_timestamp() - n * interval '1 second', clock_timestamp() - n * interval '1 second'
FROM generate_series(1, 59) AS n`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Pool.Exec(context.Background(), `
INSERT INTO orders(reference, channel_code, status, payment_status, fulfillment_status, currency,
                   item_count, total_minor, placed_at, updated_at)
VALUES ('ORDER-NEEDLE-60', 'pos', 'placed', 'pending', 'pending', 'VND', 0, 0,
        clock_timestamp() - interval '60 seconds', clock_timestamp() - interval '60 seconds')`)
	if err != nil {
		t.Fatal(err)
	}

	page, err := s.List(context.Background(), ListParams{Query: "needle-60", Limit: 25})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalCount != 1 || len(page.Orders) != 1 || page.Orders[0].Reference != "ORDER-NEEDLE-60" || page.NextCursor != "" {
		t.Fatalf("server search did not find the matching record beyond the first 50: %+v", page)
	}
}
