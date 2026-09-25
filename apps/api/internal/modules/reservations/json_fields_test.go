package reservations

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJSONFieldsMatchContractExactly(t *testing.T) {
	for _, body := range []string{`{"Quantity":1}`, `{"quantity":1,"Quantity":2}`, `{"SKU":"A"}`, `{"Reservation_ID":"30000000-0000-4000-8000-000000000001"}`} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "case-test")
		w := httptest.NewRecorder()
		stub := &commandStub{}
		Handler{Service: stub}.Reserve(w, r)
		if w.Code != 400 || stub.calls != 0 {
			t.Fatalf("noncanonical field accepted: %s", body)
		}
	}
}
