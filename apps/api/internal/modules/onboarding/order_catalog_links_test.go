package onboarding

import "testing"

func TestCatalogLinkMetadataContract(t *testing.T) {
	for _, tc := range []struct {
		name  string
		meta  map[string]string
		valid bool
	}{
		{"legacy", nil, true},
		{"unverified", map[string]string{"catalog_link_state": "UNVERIFIED", "catalog_link_reason": "CATALOG_IDS_MISSING"}, true},
		{"missing_reason", map[string]string{"catalog_link_state": "UNVERIFIED"}, false},
		{"missing_state", map[string]string{"catalog_link_reason": "CATALOG_IDS_MISSING"}, false},
		{"false_verification", map[string]string{"catalog_link_state": "VERIFIED", "catalog_link_reason": "CATALOG_IDS_MISSING"}, false},
		{"unknown_reason", map[string]string{"catalog_link_state": "UNVERIFIED", "catalog_link_reason": "unknown"}, false},
		{"unknown_field", map[string]string{"catalog_access_token": "forbidden"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if validLazadaLineMetadata(tc.meta) != tc.valid {
				t.Fatal("catalog-link evidence contract")
			}
		})
	}
}
