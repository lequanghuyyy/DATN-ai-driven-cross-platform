package orders

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestListParamsParsesSearchAndFilterBoundaries(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/v1/orders?q=ORD-42&fulfillment_status=shipped&placed_from=2026-10-01&placed_to=2026-10-25", nil)
	params, err := listParams(r)
	if err != nil {
		t.Fatal(err)
	}
	if params.Query != "ORD-42" || params.Fulfillment != "shipped" {
		t.Fatalf("search filters not parsed: %+v", params)
	}
	if params.PlacedFrom == nil || !params.PlacedFrom.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("placed_from was not interpreted as UTC midnight: %v", params.PlacedFrom)
	}
	if params.PlacedTo == nil || !params.PlacedTo.Equal(time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("placed_to was not interpreted as UTC midnight: %v", params.PlacedTo)
	}
}

func TestListParamsRejectsUnsupportedOrInvertedFilters(t *testing.T) {
	for _, target := range []string{
		"/api/v1/orders?fulfillment_status=cancelled",
		"/api/v1/orders?placed_from=2026-10-25&placed_to=2026-10-01",
		"/api/v1/orders?placed_from=2026-10-01T00:00:00",
		"/api/v1/orders?q=" + strings.Repeat("x", 257),
	} {
		r := httptest.NewRequest("GET", target, nil)
		if _, err := listParams(r); err == nil {
			t.Errorf("accepted invalid order-list filter: %s", target)
		}
	}
}
