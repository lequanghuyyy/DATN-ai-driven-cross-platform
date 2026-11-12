package lazada

import "testing"

func TestCategoryIDRejectsUnsafePathValues(t *testing.T) {
	for _, id := range []string{"1", "123456789"} {
		if !validCategoryID(id) {
			t.Errorf("valid category ID %q was rejected", id)
		}
	}
	for _, id := range []string{"", "0", "01", "-1", "1/../../orders", "1%2F2", "1234567890123456789"} {
		if validCategoryID(id) {
			t.Errorf("unsafe category ID %q was accepted", id)
		}
	}
}
